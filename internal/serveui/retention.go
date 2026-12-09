package serveui

import (
	"fmt"
	"net/http"
	"rommeta/internal/catalogedit"
	"rommeta/internal/cataloghistory"
)

type historyExpireRequest struct {
	Before   string `json:"before"`
	Revision string `json:"revision,omitempty"`
	Apply    bool   `json:"apply,omitempty"`
	Confirm  bool   `json:"confirm,omitempty"`
}

func (s *server) historyUsage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		methodNotAllowed(w)
		return
	}
	if !s.allowEdit {
		writeError(w, 403, fmt.Errorf("catalog editing is disabled"))
		return
	}
	usage, err := cataloghistory.StorageUsage(r.Context(), s.root)
	if err != nil {
		writeError(w, 409, err)
		return
	}
	writeJSON(w, usage)
}

func (s *server) historyExpire(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req historyExpireRequest
	if !s.editRequest(w, r, &req) {
		return
	}
	before, err := cataloghistory.ParseCutoff(req.Before)
	if err != nil {
		writeError(w, 400, err)
		return
	}
	if req.Apply != req.Confirm || req.Apply != (req.Revision != "") {
		writeError(w, 400, fmt.Errorf("preview with a cutoff alone, then supply apply, confirm and the preview revision together"))
		return
	}
	if !s.editMu.TryLock() {
		writeError(w, 409, fmt.Errorf("another catalog operation is running"))
		return
	}
	defer s.editMu.Unlock()
	var plan cataloghistory.Expiration
	if req.Apply {
		release, lockErr := catalogedit.Lock(s.root)
		if lockErr != nil {
			writeError(w, 409, lockErr)
			return
		}
		defer release()
		plan, err = cataloghistory.ApplyExpiration(r.Context(), s.root, before, req.Revision)
	} else {
		plan, err = cataloghistory.PreviewExpiration(r.Context(), s.root, before)
	}
	if err != nil {
		writeError(w, 409, err)
		return
	}
	writeJSON(w, plan)
}
