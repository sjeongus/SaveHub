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
	if !bytes.HasPrefix(raw, []byte("RASTATE")) {
		t.Fatalf("decoded RetroArch state should be a RASTATE container: % x", raw[:8])
	}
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

func TestStateFormat(t *testing.T) {
	v7 := append([]byte{0x07, 0, 0, 0x01}, make([]byte, 64)...)
	v11 := append([]byte{0x0b, 0, 0, 0x01}, make([]byte, 64)...)
	gb := append([]byte{0x02, 0, 0x40, 0}, make([]byte, 64)...)
	if StateFormat(v7) != "mgba-gba-v7" || StateFormat(gb) != "mgba-gb-v2" || StateFormat([]byte("hello world")) != "" {
		t.Fatalf("raw: %q %q", StateFormat(v7), StateFormat(gb))
	}
	// RetroArch: RZIP( RASTATE v1 { MEM <v11 state>, END } )
	var ra bytes.Buffer
	ra.WriteString("RASTATE\x01")
	ra.WriteString("MEM ")
	binary.Write(&ra, binary.LittleEndian, uint32(len(v11)))
	ra.Write(v11)
	for ra.Len()%8 != 0 {
		ra.WriteByte(0)
	}
	ra.WriteString("END ")
	binary.Write(&ra, binary.LittleEndian, uint32(0))
	if f := StateFormat(makeRZIP(ra.Bytes(), 131072)); f != "mgba-gba-v11" {
		t.Fatalf("retroarch wrapped: %q", f)
	}
	if fam, n, ok := SplitFormat("mgba-gba-v11"); !ok || fam != "mgba-gba" || n != 11 {
		t.Fatal("SplitFormat")
	}
}

func TestRealStateFormat(t *testing.T) {
	b, err := os.ReadFile(os.Getenv("SAVEHUB_RA_STATE"))
	if err != nil {
		t.Skip("set SAVEHUB_RA_STATE")
	}
	if f := StateFormat(b); f != "mgba-gba-v11" {
		t.Fatalf("got %q", f)
	}
}
