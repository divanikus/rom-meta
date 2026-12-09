package serveui

import (
	"fmt"
	"net/http"
	"time"

	"rommeta/internal/catalogfold"
)

// Estimate against the same retained revisions as apply. The estimate must
// not consume the browser review, acquire a writer lock or publish any data.
func (s *server) foldHistoryCost(w http.ResponseWriter, r *http.Request) {
	var req foldApplyRequest
	if !s.editRequest(w, r, &req) {
		return
	}
	if !s.editMu.TryLock() {
		writeError(w, 409, fmt.Errorf("another catalog operation is running"))
		return
	}
	defer s.editMu.Unlock()
	stored, ok := s.plans[req.Plan]
	if !ok || time.Since(stored.created) > 30*time.Minute {
		writeError(w, 409, fmt.Errorf("review expired"))
		return
	}
	if len(req.Decisions) == 0 {
		writeError(w, 400, fmt.Errorf("no decisions to estimate"))
		return
	}
	parts, err := stored.plan.split(req.Decisions)
	if err != nil {
		writeError(w, 400, err)
		return
	}
	estimates := []catalogfold.MutationResult{}
	for i, part := range parts {
		if len(part) == 0 {
			continue
		}
		child := stored.plan.plans[i]
		cost, err := child.PreviewHistory(r.Context(), part)
		if err != nil {
			writeError(w, 409, fmt.Errorf("%s: %w", child.Platform, err))
			return
		}
		estimates = append(estimates, catalogfold.MutationResult{Platform: child.Platform, Cost: cost})
	}
	writeJSON(w, map[string]any{"estimates": estimates})
}
