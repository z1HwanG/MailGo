package backup

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sync"
)

// EncryptedArchiveSuffix marks backup archives encrypted with the streaming format below.
const EncryptedArchiveSuffix = ".zip.enc"

const (
	encryptedMagic          = "MGBKUP01"
	encryptedHeaderSize     = 8 + 4 + 4 + 16 + 8
	encryptedChunkSize      = 64 * 1024
	encryptedTagSize        = 16
	encryptedKDFIterations  = 600000
	encryptedMinIterations  = 10000
	encryptedMaxIterations  = 2000000
	encryptedMinChunkSize   = 4096
	encryptedMaxChunkSize   = 4 * 1024 * 1024
	encryptedKindData       = byte(0)
	encryptedKindMetadata   = byte(1)
	encryptedMetadataPrefix = 8
)

var (
	// ErrBackupEncryptionKeyMissing reports that an encrypted archive was accessed without a key.
	ErrBackupEncryptionKeyMissing = errors.New("backup encryption key is missing")
	// ErrBackupDecryptionFailed reports a wrong key, corruption, truncation, or invalid container.
	ErrBackupDecryptionFailed = errors.New("backup decryption failed")
)

// encryptedWriter streams plaintext into a chunked AES-256-GCM container. Each chunk has
// a fixed ciphertext size, a per-chunk nonce derived from a random prefix and index, and
// header/index/kind authenticated data. A final encrypted metadata chunk stores the exact
// plaintext length, so truncation and appended trailing chunks are rejected deterministically.
type encryptedWriter struct {
	w          io.Writer
	aead       cipher.AEAD
	header     []byte
	prefix     [8]byte
	chunkSize  int
	buf        []byte
	dataChunks uint32
	written    uint64
	closed     bool
	err        error
}

func newEncryptedArchiveWriter(w io.Writer, password string) (io.WriteCloser, error) {
	return newEncryptedWriter(w, password, encryptedChunkSize, encryptedKDFIterations)
}

