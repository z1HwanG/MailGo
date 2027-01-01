// Package imapsrv provides an IMAP4rev1 server backed by PostgreSQL metadata and Maildir files.
package imapsrv

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-sasl"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/connlimit"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/mailstore"
	"github.com/z1HwanG/MailGo/internal/store"
)

// Server wraps listeners for IMAP (143) and implicit TLS IMAPS (993).
type Server struct {
	cfg      config.Config
	db       *store.DB
	mail     *maildir.Store
	messages *mailstore.Service
	tlsCfg   *tls.Config
	limiter  *connlimit.Limiter
}

// New constructs an IMAP server instance.
func New(cfg config.Config, db *store.DB, mail *maildir.Store, tlsCfg *tls.Config) *Server {
	s := &Server{cfg: cfg, db: db, mail: mail, messages: mailstore.New(db, mail), tlsCfg: tlsCfg}
	s.limiter = connlimit.New(cfg.IMAPMaxConnectionsPerIP, cfg.IMAPConnectionsPerMinute)
	return s
}

// Start launches plaintext/STARTTLS and optional implicit TLS listeners.
func (s *Server) Start() {
	ln, err := net.Listen("tcp", s.cfg.IMAPAddr)
	if err != nil {
		log.Printf("imap listen %s failed: %v", s.cfg.IMAPAddr, err)
	} else {
		go s.serve(s.limitListener(ln, false), false)
	}
	if s.tlsCfg != nil && s.cfg.IMAPSAddr != "" {
		tln, err := net.Listen("tcp", s.cfg.IMAPSAddr)
		if err != nil {
			log.Printf("imaps listen %s failed: %v", s.cfg.IMAPSAddr, err)
		} else {
			go s.serve(tls.NewListener(s.limitListener(tln, true), s.tlsCfg), true)
		}
	}
}

func (s *Server) limitListener(ln net.Listener, implicitTLS bool) net.Listener {
	if implicitTLS {
		return connlimit.NewListener(ln, s.limiter, s.rejectIMAPS)
	}
	return connlimit.NewListener(ln, s.limiter, rejectIMAP)
}

func rejectIMAP(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(connlimit.RejectTimeout))
	_, _ = io.WriteString(conn, "* BYE [UNAVAILABLE] Too many connections, try again later\r\n")
}

func (s *Server) rejectIMAPS(conn net.Conn) {
	tc := tls.Server(conn, s.tlsCfg)
	defer tc.Close()
	_ = tc.SetDeadline(time.Now().Add(connlimit.RejectTimeout))
	if err := tc.Handshake(); err == nil {
		_, _ = io.WriteString(tc, "* BYE [UNAVAILABLE] Too many connections, try again later\r\n")
	}
}

func (s *Server) serve(ln net.Listener, implicitTLS bool) {
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(c *imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return &session{s: s, tlsActive: implicitTLS, remoteIP: remoteIPFromConn(c)}, nil, nil
		},
		TLSConfig:    s.tlsCfg,
		InsecureAuth: s.tlsCfg == nil,
		Caps: imap.CapSet{
			imap.CapIMAP4rev1: {},
			imap.CapIdle:      {},
			imap.CapMove:      {},
			imap.CapUIDPlus:   {},
		},
	})
	log.Printf("imap listening on %s (tls=%v)", ln.Addr(), implicitTLS)
	if err := srv.Serve(ln); err != nil {
		log.Printf("imap serve stopped: %v", err)
	}
}

type session struct {
	s         *Server
	email     string
	selected  string
	tlsActive bool
	remoteIP  string
}

func remoteIPFromAddr(addr net.Addr) string {
	if addr == nil {
		return ""
	}
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		host = addr.String()
	}
	host = strings.TrimSpace(host)
	if ip := net.ParseIP(host); ip != nil {
		return ip.String()
	}
	return host
}

func remoteIPFromConn(c *imapserver.Conn) string {
	if c == nil {
		return ""
	}
	nc := c.NetConn()
	if nc == nil {
		return ""
	}
	return remoteIPFromAddr(nc.RemoteAddr())
}

func (se *session) Close() error { return nil }

