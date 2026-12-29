package api

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"

	"savehub/internal/companion"
	"savehub/internal/db"
	"savehub/internal/migrate"
	"savehub/internal/profiles"
	"savehub/internal/vault"
)

// UI side

func (s *Server) companionCode(w http.ResponseWriter, r *http.Request) {
	code, exp, err := companion.NewCode(ctxOf(r), s.e.Store().DB, r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": code, "expires_at": exp})
}

func (s *Server) companionStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, companion.GetStatus(ctxOf(r), s.e.Store().DB, r.PathValue("id")))
}

func (s *Server) companionUnpair(w http.ResponseWriter, r *http.Request) {
	if err := companion.Unpair(ctxOf(r), s.e.Store().DB, r.PathValue("id")); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// App side (bearer token)

func (s *Server) companionPair(w http.ResponseWriter, r *http.Request) {
	var req companion.PairRequest
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	res, err := companion.Pair(ctxOf(r), s.e.Store(), s.st, req)
	if errors.Is(err, companion.ErrInvalidCode) {
		writeErr(w, http.StatusUnauthorized, err)
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.log.Info("companion paired", "device", res.DeviceID, "model", req.Model)
	s.connectCompanion(ctxOf(r), res.DeviceID)
	s.lib.kick(res.DeviceID)
	writeJSON(w, http.StatusOK, res)
}

// connectCompanion finishes the hub's side for a device whose app syncs through
// Syncthing: adds the device to the hub's Syncthing and offers it the folders
// of its apps. The pairing code is the permission. A device that already has
// a connection, or is being moved out of a shared folder, is left alone.
func (s *Server) connectCompanion(ctx context.Context, id string) {
	q := s.e.Store().DB
	cs := companion.GetStatus(ctx, q, id)
	if s.st == nil || s.e.Config().DryRun || cs.SyncthingID == "" || cs.SyncMode != companion.SyncModeSyncthing {
		return
	}
	s.connectMu.Lock()
	defer s.connectMu.Unlock()
	d, err := db.GetDevice(ctx, q, id)
	if err != nil || d.IsShared() || len(d.Folders) > 0 {
		return
	}
	if len(d.Members) == 0 {
		if err := s.st.AddDevice(ctx, cs.SyncthingID, d.DisplayName); err != nil {
			s.log.Warn("add paired device to Syncthing", "device", id, "err", err)
			return
		}
		d.Members = []string{cs.SyncthingID}
		if err := db.UpsertDevice(ctx, q, d); err != nil {
			s.log.Warn("connect paired device", "device", id, "err", err)
			return
		}
	}
	ps, err := profiles.Load(ctx, q, id)
	if err != nil || len(ps) == 0 {
		return // the folders follow once its apps are chosen
	}
	if _, err := migrate.EnsureProfileFolders(ctx, s.e.Store(), s.st, s.e.Config().DevicesDir, id, ps); err != nil {
		s.log.Warn("provision app folders", "device", id, "err", err)
	}
	if err := s.e.Reload(ctx); err != nil {
		s.log.Error("reload", "err", err)
	}
	s.e.RefreshWatches()
}

func (s *Server) companionDevice(w http.ResponseWriter, r *http.Request) (string, bool) {
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	dev, err := companion.Authenticate(ctxOf(r), s.e.Store().DB, tok)
	if tok == "" || err != nil {
		writeErr(w, http.StatusUnauthorized, errors.New("not paired: pair the app again"))
		return "", false
	}
	return dev, true
}

func (s *Server) companionPlan(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.companionDevice(w, r)
	if !ok {
		return
	}
	s.connectCompanion(ctxOf(r), dev) // devices paired before SaveHub did this
	p, err := companion.BuildPlan(ctxOf(r), s.e.Store(), s.st, dev)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSONCacheable(w, r, p)
}

func (s *Server) companionReport(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.companionDevice(w, r)
	if !ok {
		return
	}
	var rep companion.Report
	if err := decode(r, &rep); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := companion.SaveReport(ctxOf(r), s.e.Store().DB, dev, rep); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.e.InvalidateReady(dev)
	if s.st != nil && !s.e.Config().DryRun {
		go migrate.AdvanceSplits(ctxBackground(), s.e.Store(), s.st, s.log)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) companionSetMode(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.companionDevice(w, r)
	if !ok {
		return
	}
	var req struct {
		SyncMode string `json:"sync_mode"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := companion.SetSyncMode(ctxOf(r), s.e.Store().DB, dev, req.SyncMode); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	mode := companion.NormalizeSyncMode(req.SyncMode)
	s.e.InvalidateReady(dev)
	s.connectCompanion(ctxOf(r), dev)
	if mode == companion.SyncModeDirect && !s.e.Config().DryRun {
		go s.e.ReconcileAll(ctxBackground())
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "sync_mode": mode})
}

func (s *Server) companionListFiles(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.companionDevice(w, r)
	if !ok {
		return
	}
	d, err := db.GetDevice(ctxOf(r), s.e.Store().DB, dev)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	files, err := companion.ListDeviceFiles(s.e.DeviceRoot(d))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	// Tells the app it may gzip uploads (older hubs would store the gzip bytes).
	w.Header().Set("X-SaveHub-Upload-Encoding", "gzip")
	writeJSONCacheable(w, r, map[string]any{"device_id": dev, "files": files})
}

func (s *Server) companionDownloadFile(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.companionDevice(w, r)
	if !ok {
		return
	}
	rel, err := companion.CleanDirectRelPath(r.URL.Query().Get("path"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	d, err := db.GetDevice(ctxOf(r), s.e.Store().DB, dev)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	abs, err := vault.SafeJoin(s.e.DeviceRoot(d), rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	st, err := os.Stat(abs)
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	sha, _, err := vault.HashFile(abs)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("X-SaveHub-SHA256", sha)
	w.Header().Set("X-SaveHub-Mtime", strconv.FormatInt(st.ModTime().Unix(), 10))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+path.Base(rel)+"\"")
	serveFileMaybeGzip(w, r, abs, st.Size())
}

func (s *Server) companionUploadFile(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.companionDevice(w, r)
	if !ok {
		return
	}
	if s.e.Config().DryRun {
		writeErr(w, http.StatusBadRequest, errors.New("DRY_RUN is enabled; file uploads are disabled"))
		return
	}
	rel := r.URL.Query().Get("path")
	baseSHA := r.URL.Query().Get("base_sha256")
	var mtime int64
	if raw := strings.TrimSpace(r.URL.Query().Get("mtime")); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			writeErr(w, http.StatusBadRequest, errors.New("invalid mtime"))
			return
		}
		mtime = v
	}
	const maxUpload = 64 << 20
	data, err := requestBody(w, r, maxUpload)
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeErr(w, http.StatusRequestEntityTooLarge, errors.New("upload exceeds 64 MiB limit"))
			return
		}
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	d, err := db.GetDevice(ctxOf(r), s.e.Store().DB, dev)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	res, err := companion.WriteDirectUpload(s.e.DeviceRoot(d), rel, data, mtime, baseSHA)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	outcome := "unchanged"
	if !res.Unchanged {
		outcome = string(s.e.ProcessPath(ctxOf(r), dev, res.WrittenRel))
	}
	if res.Conflict {
		writeJSON(w, http.StatusConflict, map[string]any{
			"ok":            false,
			"conflict":      true,
			"rel_path":      rel,
			"conflict_path": res.WrittenRel,
			"sha256":        res.SHA256,
			"hub_sha256":    res.HubSHA256,
			"outcome":       outcome,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"rel_path":  res.WrittenRel,
		"sha256":    res.SHA256,
		"unchanged": res.Unchanged,
		"outcome":   outcome,
	})
}
