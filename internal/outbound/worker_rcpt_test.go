package outbound

import (
	"bytes"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	smtpclient "github.com/emersion/go-smtp"
	"github.com/z1HwanG/MailGo/internal/store"
)

type fakeDeliverySession struct {
	rcptErrs  map[string]error
	rcptCalls []string
	dataCalls int
	dataErr   error
	writeErr  error
	closeErr  error
	quitCalls int
	written   bytes.Buffer
}

func (s *fakeDeliverySession) Rcpt(to string, _ *smtpclient.RcptOptions) error {
	s.rcptCalls = append(s.rcptCalls, to)
	return s.rcptErrs[to]
}

func (s *fakeDeliverySession) Data() (io.WriteCloser, error) {
	s.dataCalls++
	if s.dataErr != nil {
		return nil, s.dataErr
	}
	return s, nil
}

func (s *fakeDeliverySession) Write(p []byte) (int, error) {
	if s.writeErr != nil {
		return 0, s.writeErr
	}
	return s.written.Write(p)
}

func (s *fakeDeliverySession) Close() error {
	return s.closeErr
}

func (s *fakeDeliverySession) Quit() error {
	s.quitCalls++
	return nil
}

func writeOutboundSpool(t *testing.T, raw string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "message.eml")
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatalf("write spool: %v", err)
	}
	return path
}