func (se *session) Login(username, password string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	email := store.NormalizeLoginEmail(username)
	ip := se.remoteIP
	if se.s != nil && se.s.db != nil {
		if ip != "" {
			if n, err := se.s.db.RecentFailedLoginsByIP(ctx, ip, 10*time.Minute); err != nil {
				log.Printf("imap login throttle check by ip failed: %v", err)
			} else if n >= 20 {
				log.Printf("imap login throttled ip=%q email=%q", ip, email)
				return &imap.Error{Type: imap.StatusResponseTypeNo, Code: imap.ResponseCodeUnavailable, Text: "Too many failed login attempts"}
			}
		}
		if n, err := se.s.db.RecentFailedLoginsByAccount(ctx, email, 10*time.Minute); err != nil {
			log.Printf("imap login throttle check by account failed: %v", err)
		} else if n >= 10 {
			log.Printf("imap login throttled ip=%q email=%q", ip, email)
			return &imap.Error{Type: imap.StatusResponseTypeNo, Code: imap.ResponseCodeUnavailable, Text: "Too many failed login attempts"}
		}
	}
	if se.s == nil || se.s.db == nil || !se.s.db.CheckPassword(ctx, username, password) {
		if se.s != nil && se.s.db != nil {
			if err := se.s.db.RecordLoginAttempt(ctx, ip, email, "failed"); err != nil {
				log.Printf("imap record failed login attempt failed: %v", err)
			}
		}
		log.Printf("imap login failed ip=%q email=%q", ip, email)
		return imapserver.ErrAuthFailed
	}
	if se.s != nil && se.s.db != nil {
		if err := se.s.db.RecordLoginAttempt(ctx, ip, email, "success"); err != nil {
			log.Printf("imap record successful login attempt failed: %v", err)
		}
	}
	se.email = email
	_, _ = se.s.db.EnsureMailbox(ctx, se.email, "INBOX")
	return nil
}

func (se *session) AuthenticateMechanisms() []string { return []string{sasl.Plain} }

func (se *session) Authenticate(mech string) (sasl.Server, error) {
	if mech != sasl.Plain {
		return nil, fmt.Errorf("unsupported mechanism")
	}
	return sasl.NewPlainServer(func(identity, username, password string) error {
		return se.Login(username, password)
	}), nil
}

func (se *session) Unselect() error {
	se.selected = ""
	return nil
}

func normalizeFolder(name string) string {
	if name == "" || strings.EqualFold(name, "INBOX") {
		return "INBOX"
	}
	return strings.TrimPrefix(name, ".")
}

func (se *session) Select(mailbox string, options *imap.SelectOptions) (*imap.SelectData, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	name := normalizeFolder(mailbox)
	uidValid, err := se.s.db.EnsureMailbox(ctx, se.email, name)
	if err != nil {
		return nil, err
	}
	msgs, err := se.s.db.ListFolderMessages(ctx, se.email, name)
	if err != nil {
		return nil, err
	}
	se.selected = name
	uidNext, err := se.s.db.MailboxUIDNext(ctx, se.email, name)
	if err != nil {
		return nil, err
	}
	return &imap.SelectData{
		Flags:          []imap.Flag{imap.FlagSeen, imap.FlagAnswered, imap.FlagFlagged, imap.FlagDeleted, imap.FlagDraft},
		PermanentFlags: []imap.Flag{imap.FlagSeen, imap.FlagAnswered, imap.FlagFlagged, imap.FlagDeleted, imap.FlagDraft},
		NumMessages:    uint32(len(msgs)),
		UIDNext:        imap.UID(uidNext),
		UIDValidity:    uidValid,
	}, nil
}

func (se *session) Create(mailbox string, options *imap.CreateOptions) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := se.s.db.EnsureMailbox(ctx, se.email, normalizeFolder(mailbox))
	return err
}

