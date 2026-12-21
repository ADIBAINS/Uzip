package main

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestRange(t *testing.T) {
	for _, query := range []string{"from=bad", "to=2025", "from=2026-02-01T00:00:00Z&to=2026-01-01T00:00:00Z", "from=2021-01-01T00:00:00Z&to=2026-01-01T00:00:00Z", "link_id=xyz"} {
		w := httptest.NewRecorder()
		if _, _, ok := rangeFromRequest(w, httptest.NewRequest("GET", "/?"+query, nil)); ok || w.Code != 422 {
			t.Errorf("accepted %s", query)
		}
	}
	from, to, ok := rangeFromRequest(httptest.NewRecorder(), httptest.NewRequest("GET", "/?to=2020-01-01T00:00:00Z", nil))
	if !ok || to.Sub(from) != 30*24*time.Hour {
		t.Fatal("historical window must be relative to end time")
	}
}
