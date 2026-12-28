// Package update keeps the Windows app current from the web UI: it finds the
// newest Windows release on GitHub, downloads its installer, verifies it and
// runs it silently. The installer closes SaveHub, replaces the program files
// and starts SaveHub again, exactly as when it's run by hand.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Set with -ldflags -X by packaging/windows/build.ps1.
var (
	// WindowsVersion is the version of the installer this server came with.
	// Empty anywhere but in the Windows app, which turns updating off.
	WindowsVersion = ""
	releasesURL    = "https://api.github.com/repos/sjeongus/SaveHub/releases?per_page=60"
)

const (
	tagPrefix   = "windows/v"
	assetPrefix = "SaveHub-Windows-Setup-"
	checkEvery  = 6 * time.Hour
	retryEvery  = 15 * time.Minute // after a failed check
	maxSize     = 500 << 20
)

// Phases of an update.
const (
	Idle        = "idle"
	Downloading = "downloading"
	Installing  = "installing"
	Failed      = "failed"
)

var (
	ErrUnsupported = errors.New("only SaveHub for Windows updates itself; for Docker, pull the new image and recreate the container")
	ErrBusy        = errors.New("an update is already running")
	ErrUpToDate    = errors.New("SaveHub is already up to date")
)

// Status is what the web UI shows.
type Status struct {
	Supported  bool   `json:"supported"`
	Current    string `json:"current"`
	Latest     string `json:"latest,omitempty"`
	Available  bool   `json:"available"`
	NotesURL   string `json:"notes_url,omitempty"`
	CheckedAt  int64  `json:"checked_at,omitempty"`
	CheckError string `json:"check_error,omitempty"`
	Phase      string `json:"phase"`
	Progress   int    `json:"progress"` // percent downloaded
	Error      string `json:"error,omitempty"`
}

type release struct {
	version, notesURL, assetName, assetURL, sha256 string
	size                                           int64
}

// Updater checks for and installs updates.
type Updater struct {
	current string
	url     string
	dir     string // downloads
	logFile string // the installer's log
	log     *slog.Logger
	client  *http.Client
	run     func(path, logFile string) error // blocks until the installer exits

	checkMu sync.Mutex // one check at a time
	mu      sync.Mutex
	st      Status
	latest  release
	tried   time.Time
}

// New makes the updater. dir receives downloads, logDir the installer's log.
func New(dir, logDir string, log *slog.Logger) *Updater {
	u := &Updater{
		current: WindowsVersion,
		url:     releasesURL,
		dir:     dir,
		logFile: filepath.Join(logDir, "update.log"),
		log:     log,
		client:  &http.Client{Timeout: 15 * time.Minute},
		run:     runInstaller,
	}
	u.st = Status{Supported: canInstall && u.current != "", Current: u.current, Phase: Idle}
	return u
}

// Cleanup removes installers left by earlier updates.
func (u *Updater) Cleanup() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.st.Supported && !u.busy() {
		os.RemoveAll(u.dir)
	}
}

// Status returns the current state, asking GitHub first if the last check is old.
func (u *Updater) Status(ctx context.Context) Status {
	u.mu.Lock()
	wait := checkEvery
	if u.st.CheckError != "" {
		wait = retryEvery
	}
	due := u.st.Supported && !u.busy() && time.Since(u.tried) > wait
	u.mu.Unlock()
	if due {
		u.Check(ctx, false)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.st
}

// Check asks GitHub for the newest Windows release. Unless forced, it keeps
// the answer of a check that finished while it was waiting its turn.
func (u *Updater) Check(ctx context.Context, force bool) Status {
	asked := time.Now()
	u.checkMu.Lock()
	defer u.checkMu.Unlock()
	u.mu.Lock()
	if !u.st.Supported || u.busy() || (!force && u.tried.After(asked)) {
		defer u.mu.Unlock()
		return u.st
	}
	u.mu.Unlock()

	r, err := u.fetchLatest(ctx)

	u.mu.Lock()
	defer u.mu.Unlock()
	u.tried = time.Now()
	if err != nil {
		u.log.Warn("update check", "err", err)
		u.st.CheckError = "Couldn't check for updates: " + err.Error()
		return u.st
	}
	u.latest = r
	u.st.CheckError = ""
	u.st.CheckedAt = u.tried.Unix()
	u.st.Latest, u.st.NotesURL = r.version, r.notesURL
	u.st.Available = Compare(r.version, u.current) > 0
	return u.st
}

// Install downloads and runs the newest installer in the background.
// Follow it with Status: a successful update ends by restarting SaveHub.
func (u *Updater) Install() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	switch {
	case !u.st.Supported:
		return ErrUnsupported
	case u.busy():
		return ErrBusy
	case !u.st.Available:
		return ErrUpToDate
	}
	u.st.Phase, u.st.Progress, u.st.Error = Downloading, 0, ""
	go u.install(u.latest)
	return nil
}

