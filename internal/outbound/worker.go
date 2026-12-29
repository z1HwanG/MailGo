// Package outbound delivers queued mail to remote MX hosts or a configured relay.
package outbound

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	netmail "net/mail"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-sasl"
	smtpclient "github.com/emersion/go-smtp"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/notify"
	"github.com/z1HwanG/MailGo/internal/store"
)

const (
	deliveryConcurrency  = 4
	perDomainConcurrency = 2
	deliveryPollInterval = 15 * time.Second
	deliveryItemTimeout  = 2 * time.Minute
)

// Worker polls the PostgreSQL outbound_queue with a bounded delivery pool.
type Worker struct {
	cfg            config.Config
	db             *store.DB
	mail           *maildir.Store
	notifier       *notify.Notifier
	wake           chan struct{}
	domainLimits   *domainLimiter
	claim          func(context.Context, int) ([]store.QueueItem, error)
	claimExcluding func(context.Context, int, []string) ([]store.QueueItem, error)
	completeBounce func(ctx context.Context, queueID int64, claimToken, owner, from, subject, relpath string, size int64) error
}

// New creates a bounded outbound worker pool.
func New(cfg config.Config, db *store.DB) *Worker {
	return &Worker{
		cfg: cfg, db: db, wake: make(chan struct{}, 1),
		domainLimits: newDomainLimiter(perDomainConcurrency),
	}
}

// EnableLocalDelivery lets the queue deliver local recipients directly so mixed
// local+remote web submissions are atomic at enqueue time and never half-delivered.
func (w *Worker) EnableLocalDelivery(mailStore *maildir.Store, notifier *notify.Notifier) {
	w.mail = mailStore
	w.notifier = notifier
}

// Notify wakes the worker so newly queued mail is attempted promptly.
func (w *Worker) Notify() {
	if w.wake == nil {
		return
	}
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Run blocks until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) {
	jobs := make(chan store.QueueItem)
	done := make(chan store.QueueItem, deliveryConcurrency)
	var workers sync.WaitGroup
	for i := 0; i < deliveryConcurrency; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for it := range jobs {
				w.process(ctx, it)
				done <- it
			}
		}()
	}
	w.dispatch(ctx, jobs, done)
	close(jobs)
	workers.Wait()
}

func (w *Worker) dispatch(ctx context.Context, jobs chan<- store.QueueItem, done <-chan store.QueueItem) {
	available := deliveryConcurrency
	inflight := map[int64][]string{}
	keyCounts := map[string]int{}
	w.processPendingBounces(ctx)
	fill := func() {
		for available > 0 && ctx.Err() == nil {
			blocked := blockedDeliveryKeys(keyCounts, perDomainConcurrency)
			for _, key := range blocked {
				if strings.HasPrefix(key, "relay:") {
					return
				}
			}
			claimLimit := 1
			if len(keyCounts) == 0 {
				claimLimit = available
				if claimLimit > perDomainConcurrency {
					claimLimit = perDomainConcurrency
				}
			}
			items, err := w.claimJobs(ctx, claimLimit, blocked)
			if err != nil {
				log.Printf("queue claim failed: %v", err)
				return
			}
			if len(items) == 0 {
				return
			}
			for _, it := range items {
				keys := w.deliveryLimitKeys(it.Recipients)
				inflight[it.ID] = keys
				for _, key := range keys {
					keyCounts[key]++
				}
				select {
				case jobs <- it:
					available--
				case <-ctx.Done():
					return
				}
			}
		}
	}
	fill()
	ticker := time.NewTicker(deliveryPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
			w.processPendingBounces(ctx)
			fill()
		case it := <-done:
			for _, key := range inflight[it.ID] {
				if keyCounts[key] <= 1 {
					delete(keyCounts, key)
				} else {
					keyCounts[key]--
				}
			}
			delete(inflight, it.ID)
			available++
			fill()
		case <-ticker.C:
			w.processPendingBounces(ctx)
			fill()
		}
	}
}