func newEncryptedWriter(w io.Writer, password string, chunkSize, iterations int) (*encryptedWriter, error) {
	if password == "" {
		return nil, fmt.Errorf("%w: set BACKUP_ENCRYPTION_KEY to encrypt backups", ErrBackupEncryptionKeyMissing)
	}
	if chunkSize < encryptedMinChunkSize || chunkSize > encryptedMaxChunkSize {
		return nil, fmt.Errorf("invalid encryption chunk size")
	}
	if iterations < encryptedMinIterations || iterations > encryptedMaxIterations {
		return nil, fmt.Errorf("invalid encryption iteration count")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	var prefix [8]byte
	if _, err := rand.Read(prefix[:]); err != nil {
		return nil, err
	}
	header := make([]byte, 0, encryptedHeaderSize)
	header = append(header, encryptedMagic...)
	header = binary.BigEndian.AppendUint32(header, uint32(iterations))
	header = binary.BigEndian.AppendUint32(header, uint32(chunkSize))
	header = append(header, salt...)
	header = append(header, prefix[:]...)
	key, err := pbkdf2.Key(sha256.New, password, salt, iterations, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(header); err != nil {
		return nil, err
	}
	return &encryptedWriter{
		w:         w,
		aead:      aead,
		header:    header,
		prefix:    prefix,
		chunkSize: chunkSize,
		buf:       make([]byte, 0, chunkSize),
	}, nil
}

func (ew *encryptedWriter) Write(p []byte) (int, error) {
	if ew.err != nil {
		return 0, ew.err
	}
	if ew.closed {
		ew.err = errors.New("encrypted writer is closed")
		return 0, ew.err
	}
	total := 0
	for len(p) > 0 {
		space := ew.chunkSize - len(ew.buf)
		n := len(p)
		if n > space {
			n = space
		}
		ew.buf = append(ew.buf, p[:n]...)
		p = p[n:]
		total += n
		if len(ew.buf) == ew.chunkSize {
			if err := ew.writeChunk(ew.buf, encryptedKindData); err != nil {
				ew.err = err
				return total, err
			}
			ew.buf = ew.buf[:0]
		}
	}
	if uint64(total) > math.MaxUint64-ew.written {
		ew.err = errors.New("encrypted archive size overflow")
		return 0, ew.err
	}
	ew.written += uint64(total)
	return total, nil
}

func (ew *encryptedWriter) writeChunk(plain []byte, kind byte) error {
	if kind == encryptedKindData && uint64(ew.dataChunks)+1 >= math.MaxUint32 {
		return errors.New("encrypted archive exceeds chunk limit")
	}
	idx := ew.dataChunks
	nonce := make([]byte, 12)
	copy(nonce, ew.prefix[:])
	binary.BigEndian.PutUint32(nonce[8:], idx)
	aad := make([]byte, 0, len(ew.header)+5)
	aad = append(aad, ew.header...)
	aad = binary.BigEndian.AppendUint32(aad, idx)
	aad = append(aad, kind)
	ciphertext := ew.aead.Seal(nil, nonce, plain, aad)
	if _, err := ew.w.Write(ciphertext); err != nil {
		return err
	}
	if kind == encryptedKindData {
		ew.dataChunks++
	}
	return nil
}

func (ew *encryptedWriter) Close() error {
	if ew.closed {
		return ew.err
	}
	ew.closed = true
	if ew.err != nil {
		return ew.err
	}
	if len(ew.buf) > 0 {
		pad := make([]byte, ew.chunkSize)
		copy(pad, ew.buf)
		if err := ew.writeChunk(pad, encryptedKindData); err != nil {
			ew.err = err
			return err
		}
		ew.buf = ew.buf[:0]
	}
	meta := make([]byte, ew.chunkSize)
	binary.BigEndian.PutUint64(meta[:encryptedMetadataPrefix], ew.written)
	if err := ew.writeChunk(meta, encryptedKindMetadata); err != nil {
		ew.err = err
		return err
	}
	return nil
}

// decryptReaderAt provides random-access decryption of an encrypted archive without ever
// writing a plaintext archive to disk. It decrypts and authenticates one bounded chunk at
// a time, caching the most recently used chunk.
type decryptReaderAt struct {
	f          *os.File
	header     []byte
	aead       cipher.AEAD
	prefix     [8]byte
	chunkSize  int
	recordSize int64
	dataChunks uint32
	dataSize   int64

	mu         sync.Mutex
	cacheIdx   int64
	cachePlain []byte
}

func newDecryptReaderAt(f *os.File, size int64, password string) (*decryptReaderAt, error) {
	if password == "" {
		return nil, fmt.Errorf("%w: set BACKUP_ENCRYPTION_KEY to read encrypted backups", ErrBackupEncryptionKeyMissing)
	}
	if size < encryptedHeaderSize+encryptedTagSize+encryptedMinChunkSize {
		return nil, fmt.Errorf("%w: encrypted archive is truncated or corrupted", ErrBackupDecryptionFailed)
	}
	header := make([]byte, encryptedHeaderSize)
	if _, err := f.ReadAt(header, 0); err != nil {
		return nil, fmt.Errorf("%w: encrypted archive is truncated", ErrBackupDecryptionFailed)
	}
	if string(header[:8]) != encryptedMagic {
		return nil, fmt.Errorf("%w: unrecognized encrypted archive header", ErrBackupDecryptionFailed)
	}
	iterations := int(binary.BigEndian.Uint32(header[8:12]))
	chunkSize := int(binary.BigEndian.Uint32(header[12:16]))
	if iterations < encryptedMinIterations || iterations > encryptedMaxIterations {
		return nil, fmt.Errorf("%w: invalid key derivation parameters", ErrBackupDecryptionFailed)
	}
	if chunkSize < encryptedMinChunkSize || chunkSize > encryptedMaxChunkSize {
		return nil, fmt.Errorf("%w: invalid chunk size", ErrBackupDecryptionFailed)
	}
	salt := header[16:32]
	var prefix [8]byte
	copy(prefix[:], header[32:40])
	key, err := pbkdf2.Key(sha256.New, password, salt, iterations, 32)
	if err != nil {
		return nil, fmt.Errorf("%w: key derivation failed", ErrBackupDecryptionFailed)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("%w: cipher initialization failed", ErrBackupDecryptionFailed)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("%w: cipher initialization failed", ErrBackupDecryptionFailed)
	}
	recordSize := int64(chunkSize) + int64(aead.Overhead())
	payloadSize := size - int64(encryptedHeaderSize)
	if payloadSize < recordSize || payloadSize%recordSize != 0 {
		return nil, fmt.Errorf("%w: encrypted archive is truncated or corrupted", ErrBackupDecryptionFailed)
	}
	totalRecords := payloadSize / recordSize
	if totalRecords < 1 || totalRecords > math.MaxUint32 {
		return nil, fmt.Errorf("%w: invalid encrypted archive size", ErrBackupDecryptionFailed)
	}
	metaIdx := uint32(totalRecords - 1)
	metaPlain, err := decryptRecord(f, header, aead, prefix, chunkSize, metaIdx, encryptedKindMetadata)
	if err != nil || len(metaPlain) != chunkSize {
		return nil, fmt.Errorf("%w: wrong key or corrupted archive", ErrBackupDecryptionFailed)
	}
	declared := binary.BigEndian.Uint64(metaPlain[:encryptedMetadataPrefix])
	if declared > math.MaxInt64 {
		return nil, fmt.Errorf("%w: invalid plaintext length", ErrBackupDecryptionFailed)
	}
	var expectedDataChunks uint64
	if declared > 0 {
		expectedDataChunks = (declared + uint64(chunkSize) - 1) / uint64(chunkSize)
	}
	if expectedDataChunks != uint64(totalRecords-1) {
		return nil, fmt.Errorf("%w: encrypted archive is truncated or corrupted", ErrBackupDecryptionFailed)
	}
	return &decryptReaderAt{
		f:          f,
		header:     header,
		aead:       aead,
		prefix:     prefix,
		chunkSize:  chunkSize,
		recordSize: recordSize,
		dataChunks: uint32(expectedDataChunks),
		dataSize:   int64(declared),
		cacheIdx:   -1,
	}, nil
}

func decryptRecord(f *os.File, header []byte, aead cipher.AEAD, prefix [8]byte, chunkSize int, idx uint32, kind byte) ([]byte, error) {
	recordSize := int64(chunkSize) + int64(aead.Overhead())
	offset := int64(encryptedHeaderSize) + int64(idx)*recordSize
	ciphertext := make([]byte, recordSize)
	if _, err := f.ReadAt(ciphertext, offset); err != nil {
		return nil, err
	}
	nonce := make([]byte, 12)
	copy(nonce, prefix[:])
	binary.BigEndian.PutUint32(nonce[8:], idx)
	aad := make([]byte, 0, len(header)+5)
	aad = append(aad, header...)
	aad = binary.BigEndian.AppendUint32(aad, idx)
	aad = append(aad, kind)
	return aead.Open(nil, nonce, ciphertext, aad)
}

// Size returns the plaintext ZIP archive size.
func (d *decryptReaderAt) Size() int64 { return d.dataSize }

// ReadAt decrypts and authenticates the chunks covering p at the plaintext offset.
func (d *decryptReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if off < 0 {
		return 0, fmt.Errorf("%w: negative offset", ErrBackupDecryptionFailed)
	}
	if off >= d.dataSize {
		return 0, io.EOF
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	total := 0
	remaining := len(p)
	if max := d.dataSize - off; int64(remaining) > max {
		remaining = int(max)
	}
	for remaining > 0 {
		chunkIdx := off / int64(d.chunkSize)
		if chunkIdx >= int64(d.dataChunks) {
			return total, fmt.Errorf("%w: encrypted archive is truncated", ErrBackupDecryptionFailed)
		}
		inChunk := int(off % int64(d.chunkSize))
		var plain []byte
		if d.cacheIdx == chunkIdx && d.cachePlain != nil {
			plain = d.cachePlain
		} else {
			decrypted, err := decryptRecord(d.f, d.header, d.aead, d.prefix, d.chunkSize, uint32(chunkIdx), encryptedKindData)
			if err != nil || len(decrypted) != d.chunkSize {
				return total, fmt.Errorf("%w: wrong key or corrupted archive", ErrBackupDecryptionFailed)
			}
			d.cacheIdx = chunkIdx
			d.cachePlain = decrypted
			plain = decrypted
		}
		copyN := d.chunkSize - inChunk
		if copyN > remaining {
			copyN = remaining
		}
		copy(p[total:total+copyN], plain[inChunk:inChunk+copyN])
		total += copyN
		remaining -= copyN
		off += int64(copyN)
	}
	if total < len(p) {
		return total, io.EOF
	}
	return total, nil
}

// verifyAll authenticates every data chunk before an archive is trusted for verification.
func (d *decryptReaderAt) verifyAll() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for idx := uint32(0); idx < d.dataChunks; idx++ {
		plain, err := decryptRecord(d.f, d.header, d.aead, d.prefix, d.chunkSize, idx, encryptedKindData)
		if err != nil || len(plain) != d.chunkSize {
			return fmt.Errorf("%w: wrong key or corrupted archive", ErrBackupDecryptionFailed)
		}
	}
	return nil
}
