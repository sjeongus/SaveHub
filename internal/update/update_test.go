package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const installer = "pretend installer"

// fake serves a release list where 0.10.0 is the newest usable Windows
// release, with the given checksum for its installer.
func fake(t *testing.T, sum string) (*Updater, chan string) {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/releases" {
			fmt.Fprint(w, installer)
			return
		}
		rel := func(tag, version, digest, extra string) string {
			return fmt.Sprintf(`{"tag_name":%q,"html_url":"https://example.test/%s"%s,"assets":[{"name":"SaveHub-Windows-Setup-%s.exe","browser_download_url":"%s/file","size":%d,"digest":%q}]}`,
				tag, version, extra, version, srv.URL, len(installer), digest)
		}
		fmt.Fprintf(w, "[%s]", strings.Join([]string{
			rel("server/v9.0.0", "9.0.0", "sha256:"+sum, ""),
			rel("windows/v0.9.0", "0.9.0", "sha256:"+sum, ""),
			rel("windows/v0.10.0", "0.10.0", "sha256:"+sum, ""),
			rel("windows/v0.11.0", "0.11.0", "", ""), // no checksum
			rel("windows/v0.12.0", "0.12.0", "sha256:"+sum, `,"prerelease":true`),
			rel("windows/v0.13.0", "0.13.0", "sha256:"+sum, `,"draft":true`),
			rel("windows/v0.14.0-beta", "0.14.0-beta", "sha256:"+sum, ""),
		}, ","))
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	u := New(filepath.Join(dir, "updates"), dir, slog.New(slog.DiscardHandler))
	u.current, u.url = "0.9.0", srv.URL+"/releases"
	u.st.Supported, u.st.Current = true, u.current
	ran := make(chan string, 1)
	u.run = func(path, _ string) error {
		b, _ := os.ReadFile(path)
		ran <- string(b)
		return errors.New("exit status 5")
	}
	return u, ran
}

func goodSum() string {
	h := sha256.Sum256([]byte(installer))
	return hex.EncodeToString(h[:])
}

func waitFailed(t *testing.T, u *Updater) Status {
	t.Helper()
	for range 200 {
		if st := u.Status(context.Background()); st.Phase == Failed {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("update never finished")
	return Status{}
}

func TestFindsAndInstallsNewestWindowsRelease(t *testing.T) {
	u, ran := fake(t, goodSum())
	st := u.Status(context.Background())
	if !st.Available || st.Latest != "0.10.0" || st.NotesURL != "https://example.test/0.10.0" {
		t.Fatalf("status = %+v", st)
	}
	if err := u.Install(); err != nil {
		t.Fatal(err)
	}
	if got := <-ran; got != installer {
		t.Fatalf("ran %q", got)
	}
	// Still being here means the installer failed: say so, and allow a retry.
	if st := waitFailed(t, u); !strings.Contains(st.Error, "exit status 5") {
		t.Fatalf("error = %q", st.Error)
	}
	if err := u.Install(); err != nil {
		t.Fatalf("retry: %v", err)
	}
	<-ran
	waitFailed(t, u)
}

func TestNeverRunsAnInstallerThatFailsItsChecksum(t *testing.T) {
	u, ran := fake(t, strings.Repeat("0", 64))
	u.Status(context.Background())
	if err := u.Install(); err != nil {
		t.Fatal(err)
	}
	if st := waitFailed(t, u); !strings.Contains(st.Error, "damaged") {
		t.Fatalf("error = %q", st.Error)
	}
	select {
	case <-ran:
		t.Fatal("ran an unverified installer")
	default:
	}
	if left, _ := filepath.Glob(filepath.Join(u.dir, "*")); len(left) != 0 {
		t.Fatalf("left %v behind", left)
	}
}

func TestRefusesWhenThereIsNothingToDo(t *testing.T) {
	u, _ := fake(t, goodSum())
	u.current = "0.10.0"
	if st := u.Status(context.Background()); st.Available {
		t.Fatalf("status = %+v", st)
	}
	if err := u.Install(); !errors.Is(err, ErrUpToDate) {
		t.Fatalf("err = %v", err)
	}
	// Anything but the Windows app has no installer version.
	docker := New(t.TempDir(), t.TempDir(), slog.New(slog.DiscardHandler))
	if st := docker.Status(context.Background()); st.Supported {
		t.Fatalf("status = %+v", st)
	}
	if err := docker.Install(); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("err = %v", err)
	}
}

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{{"0.10.0", "0.9.9", 1}, {"1.0.0", "1.0.0", 0}, {"0.3.2", "0.4.0", -1}, {"1.0.0-dev", "1.0.0", 0}} {
		got := Compare(c.a, c.b)
		if (got > 0) != (c.want > 0) || (got < 0) != (c.want < 0) {
			t.Errorf("Compare(%s, %s) = %d", c.a, c.b, got)
		}
	}
}
