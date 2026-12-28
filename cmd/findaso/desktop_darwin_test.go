package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"findaso/internal/archive"
	"findaso/migrations"
	"github.com/jackc/pgx/v5"
)

func TestDesktopProfileUpgrade(t *testing.T) {
	for _, suffix := range []string{"", " Local"} {
		home := t.TempDir()
		name := "FindASO" + suffix
		current, err := profileRoot(home, name)
		if err != nil || filepath.Base(current) != name {
			t.Fatal(current, err)
		}
		old := filepath.Join(filepath.Dir(current), "OpenASO"+suffix)
		if err := os.MkdirAll(old, 0700); err != nil {
			t.Fatal(err)
		}
		if got, err := profileRoot(home, name); err != nil || got != old {
			t.Fatal(got, err)
		}
		if err := os.Mkdir(current, 0700); err != nil {
			t.Fatal(err)
		}
		if _, err := profileRoot(home, name); err == nil {
			t.Fatal("ambiguous profile accepted")
		}
	}
}

func TestDesktopBoundary(t *testing.T) {
	key := rand.Text()
	const addr = "127.0.0.1:23456"
	h := protect(addr, key, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("credential forwarded")
		}
		w.WriteHeader(204)
	}))
	for _, tc := range []struct {
		host, origin, token string
		status              int
	}{
		{addr, "", "", 401}, {addr, "", rand.Text(), 401}, {"localhost:23456", "", key, 403},
		{addr, "http://127.0.0.1:8080", key, 403}, {addr, "http://" + addr, key, 204},
	} {
		for _, path := range []string{"/", "/api/v1/status", "/assets/app.js"} {
			req := httptest.NewRequest("GET", "http://"+tc.host+path, nil)
			req.Header.Set("Origin", tc.origin)
			if tc.token != "" {
				req.SetBasicAuth("findaso", tc.token)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Fatal(path, w.Code, tc.status)
			}
		}
	}
}

func TestDesktopMajor(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"", "17", "16.9", "16"} {
		if err := save(filepath.Join(dir, "PG_VERSION"), v); err != nil {
			t.Fatal(err)
		}
		if (checkMajor(dir) == nil) != (v == "16") {
			t.Fatal(v)
		}
	}
}

// This test starts only the packaged PostgreSQL binaries under t.TempDir.
func TestDesktopDatabase(t *testing.T) {
	bin := os.Getenv("FINDASO_TEST_MAC_BIN")
	if bin == "" {
		t.Skip("run with deploy/macos local")
	}
	root := t.TempDir()
	var secret [64]byte
	rand.Read(secret[:])
	db := localDB{bin: bin, data: filepath.Join(root, "data"), admin: hex.EncodeToString(secret[:32]), app: hex.EncodeToString(secret[32:])}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	defer func() { check(db.stop()) }()
	check(db.start(ctx, true))
	// Interrupted after CREATE DATABASE, before the transactional role/schema setup.
	check(db.stop())
	db = localDB{bin: bin, data: db.data, admin: db.admin, app: db.app}
	check(db.start(ctx, true))
	check(db.prepare(ctx, true))
	p, err := db.connect(ctx, "openaso", true)
	check(err)
	defer p.Close()
	var ok bool
	check(p.QueryRow(ctx, `SELECT lower('ABC' COLLATE pg_catalog."und-x-icu")='abc' AND current_setting('listen_addresses')='' AND current_setting('server_encoding')='UTF8'`).Scan(&ok))
	if !ok {
		t.Fatal("database settings")
	}
	// Simulate the last supported schema in an isolated cluster.
	_, err = p.Exec(ctx, `ALTER TABLE http_attempts DROP CONSTRAINT http_attempts_source, DROP COLUMN finder_id,
 ADD CONSTRAINT http_attempts_source CHECK (num_nonnulls(run_id,lookup_run_id,ads_run_id,subtitle_id)=1);
 DROP TABLE app_finder_requests;
 DELETE FROM openaso_migrations WHERE filename='045_app_finder.sql' `)
	check(err)
	var id int64
	check(pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		var run int64
		if err := tx.QueryRow(ctx, `INSERT INTO ads_runs(request_key,query,request_body) VALUES(decode(repeat('00',32),'hex'),'{}','{}') RETURNING id`).Scan(&run); err != nil {
			return err
		}
		var e error
		id, e = archive.BeginAds(ctx, tx, run, "https://example.invalid")
		if e != nil {
			return e
		}
		return archive.Save(ctx, tx, id, archive.Response{Body: []byte("synthetic"), Status: 200, ReceivedAt: time.Now()})
	}))
	check(db.prepare(ctx, false))
	check(db.prepare(ctx, false))
	list, err := filepath.Glob(filepath.Join(root, "Backups", "*.dump"))
	check(err)
	if len(list) != 2 {
		t.Fatal("expected only initial and pre-upgrade backups", len(list))
	}
	row, err := archive.Load(ctx, p, id)
	check(err)
	if string(row.Body) != "synthetic" {
		t.Fatal("lost body")
	}
	_, err = p.Exec(ctx, `INSERT INTO openaso_migrations(filename,checksum) VALUES('999_future.sql','test')`)
	check(err)
	if _, err = migrations.Pending(ctx, p); err == nil {
		t.Fatal("accepted future schema")
	}
	stamp := filepath.Join(root, "restore-verified-at")
	before, err := os.ReadFile(stamp)
	check(err)
	_, err = p.Exec(ctx, `UPDATE http_responses SET body_sha256=decode(repeat('00',32),'hex')`)
	check(err)
	if db.backup(ctx, p) == nil {
		t.Fatal("accepted corrupt archive")
	}
	after, err := os.ReadFile(stamp)
	check(err)
	if string(before) != string(after) {
		t.Fatal("failed backup moved timestamp")
	}
}
