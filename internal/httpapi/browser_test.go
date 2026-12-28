//go:build browser

package httpapi

import (
	"context"
	"findaso/internal/search"
	"net"
	"net/http"
	"os"
	"testing"
	"time"
)

// Only the isolated compose.test database may be used. The fixture never
// contacts Apple, and workers stay paused to test deterministic cancellation.
func TestPanelBrowser(t *testing.T) {
	p := routeDatabase(t)
	s, err := search.New(p, routeFixture{})
	if err != nil {
		t.Fatal(err)
	}
	s.SetAIKey([]byte("test-browser-ai-key-0123456789abcdefgh"))
	s.Ads.SetSessionKey([]byte("browser-fixture-key-0123456789abcdef0123456789"))
	ln, err := net.Listen("tcp", ":8098")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{}, 1)
	handler := New(p, s, os.DirFS("/panel"))
	srv := http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/__test_done" && r.Method == "POST" && r.Header.Get("X-FindASO") == "1" {
			w.WriteHeader(204)
			select {
			case done <- struct{}{}:
			default:
			}
			return
		}
		w.Header().Set("X-FindASO-Test", "pgtest")
		handler.ServeHTTP(w, r)
	})}
	go srv.Serve(ln)
	defer srv.Shutdown(context.Background())
	select {
	case <-done:
	case <-time.After(4 * time.Minute):
		t.Fatal("browser test timed out")
	}
}
