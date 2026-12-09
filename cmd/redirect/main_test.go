package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/adilbains/uzip/internal/model"
)

func TestRedirectCountsGETOnly(t *testing.T) {
	link := model.Link{Alias: "launch", Destination: "https://example.com", Redirect: http.StatusFound}
	for _, test := range []struct {
		method string
		clicks int
	}{{http.MethodHead, 0}, {http.MethodGet, 1}} {
		t.Run(test.method, func(t *testing.T) {
			app := &redirector{clicks: make(chan model.ClickEvent, 1)}
			mux := http.NewServeMux()
			mux.HandleFunc("GET /{alias}", func(w http.ResponseWriter, r *http.Request) {
				app.serveLink(w, r, link)
			})
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, httptest.NewRequest(test.method, "/launch", nil))
			if location := response.Header().Get("Location"); response.Code != link.Redirect || location != link.Destination {
				t.Fatalf("redirect = %d, %q", response.Code, location)
			}
			if count := len(app.clicks); count != test.clicks {
				t.Fatalf("queued %d clicks, want %d", count, test.clicks)
			}
		})
	}
}
