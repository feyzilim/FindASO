package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/ads"
	"findaso/migrations"
)

type localDB struct {
	bin, data, socket, admin, app string
	proc                          *exec.Cmd
	lifetime                      io.WriteCloser
	exited                        chan struct{}
}

func (db *localDB) command(ctx context.Context, program string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, filepath.Join(db.bin, program), args...)
	cmd.Dir = db.socket
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C", "LC_ALL=C", "TZ=UTC", "PGHOST=" + db.socket, "PGUSER=postgres", "PGPORT=5432", "PGPASSFILE=" + filepath.Join(db.socket, "pgpass")}
	return cmd
}

func (db *localDB) connect(ctx context.Context, name string, admin bool) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig("host=" + db.socket + " port=5432 database=" + name + " user=openaso sslmode=disable connect_timeout=3")
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 10
	cfg.ConnConfig.Password = db.app
	if admin {
		cfg.ConnConfig.User = "postgres"
		cfg.ConnConfig.Password = db.admin
		cfg.MaxConns = 3
	}
	p, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err = p.Ping(ctx); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

// PostgreSQL owns postmaster.pid. The guardian never signals a PID from disk.
func (db *localDB) start(ctx context.Context, initial bool) error {
	dir, err := os.MkdirTemp("/private/tmp", "oa-")
	if err != nil {
		return err
	}
	db.socket = dir
	if initial {
		if _, err := os.Lstat(db.data); os.IsNotExist(err) {
			tmp, err := os.MkdirTemp(filepath.Dir(db.data), "init-")
			if err != nil {
				return err
			}
			init := db.command(ctx, "initdb", "-D", tmp, "-U", "postgres", "-E", "UTF8", "--locale=C", "--auth-local=scram-sha-256", "--auth-host=reject", "--pwfile=/dev/stdin", "--data-checksums")
			init.Stdin = strings.NewReader(db.admin + "\n")
			if err = init.Run(); err != nil {
				return fmt.Errorf("initdb: %w", err)
			}
			if err = os.Rename(tmp, db.data); err != nil {
				return err
			}
		}
	}
	if err = checkMajor(db.data); err != nil {
		return err
	}
	cmd := db.command(context.Background(), "findaso-core", "desktop-postmaster")
	cmd.Env = append(cmd.Env, "PGDATA="+db.data)
	db.lifetime, err = cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		db.lifetime.Close()
		return err
	}
	db.proc = cmd
	db.exited = make(chan struct{})
	go func() { _ = cmd.Wait(); close(db.exited) }()
	deadline, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	for {
		p, err := db.connect(deadline, "postgres", true)
		if err == nil {
			defer p.Close()
			var exists bool
			if err = p.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_database WHERE datname='openaso')").Scan(&exists); err != nil {
				return err
			}
			if !exists && initial {
				_, err = p.Exec(ctx, "CREATE DATABASE openaso")
				return err
			}
			if !exists {
				return errors.New("missing database")
			}
			return nil
		}
		select {
		case <-deadline.Done():
			return deadline.Err()
		case <-db.exited:
			return errors.New("postgres stopped during startup")
		case <-time.After(150 * time.Millisecond):
		}
	}
}

// A dedicated child retains the postmaster handle when the worker is killed.
// The lifetime pipe closes both on an orderly stop and on unexpected exit.
func guardPostgres(ctx context.Context) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dir := os.Getenv("PGHOST")
	data := os.Getenv("PGDATA")
	if !private(dir) || !private(data) || filepath.Dir(dir) != "/private/tmp" || !strings.HasPrefix(filepath.Base(dir), "oa-") {
		return errors.New("bad private instance")
	}
	db := localDB{bin: filepath.Dir(exe), socket: dir}
	child := db.command(context.Background(), "postgres", "-D", data, "-k", dir, "-p", "5432", "-h", "", "-c", "unix_socket_permissions=0700", "-c", "shared_buffers=32MB", "-c", "max_connections=32", "-c", "log_min_error_statement=panic")
	if err = child.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- child.Wait() }()
	closed := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, os.Stdin); close(closed) }()
	select {
	case <-closed:
	case <-ctx.Done():
	case err = <-exited:
		return errors.Join(errors.New("unexpected PostgreSQL exit"), err)
	}
	_ = child.Process.Signal(syscall.SIGINT)
	err = <-exited
	// Only remove this instance's known transient files, never the database.
	for _, name := range []string{"mcp", "pgpass"} {
		_ = os.Remove(filepath.Join(dir, name))
	}
	_ = os.Remove(dir)
	return err
}

func checkMajor(data string) error {
	info, err := os.Lstat(data)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("unsafe PostgreSQL directory")
	}
	b, err := os.ReadFile(filepath.Join(data, "PG_VERSION"))
	if err != nil || strings.TrimSpace(string(b)) != "16" {
		return errors.New("incompatible or missing PostgreSQL version")
	}
	return nil
}

func (db *localDB) stop() error {
	if db.proc != nil {
		select {
		case <-db.exited:
			return errors.New("unexpected PostgreSQL exit")
		default:
		}
		if err := db.lifetime.Close(); err != nil {
			return err
		}
		<-db.exited
		if !db.proc.ProcessState.Success() {
			return errors.New("PostgreSQL shutdown failed")
		}
	}
	if db.socket != "" {
		return os.RemoveAll(db.socket)
	}
	return nil
}

func (db *localDB) prepare(ctx context.Context, initial bool) error {
	p, err := db.connect(ctx, "openaso", true)
	if err != nil {
		return err
	}
	defer p.Close()
	var installed bool
	if err = p.QueryRow(ctx, "SELECT to_regclass('public.openaso_migrations') IS NOT NULL").Scan(&installed); err != nil {
		return err
	}
	if !installed && !initial {
		return errors.New("missing installation")
	}
	pending := true
	if installed {
		pending, err = migrations.Pending(ctx, p)
		if err != nil {
			return err
		}
		kinds := []string{"search_fetch", "search_parse", "lookup_fetch", "lookup_parse", "product_subtitle", "discovery_ai", ads.Queue, ads.KeywordQueue}
		var compatible bool
		if err = p.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM river_job WHERE state NOT IN ('completed','cancelled','discarded') AND NOT(kind=ANY($1))) AND NOT EXISTS (SELECT FROM pg_collation WHERE collprovider='i' AND collversion IS DISTINCT FROM pg_collation_actual_version(oid))`, kinds).Scan(&compatible); err != nil {
			return err
		}
		if !compatible {
			return errors.New("unsupported jobs or ICU version")
		}
		// Verify existing credentials before making any changes.
		role, err := db.connect(ctx, "openaso", false)
		if err != nil {
			return err
		}
		role.Close()
		if pending {
			if err = db.backup(ctx, p); err != nil {
				return err
			}
		}
	}
	if pending {
		if err = migrations.Apply(ctx, p, db.app); err != nil {
			return err
		}
	}
	if initial {
		return db.backup(ctx, p)
	}
	return nil
}