func blockedDeliveryKeys(counts map[string]int, limit int) []string {
	if limit <= 0 {
		return nil
	}
	var blocked []string
	for key, count := range counts {
		if count >= limit {
			blocked = append(blocked, key)
		}
	}
	sort.Strings(blocked)
	return blocked
}

func (w *Worker) claimJobs(ctx context.Context, limit int, excludedDomains []string) ([]store.QueueItem, error) {
	if w.claim != nil {
		return w.claim(ctx, limit)
	}
	if w.claimExcluding != nil {
		return w.claimExcluding(ctx, limit, excludedDomains)
	}
	return w.db.ClaimPendingExcluding(ctx, limit, excludedDomains)
}

func (w *Worker) process(ctx context.Context, it store.QueueItem) {
	itemCtx, cancel := context.WithTimeout(ctx, deliveryItemTimeout)
	remaining, delivered, permFailed, err := w.deliver(itemCtx, it)
	cancel()
	attempts := it.Attempts + 1
	result := buildQueueResult(it, attempts, remaining, delivered, permFailed, err)
	result.AttemptFailures = buildAttemptFailures(permFailed, remaining, err)
	result.DeliveredRecipients = deliveredNames(delivered)
	result.LegacyFailureHistory = legacyFailureHistory(it)
	if result.Done && (result.Outcome == "failed" || result.Outcome == "partial") {
		result.OriginalSubject, result.OriginalMessageID, result.AutoGenerated = originalMailMetadata(it.SpoolPath)
	}
	cleanupSpool := result.Done && len(result.Recipients) == 0
	resultCtx, resultCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	merr := w.db.UpdateQueueResult(resultCtx, it.ID, it.ClaimToken, result)
	resultCancel()
	if merr != nil {
		log.Printf("queue result update failed for #%d: %v", it.ID, merr)
		return
	}
	if cleanupSpool {
		if rerr := os.Remove(it.SpoolPath); rerr != nil && !os.IsNotExist(rerr) {
			log.Printf("queue spool cleanup failed for #%d: %v", it.ID, rerr)
		}
	}
	w.processPendingBounces(ctx)
}

// legacyFailureHistory reports whether an upgraded in-flight job already carried failure
// history that cannot be reconstructed into structured per-recipient bounce reasons.
func legacyFailureHistory(it store.QueueItem) bool {
	return it.HadPermanentFailure || it.Outcome == "partial"
}

func deliveredNames(delivered map[string]bool) []string {
	out := make([]string, 0, len(delivered))
	for name, ok := range delivered {
		if ok {
			out = append(out, name)
		}
	}
	return out
}

func buildQueueResult(it store.QueueItem, attempts int, remaining []string, delivered map[string]bool, permFailed map[string]string, deliveryErr error) store.QueueResult {
	priorPartial := it.Outcome == "partial"
	hadDelivery := it.HadDelivery || priorPartial || len(delivered) > 0
	hadPermanentFailure := it.HadPermanentFailure || priorPartial || len(permFailed) > 0
	done, retrySecs, outcome := queueResult(remaining, attempts, hadDelivery, hadPermanentFailure)
	var lastError string
	if len(permFailed) > 0 {
		lastError = combineErrText(nil, permFailed)
		if it.HadPermanentFailure || priorPartial {
			lastError = mergePermanentErrorText(it.LastError, lastError)
		}
	} else if it.HadPermanentFailure || priorPartial {
		lastError = it.LastError
	} else {
		lastError = combineErrText(deliveryErr, nil)
	}
	return store.QueueResult{
		Recipients:          remaining,
		Attempts:            attempts,
		LastError:           lastError,
		Done:                done,
		RetrySecs:           retrySecs,
		Outcome:             outcome,
		HadDelivery:         hadDelivery,
		HadPermanentFailure: hadPermanentFailure,
	}
}

func queueResult(remaining []string, attempts int, hadDelivery, hadPermanentFailure bool) (done bool, retrySecs int, outcome string) {
	if len(remaining) > 0 && attempts < 10 {
		return false, retryDelay(attempts), "retrying"
	}
	done = true
	if !hadDelivery {
		outcome = "failed"
	} else if len(remaining) > 0 || hadPermanentFailure {
		outcome = "partial"
	} else {
		outcome = "delivered"
	}
	return done, retrySecs, outcome
}

