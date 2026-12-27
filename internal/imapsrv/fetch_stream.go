package imapsrv

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	gomessage "github.com/emersion/go-message"
	"github.com/emersion/go-message/textproto"
)

const (
	fetchCopyBufferSize = 32 * 1024
	fetchMaxHeaderBytes = 1 << 20
)

var errFetchHeaderTooLarge = errors.New("imap fetch: header exceeds maximum size")

type headerLimitReader struct {
	r io.Reader
	n int64
}

func (lr *headerLimitReader) Read(p []byte) (int, error) {
	if lr.n <= 0 {
		return 0, errFetchHeaderTooLarge
	}
	if int64(len(p)) > lr.n {
		p = p[:lr.n]
	}
	n, err := lr.r.Read(p)
	lr.n -= int64(n)
	return n, err
}

func readFetchHeader(r io.Reader) (textproto.Header, io.Reader, error) {
	lr := &headerLimitReader{r: r, n: fetchMaxHeaderBytes}
	br := bufio.NewReader(lr)
	header, err := textproto.ReadHeader(br)
	lr.n = math.MaxInt64
	return header, br, err
}

func openFetchMessagePart(header textproto.Header, body io.Reader, parentMediaType string) (textproto.Header, io.Reader) {
	msgHeader := gomessage.Header{Header: header}
	mediaType, _, _ := msgHeader.ContentType()
	if !msgHeader.Has("Content-Type") && parentMediaType == "multipart/digest" {
		mediaType = "message/rfc822"
	}
	if mediaType == "message/rfc822" || mediaType == "message/global" {
		h, br, _ := readFetchHeader(body)
		return h, br
	}
	return header, body
}

func findFetchMessagePart(header textproto.Header, body io.Reader, partPath []int) (string, textproto.Header, io.Reader) {
	msgHeader := gomessage.Header{Header: header}
	mediaType, _, _ := msgHeader.ContentType()
	if !strings.HasPrefix(mediaType, "multipart/") && len(partPath) > 0 && partPath[0] == 1 {
		partPath = partPath[1:]
	}

	var parentMediaType string
	for i := 0; i < len(partPath); i++ {
		partNum := partPath[i]

		header, body = openFetchMessagePart(header, body, parentMediaType)

		msgHeader := gomessage.Header{Header: header}
		mediaType, typeParams, _ := msgHeader.ContentType()
		if !strings.HasPrefix(mediaType, "multipart/") {
			if partNum != 1 {
				return "", textproto.Header{}, nil
			}
			continue
		}

		mr := textproto.NewMultipartReader(body, typeParams["boundary"])
		found := false
		for j := 1; j <= partNum; j++ {
			p, err := mr.NextPart()
			if err != nil {
				return "", textproto.Header{}, nil
			}

			if j == partNum {
				parentMediaType = mediaType
				header = p.Header
				body = p
				found = true
				break
			}
		}
		if !found {
			return "", textproto.Header{}, nil
		}
	}

	return parentMediaType, header, body
}

func filterFetchSectionHeader(header textproto.Header, item *imap.FetchItemBodySection) textproto.Header {
	if len(item.HeaderFields) > 0 {
		keep := make(map[string]struct{}, len(item.HeaderFields))
		for _, k := range item.HeaderFields {
			keep[strings.ToLower(k)] = struct{}{}
		}
		for field := header.Fields(); field.Next(); {
			if _, ok := keep[strings.ToLower(field.Key())]; !ok {
				field.Del()
			}
		}
	}
	for _, k := range item.HeaderFieldsNot {
		header.Del(k)
	}
	return header
}

