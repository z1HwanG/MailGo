package imapsrv

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-message/textproto"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/store"
)

func complexTestMessages() map[string][]byte {
	innerMessage := strings.Join([]string{
		"From: =?utf-8?q?Inner_Sender?= <inner@example.com>",
		"To: dest@example.net",
		"Subject: Nested =?utf-8?b?5LiW55WM?=",
		"Date: Tue, 15 Nov 2022 12:35:02 +0200",
		"Content-Type: multipart/alternative; boundary=\"inner-b\"",
		"MIME-Version: 1.0",
		"",
		"--inner-b",
		"Content-Type: text/plain; charset=utf-8",
		"",
		"plain inner line 1",
		"plain inner line 2",
		"--inner-b",
		"Content-Type: text/html; charset=utf-8",
		"",
		"<p>html inner</p>",
		"--inner-b--",
		"",
	}, "\r\n")

	digestInner := "From: digest@example.org\r\nSubject: Digest subject\r\nContent-Type: text/plain\r\nMIME-Version: 1.0\r\n\r\nDigest body line\r\nSecond line"

	nestedMultipart := strings.Join([]string{
		"From: \"Sender, Name\" <sender@example.com>",
		"Subject: Combined =?utf-8?q?_test?= subject",
		"To: one@example.com, two@example.org",
		"Cc: three@example.net",
		"Reply-To: reply@example.com",
		"Date: Wed, 16 Nov 2022 08:09:10 -0500",
		"Message-ID: <msg-123@example.com>",
		"In-Reply-To: <prev-1@example.com> <prev-2@example.com>",
		"MIME-Version: 1.0",
		"X-Custom: keep-me",
		"X-Folded: first part",
		"\tsecond part",
		"Content-Type: multipart/mixed; boundary=\"outer-b\"; charset=utf-8",
		"",
		"preamble text",
		"--outer-b",
		"Content-Type: text/plain; charset=utf-8",
		"Content-Language: en, fr",
		"",
		"Hello world!",
		"Second line of text.",
		"Third line.",
		"--outer-b",
		"Content-Type: multipart/related; boundary=\"rel-b\"",
		"Content-Disposition: inline",
		"",
		"--rel-b",
		"Content-Type: application/octet-stream; name=\"data.bin\"",
		"Content-Transfer-Encoding: base64",
		"Content-Disposition: attachment; filename=\"data.bin\"",
		"Content-ID: <part-2-1@example.com>",
		"",
		"AAECAwQFBgcICQoLDA0ODxAREhM=",
		"--rel-b--",
		"--outer-b",
		"Content-Type: message/rfc822",
		"Content-Disposition: attachment; filename=\"forwarded.eml\"",
		"",
		innerMessage,
		"--outer-b",
		"Content-Type: application/pdf",
		"Content-Transfer-Encoding: binary",
		"",
		"PDF\x00binary\r\nbytes\xffwithout-boundary",
		"--outer-b--",
		"epilogue",
		"",
	}, "\r\n")

	digestMultipart := strings.Join([]string{
		"Content-Type: multipart/digest; boundary=\"dig-b\"",
		"Subject: digest wrapper",
		"",
		"--dig-b",
		"",
		digestInner,
		"--dig-b",
		"Content-Type: message/rfc822",
		"",
		digestInner,
		"--dig-b--",
		"",
	}, "\r\n")

	nonMultipart := strings.Join([]string{
		"Subject: Plain non-multipart",
		"From: solo@example.com",
		"Content-Type: text/plain; charset=us-ascii",
		"",
		"first line",
		"second line",
	}, "\n")

	nonMultipartRFC822 := strings.Join([]string{
		"Subject: Outer rfc822",
		"Content-Type: message/rfc822",
		"",
		innerMessage,
	}, "\r\n")

	unknownEncoding := strings.Join([]string{
		"Content-Type: application/octet-stream",
		"Content-Transfer-Encoding: x-weird",
		"",
		"abc",
	}, "\r\n")

	return map[string][]byte{
		"nested_multipart":     []byte(nestedMultipart),
		"multipart_digest":     []byte(digestMultipart),
		"non_multipart_lf":     []byte(nonMultipart),
		"non_multipart_rfc822": []byte(nonMultipartRFC822),
		"unknown_encoding":     []byte(unknownEncoding),
	}
}

