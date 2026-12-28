package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestLegacyClientMarker(t *testing.T) {
	h := New(nil, nil, fstest.MapFS{})
	for _, tc := range []struct {
		origin, marker string
		want           int
	}{
		{"http://localhost:8080", "", 405},
		{"https://other.test", "", 403},
		{"http://localhost:8080", "wrong", 403},
	} {
		req := httptest.NewRequest("POST", "http://localhost:8080/api/v1/locales", nil)
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("X-OpenASO", "1")
		req.Header.Set("X-FindASO", tc.marker)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Errorf("got %d, want %d", w.Code, tc.want)
		}
	}
}

func TestLocalBoundary(t *testing.T) {
	h := New(nil, nil, fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("panel")}, "assets/app.js": &fstest.MapFile{Data: []byte("panel")}})
	for _, tc := range []struct {
		method, path, host, origin, site, marker, mime string
		want                                           int
	}{
		{"GET", "/", "localhost:8080", "", "", "", "", 200},
		{"GET", "/assets/app.js", "127.0.0.1:8080", "", "same-origin", "", "", 200},
		{"GET", "/assets/", "localhost", "", "", "", "", 404},
		{"GET", "/api/v1/locales", "localhost:8080", "", "same-origin", "", "", 200},
		{"GET", "/api/v1/locales", "localhost.bad:8080", "", "", "", "", 403},
		{"GET", "/api/v1/locales", "localhost:8080", "https://other.test", "", "", "", 403},
		{"GET", "/api/v1/locales", "localhost:8080", "", "cross-site", "", "", 403},
		{"POST", "/api/v1/apps", "localhost:8080", "", "", "", "application/json", 403},
		{"POST", "/api/v1/apps", "localhost:8080", "http://localhost:8080", "same-origin", "1", "text/plain", 415},
		{"GET", "/api/v1/dashboard?extra=1", "localhost:8080", "", "", "", "", 400},
		{"GET", "/api/v1/apps/1/../2", "localhost:8080", "", "", "", "", 400},
		{"GET", "/api/v1/nope", "localhost:8080", "", "", "", "", 404},
		{"POST", "/api/v1/locales", "localhost:8080", "", "", "1", "application/json", 405},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Host = tc.host
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Sec-Fetch-Site", tc.site)
		req.Header.Set("X-FindASO", tc.marker)
		req.Header.Set("Content-Type", tc.mime)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.want || w.Header().Get("Content-Security-Policy") == "" || (tc.path[:min(len(tc.path), 5)] == "/api/" && !json.Valid(w.Body.Bytes())) {
			t.Errorf("unexpected %d for %+v", w.Code, tc)
		}
	}
}