func (u *Updater) busy() bool { return u.st.Phase == Downloading || u.st.Phase == Installing }

func (u *Updater) install(r release) {
	fail := func(what string, err error) {
		u.log.Error("update", "version", r.version, "step", what, "err", err)
		u.mu.Lock()
		u.st.Phase, u.st.Error = Failed, what+": "+err.Error()
		u.mu.Unlock()
	}
	u.log.Info("downloading update", "from", u.current, "to", r.version)
	path, err := u.download(r)
	if err != nil {
		fail("Couldn't download the update", err)
		return
	}
	u.mu.Lock()
	u.st.Phase, u.st.Progress = Installing, 100
	u.mu.Unlock()
	u.log.Info("installing update", "version", r.version, "log", u.logFile)
	// The installer stops this process, so getting an answer means it didn't work.
	err = u.run(path, u.logFile)
	if err == nil {
		err = errors.New("the installer finished without restarting SaveHub")
	}
	fail("Couldn't install the update", fmt.Errorf("%w (details in %s)", err, u.logFile))
}

func (u *Updater) get(ctx context.Context, url, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "SaveHub")
	req.Header.Set("Accept", accept)
	resp, err := u.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
			return nil, errors.New("GitHub is limiting requests from this network; try again in an hour")
		}
		return nil, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	return resp, nil
}

func (u *Updater) fetchLatest(ctx context.Context) (release, error) {
	// Closing the page mustn't fail a check whose answer is kept.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	resp, err := u.get(ctx, u.url, "application/vnd.github+json")
	if err != nil {
		return release{}, err
	}
	defer resp.Body.Close()
	var list []struct {
		Tag        string `json:"tag_name"`
		URL        string `json:"html_url"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Size   int64  `json:"size"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&list); err != nil {
		return release{}, err
	}
	var best release
	for _, r := range list {
		v, ok := strings.CutPrefix(r.Tag, tagPrefix)
		if !ok || r.Draft || r.Prerelease || !valid(v) || (best.version != "" && Compare(v, best.version) <= 0) {
			continue
		}
		for _, a := range r.Assets {
			sum, ok := strings.CutPrefix(a.Digest, "sha256:")
			// Without a checksum it can't be verified, so it isn't offered.
			if a.Name == assetPrefix+v+".exe" && ok && len(sum) == 64 && a.Size > 0 && a.Size <= maxSize {
				best = release{version: v, notesURL: r.URL, assetName: a.Name, assetURL: a.URL, sha256: strings.ToLower(sum), size: a.Size}
			}
		}
	}
	if best.version == "" {
		return best, errors.New("no Windows release found on GitHub")
	}
	return best, nil
}

// download fetches the installer and checks it against GitHub's checksum.
func (u *Updater) download(r release) (string, error) {
	os.RemoveAll(u.dir)
	if err := os.MkdirAll(u.dir, 0o755); err != nil {
		return "", err
	}
	resp, err := u.get(context.Background(), r.assetURL, "application/octet-stream")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	path := filepath.Join(u.dir, r.assetName)
	f, err := os.Create(path + ".part")
	if err != nil {
		return "", err
	}
	defer os.Remove(path + ".part")
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h, &progress{u: u, total: r.size}), io.LimitReader(resp.Body, r.size+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	if n != r.size || hex.EncodeToString(h.Sum(nil)) != r.sha256 {
		return "", errors.New("the file is incomplete or damaged; try again")
	}
	return path, os.Rename(path+".part", path)
}

type progress struct {
	u           *Updater
	done, total int64
}

func (p *progress) Write(b []byte) (int, error) {
	p.done += int64(len(b))
	p.u.mu.Lock()
	p.u.st.Progress = int(min(100, p.done*100/p.total))
	p.u.mu.Unlock()
	return len(b), nil
}

// valid accepts plain x.y.z versions.
func valid(v string) bool {
	parts := strings.Split(v, ".")
	for _, p := range parts {
		if _, err := strconv.ParseUint(p, 10, 31); err != nil {
			return false
		}
	}
	return len(parts) == 3
}

// Compare orders dotted versions numerically, ignoring any "-suffix".
func Compare(a, b string) int {
	a, _, _ = strings.Cut(a, "-")
	b, _, _ = strings.Cut(b, "-")
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(pa), len(pb)) {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x - y
		}
	}
	return 0
}
