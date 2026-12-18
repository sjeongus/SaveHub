package engine

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/fsnotify/fsnotify"

	"savehub/internal/adapter"
)

// Watch runs fsnotify over every device root (recursively), the Syncthing event
// stream (when a client is configured) and a periodic safety-net rescan.
func (e *Engine) Watch(ctx context.Context) error {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	go func() {
		<-ctx.Done()
		w.Close()
	}()
	e.watchMu.Lock()
	e.watcher = w
	e.watchMu.Unlock()
	e.RefreshWatches()

	go func() {
		for {
			select {
			case ev, ok := <-w.Events:
				if !ok {
					return
				}
				e.onFSEvent(w, ev)
			case err, ok := <-w.Errors:
				if !ok {
					return
				}
				e.log.Warn("fsnotify", "err", err)
			}
		}
	}()

	if e.st != nil {
		go e.st.Subscribe(ctx, e.log, func(folderID, item string) {
			dev, sub, ok := e.DeviceForFolder(folderID)
			if !ok {
				return
			}
			if item != "" && sub != "" {
				item = sub + "/" + filepath.ToSlash(item)
			}
			e.RefreshWatches() // the folder may have just been created
			if item == "" {
				e.InvalidateReady(dev)
				if _, waiting := e.Deferred()[dev]; waiting {
					go e.ReconcileAll(ctx)
				}
				if _, err := e.RescanDevice(dev, false); err != nil {
					e.log.Debug("rescan on idle", "device", dev, "err", err)
				}
				return
			}
			e.Enqueue(dev, filepath.ToSlash(item))
		})
	}

	if e.cfg.RescanInterval > 0 {
		go func() {
			t := time.NewTicker(e.cfg.RescanInterval)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					e.RescanAll(false)
				}
			}
		}()
	}
	return nil
}

// RefreshWatches adds fsnotify watches for device roots not yet watched
// (after devices are added at runtime).
func (e *Engine) RefreshWatches() {
	e.watchMu.Lock()
	defer e.watchMu.Unlock()
	if e.watcher == nil {
		return
	}
	if e.watched == nil {
		e.watched = map[string]bool{}
		e.missingLogged = map[string]bool{}
	}
	for _, id := range e.deviceIDs() {
		d, _, _ := e.device(id)
		root := e.DeviceRoot(d)
		if e.watched[root] {
			continue
		}
		if _, err := os.Stat(root); err != nil {
			if !e.missingLogged[root] {
				e.log.Warn("device folder does not exist yet (waiting for Syncthing to create it)", "device", id, "path", root)
				e.missingLogged[root] = true
			}
			continue
		}
		e.addTree(e.watcher, root)
		e.watched[root] = true
		if e.missingLogged[root] {
			e.log.Info("device folder appeared; watching and scanning it", "device", id, "path", root)
			delete(e.missingLogged, root)
		}
		go e.RescanDevice(id, false)
	}
}

func (e *Engine) addTree(w *fsnotify.Watcher, root string) {
	filepath.WalkDir(root, func(p string, de os.DirEntry, err error) error {
		if err != nil || !de.IsDir() {
			return nil
		}
		if rel, _ := filepath.Rel(root, p); rel != "." && adapter.IsIgnored(filepath.ToSlash(rel)) {
			return filepath.SkipDir
		}
		if err := w.Add(p); err != nil {
			e.log.Warn("watch dir", "path", p, "err", err)
		}
		return nil
	})
}

func (e *Engine) onFSEvent(w *fsnotify.Watcher, ev fsnotify.Event) {
	if ev.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Rename|fsnotify.Chmod) == 0 {
		return
	}
	if ev.Op&fsnotify.Create != 0 {
		if st, err := os.Stat(ev.Name); err == nil && st.IsDir() {
			e.addTree(w, ev.Name)
			// Files may have landed before the watch was added.
			if dev, _, ok := e.DeviceRelFromAbs(ev.Name); ok {
				e.RescanDevice(dev, false)
			}
			return
		}
	}
	dev, rel, ok := e.DeviceRelFromAbs(ev.Name)
	if !ok || adapter.IsIgnored(rel) {
		return
	}
	_, m, ok := e.device(dev)
	if !ok {
		return
	}
	if _, matched := m.Match(rel); !matched {
		return
	}
	e.Enqueue(dev, rel)
}
