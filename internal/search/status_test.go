package search

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestStatusRestoreVerification(t *testing.T) {
	dir := t.TempDir()
	report := filepath.Join(dir, "free-kib")
	marker := filepath.Join(dir, "restore-verified-at")
	if state, at := restoreVerification(""); state != "unavailable" || at != nil {
		t.Fatal("unconfigured marker reported as verified")
	}
	if state, at := restoreVerification(report); state != "missing" || at != nil {
		t.Fatal("expected missing marker")
	}
	for _, body := range []string{
		"", "invalid", "2023-02-29T00:00:00Z\n", "2020-01-01T00:00:00Z\nextra",
		time.Now().UTC().Add(time.Hour).Format(time.RFC3339) + "\n",
	} {
		check(t, os.WriteFile(marker, []byte(body), 0600))
		if state, at := restoreVerification(report); state != "invalid" || at != nil {
			t.Fatal("accepted invalid marker")
		}
	}
	check(t, os.Remove(marker))
	check(t, os.WriteFile(report, []byte("2020-01-01T00:00:00Z\n"), 0600))
	check(t, os.Symlink(report, marker))
	if state, at := restoreVerification(report); state != "invalid" || at != nil {
		t.Fatal("accepted symlink")
	}
}

func TestStatusBuildSchemaAndRestore(t *testing.T) {
	var owner *pgxpool.Pool
	pool := databaseSeeded(t, func(db *pgxpool.Pool) { owner = db })
	ctx := t.Context()
	dir := t.TempDir()
	report := filepath.Join(dir, "free-kib")
	t.Setenv("FINDASO_DISK_REPORT", report)
	check(t, os.WriteFile(report, []byte("4194304\n"), 0600))
	const verified = "2020-02-29T11:22:33Z"
	check(t, os.WriteFile(filepath.Join(dir, "restore-verified-at"), []byte(verified+"\n"), 0600))
	var latest string
	check(t, owner.QueryRow(ctx, `SELECT left(filename,3) FROM openaso_migrations
		ORDER BY filename COLLATE "C" DESC LIMIT 1`).Scan(&latest))
	assertDB(t, pool, `SELECT has_column_privilege('openaso_migrations','filename','SELECT')
		AND NOT has_column_privilege('openaso_migrations','checksum','SELECT')`)
	var out bytes.Buffer
	check(t, Status(ctx, pool, &out))
	var status struct {
		Build   *string `json:"build_id"`
		Schema  string  `json:"schema_version"`
		State   string  `json:"restore_verification"`
		Restore string  `json:"restore_verified_at"`
	}
	check(t, json.Unmarshal(out.Bytes(), &status))
	if status.State != "verified" || status.Restore != verified || status.Schema != latest {
		t.Fatal(status)
	}
	if !strings.Contains(out.String(), `"build_id"`) || (status.Build == nil) != (buildID == "") || (status.Build != nil && *status.Build != buildID) {
		t.Fatal("status does not identify running build")
	}
}