func fetchSectionCases() []struct {
	name string
	item imap.FetchItemBodySection
} {
	type tc = struct {
		name string
		item imap.FetchItemBodySection
	}
	return []tc{
		{"body_all", imap.FetchItemBodySection{}},
		{"body_peek_all", imap.FetchItemBodySection{Peek: true}},
		{"header", imap.FetchItemBodySection{Specifier: imap.PartSpecifierHeader}},
		{"text", imap.FetchItemBodySection{Specifier: imap.PartSpecifierText}},
		{"header_fields", imap.FetchItemBodySection{Specifier: imap.PartSpecifierHeader, HeaderFields: []string{"subject", "FROM", "X-Missing"}}},
		{"header_fields_not", imap.FetchItemBodySection{Specifier: imap.PartSpecifierHeader, HeaderFieldsNot: []string{"Subject", "Content-Type"}}},
		{"part_1", imap.FetchItemBodySection{Part: []int{1}}},
		{"part_1_text", imap.FetchItemBodySection{Part: []int{1}, Specifier: imap.PartSpecifierText}},
		{"part_1_header", imap.FetchItemBodySection{Part: []int{1}, Specifier: imap.PartSpecifierHeader}},
		{"part_1_header_fields", imap.FetchItemBodySection{Part: []int{1}, Specifier: imap.PartSpecifierHeader, HeaderFields: []string{"content-type"}}},
		{"part_1_mime", imap.FetchItemBodySection{Part: []int{1}, Specifier: imap.PartSpecifierMIME}},
		{"part_2", imap.FetchItemBodySection{Part: []int{2}}},
		{"part_2_mime", imap.FetchItemBodySection{Part: []int{2}, Specifier: imap.PartSpecifierMIME}},
		{"part_2_text", imap.FetchItemBodySection{Part: []int{2}, Specifier: imap.PartSpecifierText}},
		{"part_2_header", imap.FetchItemBodySection{Part: []int{2}, Specifier: imap.PartSpecifierHeader}},
		{"part_3", imap.FetchItemBodySection{Part: []int{3}}},
		{"part_3_header", imap.FetchItemBodySection{Part: []int{3}, Specifier: imap.PartSpecifierHeader}},
		{"part_3_text", imap.FetchItemBodySection{Part: []int{3}, Specifier: imap.PartSpecifierText}},
		{"part_3_mime", imap.FetchItemBodySection{Part: []int{3}, Specifier: imap.PartSpecifierMIME}},
		{"part_4", imap.FetchItemBodySection{Part: []int{4}}},
		{"part_4_text", imap.FetchItemBodySection{Part: []int{4}, Specifier: imap.PartSpecifierText}},
		{"nested_2_1", imap.FetchItemBodySection{Part: []int{2, 1}}},
		{"nested_2_1_text", imap.FetchItemBodySection{Part: []int{2, 1}, Specifier: imap.PartSpecifierText}},
		{"nested_2_1_mime", imap.FetchItemBodySection{Part: []int{2, 1}, Specifier: imap.PartSpecifierMIME}},
		{"nested_3_1_2_text", imap.FetchItemBodySection{Part: []int{3, 1, 2}, Specifier: imap.PartSpecifierText}},
		{"nested_3_1_2_mime", imap.FetchItemBodySection{Part: []int{3, 1, 2}, Specifier: imap.PartSpecifierMIME}},
		{"nested_3_1_1_header_fields", imap.FetchItemBodySection{Part: []int{3, 1, 1}, Specifier: imap.PartSpecifierHeader, HeaderFields: []string{"Subject"}}},
		{"missing_part_99", imap.FetchItemBodySection{Part: []int{99}}},
		{"missing_part_1_99", imap.FetchItemBodySection{Part: []int{1, 99}}},
		{"part_zero", imap.FetchItemBodySection{Part: []int{0}}},
		{"negative_part", imap.FetchItemBodySection{Part: []int{-1}}},
		{"partial_start", imap.FetchItemBodySection{Partial: &imap.SectionPartial{Offset: 0, Size: 10}}},
		{"partial_middle", imap.FetchItemBodySection{Part: []int{2}, Partial: &imap.SectionPartial{Offset: 5, Size: 20}}},
		{"partial_zero_size", imap.FetchItemBodySection{Partial: &imap.SectionPartial{Offset: 5, Size: 0}}},
		{"partial_offset_past_end", imap.FetchItemBodySection{Partial: &imap.SectionPartial{Offset: 1 << 20, Size: 10}}},
		{"partial_offset_at_end", imap.FetchItemBodySection{Part: []int{1}, Partial: &imap.SectionPartial{Offset: 10, Size: math.MaxInt64}}},
		{"partial_overflow_clamp", imap.FetchItemBodySection{Partial: &imap.SectionPartial{Offset: 20, Size: math.MaxInt64}}},
		{"partial_negative_size", imap.FetchItemBodySection{Part: []int{1}, Partial: &imap.SectionPartial{Offset: 7, Size: -1}}},
	}
}