func combineErrText(err error, permFailed map[string]string) string {
	var parts []string
	if err != nil {
		parts = append(parts, err.Error())
	}
	for rcpt, reason := range permFailed {
		parts = append(parts, rcpt+": "+reason)
	}
	sort.Strings(parts)
	return strings.Join(parts, "; ")
}

func mergePermanentErrorText(existing, current string) string {
	existing = strings.TrimSpace(existing)
	current = strings.TrimSpace(current)
	if existing == "" {
		return current
	}
	if current == "" || strings.Contains(existing, current) {
		return existing
	}
	if strings.Contains(current, existing) {
		return current
	}
	return existing + "; " + current
}

func retryDelay(attempts int) int {
	switch {
	case attempts <= 1:
		return 60
	case attempts == 2:
		return 5 * 60
	case attempts == 3:
		return 15 * 60
	case attempts == 4:
		return 30 * 60
	default:
		return 60 * 60
	}
}

// deliver returns the recipients that still need retry plus permanently rejected recipients.
// Already-delivered recipients are never returned, preventing duplicate mail on retries.
func (w *Worker) deliver(ctx context.Context, it store.QueueItem) (remaining []string, delivered map[string]bool, permFailed map[string]string, err error) {
	delivered = map[string]bool{}
	normalized, permFailed := normalizeRecipients(it.Recipients)
	allRecipients := normalized
	if w.mail != nil {
		var remoteList []string
		var localErrs []error
		for _, addr := range normalized {
			if permFailed[addr] != "" || delivered[addr] {
				continue
			}
			local, localErr := w.db.IsLocalUser(ctx, addr)
			if localErr != nil {
				localErrs = append(localErrs, fmt.Errorf("%s: 查询本地用户失败: %w", addr, localErr))
				continue
			}
			if local {
				if lerr := w.deliverLocal(ctx, it, addr); lerr != nil {
					// Transient local delivery failure: keep pending for retry.
					localErrs = append(localErrs, fmt.Errorf("%s: %w", addr, lerr))
					continue
				}
				delivered[addr] = true
			} else {
				remoteList = append(remoteList, addr)
			}
		}
		if len(remoteList) == 0 {
			return remainingRecipients(allRecipients, delivered, permFailed), delivered, permFailed, errors.Join(localErrs...)
		}
		if len(localErrs) > 0 {
			// Keep local errors in err result so last_error reflects them even if remote delivery succeeds.
			defer func() {
				err = errors.Join(err, errors.Join(localErrs...))
			}()
		}
		normalized = remoteList
	}
	release, lockErr := w.domainLimits.acquire(ctx, w.deliveryLimitKeys(normalized))
	if lockErr != nil {
		return remainingRecipients(allRecipients, delivered, permFailed), delivered, permFailed, lockErr
	}
	defer release()
	if w.cfg.RelayHost != "" {
		batchErr := w.deliverBatch(ctx, it, normalized, w.cfg.RelayHost, w.cfg.RelayPort, true, delivered, permFailed)
		return remainingRecipients(allRecipients, delivered, permFailed), delivered, permFailed, batchErr
	}
	byDomain := map[string][]string{}
	for _, addr := range normalized {
		d := domainOf(addr)
		byDomain[d] = append(byDomain[d], addr)
	}
	var errs []error
	for domain, rcpts := range byDomain {
		mxRecords, err := net.DefaultResolver.LookupMX(ctx, domain)
		if err != nil || len(mxRecords) == 0 {
			if err == nil {
				err = errors.New("no MX records found for " + domain)
			}
			errs = append(errs, err)
			continue
		}
		sort.SliceStable(mxRecords, func(i, j int) bool { return mxRecords[i].Pref < mxRecords[j].Pref })
		var domainErrs []error
		domainOK := false
		for _, mx := range mxRecords {
			host := mx.Host
			pending := remainingRecipients(rcpts, delivered, permFailed)
			if len(pending) == 0 {
				domainOK = true
				break
			}
			batchErr := w.deliverBatch(ctx, it, pending, host, 25, false, delivered, permFailed)
			if len(remainingRecipients(pending, delivered, permFailed)) == 0 {
				domainOK = true
				break
			}
			if batchErr != nil {
				domainErrs = append(domainErrs, batchErr)
			}
		}
		if !domainOK && len(domainErrs) > 0 {
			errs = append(errs, domainErrs[len(domainErrs)-1])
		}
	}
	return remainingRecipients(allRecipients, delivered, permFailed), delivered, permFailed, errors.Join(errs...)
}

