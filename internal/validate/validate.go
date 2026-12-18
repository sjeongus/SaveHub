// Package validate performs deterministic sanity checks on incoming files.
package validate

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
)

var (
	pngSig  = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	jpegSig = []byte{0xFF, 0xD8, 0xFF}
	gzipSig = []byte{0x1f, 0x8b}
	zstdSig = []byte{0x28, 0xb5, 0x2f, 0xfd}
)

// ErrEmpty marks zero-byte files.
var ErrEmpty = errors.New("zero-byte file")

// Kind selects which checks run.
type Kind int

const (
	Battery Kind = iota
	State
	Thumbnail
)

// Bytes validates file content for kind.
//
//   - every kind: must be non-empty
//   - Thumbnail: PNG (signature + IHDR) or JPEG
//   - State: if gzip-compressed, the stream must fully decompress (CRC verified);
//     if zstd-compressed, the frame header must be well formed. Uncompressed
//     states (e.g. RetroArch "RASTATE" or raw core dumps) pass.
//   - Battery: no format is assumed (all-0xFF or all-0x00 saves are legitimate).
func Bytes(data []byte, kind Kind) error {
	if len(data) == 0 {
		return ErrEmpty
	}
	switch kind {
	case Thumbnail:
		return Image(data)
	case State:
		if bytes.HasPrefix(data, gzipSig) {
			return gzipIntact(data)
		}
		if bytes.HasPrefix(data, zstdSig) {
			return zstdHeader(data)
		}
	}
	return nil
}

// Image accepts PNG (with IHDR as first chunk) or JPEG.
func Image(head []byte) error {
	if bytes.HasPrefix(head, pngSig) {
		if len(head) < 16 || string(head[12:16]) != "IHDR" {
			return fmt.Errorf("png missing IHDR chunk")
		}
		return nil
	}
	if bytes.HasPrefix(head, jpegSig) {
		return nil
	}
	return fmt.Errorf("not a PNG or JPEG image")
}

// gzipIntact fully decompresses the stream, which verifies the CRC32 trailer.
func gzipIntact(data []byte) error {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("invalid gzip header: %w", err)
	}
	defer zr.Close()
	if _, err := io.Copy(io.Discard, zr); err != nil {
		return fmt.Errorf("corrupt gzip stream: %w", err)
	}
	return nil
}

// zstdHeader checks the frame header descriptor of a zstd frame.
func zstdHeader(data []byte) error {
	if len(data) < 6 {
		return fmt.Errorf("truncated zstd frame header")
	}
	if data[4]&0x08 != 0 {
		return fmt.Errorf("zstd frame header reserved bit set")
	}
	return nil
}
