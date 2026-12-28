// Package httpapi serves the local administration UI and its same-origin API.
package httpapi

import (
	"context"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"path"
	"strings"
	"time"

	"findaso/internal/search"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The Compose port binds to loopback. Validate Host separately to reject
// requests sent by a browser to a DNS name resolving to the loopback address.
func localHost(authority string) bool {
	host, _, err := net.SplitHostPort(authority)
	if err != nil {
		host = authority
	}
	return host == "localhost" || host == "127.0.0.1" || host == "::1" || host == "[::1]"
}

func New(pool *pgxpool.Pool, s *search.Service, assets fs.FS) http.Handler {
	api := http.NewServeMux()
	register(api, pool, s)
	var files http.Handler
	if assets != nil {
		files = http.FileServerFS(assets)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https://*.mzstatic.com")
		h.Set("Cache-Control", "no-store")
		origin := r.Header.Get("Origin")
		if !localHost(r.Host) || (origin != "" && origin != "http://"+r.Host) {
			writeRouteError(w, http.StatusForbidden, "Sadece yerel panelden erişilebilir.")
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			// Navigation uses URL fragments. Serve only the built SPA, no directory listings.
			path := r.URL.Path
			if files == nil || (path != "/" && path != "/logo.svg" && !(strings.HasPrefix(path, "/assets/") && fs.ValidPath(path[1:]) && !strings.Contains(path[8:], "/"))) {
				http.NotFound(w, r)
				return
			}
			if path != "/" {
				h.Set("Cache-Control", "public, max-age=86400")
			}
			files.ServeHTTP(w, r)
			return
		}
		if path.Clean(r.URL.Path) != r.URL.Path {
			writeRouteError(w, 400, "Geçersiz API yolu.")
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			writeRouteError(w, 403, "Bu sayfanın API erişimi yok.")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			// Older local clients use the original marker. All origin checks still apply.
			marker := r.Header.Get("X-FindASO")
			if marker != "1" && !(marker == "" && r.Header.Get("X-OpenASO") == "1") {
				writeRouteError(w, 403, "X-FindASO başlığı eksik.")
				return
			}
			mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if mt != "application/json" {
				writeRouteError(w, 415, "JSON gövdesi gerekiyor.")
				return
			}
		}
		if _, pattern := api.Handler(r); pattern == "" {
			probe := *r
			for _, method := range []string{"GET", "POST", "DELETE"} {
				probe.Method = method
				if _, p := api.Handler(&probe); p != "" {
					writeRouteError(w, 405, "Geçersiz yöntem.")
					return
				}
			}
			writeRouteError(w, 404, "API yolu bulunamadı.")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		api.ServeHTTP(w, r.WithContext(ctx))
	})
}