func normalizeRecipients(raw []string) ([]string, map[string]string) {
	normalized := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	permFailed := map[string]string{}
	for _, rcpt := range raw {
		addr, err := normalizeAddress(rcpt)
		if err != nil {
			permFailed[rcpt] = err.Error()
			continue
		}
		if seen[addr] {
			continue
		}
		seen[addr] = true
		normalized = append(normalized, addr)
	}
	return normalized, permFailed
}

func (w *Worker) deliveryLimitKeys(recipients []string) []string {
	if w.cfg.RelayHost != "" {
		return []string{"relay:" + strings.ToLower(w.cfg.RelayHost) + ":" + itoa(w.cfg.RelayPort)}
	}
	seen := make(map[string]bool, len(recipients))
	keys := make([]string, 0, len(recipients))
	for _, raw := range recipients {
		addr := strings.ToLower(strings.TrimSpace(raw))
		if normalized, err := normalizeAddress(raw); err == nil {
			addr = normalized
		}
		domain := domainOf(addr)
		if !seen[domain] {
			seen[domain] = true
			keys = append(keys, domain)
		}
	}
	sort.Strings(keys)
	return keys
}

func (w *Worker) deliverLocal(ctx context.Context, it store.QueueItem, rcpt string) error {
	if _, err := w.db.EnsureMailbox(ctx, rcpt, "INBOX"); err != nil {
		return err
	}
	rel, size, err := deliverSpoolFile(w.mail, rcpt, "INBOX", it.SpoolPath)
	if err != nil {
		return err
	}
	if err := w.db.RecordMessage(ctx, rcpt, rel, it.Sender, []string{rcpt}, size); err != nil {
		_ = w.mail.Remove(rcpt, rel)
		return err
	}
	if w.notifier != nil {
		if raw, readErr := os.ReadFile(it.SpoolPath); readErr == nil {
			w.notifier.NotifyNewMail(rcpt, raw)
		}
	}
	return nil
}

func deliverSpoolFile(mailStore *maildir.Store, owner, folder, spoolPath string) (string, int64, error) {
	f, err := os.Open(spoolPath)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	return mailStore.Deliver(owner, folder, f)
}