func TestFetchBodySectionMatchesReference(t *testing.T) {
	for msgName, raw := range complexTestMessages() {
		t.Run(msgName, func(t *testing.T) {
			f, err := os.Open(writeTempMessage(t, raw))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			buf := make([]byte, fetchCopyBufferSize)

			for _, tc := range fetchSectionCases() {
				t.Run(tc.name, func(t *testing.T) {
					want := imapserver.ExtractBodySection(bytes.NewReader(raw), &tc.item)
					if _, err := f.Seek(0, io.SeekStart); err != nil {
						t.Fatal(err)
					}
					size, err := measureFetchBodySection(f, &tc.item, buf)
					if err != nil {
						t.Fatalf("measureFetchBodySection: %v", err)
					}
					if size != int64(len(want)) {
						t.Fatalf("measured size = %d, reference size = %d", size, len(want))
					}
					if _, err := f.Seek(0, io.SeekStart); err != nil {
						t.Fatal(err)
					}
					var out bytes.Buffer
					if err := writeFetchBodySection(f, &out, &tc.item, size, buf); err != nil {
						t.Fatalf("writeFetchBodySection: %v", err)
					}
					if !bytes.Equal(out.Bytes(), want) {
						t.Fatalf("body section mismatch:\n got (%d): %q\nwant (%d): %q", out.Len(), out.String(), len(want), string(want))
					}
				})
			}
		})
	}
}

func TestFetchBodyStructureMatchesReference(t *testing.T) {
	for msgName, raw := range complexTestMessages() {
		t.Run(msgName, func(t *testing.T) {
			want := imapserver.ExtractBodyStructure(bytes.NewReader(raw))
			got := extractStreamBodyStructure(bytes.NewReader(raw))
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("body structure mismatch:\n got: %#v\nwant: %#v", got, want)
			}
		})
	}
}

func writeTempMessage(t testing.TB, raw []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "msg.eml")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

type discardLogger struct{}

func (discardLogger) Printf(string, ...interface{}) {}

