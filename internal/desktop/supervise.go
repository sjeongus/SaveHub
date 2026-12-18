package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// Proc is a child process kept running until its context ends.
type Proc struct {
	Name string
	Path string
	Args []string
	Env  []string // added to the current environment
	// Prepare, if set, runs before every start and may update Env.
	Prepare func(p *Proc)
	Log  string   // file that receives stdout/stderr

	quit   atomic.Bool // set before a deliberate shutdown: don't restart
	mu     sync.Mutex
	exited chan struct{} // closed when the current process has exited
}

// Run starts the process and restarts it whenever it exits, with a growing
// pause after quick crashes. status reports "running" or an error text.
func (p *Proc) Run(ctx context.Context, status func(string)) {
	backoff := time.Second
	for ctx.Err() == nil {
		started := time.Now()
		err := p.once(ctx, status)
		if ctx.Err() != nil || p.quit.Load() {
			return
		}
		if time.Since(started) > time.Minute {
			backoff = time.Second
		}
		status(fmt.Sprintf("%s stopped (%v); restarting", p.Name, err))
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

func (p *Proc) once(ctx context.Context, status func(string)) error {
	logf, err := openLog(p.Log)
	if err != nil {
		return err
	}
	defer logf.Close()
	if p.Prepare != nil {
		p.Prepare(p)
	}
	cmd := exec.Command(p.Path, p.Args...)
	cmd.Dir = filepath.Dir(p.Path)
	cmd.Env = append(os.Environ(), p.Env...)
	cmd.Stdout, cmd.Stderr = logf, logf
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	adopt(cmd)
	exited := make(chan struct{})
	p.mu.Lock()
	p.exited = exited
	p.mu.Unlock()
	status("running")
	done := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		close(exited)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			err = errors.New("exited")
		}
		return err
	case <-ctx.Done():
		cmd.Process.Kill()
		<-done
		return ctx.Err()
	}
}

// NoRestart stops Run from restarting the process after it next exits.
func (p *Proc) NoRestart() { p.quit.Store(true) }

// Wait blocks until the current process has exited or the timeout passes.
func (p *Proc) Wait(timeout time.Duration) {
	p.mu.Lock()
	ch := p.exited
	p.mu.Unlock()
	if ch == nil {
		return
	}
	select {
	case <-ch:
	case <-time.After(timeout):
	}
}

// openLog appends to a log file, starting over once it passes 5 MB.
func openLog(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if st, err := os.Stat(path); err == nil && st.Size() > 5<<20 {
		os.Rename(path, path+".old")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(f, "\n---- %s ----\n", time.Now().Format(time.RFC3339))
	return f, nil
}

// LogDir holds the tray app's and its children's logs.
func LogDir() string { return filepath.Join(AppDir(), "logs") }