func fetchSectionReader(r io.Reader, item *imap.FetchItemBodySection) io.Reader {
	header, body, err := readFetchHeader(r)
	if err != nil {
		return bytes.NewReader(nil)
	}

	parentMediaType, header, body := findFetchMessagePart(header, body, item.Part)
	if body == nil {
		return bytes.NewReader(nil)
	}

	if len(item.Part) > 0 {
		switch item.Specifier {
		case imap.PartSpecifierHeader, imap.PartSpecifierText:
			header, body = openFetchMessagePart(header, body, parentMediaType)
		}
	}

	header = filterFetchSectionHeader(header, item)

	writeHeader := true
	switch item.Specifier {
	case imap.PartSpecifierNone:
		writeHeader = len(item.Part) == 0
	case imap.PartSpecifierText:
		writeHeader = false
	}

	var parts []io.Reader
	if writeHeader {
		var buf bytes.Buffer
		if err := textproto.WriteHeader(&buf, header); err != nil {
			return bytes.NewReader(nil)
		}
		parts = append(parts, bytes.NewReader(buf.Bytes()))
	}

	switch item.Specifier {
	case imap.PartSpecifierNone, imap.PartSpecifierText:
		parts = append(parts, body)
	}

	return io.MultiReader(parts...)
}

func skipPartialOffset(r io.Reader, partial *imap.SectionPartial) (bool, error) {
	if partial == nil || partial.Offset <= 0 {
		return true, nil
	}
	n, err := io.CopyN(io.Discard, r, partial.Offset)
	if err != nil {
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		return false, err
	}
	return n == partial.Offset, nil
}

func partialLimit(partial *imap.SectionPartial) int64 {
	if partial != nil && partial.Size >= 0 {
		return partial.Size
	}
	return math.MaxInt64
}

type countingDiscardWriter struct {
	n int64
}

func (w *countingDiscardWriter) Write(p []byte) (int, error) {
	w.n += int64(len(p))
	return len(p), nil
}

func measureFetchBodySection(r io.Reader, item *imap.FetchItemBodySection, buf []byte) (int64, error) {
	sr := fetchSectionReader(r, item)
	ok, err := skipPartialOffset(sr, item.Partial)
	if err != nil {
		// ExtractBodySection discards its partial buffer on read errors and returns nil.
		return 0, nil
	}
	if !ok {
		return 0, nil
	}

	cw := &countingDiscardWriter{}
	_, err = io.CopyBuffer(cw, io.LimitReader(sr, partialLimit(item.Partial)), buf)
	if err != nil {
		return 0, nil
	}
	return cw.n, nil
}

func writeFetchBodySection(r io.Reader, w io.Writer, item *imap.FetchItemBodySection, size int64, buf []byte) error {
	if size == 0 {
		return nil
	}

	sr := fetchSectionReader(r, item)
	ok, err := skipPartialOffset(sr, item.Partial)
	if err != nil {
		return err
	}
	if !ok {
		return io.ErrUnexpectedEOF
	}

	n, err := io.CopyBuffer(w, io.LimitReader(sr, size), buf)
	if err != nil {
		return err
	}
	if n != size {
		return fmt.Errorf("imap fetch: body section changed during read: wrote %d of %d bytes", n, size)
	}
	return nil
}

