package backup

import (
	"archive/zip"
	"errors"
	"fmt"
	"os"
	"strings"
)

type openedArchive struct {
	file      *os.File
	zr        *zip.Reader
	encrypted *decryptReaderAt
}

func (a *openedArchive) Close() error {
	if a == nil || a.file == nil {
		return nil
	}
	return a.file.Close()
}

// openZip opens a plaintext legacy .zip or a .zip.enc archive transparently. Encrypted
// archives require the configured key and are decrypted on demand through an in-memory
// bounded ReaderAt; no plaintext archive is written to disk.
func (s *Service) openZip(name string) (*openedArchive, error) {
	f, err := s.Open(name)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if strings.HasSuffix(name, EncryptedArchiveSuffix) {
		dra, err := newDecryptReaderAt(f, st.Size(), s.EncryptionKey)
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		zr, err := zip.NewReader(dra, dra.Size())
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("open encrypted backup: %w", err)
		}
		return &openedArchive{file: f, zr: zr, encrypted: dra}, nil
	}
	zr, err := zip.NewReader(f, st.Size())
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return &openedArchive{file: f, zr: zr}, nil
}

// IsEncryptedArchiveName reports whether name uses the encrypted archive suffix.
func IsEncryptedArchiveName(name string) bool {
	return strings.HasSuffix(name, EncryptedArchiveSuffix)
}

func validArchiveName(name string) bool {
	if strings.Contains(name, "/") || strings.Contains(name, `\`) || strings.Contains(name, "..") {
		return false
	}
	return strings.HasSuffix(name, ".zip") || strings.HasSuffix(name, EncryptedArchiveSuffix)
}

var errInvalidBackupName = errors.New("invalid backup name")