func (se *session) Delete(mailbox string) error {
	if normalizeFolder(mailbox) == "INBOX" {
		return fmt.Errorf("cannot delete INBOX")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	name := normalizeFolder(mailbox)
	rels, err := se.s.db.DeleteFolderMailbox(ctx, se.email, name)
	if err != nil {
		return err
	}
	for _, rel := range rels {
		_ = se.s.mail.Remove(se.email, rel)
	}
	_ = se.s.mail.RemoveFolder(se.email, name)
	return nil
}

func (se *session) Rename(mailbox, newName string, options *imap.RenameOptions) error {
	return fmt.Errorf("RENAME is not supported")
}
func (se *session) Subscribe(mailbox string) error   { return nil }
func (se *session) Unsubscribe(mailbox string) error { return nil }

func (se *session) List(w *imapserver.ListWriter, ref string, patterns []string, options *imap.ListOptions) error {
	names := []string{"INBOX", "Sent", "Drafts", "Trash"}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	distinct, _ := se.s.db.DistinctFolders(ctx, se.email)
	seen := map[string]bool{}
	for _, n := range names {
		seen[n] = true
	}
	for _, n := range distinct {
		if !seen[n] {
			names = append(names, n)
			seen[n] = true
		}
	}
	for _, name := range names {
		match := false
		for _, p := range patterns {
			if p == "*" || p == "%" || strings.EqualFold(p, name) {
				match = true
			}
		}
		if !match {
			continue
		}
		var status *imap.StatusData
		if options.ReturnStatus != nil {
			if st, serr := se.Status(name, options.ReturnStatus); serr == nil {
				status = st
			}
		}
		if err := w.WriteList(&imap.ListData{Mailbox: name, Delim: '.', Status: status}); err != nil {
			return err
		}
	}
	return nil
}

func (se *session) Status(mailbox string, options *imap.StatusOptions) (*imap.StatusData, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	name := normalizeFolder(mailbox)
	msgs, err := se.s.db.ListFolderMessages(ctx, se.email, name)
	if err != nil {
		return nil, err
	}
	var unseen uint32
	for _, m := range msgs {
		if !containsFlag(m.Flags, imap.FlagSeen) {
			unseen++
		}
	}
	uidV, _ := se.s.db.EnsureMailbox(ctx, se.email, name)
	uidNext, err := se.s.db.MailboxUIDNext(ctx, se.email, name)
	if err != nil {
		return nil, err
	}
	return &imap.StatusData{
		Mailbox:     name,
		NumMessages: u32ptr(uint32(len(msgs))),
		UIDNext:     imap.UID(uidNext),
		UIDValidity: uidV,
		NumUnseen:   &unseen,
	}, nil
}

func u32ptr(v uint32) *uint32 { return &v }

func (s *Server) persistFlags(ctx context.Context, email string, m store.MessageMeta, flags []string) error {
	return s.messages.SetFlags(ctx, email, m, flags)
}

func (se *session) Append(mailbox string, r imap.LiteralReader, options *imap.AppendOptions) (*imap.AppendData, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	name := normalizeFolder(mailbox)
	var flags []string
	if options != nil {
		for _, f := range options.Flags {
			flags = append(flags, string(f))
		}
	}
	uidV, m, err := se.s.messages.Append(ctx, se.email, name, r, flags)
	if err != nil {
		return nil, err
	}
	return &imap.AppendData{UIDValidity: uidV, UID: imap.UID(m.ID)}, nil
}

func (se *session) Poll(w *imapserver.UpdateWriter, allowExpunge bool) error {
	if se.selected == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stats, err := se.s.db.FolderMessageStats(ctx, se.email, se.selected)
	if err != nil {
		return err
	}
	return w.WriteNumMessages(uint32(stats.Count))
}

func (se *session) Idle(w *imapserver.UpdateWriter, stop <-chan struct{}) error {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	var knownIDs []int64
	var knownStats store.FolderMessageStats
	if se.selected != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if ids, err := se.s.db.ListFolderMessageIDs(ctx, se.email, se.selected); err == nil {
			knownIDs = ids
			knownStats = folderStatsFromIDs(ids)
		}
		cancel()
	}
	for {
		select {
		case <-stop:
			return nil
		case <-ticker.C:
			if se.selected == "" {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			stats, err := se.s.db.FolderMessageStats(ctx, se.email, se.selected)
			if err != nil {
				cancel()
				continue
			}
			if stats == knownStats {
				cancel()
				continue
			}
			ids, err := se.s.db.ListFolderMessageIDs(ctx, se.email, se.selected)
			cancel()
			if err != nil {
				continue
			}
			removed := expungedSeqNumbers(knownIDs, ids)
			for i := len(removed) - 1; i >= 0; i-- {
				if err := w.WriteExpunge(removed[i]); err != nil {
					return err
				}
			}
			if hasNewMessageID(knownIDs, ids) {
				if err := w.WriteNumMessages(uint32(len(ids))); err != nil {
					return err
				}
			}
			knownIDs = ids
			knownStats = folderStatsFromIDs(ids)
		}
	}
}

func folderStatsFromIDs(ids []int64) store.FolderMessageStats {
	stats := store.FolderMessageStats{Count: len(ids)}
	if len(ids) > 0 {
		stats.MaxUID = ids[len(ids)-1]
	}
	return stats
}

func expungedSeqNumbers(known, current []int64) []uint32 {
	present := make(map[int64]bool, len(current))
	for _, id := range current {
		present[id] = true
	}
	seqs := make([]uint32, 0)
	for index, id := range known {
		if !present[id] {
			seqs = append(seqs, uint32(index+1))
		}
	}
	return seqs
}

func hasNewMessageID(known, current []int64) bool {
	if len(current) == 0 {
		return false
	}
	seen := make(map[int64]bool, len(known))
	for _, id := range known {
		seen[id] = true
	}
	for _, id := range current {
		if !seen[id] {
			return true
		}
	}
	return false
}

type expungeResponseWriter interface {
	WriteExpunge(seqNum uint32) error
}

func (se *session) Expunge(w *imapserver.ExpungeWriter, uids *imap.UIDSet) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return se.expunge(ctx, w, uids)
}

