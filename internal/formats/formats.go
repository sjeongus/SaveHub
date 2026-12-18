// Package formats converts between save/state file encodings whose layout is
// precisely known, so the same game data can move between emulators safely.
//
// SaveHub stores a canonical form (the raw emulator data) and re-encodes it
// for each target. Every conversion is checked before use: a file is only
// normalised when re-encoding the canonical bytes reproduces the original
// exactly (or the original stays in history as raw bytes), and a target
// encoding is only produced from information that is known to be correct.
// Anything else is refused rather than guessed.
//
// Known encodings:
//   - RetroArch RZIP ("#RZIPv\x01#"): zlib-chunked container RetroArch uses for
//     compressed states (and SaveRAM when compression is on). RetroArch reads
//     uncompressed files too, so canonical = decompressed bytes.
//   - DeSmuME .dsv: raw NDS backup memory followed by a DeSmuME footer.
//     Canonical = the raw bytes; the footer is re-attached only by reusing the
//     exact footer the target file already has.
//   - .srm / .sav / .mcr / .mcd / .ss: raw data; only the extension differs.
package formats

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Kind of encoding detected in a file.
const (
	Raw  = "raw"
	RZIP = "rzip"
	DSV  = "dsv"
)

var rzipMagic = []byte("#RZIPv\x01#")

// Detect reports a file's encoding.
func Detect(b []byte) string {
	switch {
	case bytes.HasPrefix(b, rzipMagic):
		return RZIP
	case dsvFooterStart(b) >= 0:
		return DSV
	}
	return Raw
}

// Normalize returns the canonical (raw emulator) bytes of a file.
func Normalize(b []byte) ([]byte, string, error) {
	switch Detect(b) {
	case RZIP:
		out, err := decodeRZIP(b)
		return out, RZIP, err
	case DSV:
		return b[:dsvFooterStart(b)], DSV, nil
	}
	return b, Raw, nil
}

// Encode produces the bytes to write for a target file with extension ext.
// existing is the target's current content (nil if none); it supplies the
// DeSmuME footer for .dsv targets.
func Encode(canonical []byte, ext string, existing []byte) ([]byte, error) {
	if strings.EqualFold(ext, ".dsv") {
		i := dsvFooterStart(existing)
		if i < 0 {
			return nil, errors.New("target is a DeSmuME .dsv but has no existing footer to reuse; copy one save from DeSmuME first")
		}
		footer := existing[i:]
		if sz, ok := dsvFooterSize(footer); ok && sz != len(canonical) {
			return nil, fmt.Errorf("DeSmuME footer describes %d bytes but the save has %d; refusing to mix them", sz, len(canonical))
		}
		out := append(append([]byte{}, canonical...), footer...)
		return out, nil
	}
	return canonical, nil
}

// ---------- RetroArch RZIP ----------

// decodeRZIP: header = magic(8) + chunk size u32 + total size u64, then for
// each chunk a u32 compressed length followed by a zlib stream.
func decodeRZIP(b []byte) ([]byte, error) {
	if len(b) < 20 {
		return nil, errors.New("rzip: truncated header")
	}
	chunk := binary.LittleEndian.Uint32(b[8:12])
	total := binary.LittleEndian.Uint64(b[12:20])
	if chunk == 0 || total > 1<<30 {
		return nil, errors.New("rzip: implausible header")
	}
	out := make([]byte, 0, total)
	p := 20
	for uint64(len(out)) < total {
		if p+4 > len(b) {
			return nil, errors.New("rzip: truncated chunk header")
		}
		n := int(binary.LittleEndian.Uint32(b[p : p+4]))
		p += 4
		if n <= 0 || p+n > len(b) {
			return nil, errors.New("rzip: truncated chunk")
		}
		zr, err := zlib.NewReader(bytes.NewReader(b[p : p+n]))
		if err != nil {
			return nil, fmt.Errorf("rzip: %w", err)
		}
		part, err := io.ReadAll(io.LimitReader(zr, int64(chunk)+1))
		zr.Close()
		if err != nil {
			return nil, fmt.Errorf("rzip: %w", err)
		}
		if len(part) > int(chunk) {
			return nil, errors.New("rzip: chunk larger than declared")
		}
		out = append(out, part...)
		p += n
	}
	if uint64(len(out)) != total {
		return nil, fmt.Errorf("rzip: decoded %d bytes, header says %d", len(out), total)
	}
	return out, nil
}

// ---------- DeSmuME .dsv ----------

const (
	dsvSnip   = "|<--Snip above here to create a raw sav by excluding this DeSmuME savedata footer:"
	dsvCookie = "|-DESMUME SAVE-|"
)

func dsvFooterStart(b []byte) int {
	if len(b) < len(dsvSnip)+len(dsvCookie) || !bytes.HasSuffix(b, []byte(dsvCookie)) {
		return -1
	}
	return bytes.LastIndex(b, []byte(dsvSnip))
}

// dsvFooterSize reads the first u32 after the snip marker (the raw size
// DeSmuME recorded), when present.
func dsvFooterSize(footer []byte) (int, bool) {
	p := len(dsvSnip)
	if len(footer) < p+4 {
		return 0, false
	}
	return int(binary.LittleEndian.Uint32(footer[p : p+4])), true
}

// ---------- size sanity per system ----------

// ValidBatterySize reports whether n bytes is a plausible battery save for
// system (unknown systems are always accepted).
func ValidBatterySize(system string, n int) bool {
	pow2 := func(n, min, max int) bool {
		for s := min; s <= max; s *= 2 {
			if n == s {
				return true
			}
		}
		return false
	}
	switch system {
	case "gba":
		return n == 512 || n == 8192 || n == 32768 || n == 65536 || n == 131072
	case "gb", "gbc":
		// Cartridge RAM, optionally followed by an RTC block (mGBA/VBA-M 44 or 48 bytes).
		for _, rtc := range []int{0, 44, 48} {
			if pow2(n-rtc, 512, 131072) {
				return true
			}
		}
		return false
	case "ps1":
		return n == 131072
	case "nds":
		return pow2(n, 512, 1<<23)
	}
	return true
}
