package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPanelHealthRequiresWorkersEvenWhenHTTPIsLive(t *testing.T) {
	for _, tc := range []struct {
		body  string
		ready bool
	}{
		{`{}`, false},
		{`{"live":true,"workers":{"ready":false}}`, false},
		{`{"live":false,"workers":{"ready":true}}`, false},
		{`{"live":true,"workers":{"ready":true},"disk_paused":true}`, true},
		{`{"live":true,"workers":{"ready":true}}`, true},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/" {
				w.Header().Set("Content-Type", "text/html")
				return
			}
			fmt.Fprint(w, tc.body)
		}))
		t.Setenv("FINDASO_HTTP_ADDR", srv.Listener.Addr().String())
		err := panelHealth(t.Context())
		srv.Close()
		if (err == nil) != tc.ready {
			t.Fatal(tc, err)
		}
	}
}
