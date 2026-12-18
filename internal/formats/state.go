package formats

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
)

// StateFormat identifies the emulator state format inside a save-state file,
// looking through RetroArch's RZIP and RASTATE containers. It returns "" when
// the format is not recognised (such states keep a single lineage).
//
//	mGBA GBA states: "mgba-gba-v<N>" (magic 0x01000000 + N)
//	mGBA GB/GBC:     "mgba-gb-v<N>"  (magic 0x00400000 + N)
//
// mGBA loads states of its own version or older, never newer ones.
func StateFormat(data []byte) string {
	raw := unwrapState(data)
	if len(raw) < 4 {
		return ""
	}
	v := binary.LittleEndian.Uint32(raw[:4])
	switch {
	case v>>8 == 0x010000:
		return fmt.Sprintf("mgba-gba-v%d", v&0xFF)
	case v>>8 == 0x004000:
		return fmt.Sprintf("mgba-gb-v%d", v&0xFF)
	}
	return ""
}

// SplitFormat splits "mgba-gba-v11" into ("mgba-gba", 11).
func SplitFormat(f string) (string, int, bool) {
	i := strings.LastIndex(f, "-v")
	if i <= 0 {
		return "", 0, false
	}
	n, err := strconv.Atoi(f[i+2:])
	if err != nil {
		return "", 0, false
	}
	return f[:i], n, true
}

// unwrapState returns the core's own state bytes from a RetroArch state file
// (RZIP-compressed and/or RASTATE-wrapped) or the input unchanged.
func unwrapState(b []byte) []byte {
	if bytes.HasPrefix(b, rzipMagic) {
		if d, err := decodeRZIP(b); err == nil {
			b = d
		} else {
			return nil
		}
	}
	if bytes.HasPrefix(b, []byte("RASTATE")) && len(b) >= 8 {
		for p := 8; p+8 <= len(b); {
			tag := string(b[p : p+4])
			n := int(binary.LittleEndian.Uint32(b[p+4 : p+8]))
			if p+8+n > len(b) {
				return nil
			}
			if tag == "MEM " {
				return b[p+8 : p+8+n]
			}
			if tag == "END " {
				return nil
			}
			p += 8 + ((n + 7) &^ 7)
		}
		return nil
	}
	return b
}