// legacyFetchOne reproduces the pre-change fetchOne implementation for comparisons.
func legacyFetchOne(s *session, ctx context.Context, rw *imapserver.FetchResponseWriter, m store.MessageMeta, o *imap.FetchOptions) (err error) {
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
	if markSeen && !containsFlag(flags, imap.FlagSeen) {
		flags = append(flags, string(imap.FlagSeen))
		_ = s.s.persistFlags(ctx, s.email, m, flags)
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
	if o.Envelope || o.BodyStructure != nil || len(o.BodySection) > 0 {
		f, err := s.s.mail.Open(s.email, m.RelPath)
		if err != nil {
			return err
		}
		raw, err := io.ReadAll(f)
		_ = f.Close()
		if err != nil {
			return err
		}
		if o.Envelope {
			hdr, herr := textproto.ReadHeader(bufio.NewReader(bytes.NewReader(raw)))
			if herr == nil {
				rw.WriteEnvelope(imapserver.ExtractEnvelope(hdr))
			}
		}
		if o.BodyStructure != nil {
			rw.WriteBodyStructure(imapserver.ExtractBodyStructure(bytes.NewReader(raw)))
		}
		for _, bs := range o.BodySection {
			b := imapserver.ExtractBodySection(bytes.NewReader(raw), bs)
			wc := rw.WriteBodySection(bs, int64(len(b)))
			_, werr := wc.Write(b)
			cerr := wc.Close()
			if werr != nil {
				return werr
			}
			if cerr != nil {
				return cerr
			}
		}
	}
	return nil
}

type fetchSessionForTest struct {
	s      *session
	meta   store.MessageMeta
	legacy bool
}

func (s *fetchSessionForTest) Close() error { return nil }
func (s *fetchSessionForTest) Login(username, password string) error {
	return nil
}
func (s *fetchSessionForTest) Select(mailbox string, options *imap.SelectOptions) (*imap.SelectData, error) {
	return &imap.SelectData{NumMessages: 1, UIDNext: 2, UIDValidity: 1}, nil
}
func (s *fetchSessionForTest) Create(mailbox string, options *imap.CreateOptions) error { return nil }
func (s *fetchSessionForTest) Delete(mailbox string) error                              { return nil }
func (s *fetchSessionForTest) Rename(mailbox, newName string, options *imap.RenameOptions) error {
	return nil
}
func (s *fetchSessionForTest) Subscribe(mailbox string) error   { return nil }
func (s *fetchSessionForTest) Unsubscribe(mailbox string) error { return nil }
func (s *fetchSessionForTest) List(w *imapserver.ListWriter, ref string, patterns []string, options *imap.ListOptions) error {
	return nil
}
func (s *fetchSessionForTest) Status(mailbox string, options *imap.StatusOptions) (*imap.StatusData, error) {
	return &imap.StatusData{}, nil
}
func (s *fetchSessionForTest) Append(mailbox string, r imap.LiteralReader, options *imap.AppendOptions) (*imap.AppendData, error) {
	return &imap.AppendData{}, nil
}
func (s *fetchSessionForTest) Poll(w *imapserver.UpdateWriter, allowExpunge bool) error { return nil }
func (s *fetchSessionForTest) Idle(w *imapserver.UpdateWriter, stop <-chan struct{}) error {
	<-stop
	return nil
}
func (s *fetchSessionForTest) Unselect() error { return nil }
func (s *fetchSessionForTest) Expunge(w *imapserver.ExpungeWriter, uids *imap.UIDSet) error {
	return nil
}
func (s *fetchSessionForTest) Search(kind imapserver.NumKind, criteria *imap.SearchCriteria, options *imap.SearchOptions) (*imap.SearchData, error) {
	return &imap.SearchData{}, nil
}
func (s *fetchSessionForTest) Fetch(w *imapserver.FetchWriter, numSet imap.NumSet, options *imap.FetchOptions) error {
	rw := w.CreateMessage(1)
	if !s.legacy {
		return s.s.fetchOne(context.Background(), rw, s.meta, options)
	}
	return legacyFetchOne(s.s, context.Background(), rw, s.meta, options)
}
func (s *fetchSessionForTest) Store(w *imapserver.FetchWriter, numSet imap.NumSet, flags *imap.StoreFlags, options *imap.StoreOptions) error {
	return nil
}
func (s *fetchSessionForTest) Copy(numSet imap.NumSet, dest string) (*imap.CopyData, error) {
	return &imap.CopyData{}, nil
}

type singlePipeListener struct {
	conn net.Conn
	mu   sync.Mutex
	used bool
	done chan struct{}
}

func (l *singlePipeListener) Accept() (net.Conn, error) {
	l.mu.Lock()
	if !l.used {
		l.used = true
		l.mu.Unlock()
		return l.conn, nil
	}
	l.mu.Unlock()
	<-l.done
	return nil, net.ErrClosed
}

func (l *singlePipeListener) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	select {
	case <-l.done:
	default:
		close(l.done)
	}
	return l.conn.Close()
}

func (l *singlePipeListener) Addr() net.Addr { return &net.TCPAddr{} }

type pipeFetchHarness struct {
	conn net.Conn
	br   *bufio.Reader
	done chan struct{}
}

func startPipeFetchHarness(t testing.TB, mailRoot, relPath string, size int64, legacy bool) *pipeFetchHarness {
	t.Helper()
	s := &session{s: &Server{mail: &maildir.Store{Root: mailRoot}}, email: "alice@example.com"}
	meta := store.MessageMeta{ID: 1, RelPath: relPath, Flags: []string{"\\Seen"}, SizeBytes: size}

	serverConn, clientConn := net.Pipe()
	ln := &singlePipeListener{conn: serverConn, done: make(chan struct{})}
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(c *imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return &fetchSessionForTest{s: s, meta: meta, legacy: legacy}, &imapserver.GreetingData{PreAuth: true}, nil
		},
		Caps:   imap.CapSet{imap.CapIMAP4rev1: {}},
		Logger: discardLogger{},
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(ln)
	}()

	h := &pipeFetchHarness{conn: clientConn, br: bufio.NewReader(clientConn), done: done}
	_ = h.readLine() // greeting
	_, _ = io.WriteString(clientConn, "a0 SELECT INBOX\r\n")
	h.readUntilTag("a0")

	t.Cleanup(func() {
		_ = clientConn.Close()
		_ = ln.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("timed out waiting for IMAP pipe server to stop")
		}
	})
	return h
}

