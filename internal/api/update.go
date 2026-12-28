package api

import (
	"errors"
	"net/http"
	"path/filepath"
	"time"

	"savehub/internal/desktop"
	"savehub/internal/update"
)

func (s *Server) startUpdater() {
	s.upd = update.New(filepath.Join(desktop.AppDir(), "updates"), desktop.LogDir(), s.log)
	// Later, as the installer that just updated SaveHub may still be closing.
	time.AfterFunc(time.Minute, s.upd.Cleanup)
}

func (s *Server) updateStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.upd.Status(r.Context()))
}

func (s *Server) updateCheck(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.upd.Check(r.Context(), true))
}

func (s *Server) updateInstall(w http.ResponseWriter, r *http.Request) {
	if err := s.upd.Install(); err != nil {
		code := http.StatusConflict
		if errors.Is(err, update.ErrUnsupported) {
			code = http.StatusBadRequest
		}
		writeErr(w, code, err)
		return
	}
	writeJSON(w, http.StatusAccepted, s.upd.Status(r.Context()))
}
