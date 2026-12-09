package serveui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"rommeta/internal/catalogedit"
	"rommeta/internal/cataloghistory"
)

func TestHistoryExpirationWeb(t *testing.T) {
	root, h, id := recordedFold(t)
	readonly, err := Handler(root)
	if err != nil {
		t.Fatal(err)
	}
	const usagePath = "/api/catalog/history-usage"
	const expirePath = "/api/catalog/history-expire"
	usage := func(handler http.Handler, code int) cataloghistory.Usage {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", usagePath, nil))
		if w.Code != code || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w.Code, w.Body.String())
		}
		var u cataloghistory.Usage
		if code == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &u); err != nil {
				t.Fatal(err)
			}
		}
		return u
	}
	usage(readonly, 403)
	req := historyExpireRequest{Before: "2099-01-01"}
	if w, _ := catalogCall(t, readonly, expirePath, req); w.Code != 403 {
		t.Fatal(w.Code, w.Body.String())
	}
	u := usage(h, 200)
	if u.ObjectBytes == 0 || u.ManifestBytes == 0 || u.Records != 2 {
		t.Fatal(u)
	}
	call := func(code int) cataloghistory.Expiration {
		t.Helper()
		w, _ := catalogCall(t, h, expirePath, req)
		if w.Code != code || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w.Code, w.Body.String())
		}
		var p cataloghistory.Expiration
		if code == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
				t.Fatal(err)
			}
		}
		return p
	}
	plan := call(200)
	if plan.Applied || len(plan.IDs) != 2 || plan.Bytes != u.ObjectBytes || plan.Revision == "" {
		t.Fatal(plan)
	}
	req.Apply = true
	req.Revision = plan.Revision
	call(400)
	req.Confirm = true
	req.Revision = ""
	call(400)
	req.Revision = plan.Revision
	release, err := catalogedit.Lock(root)
	if err != nil {
		t.Fatal(err)
	}
	call(409)
	release()
	if p := call(200); !p.Applied || p.Bytes != u.ObjectBytes {
		t.Fatal(p)
	}
	call(409)
	if after := usage(h, 200); after.ObjectBytes != 0 || after.Expired != 2 || after.ManifestBytes == 0 {
		t.Fatal(after)
	}
	w, result := catalogCall(t, h, "/api/catalog/history-preview", historyPreviewRequest{ID: id})
	if w.Code != 200 || result["eligible"] != false || result["state"] != "expired" {
		t.Fatal(w.Code, w.Body.String())
	}
}