func TestDeliverBatchRecipients(t *testing.T) {
	raw := "Subject: batch\r\n\r\nbody\r\n"
	spoolPath := writeOutboundSpool(t, raw)
	tempErr := &smtpclient.SMTPError{Code: 450, Message: "try later"}
	permErr := &smtpclient.SMTPError{Code: 550, Message: "mailbox unavailable"}
	noUserErr := &smtpclient.SMTPError{Code: 550, Message: "no user"}
	tooLargeErr := &smtpclient.SMTPError{Code: 552, Message: "too large"}
	dataPermErr := &smtpclient.SMTPError{Code: 552, Message: "message too large"}
	transactionFailedErr := &smtpclient.SMTPError{Code: 554, Message: "transaction failed"}
	dataTempErr := &smtpclient.SMTPError{Code: 450, Message: "try data later"}
	cases := []struct {
		name            string
		recipients      []string
		rcptErrs        map[string]error
		dataErr         error
		writeErr        error
		closeErr        error
		wantRCPT        []string
		wantDataCalls   int
		wantWritten     string
		wantDelivered   map[string]bool
		wantPermFailed  map[string]string
		wantRemaining   []string
		wantErrContains []string
		wantErrIs       error
		wantQuitCalls   int
	}{
		{
			name:            "continues after temporary RCPT failure",
			recipients:      []string{"ok1@example.com", "temp@example.com", "ok2@example.com"},
			rcptErrs:        map[string]error{"temp@example.com": tempErr},
			wantDataCalls:   1,
			wantWritten:     raw,
			wantDelivered:   map[string]bool{"ok1@example.com": true, "ok2@example.com": true},
			wantRemaining:   []string{"temp@example.com"},
			wantErrContains: []string{"temp@example.com", "450"},
			wantQuitCalls:   1,
		},
		{
			name:       "keeps permanent and temporary failures distinct",
			recipients: []string{"ok1@example.com", "perm@example.com", "temp@example.com", "ok2@example.com"},
			rcptErrs: map[string]error{
				"perm@example.com": permErr,
				"temp@example.com": &smtpclient.SMTPError{Code: 451, Message: "busy"},
			},
			wantDataCalls:   1,
			wantWritten:     raw,
			wantDelivered:   map[string]bool{"ok1@example.com": true, "ok2@example.com": true},
			wantPermFailed:  map[string]string{"perm@example.com": permErr.Error()},
			wantRemaining:   []string{"temp@example.com"},
			wantErrContains: []string{"temp@example.com"},
			wantQuitCalls:   1,
		},
		{
			name:            "stops on 421 before DATA",
			recipients:      []string{"first@example.com", "second@example.com", "third@example.com"},
			rcptErrs:        map[string]error{"second@example.com": &smtpclient.SMTPError{Code: 421, Message: "closing transmission channel"}},
			wantRCPT:        []string{"first@example.com", "second@example.com"},
			wantRemaining:   []string{"first@example.com", "second@example.com", "third@example.com"},
			wantErrContains: []string{"421"},
		},
		{
			name:          "stops on connection drop before DATA",
			recipients:    []string{"first@example.com", "second@example.com", "third@example.com"},
			rcptErrs:      map[string]error{"second@example.com": io.ErrUnexpectedEOF},
			wantRCPT:      []string{"first@example.com", "second@example.com"},
			wantRemaining: []string{"first@example.com", "second@example.com", "third@example.com"},
			wantErrIs:     io.ErrUnexpectedEOF,
		},
		{
			name:       "all temporary skips DATA",
			recipients: []string{"one@example.com", "two@example.com"},
			rcptErrs: map[string]error{
				"one@example.com": &smtpclient.SMTPError{Code: 450, Message: "try later"},
				"two@example.com": &smtpclient.SMTPError{Code: 452, Message: "mailbox full"},
			},
			wantRemaining:   []string{"one@example.com", "two@example.com"},
			wantErrContains: []string{"one@example.com", "two@example.com"},
		},
		{
			name:       "all permanent returns nil",
			recipients: []string{"one@example.com", "two@example.com"},
			rcptErrs: map[string]error{
				"one@example.com": noUserErr,
				"two@example.com": tooLargeErr,
			},
			wantPermFailed: map[string]string{
				"one@example.com": noUserErr.Error(),
				"two@example.com": tooLargeErr.Error(),
			},
		},
		{
			name:            "DATA command error keeps pending",
			recipients:      []string{"one@example.com", "two@example.com"},
			dataErr:         &smtpclient.SMTPError{Code: 421, Message: "closing"},
			wantDataCalls:   1,
			wantRemaining:   []string{"one@example.com", "two@example.com"},
			wantErrContains: []string{"421"},
		},
		{
			name:          "permanent DATA command error rejects accepted recipients",
			recipients:    []string{"one@example.com", "two@example.com"},
			dataErr:       dataPermErr,
			wantDataCalls: 1,
			wantPermFailed: map[string]string{
				"one@example.com": dataPermErr.Error(),
				"two@example.com": dataPermErr.Error(),
			},
		},
		{
			name:            "DATA write error keeps pending",
			recipients:      []string{"one@example.com", "two@example.com"},
			writeErr:        errors.New("broken pipe"),
			wantDataCalls:   1,
			wantRemaining:   []string{"one@example.com", "two@example.com"},
			wantErrContains: []string{"broken pipe"},
			wantQuitCalls:   1,
		},
		{
			name:          "DATA response lost keeps pending",
			recipients:    []string{"one@example.com", "two@example.com"},
			closeErr:      io.ErrUnexpectedEOF,
			wantDataCalls: 1,
			wantWritten:   raw,
			wantRemaining: []string{"one@example.com", "two@example.com"},
			wantErrIs:     io.ErrUnexpectedEOF,
			wantQuitCalls: 1,
		},
		{
			name:            "temporary DATA response keeps pending",
			recipients:      []string{"one@example.com", "two@example.com"},
			closeErr:        dataTempErr,
			wantDataCalls:   1,
			wantWritten:     raw,
			wantRemaining:   []string{"one@example.com", "two@example.com"},
			wantErrContains: []string{"450", "try data later"},
			wantQuitCalls:   1,
		},
		{
			name:          "permanent DATA response preserves temporary RCPT failure",
			recipients:    []string{"one@example.com", "temp@example.com", "two@example.com"},
			rcptErrs:      map[string]error{"temp@example.com": tempErr},
			closeErr:      transactionFailedErr,
			wantDataCalls: 1,
			wantWritten:   raw,
			wantPermFailed: map[string]string{
				"one@example.com": transactionFailedErr.Error(),
				"two@example.com": transactionFailedErr.Error(),
			},
			wantRemaining:   []string{"temp@example.com"},
			wantErrContains: []string{"temp@example.com", "450"},
			wantQuitCalls:   1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			session := &fakeDeliverySession{
				rcptErrs: tc.rcptErrs,
				dataErr:  tc.dataErr,
				writeErr: tc.writeErr,
				closeErr: tc.closeErr,
			}
			delivered := map[string]bool{}
			permFailed := map[string]string{}

			err := deliverBatchRecipients(session, spoolPath, tc.recipients, delivered, permFailed)
			wantRCPT := tc.wantRCPT
			if wantRCPT == nil {
				wantRCPT = tc.recipients
			}
			if !slices.Equal(session.rcptCalls, wantRCPT) {
				t.Fatalf("RCPT calls = %v, want %v", session.rcptCalls, wantRCPT)
			}
			if session.dataCalls != tc.wantDataCalls {
				t.Fatalf("DATA calls = %d, want %d", session.dataCalls, tc.wantDataCalls)
			}
			if session.written.String() != tc.wantWritten {
				t.Fatalf("written = %q, want %q", session.written.String(), tc.wantWritten)
			}
			if !maps.Equal(delivered, tc.wantDelivered) {
				t.Fatalf("delivered = %v, want %v", delivered, tc.wantDelivered)
			}
			if !maps.Equal(permFailed, tc.wantPermFailed) {
				t.Fatalf("permanent failures = %v, want %v", permFailed, tc.wantPermFailed)
			}
			if got := remainingRecipients(tc.recipients, delivered, permFailed); !slices.Equal(got, tc.wantRemaining) {
				t.Fatalf("remaining recipients = %v, want %v", got, tc.wantRemaining)
			}
			if session.quitCalls != tc.wantQuitCalls {
				t.Fatalf("QUIT calls = %d, want %d", session.quitCalls, tc.wantQuitCalls)
			}
			if tc.wantErrIs == nil && len(tc.wantErrContains) == 0 {
				if err != nil {
					t.Fatalf("delivery error = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatal("delivery error = nil, want error")
			}
			for _, want := range tc.wantErrContains {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("delivery error = %q, want substring %q", err, want)
				}
			}
			if tc.wantErrIs != nil && !errors.Is(err, tc.wantErrIs) {
				t.Fatalf("delivery error = %v, want %v", err, tc.wantErrIs)
			}
		})
	}
}

