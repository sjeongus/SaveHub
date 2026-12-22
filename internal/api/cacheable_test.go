package api

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteJSONCacheable(t *testing.T) {
	big := map[string]any{"files": strings.Repeat("save ", 1000)}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/x", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	writeJSONCacheable(rec, req, big)
	if rec.Code != 200 || rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("want gzipped 200, got %d %q", rec.Code, rec.Header().Get("Content-Encoding"))
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := io.ReadAll(zr)
	if !bytes.Contains(plain, []byte(`"files"`)) {
		t.Fatalf("bad body %q", plain[:40])
	}
	tag := rec.Header().Get("ETag")
	if tag == "" {
		t.Fatal("no ETag")
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/x", nil)
	req.Header.Set("If-None-Match", tag)
	writeJSONCacheable(rec, req, big)
	if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Fatalf("want empty 304, got %d (%d bytes)", rec.Code, rec.Body.Len())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/x", nil)
	req.Header.Set("If-None-Match", tag)
	writeJSONCacheable(rec, req, map[string]any{"files": "changed"})
	if rec.Code != 200 || rec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("changed small body: want plain 200, got %d %q", rec.Code, rec.Header().Get("Content-Encoding"))
	}
}

func TestRequestBodyGzip(t *testing.T) {
	data := bytes.Repeat([]byte{0xff}, 64<<10)
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(data)
	zw.Close()

	req := httptest.NewRequest("PUT", "/x", bytes.NewReader(buf.Bytes()))
	req.Header.Set("Content-Encoding", "gzip")
	got, err := requestBody(httptest.NewRecorder(), req, 1<<20)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("gzip body: err=%v len=%d", err, len(got))
	}

	req = httptest.NewRequest("PUT", "/x", bytes.NewReader(buf.Bytes()))
	req.Header.Set("Content-Encoding", "gzip")
	if _, err := requestBody(httptest.NewRecorder(), req, 1000); err == nil {
		t.Fatal("decoded size over the limit should fail")
	}

	req = httptest.NewRequest("PUT", "/x", bytes.NewReader(data))
	got, err = requestBody(httptest.NewRecorder(), req, 1<<20)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("plain body: err=%v", err)
	}
}

func TestServeFileMaybeGzip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.srm")
	data := bytes.Repeat([]byte{0}, 32<<10)
	os.WriteFile(p, data, 0o644)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/x", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	serveFileMaybeGzip(rec, req, p, int64(len(data)))
	if rec.Header().Get("Content-Encoding") != "gzip" || rec.Body.Len() >= len(data)/10 {
		t.Fatalf("want small gzip body, got %q %d bytes", rec.Header().Get("Content-Encoding"), rec.Body.Len())
	}
	zr, _ := gzip.NewReader(rec.Body)
	got, _ := io.ReadAll(zr)
	if !bytes.Equal(got, data) {
		t.Fatal("round trip mismatch")
	}
}
