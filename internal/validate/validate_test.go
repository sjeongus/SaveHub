package validate

import (
	"bytes"
	"compress/gzip"
	"testing"
)

func TestBytes(t *testing.T) {
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	w.Write([]byte("state payload"))
	w.Close()
	good := gz.Bytes()
	png := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13}, []byte("IHDRxxxx")...)
	cases := []struct {
		name string
		data []byte
		kind Kind
		ok   bool
	}{
		{"empty battery", nil, Battery, false},
		{"all ff battery", bytes.Repeat([]byte{0xFF}, 32768), Battery, true},
		{"raw state", []byte("RASTATE\x01..."), State, true},
		{"gzip state", good, State, true},
		{"truncated gzip state", good[:len(good)-4], State, false},
		{"zstd ok", []byte{0x28, 0xb5, 0x2f, 0xfd, 0x24, 0x00, 0x01}, State, true},
		{"zstd reserved bit", []byte{0x28, 0xb5, 0x2f, 0xfd, 0x08, 0x00, 0x01}, State, false},
		{"png thumb", png, Thumbnail, true},
		{"jpeg thumb", []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0}, Thumbnail, true},
		{"garbage thumb", []byte("not an image"), Thumbnail, false},
	}
	for _, c := range cases {
		if err := Bytes(c.data, c.kind); (err == nil) != c.ok {
			t.Errorf("%s: err=%v, want ok=%v", c.name, err, c.ok)
		}
	}
}