func (h *pipeFetchHarness) readLine() string {
	line, err := h.br.ReadString('\n')
	if err != nil {
		panic(err)
	}
	return line
}

// readUntilTag consumes a FETCH response using bounded memory: non-literal text is
// appended verbatim and every literal is replaced with {LITERAL <size> <sha256>}
// so large bodies can be compared byte-for-byte without buffering them in the test client.
func (h *pipeFetchHarness) readUntilTag(tag string) []byte {
	var out bytes.Buffer
	r := &literalCountingReader{r: h.br}
	for {
		line, err := h.readLineNoAlloc(r)
		if err != nil {
			panic(err)
		}
		out.WriteString(line)
		if strings.HasPrefix(line, tag+" ") {
			return out.Bytes()
		}
		if n, ok := trailingLiteralSize(line); ok {
			hash := sha256.New()
			copied, err := io.CopyN(hash, h.br, n)
			if err != nil {
				panic(err)
			}
			_ = copied
			fmt.Fprintf(&out, "[LITERAL n=%d sha256=%s]", n, hex.EncodeToString(hash.Sum(nil)))
		}
	}
}

func (h *pipeFetchHarness) readLineNoAlloc(_ io.Reader) (string, error) {
	var line []byte
	for {
		chunk, err := h.br.ReadSlice('\n')
		line = append(line, chunk...)
		if err != nil {
			return "", err
		}
		if len(line) >= 2 && line[len(line)-2] == '\r' {
			return string(line), nil
		}
	}
}

func trailingLiteralSize(line string) (int64, bool) {
	trimmed := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if !strings.HasSuffix(trimmed, "}") {
		return 0, false
	}
	open := strings.LastIndexByte(trimmed, '{')
	if open < 0 {
		return 0, false
	}
	var n int64
	if _, err := fmt.Sscanf(trimmed[open:], "{%d}", &n); err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

type literalCountingReader struct {
	r io.Reader
}

func (r *literalCountingReader) Read(p []byte) (int, error) { return r.r.Read(p) }

func (h *pipeFetchHarness) fetch(cmd string) []byte {
	tag := strings.Fields(cmd)[0]
	if _, err := io.WriteString(h.conn, cmd); err != nil {
		panic(err)
	}
	return h.readUntilTag(tag)
}

func writeRawMessage(tb testing.TB, mailRoot, relPath string, raw []byte) {
	tb.Helper()
	fullPath := filepath.Join(mailRoot, "alice@example.com", filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o700); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(fullPath, raw, 0o600); err != nil {
		tb.Fatal(err)
	}
}

func TestFetchProtocolSemanticsMatchLegacyWire(t *testing.T) {
	for name, raw := range complexTestMessages() {
		t.Run(name+"/fixed_commands", func(t *testing.T) {
			root := t.TempDir()
			relPath := "INBOX/cur/raw.eml"
			writeRawMessage(t, root, relPath, raw)
			legacyHarness := startPipeFetchHarness(t, root, relPath, int64(len(raw)), true)
			streamHarness := startPipeFetchHarness(t, root, relPath, int64(len(raw)), false)

			for _, cmd := range []string{
				"a1 FETCH 1 ENVELOPE\r\n",
				"a2 FETCH 1 BODY\r\n",
				"a3 FETCH 1 BODYSTRUCTURE\r\n",
				"a4 FETCH 1 FULL\r\n",
				"a5 FETCH 1 ALL\r\n",
				"a6 FETCH 1 FAST\r\n",
				"a7 FETCH 1 (FLAGS INTERNALDATE RFC822.SIZE UID ENVELOPE BODY BODYSTRUCTURE)\r\n",
				"a8 FETCH 1 (BODY.PEEK[HEADER.FIELDS (Subject From X-Missing)] BODY.PEEK[1.HEADER.FIELDS.NOT (Content-Type)])\r\n",
				"a9 FETCH 1 (RFC822 RFC822.HEADER RFC822.TEXT RFC822.SIZE FLAGS INTERNALDATE UID)\r\n",
				"a10 UID FETCH 1 (UID BODY.PEEK[2]<100.50> BODY.PEEK[3.1.MIME] BODYSTRUCTURE ENVELOPE)\r\n",
				"a11 FETCH 1 (ENVELOPE BODYSTRUCTURE BODY.PEEK[1] BODY[1.TEXT] BODY.PEEK[2.1.HEADER.FIELDS (Content-Type)] BODY.PEEK[3.1.2.TEXT] BODY.PEEK[4]<4.6> BODY.PEEK[]<10.64>)\r\n",
				"a12 FETCH 1 (BODY BODY.PEEK[TEXT] BODY[2.MIME] BODY[99])\r\n",
			} {
				want := legacyHarness.fetch(cmd)
				got := streamHarness.fetch(cmd)
				if !bytes.Equal(got, want) {
					t.Errorf("wire response mismatch for %s:\n got (%d bytes): %q\nwant (%d bytes): %q", strings.TrimSpace(cmd), len(got), got, len(want), want)
				}
			}
		})

		t.Run(name+"/section_commands", func(t *testing.T) {
			root := t.TempDir()
			relPath := "INBOX/cur/raw.eml"
			writeRawMessage(t, root, relPath, raw)
			legacyHarness := startPipeFetchHarness(t, root, relPath, int64(len(raw)), true)
			streamHarness := startPipeFetchHarness(t, root, relPath, int64(len(raw)), false)

			tagNum := 100
			for _, tc := range fetchSectionCases() {
				if tc.name == "partial_negative_size" || tc.name == "part_zero" || tc.name == "negative_part" {
					continue
				}
				spec := tc.item.Specifier
				var b strings.Builder
				tagNum++
				fmt.Fprintf(&b, "a%d FETCH 1 (", tagNum)
				if tc.item.Peek {
					b.WriteString("BODY.PEEK[")
				} else {
					b.WriteString("BODY[")
				}
				for i, p := range tc.item.Part {
					if i > 0 {
						b.WriteByte('.')
					}
					fmt.Fprintf(&b, "%d", p)
				}
				if len(tc.item.Part) > 0 && spec != imap.PartSpecifierNone {
					b.WriteByte('.')
				}
				if spec != imap.PartSpecifierNone {
					b.WriteString(string(spec))
				}
				if len(tc.item.HeaderFields) > 0 {
					b.WriteString(".FIELDS (")
					b.WriteString(strings.Join(tc.item.HeaderFields, " "))
					b.WriteByte(')')
				}
				if len(tc.item.HeaderFieldsNot) > 0 {
					b.WriteString(".FIELDS.NOT (")
					b.WriteString(strings.Join(tc.item.HeaderFieldsNot, " "))
					b.WriteByte(')')
				}
				b.WriteByte(']')
				if p := tc.item.Partial; p != nil {
					fmt.Fprintf(&b, "<%d.%d>", p.Offset, p.Size)
				}
				b.WriteString(")\r\n")
				cmd := b.String()
				want := legacyHarness.fetch(cmd)
				got := streamHarness.fetch(cmd)
				if !bytes.Equal(got, want) {
					t.Fatalf("wire response mismatch for %s:\n got (%d bytes): %q\nwant (%d bytes): %q", strings.TrimSpace(cmd), len(got), got, len(want), want)
				}
			}
		})
	}
}

type countingReadSeeker struct {
	r io.ReadSeeker
	n int64
}

func (r *countingReadSeeker) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	r.n += int64(n)
	return n, err
}