func TestTemporaryRecipientCarriesToNextMXWithoutRedelivery(t *testing.T) {
	raw := "Subject: cross mx\r\n\r\nbody\r\n"
	spoolPath := writeOutboundSpool(t, raw)
	recipients := []string{"ok1@example.com", "temp@example.com", "ok2@example.com"}
	delivered := map[string]bool{}
	permFailed := map[string]string{}
	firstMX := &fakeDeliverySession{rcptErrs: map[string]error{
		"temp@example.com": &smtpclient.SMTPError{Code: 450, Message: "try later"},
	}}

	firstErr := deliverBatchRecipients(firstMX, spoolPath, recipients, delivered, permFailed)
	if firstErr == nil {
		t.Fatal("first MX error = nil, want temporary failure for temp@example.com")
	}
	pending := remainingRecipients(recipients, delivered, permFailed)
	if !slices.Equal(pending, []string{"temp@example.com"}) {
		t.Fatalf("pending recipients = %v, want only temp@example.com", pending)
	}
	queued := buildQueueResult(store.QueueItem{}, 1, pending, delivered, permFailed, firstErr)
	if queued.Done || queued.Outcome != "retrying" || !queued.HadDelivery ||
		!slices.Equal(queued.Recipients, pending) || queued.LastError == "" {
		t.Fatalf("queued result = %+v, want retrying with only temp recipient", queued)
	}

	secondMX := &fakeDeliverySession{}
	if err := deliverBatchRecipients(secondMX, spoolPath, queued.Recipients, delivered, permFailed); err != nil {
		t.Fatalf("second MX delivery error = %v", err)
	}
	if !slices.Equal(secondMX.rcptCalls, []string{"temp@example.com"}) {
		t.Fatalf("second MX RCPT calls = %v, want only pending recipient", secondMX.rcptCalls)
	}
	if secondMX.dataCalls != 1 || secondMX.written.String() != raw {
		t.Fatalf("second MX DATA calls = %d, written = %q", secondMX.dataCalls, secondMX.written.String())
	}
	if got := remainingRecipients(recipients, delivered, permFailed); len(got) != 0 {
		t.Fatalf("remaining recipients = %v, want none after fallback MX", got)
	}
	for _, rcpt := range recipients {
		if !delivered[rcpt] {
			t.Fatalf("recipient %s was not delivered", rcpt)
		}
	}
}