func (se *session) expunge(ctx context.Context, w expungeResponseWriter, uids *imap.UIDSet) error {
	msgs, err := se.s.messages.ListFolderMessages(ctx, se.email, se.selected)
	if err != nil {
		return err
	}
	set := uids
	if set != nil && set.Dynamic() {
		if len(msgs) == 0 {
			return nil
		}
		resolved := imap.UIDSet(*set)
		for _, r := range resolveUIDRanges(resolved, uint32(msgs[len(msgs)-1].ID)) {
			resolved.AddRange(imap.UID(r.Start), imap.UID(r.Stop))
		}
		set = &resolved
	}
	// Walk in reverse so expunging higher sequence numbers never shifts lower ones.
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		match := uids == nil
		if uids != nil {
			match = set.Contains(imap.UID(m.ID))
		}
		if match && containsFlag(m.Flags, imap.FlagDeleted) {
			if err := se.s.messages.Delete(ctx, se.email, m); err != nil {
				log.Printf("imap expunge %s message %d failed: %v", se.email, m.ID, err)
				return err
			}
			if err := w.WriteExpunge(uint32(i + 1)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (se *session) Search(kind imapserver.NumKind, criteria *imap.SearchCriteria, options *imap.SearchOptions) (*imap.SearchData, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	msgs, err := se.s.messages.ListFolderMessages(ctx, se.email, se.selected)
	if err != nil {
		return nil, err
	}
	if len(msgs) > 0 && searchCriteriaDynamic(criteria) {
		criteria = resolveSearchCriteria(criteria, uint32(len(msgs)), uint32(msgs[len(msgs)-1].ID))
	}
	var seqSet imap.SeqSet
	var uidSet imap.UIDSet
	for i, m := range msgs {
		seq := uint32(i + 1)
		if !matchCriteria(m, seq, criteria) {
			continue
		}
		seqSet.AddNum(seq)
		uidSet.AddNum(imap.UID(m.ID))
	}
	data := &imap.SearchData{All: seqSet}
	if kind == imapserver.NumKindUID {
		data.All = uidSet
	}
	return data, nil
}

func seqDynamic(sets []imap.SeqSet) bool {
	for _, s := range sets {
		if s.Dynamic() {
			return true
		}
	}
	return false
}

func searchCriteriaDynamic(c *imap.SearchCriteria) bool {
	if seqDynamic(c.SeqNum) || uidDynamic(c.UID) {
		return true
	}
	for i := range c.Not {
		if searchCriteriaDynamic(&c.Not[i]) {
			return true
		}
	}
	for i := range c.Or {
		if searchCriteriaDynamic(&c.Or[i][0]) || searchCriteriaDynamic(&c.Or[i][1]) {
			return true
		}
	}
	return false
}

func uidDynamic(sets []imap.UIDSet) bool {
	for _, s := range sets {
		if s.Dynamic() {
			return true
		}
	}
	return false
}

func resolveSearchCriteria(c *imap.SearchCriteria, maxSeq, maxUID uint32) *imap.SearchCriteria {
	resolved := *c
	if seqDynamic(c.SeqNum) {
		seqNum := make([]imap.SeqSet, len(c.SeqNum))
		for i, original := range c.SeqNum {
			if !original.Dynamic() {
				seqNum[i] = original
				continue
			}
			var set imap.SeqSet
			for _, r := range resolveSeqRanges(original, maxSeq) {
				set.AddRange(uint32(r.Start), uint32(r.Stop))
			}
			seqNum[i] = set
		}
		resolved.SeqNum = seqNum
	}
	if uidDynamic(c.UID) {
		uid := make([]imap.UIDSet, len(c.UID))
		for i, original := range c.UID {
			if !original.Dynamic() {
				uid[i] = original
				continue
			}
			var set imap.UIDSet
			for _, r := range resolveUIDRanges(original, maxUID) {
				set.AddRange(imap.UID(r.Start), imap.UID(r.Stop))
			}
			uid[i] = set
		}
		resolved.UID = uid
	}
	for i := range resolved.Not {
		resolved.Not[i] = *resolveSearchCriteria(&resolved.Not[i], maxSeq, maxUID)
	}
	for i := range resolved.Or {
		resolved.Or[i][0] = *resolveSearchCriteria(&resolved.Or[i][0], maxSeq, maxUID)
		resolved.Or[i][1] = *resolveSearchCriteria(&resolved.Or[i][1], maxSeq, maxUID)
	}
	return &resolved
}

func matchCriteria(m store.MessageMeta, seq uint32, c *imap.SearchCriteria) bool {
	for _, s := range c.SeqNum {
		if !s.Contains(seq) {
			return false
		}
	}
	for _, u := range c.UID {
		if !u.Contains(imap.UID(m.ID)) {
			return false
		}
	}
	for _, sf := range c.Flag {
		if !containsFlag(m.Flags, sf) {
			return false
		}
	}
	for _, nf := range c.NotFlag {
		if containsFlag(m.Flags, nf) {
			return false
		}
	}
	for i := range c.Not {
		if matchCriteria(m, seq, &c.Not[i]) {
			return false
		}
	}
	for i := range c.Or {
		if matchCriteria(m, seq, &c.Or[i][0]) || matchCriteria(m, seq, &c.Or[i][1]) {
			return true
		}
	}
	return true
}

func (se *session) Fetch(w *imapserver.FetchWriter, numSet imap.NumSet, options *imap.FetchOptions) error {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	var indexed []store.IndexedMessage
	switch ns := numSet.(type) {
	case imap.SeqSet:
		var maxSeq uint32
		if ns.Dynamic() {
			stats, err := se.s.db.FolderMessageStats(ctx, se.email, se.selected)
			if err != nil {
				return err
			}
			maxSeq = uint32(stats.Count)
		}
		ranges := resolveSeqRanges(ns, maxSeq)
		var err error
		indexed, err = se.s.db.ListFolderMessagesBySeqRanges(ctx, se.email, se.selected, ranges)
		if err != nil {
			return err
		}
	case imap.UIDSet:
		var maxUID uint32
		if ns.Dynamic() {
			stats, err := se.s.db.FolderMessageStats(ctx, se.email, se.selected)
			if err != nil {
				return err
			}
			maxUID = uint32(stats.MaxUID)
		}
		ranges := resolveUIDRanges(ns, maxUID)
		var err error
		indexed, err = se.s.db.ListFolderMessagesByUIDRanges(ctx, se.email, se.selected, ranges)
		if err != nil {
			return err
		}
	}
	for _, message := range indexed {
		if err := se.fetchOne(ctx, w.CreateMessage(message.SeqNum), message.MessageMeta, options); err != nil {
			return err
		}
	}
	return nil
}

func resolveSeqRanges(set imap.SeqSet, max uint32) []store.MessageRange {
	ranges := make([]store.MessageRange, 0, len(set))
	for _, r := range set {
		start, stop := r.Start, r.Stop
		if start == 0 {
			start = max
		}
		if stop == 0 {
			stop = max
		}
		if start > stop {
			start, stop = stop, start
		}
		if max > 0 {
			if start > max {
				continue
			}
			if stop > max {
				stop = max
			}
		}
		if start < 1 || stop < start {
			continue
		}
		ranges = append(ranges, store.MessageRange{Start: int64(start), Stop: int64(stop)})
	}
	return normalizeMessageRanges(ranges)
}

func resolveUIDRanges(set imap.UIDSet, max uint32) []store.MessageRange {
	ranges := make([]store.MessageRange, 0, len(set))
	for _, r := range set {
		start, stop := uint32(r.Start), uint32(r.Stop)
		if start == 0 {
			start = max
		}
		if stop == 0 {
			stop = max
		}
		if start > stop {
			start, stop = stop, start
		}
		if max > 0 {
			if start > max {
				continue
			}
			if stop > max {
				stop = max
			}
		}
		if start < 1 || stop < start {
			continue
		}
		ranges = append(ranges, store.MessageRange{Start: int64(start), Stop: int64(stop)})
	}
	return normalizeMessageRanges(ranges)
}

func normalizeMessageRanges(ranges []store.MessageRange) []store.MessageRange {
	if len(ranges) == 0 {
		return nil
	}
	if len(ranges) < 2 {
		return ranges
	}
	sort.Slice(ranges, func(i, j int) bool {
		if ranges[i].Start == ranges[j].Start {
			return ranges[i].Stop < ranges[j].Stop
		}
		return ranges[i].Start < ranges[j].Start
	})
	merged := ranges[:1]
	for _, r := range ranges[1:] {
		last := &merged[len(merged)-1]
		if r.Start <= last.Stop+1 {
			if r.Stop > last.Stop {
				last.Stop = r.Stop
			}
			continue
		}
		merged = append(merged, r)
	}
	return merged
}

// resolveDynamicNumSet rewrites a standalone `*` in a sequence/UID set to the
// largest sequence number or UID in the selected mailbox at execution time.
func resolveDynamicNumSet(numSet imap.NumSet, msgs []store.MessageMeta) imap.NumSet {
	if len(msgs) == 0 {
		return nil
	}
	switch ns := numSet.(type) {
	case imap.SeqSet:
		if !ns.Dynamic() {
			return ns
		}
		var resolved imap.SeqSet
		for _, r := range resolveSeqRanges(ns, uint32(len(msgs))) {
			resolved.AddRange(uint32(r.Start), uint32(r.Stop))
		}
		return resolved
	case imap.UIDSet:
		if !ns.Dynamic() {
			return ns
		}
		var resolved imap.UIDSet
		for _, r := range resolveUIDRanges(ns, uint32(msgs[len(msgs)-1].ID)) {
			resolved.AddRange(imap.UID(r.Start), imap.UID(r.Stop))
		}
		return resolved
	}
	return numSet
}

func (se *session) fetchOne(ctx context.Context, rw *imapserver.FetchResponseWriter, m store.MessageMeta, o *imap.FetchOptions) (err error) {
	defer func() {
		if cerr := rw.Close(); err == nil {
			err = cerr
		}
	}()
	rw.WriteUID(imap.UID(m.ID))
	flags := m.Flags
	markSeen := false
	for _, bs := range o.BodySection {
		if !bs.Peek {
			markSeen = true
		}
	}
	markSeenNeeded := markSeen && !containsFlag(flags, imap.FlagSeen)
	if markSeenNeeded {
		flags = append(flags, string(imap.FlagSeen))
	}
	if o.Flags {
		imf := make([]imap.Flag, len(flags))
		for i, f := range flags {
			imf[i] = imap.Flag(f)
		}
		rw.WriteFlags(imf)
	}
	if o.InternalDate {
		rw.WriteInternalDate(m.InternalDate)
	}
	if o.RFC822Size {
		rw.WriteRFC822Size(m.SizeBytes)
	}
	var contentErr error
	if o.Envelope || o.BodyStructure != nil || len(o.BodySection) > 0 {
		f, err := se.s.mail.Open(se.email, m.RelPath)
		if err != nil {
			contentErr = err
		} else if rs, ok := f.(io.ReadSeeker); !ok {
			_ = f.Close()
			contentErr = fmt.Errorf("imap fetch: message file does not support seeking")
		} else {
			contentErr = writeFetchContent(rs, rw, o)
			closeErr := f.Close()
			if contentErr == nil {
				contentErr = closeErr
			}
		}
	}
	if markSeenNeeded {
		if err := se.s.persistFlags(ctx, se.email, m, flags); err != nil {
			log.Printf("imap auto mark-seen for %s message %d failed: %v", se.email, m.ID, err)
		}
	}
	return contentErr
}

func (se *session) Store(w *imapserver.FetchWriter, numSet imap.NumSet, flags *imap.StoreFlags, options *imap.StoreOptions) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	changedSeqs, err := se.applyStoreFlags(ctx, numSet, flags)
	if err != nil {
		return err
	}
	if !flags.Silent && len(changedSeqs) > 0 {
		var s imap.SeqSet
		for _, seq := range changedSeqs {
			s.AddNum(seq)
		}
		return se.Fetch(w, s, &imap.FetchOptions{Flags: true})
	}
	return nil
}

func (se *session) applyStoreFlags(ctx context.Context, numSet imap.NumSet, flags *imap.StoreFlags) ([]uint32, error) {
	msgs, err := se.s.messages.ListFolderMessages(ctx, se.email, se.selected)
	if err != nil {
		return nil, err
	}
	numSet = resolveDynamicNumSet(numSet, msgs)
	var changedSeqs []uint32
	for i, m := range msgs {
		seq := uint32(i + 1)
		contains := false
		switch ns := numSet.(type) {
		case imap.SeqSet:
			contains = ns.Contains(seq)
		case imap.UIDSet:
			contains = ns.Contains(imap.UID(m.ID))
		}
		if !contains {
			continue
		}
		next := applyStoreFlags(m.Flags, flags)
		if err := se.s.persistFlags(ctx, se.email, m, next); err != nil {
			log.Printf("imap store flags for %s message %d failed: %v", se.email, m.ID, err)
			return nil, err
		}
		changedSeqs = append(changedSeqs, seq)
	}
	return changedSeqs, nil
}

func applyStoreFlags(cur []string, sf *imap.StoreFlags) []string {
	out := []string{}
	if sf.Op != imap.StoreFlagsSet {
		for _, f := range cur {
			if !(sf.Op == imap.StoreFlagsDel && flagIn(sf.Flags, f)) {
				out = append(out, f)
			}
		}
	}
	for _, f := range sf.Flags {
		if !flagInStr(out, string(f)) {
			out = append(out, string(f))
		}
	}
	return out
}

func flagIn(list []imap.Flag, val string) bool {
	for _, f := range list {
		if strings.EqualFold(string(f), val) {
			return true
		}
	}
	return false
}

func flagInStr(list []string, target string) bool {
	for _, s := range list {
		if strings.EqualFold(s, target) {
			return true
		}
	}
	return false
}

func containsFlag(flags []string, target imap.Flag) bool {
	for _, f := range flags {
		if strings.EqualFold(f, string(target)) {
			return true
		}
	}
	return false
}

func (se *session) Copy(numSet imap.NumSet, dest string) (*imap.CopyData, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	return se.copyMatching(ctx, numSet, normalizeFolder(dest))
}

func (se *session) copyMatching(ctx context.Context, numSet imap.NumSet, destName string) (*imap.CopyData, error) {
	msgs, err := se.s.messages.ListFolderMessages(ctx, se.email, se.selected)
	if err != nil {
		return nil, err
	}
	numSet = resolveDynamicNumSet(numSet, msgs)
	dstUIDV, err := se.s.messages.EnsureMailbox(ctx, se.email, destName)
	if err != nil {
		return nil, err
	}
	var srcUIDs, dstUIDs imap.UIDSet
	for i, m := range msgs {
		seq := uint32(i + 1)
		ok := false
		switch ns := numSet.(type) {
		case imap.SeqSet:
			ok = ns.Contains(seq)
		case imap.UIDSet:
			ok = ns.Contains(imap.UID(m.ID))
		}
		if !ok {
			continue
		}
		copied, err := se.s.messages.Copy(ctx, se.email, m, destName)
		if err != nil {
			log.Printf("imap copy for %s message %d failed: %v", se.email, m.ID, err)
			return nil, err
		}
		srcUIDs.AddNum(imap.UID(m.ID))
		dstUIDs.AddNum(imap.UID(copied.ID))
	}
	return &imap.CopyData{UIDValidity: dstUIDV, SourceUIDs: srcUIDs, DestUIDs: dstUIDs}, nil
}

type moveResponseWriter interface {
	WriteCopyData(data *imap.CopyData) error
	WriteExpunge(seqNum uint32) error
}

type movedMessage struct {
	sourceID int64
	seq      uint32
}

func (se *session) Move(w *imapserver.MoveWriter, numSet imap.NumSet, dest string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	return se.move(ctx, w, numSet, normalizeFolder(dest))
}

func (se *session) move(ctx context.Context, w moveResponseWriter, numSet imap.NumSet, destName string) error {
	msgs, err := se.s.messages.ListFolderMessages(ctx, se.email, se.selected)
	if err != nil {
		return err
	}
	numSet = resolveDynamicNumSet(numSet, msgs)
	dstUIDV, err := se.s.messages.EnsureMailbox(ctx, se.email, destName)
	if err != nil {
		return err
	}
	var moved []movedMessage
	var srcUIDs, dstUIDs imap.UIDSet
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		seq := uint32(i + 1)
		selected := false
		switch ns := numSet.(type) {
		case imap.SeqSet:
			selected = ns.Contains(seq)
		case imap.UIDSet:
			selected = ns.Contains(imap.UID(m.ID))
		}
		if !selected {
			continue
		}
		copied, err := se.s.messages.Copy(ctx, se.email, m, destName)
		if err != nil {
			log.Printf("imap move copy for %s message %d failed: %v", se.email, m.ID, err)
			se.logPartialMove(destName, moved)
			return err
		}
		if err := se.s.messages.Delete(ctx, se.email, m); err != nil {
			log.Printf("imap move delete source for %s message %d failed: %v", se.email, m.ID, err)
			if errors.Is(err, mailstore.ErrDeleteCleanup) {
				log.Printf("imap move for %s message %d removed the source index but left staged cleanup pending", se.email, m.ID)
				se.logPartialMove(destName, moved)
				return err
			}
			rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			rollbackErr := se.s.messages.Delete(rollbackCtx, se.email, copied)
			cancel()
			if rollbackErr != nil {
				log.Printf("imap move rollback destination for %s message %d failed: %v", se.email, m.ID, rollbackErr)
				se.logPartialMove(destName, moved)
				return errors.Join(err, fmt.Errorf("rollback moved copy %d: %w", copied.ID, rollbackErr))
			}
			se.logPartialMove(destName, moved)
			return err
		}
		srcUIDs.AddNum(imap.UID(m.ID))
		dstUIDs.AddNum(imap.UID(copied.ID))
		moved = append(moved, movedMessage{sourceID: m.ID, seq: seq})
	}
	if len(moved) == 0 {
		return nil
	}
	if err := w.WriteCopyData(&imap.CopyData{
		UIDValidity: dstUIDV,
		SourceUIDs:  srcUIDs,
		DestUIDs:    dstUIDs,
	}); err != nil {
		return err
	}
	for _, item := range moved {
		if err := w.WriteExpunge(item.seq); err != nil {
			return err
		}
	}
	return nil
}

func (se *session) logPartialMove(destName string, moved []movedMessage) {
	if len(moved) == 0 {
		return
	}
	ids := make([]int64, 0, len(moved))
	for _, item := range moved {
		ids = append(ids, item.sourceID)
	}
	log.Printf("imap move for %s partially completed %d message(s) to %q before failure; source UIDs: %v",
		se.email, len(moved), destName, ids)
}