func (r *countingReadSeeker) Seek(offset int64, whence int) (int64, error) {
	return r.r.Seek(offset, whence)
}

func measureFetchAlloc(h *pipeFetchHarness, cmd string) uint64 {
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_ = h.fetch(cmd)
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func writeLargeAttachmentMessage(t testing.TB, path string, attachmentBytes int) int64 {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	bw := bufio.NewWriterSize(f, 64*1024)
	fmt.Fprint(bw, "From: large@example.com\r\nTo: dest@example.com\r\nSubject: Large attachment\r\nDate: Wed, 16 Nov 2022 08:09:10 -0500\r\nContent-Type: multipart/mixed; boundary=\"big-b\"\r\n\r\n")
	fmt.Fprint(bw, "--big-b\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nshort visible body line 1\r\nshort visible body line 2\r\n")
	fmt.Fprint(bw, "--big-b\r\nContent-Type: application/octet-stream\r\nContent-Transfer-Encoding: base64\r\nContent-Disposition: attachment; filename=\"big.bin\"\r\n\r\n")

	enc := base64.NewEncoder(base64.StdEncoding, &lineWrapWriter{w: bw, width: 76})
	chunk := bytes.Repeat([]byte{0x61, 0x62, 0x63, 0x64, 0x65}, 1024*20)
	remaining := attachmentBytes
	for remaining > 0 {
		n := remaining
		if n > len(chunk) {
			n = len(chunk)
		}
		if _, err := enc.Write(chunk[:n]); err != nil {
			t.Fatal(err)
		}
		remaining -= n
	}
	if err := enc.Close(); err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(bw, "\r\n--big-b--\r\n")
	if err := bw.Flush(); err != nil {
		t.Fatal(err)
	}
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

type lineWrapWriter struct {
	w     io.Writer
	width int
	col   int
}

func (w *lineWrapWriter) Write(p []byte) (int, error) {
	written := 0
	for len(p) > 0 {
		room := w.width - w.col
		if room == 0 {
			if _, err := io.WriteString(w.w, "\r\n"); err != nil {
				return written, err
			}
			w.col = 0
			room = w.width
		}
		n := len(p)
		if n > room {
			n = room
		}
		if _, err := w.w.Write(p[:n]); err != nil {
			return written, err
		}
		written += n
		w.col += n
		p = p[n:]
	}
	return written, nil
}

func TestFetchLargeAttachmentMemoryBound(t *testing.T) {
	root := t.TempDir()
	relPath := "INBOX/cur/large.eml"
	fullPath := filepath.Join(root, "alice@example.com", filepath.FromSlash(relPath))

	const smallAttach = 4 << 20
	const largeAttach = 32 << 20
	smallFileSize := writeLargeAttachmentMessage(t, fullPath, smallAttach)
	largeFileSize := writeLargeAttachmentMessage(t, fullPath, largeAttach)
	t.Logf("message sizes on disk: 4 MiB attachment -> %d bytes, 32 MiB attachment -> %d bytes", smallFileSize, largeFileSize)

	commands := []struct {
		name string
		cmd  string
	}{
		{"envelope", "a1 FETCH 1 ENVELOPE\r\n"},
		{"bodystructure", "a1 FETCH 1 BODYSTRUCTURE\r\n"},
		{"body_nonextended", "a1 FETCH 1 BODY\r\n"},
		{"text_peek", "a1 FETCH 1 BODY.PEEK[TEXT]\r\n"},
		{"header_peek", "a1 FETCH 1 BODY.PEEK[HEADER]\r\n"},
		{"part_text_peek", "a1 FETCH 1 BODY.PEEK[1.TEXT]\r\n"},
		{"part_mime_peek", "a1 FETCH 1 BODY.PEEK[2.MIME]\r\n"},
		{"attachment_partial_early", "a1 FETCH 1 BODY.PEEK[2]<0.65536>\r\n"},
		{"attachment_partial_late", fmt.Sprintf("a1 FETCH 1 BODY.PEEK[2]<%d.65536>\r\n", smallAttach/2)},
		{"combined_envelope_bs_sections_partial", "a1 FETCH 1 (ENVELOPE BODYSTRUCTURE BODY.PEEK[TEXT] BODY.PEEK[1] BODY.PEEK[2]<1024.131072>)\r\n"},
	}

	// Measure on separate harnesses so the 4 MiB measurement is not affected by GC/heap state
	// left by the larger run.
	smallRoot := t.TempDir()
	writeLargeAttachmentMessage(t, filepath.Join(smallRoot, "alice@example.com", filepath.FromSlash(relPath)), smallAttach)
	smallStream := startPipeFetchHarness(t, smallRoot, relPath, smallFileSize, false)
	largeStream := startPipeFetchHarness(t, root, relPath, largeFileSize, false)
	largeLegacy := startPipeFetchHarness(t, root, relPath, largeFileSize, true)

	// Warm up one round so lazy bufio pools are settled equally.
	for _, tc := range commands {
		_ = smallStream.fetch(tc.cmd)
		_ = largeStream.fetch(tc.cmd)
	}

	for i, tc := range commands {
		t.Run(tc.name, func(t *testing.T) {
			smallAlloc := measureFetchAlloc(smallStream, tc.cmd)
			largeStreamAlloc := measureFetchAlloc(largeStream, tc.cmd)
			largeLegacyAlloc := measureFetchAlloc(largeLegacy, tc.cmd)

			delta := int64(largeStreamAlloc) - int64(smallAlloc)
			t.Logf("stream 4MiB=%d B, stream 32MiB=%d B (delta=%+d B), legacy 32MiB=%d B", smallAlloc, largeStreamAlloc, delta, largeLegacyAlloc)

			const maxStreamAlloc = 1 << 20
			if largeStreamAlloc > maxStreamAlloc {
				t.Errorf("stream allocated %d bytes for %.1f MiB message, exceeds bound %d", largeStreamAlloc, float64(largeFileSize)/(1<<20), maxStreamAlloc)
			}
			if delta > 64<<10 || delta < -(64<<10) {
				t.Errorf("allocation changed by %d bytes when attachment grew 8x from 4 MiB to 32 MiB", delta)
			}
			if largeLegacyAlloc <= largeStreamAlloc*10 {
				t.Errorf("expected legacy (%d B) to use far more memory than stream (%d B)", largeLegacyAlloc, largeStreamAlloc)
			}

			// Verify wire output is still byte-identical to legacy on the large message.
			want := largeLegacy.fetch(tc.cmd)
			got := largeStream.fetch(tc.cmd)
			if !bytes.Equal(got, want) {
				t.Errorf("large-message wire mismatch for %s: got %d bytes, want %d bytes", tc.name, len(got), len(want))
			}
			_ = i
		})
	}
}

func TestFetchEnvelopeAndPartialReadBoundedIO(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("Subject: Header only test\r\nContent-Type: multipart/mixed; boundary=\"b\"\r\n\r\n--b\r\nContent-Type: text/plain\r\n\r\nhello text body\r\n--b\r\nContent-Type: application/octet-stream\r\n\r\n")
	sb.WriteString(strings.Repeat("x", 16<<20))
	sb.WriteString("\r\n--b--\r\n")
	raw := []byte(sb.String())
	f, err := os.Open(writeTempMessage(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	t.Run("envelope_reads_only_header", func(t *testing.T) {
		cr := &countingReadSeeker{r: f}
		if _, err := cr.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		h, _, err := readFetchHeader(cr)
		if err != nil {
			t.Fatal(err)
		}
		if h.Get("Subject") != "Header only test" {
			t.Fatalf("subject = %q", h.Get("Subject"))
		}
		if cr.n > 16<<10 {
			t.Fatalf("ENVELOPE header read consumed %d bytes from a 16 MiB message", cr.n)
		}
	})

	t.Run("early_partial_skips_unread_tail", func(t *testing.T) {
		cr := &countingReadSeeker{r: f}
		_, _ = cr.Seek(0, io.SeekStart)
		bs := &imap.FetchItemBodySection{Part: []int{1}, Specifier: imap.PartSpecifierText, Partial: &imap.SectionPartial{Offset: 0, Size: 5}}
		buf := make([]byte, fetchCopyBufferSize)
		size, err := measureFetchBodySection(cr, bs, buf)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Seek(0, io.SeekStart)
		var out bytes.Buffer
		if err := writeFetchBodySection(cr, &out, bs, size, buf); err != nil {
			t.Fatal(err)
		}
		if out.String() != "hello" {
			t.Fatalf("got %q, want hello", out.String())
		}
		if cr.n > 64<<10 {
			t.Fatalf("5-byte partial of part 1 read %d bytes from underlying file", cr.n)
		}
	})
}

func BenchmarkFetchLargeMessage(b *testing.B) {
	const attachmentSize = 32 << 20
	relPath := "INBOX/cur/large.eml"
	legacyRoot := b.TempDir()
	streamRoot := b.TempDir()
	legacySize := writeLargeAttachmentMessage(b, filepath.Join(legacyRoot, "alice@example.com", filepath.FromSlash(relPath)), attachmentSize)
	streamSize := writeLargeAttachmentMessage(b, filepath.Join(streamRoot, "alice@example.com", filepath.FromSlash(relPath)), attachmentSize)
	_ = legacySize
	_ = streamSize

	cases := []struct {
		name string
		cmd  string
	}{
		{"envelope", "a1 FETCH 1 ENVELOPE\r\n"},
		{"bodystructure", "a1 FETCH 1 BODYSTRUCTURE\r\n"},
		{"text_peek", "a1 FETCH 1 BODY.PEEK[TEXT]\r\n"},
		{"part_1_text", "a1 FETCH 1 BODY.PEEK[1.TEXT]\r\n"},
		{"attachment_partial", "a1 FETCH 1 BODY.PEEK[2]<1048576.65536>\r\n"},
	}

	for _, tc := range cases {
		b.Run("legacy/"+tc.name, func(b *testing.B) {
			h := startPipeFetchHarness(b, legacyRoot, relPath, legacySize, true)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = h.fetch(tc.cmd)
			}
		})
		b.Run("stream/"+tc.name, func(b *testing.B) {
			h := startPipeFetchHarness(b, streamRoot, relPath, streamSize, false)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = h.fetch(tc.cmd)
			}
		})
	}
}