func remainingRecipients(all []string, delivered map[string]bool, permFailed map[string]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range all {
		if !delivered[a] && permFailed[a] == "" && !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	return out
}

func (w *Worker) deliverBatch(ctx context.Context, it store.QueueItem, recipients []string, host string, port int, relay bool, delivered map[string]bool, permFailed map[string]string) error {
	dialer := &net.Dialer{Timeout: 20 * time.Second}
	addr := net.JoinHostPort(host, itoa(port))
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	var c *smtpclient.Client
	if relay {
		c, err = smtpclient.NewClientStartTLS(conn, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	} else {
		c = smtpclient.NewClient(conn)
	}
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer c.Close()
	if err := c.Hello(w.cfg.Hostname); err != nil {
		return err
	}
	if relay && w.cfg.RelayUsername != "" {
		if err := c.Auth(sasl.NewPlainClient("", w.cfg.RelayUsername, w.cfg.RelayPassword)); err != nil {
			return err
		}
	}
	if err := c.Mail(it.Sender, nil); err != nil {
		return err
	}
	return deliverBatchRecipients(smtpDeliverySession{client: c}, it.SpoolPath, recipients, delivered, permFailed)
}

type deliverySession interface {
	Rcpt(to string, opts *smtpclient.RcptOptions) error
	Data() (io.WriteCloser, error)
	Quit() error
}

type smtpDeliverySession struct {
	client *smtpclient.Client
}

func (s smtpDeliverySession) Rcpt(to string, opts *smtpclient.RcptOptions) error {
	return s.client.Rcpt(to, opts)
}

func (s smtpDeliverySession) Data() (io.WriteCloser, error) {
	wc, err := s.client.Data()
	if err != nil {
		return nil, err
	}
	return wc, nil
}

func (s smtpDeliverySession) Quit() error {
	return s.client.Quit()
}

func deliverBatchRecipients(session deliverySession, spoolPath string, recipients []string, delivered map[string]bool, permFailed map[string]string) error {
	var accepted []string
	var tempErrs []error
	rejectedHere := false
	for _, rcpt := range recipients {
		rcptErr := session.Rcpt(rcpt, nil)
		if rcptErr == nil {
			accepted = append(accepted, rcpt)
			continue
		}
		var smtpErr *smtpclient.SMTPError
		isSMTPError := errors.As(rcptErr, &smtpErr)
		if isSMTPError && isPermanentSMTPError(smtpErr) {
			permFailed[rcpt] = rcptErr.Error()
			rejectedHere = true
			continue
		}
		wrapped := fmt.Errorf("%s: %w", rcpt, rcptErr)
		if isSMTPError && smtpErr.Code >= 400 && smtpErr.Code < 500 && smtpErr.Code != 421 {
			tempErrs = append(tempErrs, wrapped)
			continue
		}
		tempErrs = append(tempErrs, wrapped)
		return errors.Join(tempErrs...)
	}
	if len(accepted) == 0 {
		if len(tempErrs) > 0 {
			return errors.Join(tempErrs...)
		}
		if rejectedHere {
			return nil
		}
		return errors.New("no recipients")
	}
	f, err := os.Open(spoolPath)
	if err != nil {
		tempErrs = append(tempErrs, err)
		return errors.Join(tempErrs...)
	}
	defer f.Close()
	wc, err := session.Data()
	if err != nil {
		if smtpErr, ok := permanentSMTPError(err); ok {
			for _, rcpt := range accepted {
				permFailed[rcpt] = smtpErr.Error()
			}
			return errors.Join(tempErrs...)
		}
		tempErrs = append(tempErrs, err)
		return errors.Join(tempErrs...)
	}
	_, err = io.Copy(wc, f)
	if closeErr := wc.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		for _, rcpt := range accepted {
			delivered[rcpt] = true
		}
	}
	_ = session.Quit()
	if err != nil {
		if smtpErr, ok := permanentSMTPError(err); ok {
			for _, rcpt := range accepted {
				permFailed[rcpt] = smtpErr.Error()
			}
			return errors.Join(tempErrs...)
		}
		tempErrs = append(tempErrs, err)
	}
	return errors.Join(tempErrs...)
}

func permanentSMTPError(err error) (*smtpclient.SMTPError, bool) {
	var smtpErr *smtpclient.SMTPError
	if !errors.As(err, &smtpErr) || !isPermanentSMTPError(smtpErr) {
		return nil, false
	}
	return smtpErr, true
}

func isPermanentSMTPError(err *smtpclient.SMTPError) bool {
	return err != nil && err.Code >= 500 && err.Code < 600
}

func domainOf(addr string) string {
	for i := len(addr) - 1; i >= 0; i-- {
		if addr[i] == '@' {
			return addr[i+1:]
		}
	}
	return addr
}

func normalizeAddress(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if addr, err := netmail.ParseAddress(raw); err == nil {
		raw = addr.Address
	}
	raw = strings.ToLower(raw)
	if !strings.Contains(raw, "@") || strings.ContainsAny(raw, " \t\r\n<>") {
		return "", errors.New("收件人地址无效: " + raw)
	}
	return raw, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	buf := [12]byte{}
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
