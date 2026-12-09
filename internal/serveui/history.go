package serveui

import (
	"fmt"
	"net/http"
	"strings"

	"rommeta/internal/catalogfold"
)

type historyListResponse struct {
	Entries []catalogfold.HistoryEntry `json:"entries"`
}

type historyPreviewRequest struct {
	ID string `json:"id"`
}

type historyApplyRequest struct {
	ID         string `json:"id"`
	Action     string `json:"action"`
	Revision   string `json:"revision"`
	Confirm    bool   `json:"confirm"`
	KeepBackup bool   `json:"keep_backup,omitempty"`
}

type historyApplyResponse struct {
	Result catalogfold.ReverseResult `json:"result"`
	Error  string                    `json:"error,omitempty"`
}

// A stale on-disk writer lock must not prevent read-only diagnosis.
func (s *server) catalogHistory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		methodNotAllowed(w)
		return
	}
	if !s.allowEdit {
		writeError(w, 403, fmt.Errorf("catalog editing is disabled"))
		return
	}
	q := r.URL.Query()
	if q.Has("id") {
		if strings.TrimSpace(q.Get("id")) == "" || q.Has("platform") || q.Has("card") {
			writeError(w, 400, fmt.Errorf("provide the transaction ID alone"))
			return
		}
		entry, err := catalogfold.HistoryDetail(r.Context(), s.root, q.Get("id"))
		if err != nil {
			writeError(w, 400, err)
			return
		}
		writeJSON(w, entry)
		return
	}
	entries, err := catalogfold.HistoryList(r.Context(), s.root, q.Get("platform"), q.Get("card"))
	if err != nil {
		writeError(w, 400, err)
		return
	}
	if entries == nil {
		entries = []catalogfold.HistoryEntry{}
	}
	writeJSON(w, historyListResponse{Entries: entries})
}

func (s *server) historyPreview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input historyPreviewRequest
	if !s.editRequest(w, r, &input) {
		return
	}
	if strings.TrimSpace(input.ID) == "" {
		writeError(w, 400, fmt.Errorf("transaction ID required"))
		return
	}
	if !s.editMu.TryLock() {
		writeError(w, 409, fmt.Errorf("another catalog operation is running"))
		return
	}
	defer s.editMu.Unlock()
	entry, err := catalogfold.PreviewReverse(r.Context(), s.root, input.ID)
	if err != nil {
		writeError(w, 409, err)
		return
	}
	writeJSON(w, entry)
}

func (s *server) historyApply(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input historyApplyRequest
	if !s.editRequest(w, r, &input) {
		return
	}
	if !input.Confirm || strings.TrimSpace(input.ID) == "" || strings.TrimSpace(input.Revision) == "" || (input.Action != "undo" && input.Action != "redo") {
		writeError(w, 400, fmt.Errorf("confirm undo or redo with the transaction ID and preview revision"))
		return
	}
	if !s.editMu.TryLock() {
		writeError(w, 409, fmt.Errorf("another catalog operation is running"))
		return
	}
	defer s.editMu.Unlock()
	// The shared service holds the on-disk writer lock through index refresh.
	result, err := catalogfold.ApplyReverse(r.Context(), s.root, input.ID, input.Action, input.Revision, "web", input.KeepBackup)
	if result.Published {
		s.summaryMu.Lock()
		s.summaries = nil
		s.summaryMu.Unlock()
	}
	if err != nil {
		writeJSONStatus(w, 409, historyApplyResponse{Result: result, Error: err.Error()})
		return
	}
	writeJSON(w, historyApplyResponse{Result: result})
}
