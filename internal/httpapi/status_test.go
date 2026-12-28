package httpapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"findaso/internal/search"
)

func TestStatusRestoreRecord(t *testing.T) {
	pool := routeDatabase(t)
	s, err := search.New(pool, routeFixture{})
	if err != nil {
		t.Fatal(err)
	}
	h := New(pool, s, nil)
	dir := t.TempDir()
	t.Setenv("FINDASO_DISK_REPORT", filepath.Join(dir, "free-kib"))
	const verified = "2020-02-29T11:22:33Z"
	for _, tc := range []struct{ raw, state, at string }{
		{"", "missing", ""},
		{"untrusted-report-data", "invalid", ""},
		{verified + "\n", "verified", verified},
	} {
		if tc.raw != "" {
			if err := os.WriteFile(filepath.Join(dir, "restore-verified-at"), []byte(tc.raw), 0600); err != nil {
				t.Fatal(err)
			}
		}
		w := routeCall(h, "GET", "/status", "")
		var status struct {
			Build  json.RawMessage `json:"build_id"`
			Schema string          `json:"schema_version"`
			State  string          `json:"restore_verification"`
			At     *string         `json:"restore_verified_at"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &status) != nil ||
			len(status.Build) == 0 || status.Schema == "" || status.State != tc.state ||
			(status.At == nil) != (tc.at == "") || (status.At != nil && *status.At != tc.at) ||
			strings.Contains(w.Body.String(), dir) || strings.Contains(w.Body.String(), "untrusted-report-data") {
			t.Fatalf("bad status for %s", tc.state)
		}
	}
}