func writeFetchContent(r io.ReadSeeker, rw *imapserver.FetchResponseWriter, o *imap.FetchOptions) error {
	if o.Envelope {
		if _, err := r.Seek(0, io.SeekStart); err != nil {
			return err
		}
		header, _, err := readFetchHeader(r)
		if err == nil {
			rw.WriteEnvelope(imapserver.ExtractEnvelope(header))
		}
	}

	if o.BodyStructure != nil {
		if _, err := r.Seek(0, io.SeekStart); err != nil {
			return err
		}
		rw.WriteBodyStructure(extractStreamBodyStructure(r))
	}

	if len(o.BodySection) > 0 {
		buf := make([]byte, fetchCopyBufferSize)
		for _, bs := range o.BodySection {
			if bs == nil {
				continue
			}
			if _, err := r.Seek(0, io.SeekStart); err != nil {
				return err
			}
			size, err := measureFetchBodySection(r, bs, buf)
			if err != nil {
				return err
			}
			if _, err := r.Seek(0, io.SeekStart); err != nil {
				return err
			}
			wc := rw.WriteBodySection(bs, size)
			werr := writeFetchBodySection(r, wc, bs, size, buf)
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

type bodyStatsReader struct {
	r        io.Reader
	size     int64
	newlines int64
}

func (r *bodyStatsReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	r.size += int64(n)
	r.newlines += int64(bytes.Count(p[:n], []byte{'\n'}))
	return n, err
}

func extractStreamBodyStructure(r io.Reader) imap.BodyStructure {
	header, body, _ := readFetchHeader(r)
	return extractStreamBodyStructurePart(header, body)
}

func extractStreamBodyStructurePart(rawHeader textproto.Header, r io.Reader) imap.BodyStructure {
	header := gomessage.Header{Header: rawHeader}

	mediaType, typeParams, _ := header.ContentType()
	primaryType, subType, _ := strings.Cut(mediaType, "/")

	if primaryType == "multipart" {
		bs := &imap.BodyStructureMultiPart{Subtype: subType}
		mr := textproto.NewMultipartReader(r, typeParams["boundary"])
		for {
			part, _ := mr.NextPart()
			if part == nil {
				break
			}
			bs.Children = append(bs.Children, extractStreamBodyStructurePart(part.Header, part))
		}
		bs.Extended = &imap.BodyStructureMultiPartExt{
			Params:      typeParams,
			Disposition: fetchContentDisposition(header),
			Language:    fetchContentLanguage(header),
			Location:    header.Get("Content-Location"),
		}
		return bs
	}

	stats := &bodyStatsReader{r: r}
	var messageRFC822 *imap.BodyStructureMessageRFC822
	if mediaType == "message/rfc822" || mediaType == "message/global" {
		lr := &headerLimitReader{r: stats, n: fetchMaxHeaderBytes}
		childBR := bufio.NewReader(lr)
		childHeader, _ := textproto.ReadHeader(childBR)
		lr.n = math.MaxInt64
		childBS := extractStreamBodyStructurePart(childHeader, childBR)
		_, _ = io.Copy(io.Discard, childBR)
		_, _ = io.Copy(io.Discard, stats)
		messageRFC822 = &imap.BodyStructureMessageRFC822{
			Envelope:      imapserver.ExtractEnvelope(childHeader),
			BodyStructure: childBS,
			NumLines:      stats.newlines,
		}
	} else {
		_, _ = io.Copy(io.Discard, stats)
	}

	bs := &imap.BodyStructureSinglePart{
		Type:          primaryType,
		Subtype:       subType,
		Params:        typeParams,
		ID:            header.Get("Content-Id"),
		Description:   header.Get("Content-Description"),
		Encoding:      header.Get("Content-Transfer-Encoding"),
		Size:          uint32(stats.size),
		MessageRFC822: messageRFC822,
	}
	if primaryType == "text" {
		bs.Text = &imap.BodyStructureText{NumLines: stats.newlines}
	}
	bs.Extended = &imap.BodyStructureSinglePartExt{
		Disposition: fetchContentDisposition(header),
		Language:    fetchContentLanguage(header),
		Location:    header.Get("Content-Location"),
	}
	return bs
}

func fetchContentDisposition(header gomessage.Header) *imap.BodyStructureDisposition {
	disp, dispParams, _ := header.ContentDisposition()
	if disp == "" {
		return nil
	}
	return &imap.BodyStructureDisposition{
		Value:  disp,
		Params: dispParams,
	}
}

func fetchContentLanguage(header gomessage.Header) []string {
	v := header.Get("Content-Language")
	if v == "" {
		return nil
	}
	l := strings.Split(v, ",")
	for i, lang := range l {
		l[i] = strings.TrimSpace(lang)
	}
	return l
}
