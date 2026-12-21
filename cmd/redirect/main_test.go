package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/adilbains/uzip/internal/httpx"
	"github.com/adilbains/uzip/internal/model"
)

func TestRedirectCountsGETOnly(t *testing.T) {
	link := model.Link{Alias: "launch", Destination: "https://example.com", Redirect: http.StatusFound}
	for _, test := range []struct {
		method string
		clicks int
	}{{http.MethodHead, 0}, {http.MethodGet, 1}} {
		t.Run(test.method, func(t *testing.T) {
			app := &redirector{metrics: httpx.NewMetrics(), clicks: make(chan model.ClickEvent, 1)}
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

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest("GET", "/example", nil)
	r.RemoteAddr = "192.0.2.1:4231"
	r.Header.Add("X-Forwarded-For", "192.0.2.2, 192.0.2.3")
	app := &redirector{}
	if got := app.clientIP(r); got != "192.0.2.1" {
		t.Fatalf("direct client %s", got)
	}
	app.trustProxy = true
	if got := app.clientIP(r); got != "192.0.2.3" {
		t.Fatalf("proxied client %s", got)
	}
	r.Header.Add("X-Forwarded-For", "invalid")
	if got := app.clientIP(r); got != "192.0.2.1" {
		t.Fatalf("invalid client %s", got)
	}
}
