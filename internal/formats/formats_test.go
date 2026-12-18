package formats

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"os"
	"testing"
)

func makeRZIP(raw []byte, chunk int) []byte {
	var out bytes.Buffer
	out.Write(rzipMagic)
	binary.Write(&out, binary.LittleEndian, uint32(chunk))
	binary.Write(&out, binary.LittleEndian, uint64(len(raw)))
	for i := 0; i < len(raw); i += chunk {
		end := i + chunk
		if end > len(raw) {
			end = len(raw)
		}
		var z bytes.Buffer
		zw := zlib.NewWriter(&z)
		zw.Write(raw[i:end])
		zw.Close()
		binary.Write(&out, binary.LittleEndian, uint32(z.Len()))
		out.Write(z.Bytes())
	}
	return out.Bytes()
}

func TestRZIPRoundTrip(t *testing.T) {
	raw := bytes.Repeat([]byte("mGBA-state-bytes"), 40000) // 640 KB, several chunks
	got, kind, err := Normalize(makeRZIP(raw, 131072))
	if err != nil || kind != RZIP || !bytes.Equal(got, raw) {
		t.Fatalf("kind=%s err=%v equal=%v", kind, err, bytes.Equal(got, raw))
	}
	if _, _, err := Normalize(makeRZIP(raw, 131072)[:200]); err == nil {
		t.Fatal("truncated rzip must fail")
	}
}

// A real RetroArch mGBA state pulled from a handheld, when available locally.
func TestRealRetroArchState(t *testing.T) {
	b, err := os.ReadFile(os.Getenv("SAVEHUB_RA_STATE"))
	if err != nil {
		t.Skip("set SAVEHUB_RA_STATE to a RetroArch .state file to run")
	}
	raw, kind, err := Normalize(b)
	if err != nil || kind != RZIP {
		t.Fatalf("kind=%s err=%v", kind, err)
	}
	// mGBA serialized state begins with its version magic 0x010000xx.
	if raw[3] != 0x01 || raw[2] != 0 || raw[1] != 0 {
		t.Fatalf("decoded data is not an mGBA state: % x", raw[:8])
	}
	t.Logf("decoded %d bytes, mGBA state version %d", len(raw), raw[0])
}

func TestDSV(t *testing.T) {
	raw := bytes.Repeat([]byte{0xAB}, 524288)
	footer := append([]byte(dsvSnip), make([]byte, 24)...)
	binary.LittleEndian.PutUint32(footer[len(dsvSnip):], uint32(len(raw)))
	footer = append(footer, []byte(dsvCookie)...)
	dsv := append(append([]byte{}, raw...), footer...)

	got, kind, _ := Normalize(dsv)
	if kind != DSV || !bytes.Equal(got, raw) {
		t.Fatal("dsv footer not stripped")
	}
	enc, err := Encode(raw, ".dsv", dsv)
	if err != nil || !bytes.Equal(enc, dsv) {
		t.Fatalf("reattach footer: %v", err)
	}
	if _, err := Encode(raw, ".dsv", nil); err == nil {
		t.Fatal("must refuse .dsv without a footer to reuse")
	}
	if _, err := Encode(raw[:1024], ".dsv", dsv); err == nil {
		t.Fatal("must refuse a footer describing a different size")
	}
	if out, _ := Encode(raw, ".sav", nil); !bytes.Equal(out, raw) {
		t.Fatal(".sav must be raw")
	}
}

func TestValidBatterySize(t *testing.T) {
	ok := map[string][]int{"gba": {512, 8192, 32768, 65536, 131072}, "gb": {8192, 32768, 32768 + 48, 8192 + 44}, "ps1": {131072}, "nds": {524288}}
	bad := map[string][]int{"gba": {100000, 1}, "ps1": {131073}, "gb": {9999}}
	for sys, ns := range ok {
		for _, n := range ns {
			if !ValidBatterySize(sys, n) {
				t.Errorf("%s %d should be valid", sys, n)
			}
		}
	}
	for sys, ns := range bad {
		for _, n := range ns {
			if ValidBatterySize(sys, n) {
				t.Errorf("%s %d should be invalid", sys, n)
			}
		}
	}
}
