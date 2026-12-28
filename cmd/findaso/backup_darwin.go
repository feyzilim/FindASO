package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func freeKiB(path string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, err
	}
	return st.Bavail * uint64(st.Bsize) / 1024, nil
}

func save(path, value string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".writing-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = io.WriteString(tmp, value+"\n")
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func counts(ctx context.Context, tx pgx.Tx) (map[string]int64, error) {
	rows, err := tx.Query(ctx, "SELECT tablename FROM pg_tables WHERE schemaname='public'")
	if err != nil {
		return nil, err
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	res := map[string]int64{}
	for _, table := range tables {
		var n int64
		if err = tx.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{"public", table}.Sanitize()).Scan(&n); err != nil {
			return nil, err
		}
		res[table] = n
	}
	return res, nil
}

func (db *localDB) dump(ctx context.Context, p *pgxpool.Pool, path string) (map[string]int64, error) {
	tx, err := p.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.Background())
	var snapshot string
	if err = tx.QueryRow(ctx, "SELECT pg_export_snapshot()").Scan(&snapshot); err != nil {
		return nil, err
	}
	pass := filepath.Join(db.socket, "pgpass")
	if err = save(pass, "*:5432:openaso:postgres:"+db.admin); err != nil {
		return nil, err
	}
	defer os.Remove(pass)
	if err = db.command(ctx, "pg_dump", "-w", "-Fc", "--snapshot="+snapshot, "-f", path, "openaso").Run(); err != nil {
		return nil, fmt.Errorf("pg_dump: %w", err)
	}
	return counts(ctx, tx)
}

func (db *localDB) backup(ctx context.Context, p *pgxpool.Pool) error {
	var size uint64
	if err := p.QueryRow(ctx, "SELECT pg_database_size(current_database())").Scan(&size); err != nil {
		return err
	}
	free, err := freeKiB(db.data)
	if err != nil || free < 3*size/1024+2*1024*1024 {
		return errors.New("not enough space to verify backup")
	}
	root := filepath.Dir(db.data)
	dir := filepath.Join(root, "Backups")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(dir, "check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	path := filepath.Join(stage, "findaso.dump")
	want, err := db.dump(ctx, p, path)
	if err != nil {
		return err
	}
	check := localDB{data: filepath.Join(stage, "verify"), bin: db.bin, admin: db.admin}
	if err = check.restore(ctx, path, want); err != nil {
		return err
	}
	now := time.Now().UTC()
	if err = os.Link(path, filepath.Join(dir, "FindASO-"+now.Format("20060102T150405.000000000Z")+".dump")); err != nil {
		return err
	}
	return save(filepath.Join(root, "restore-verified-at"), now.Format(time.RFC3339))
}

func (db *localDB) restore(ctx context.Context, path string, want map[string]int64) (err error) {
	defer func() { err = errors.Join(err, db.stop()) }()
	if err = db.start(ctx, true); err != nil {
		return err
	}
	p, err := db.connect(ctx, "openaso", true)
	if err != nil {
		return err
	}
	defer p.Close()
	if _, err = p.Exec(ctx, "CREATE ROLE openaso NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE"); err != nil {
		return err
	}
	pass := filepath.Join(db.socket, "pgpass")
	if err = save(pass, "*:5432:openaso:postgres:"+db.admin); err != nil {
		return err
	}
	defer os.Remove(pass)
	if err = db.command(ctx, "pg_restore", "-w", "--exit-on-error", "-d", "openaso", path).Run(); err != nil {
		return fmt.Errorf("pg_restore: %w", err)
	}
	tx, err := p.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	got, err := counts(ctx, tx)
	if err != nil || !maps.Equal(want, got) {
		return errors.New("backup table counts differ")
	}
	if _, err = tx.Exec(ctx, "SET LOCAL ROLE openaso"); err != nil {
		return err
	}
	var safe bool
	err = tx.QueryRow(ctx, `SELECT has_table_privilege('public.river_job','SELECT') AND
 bool_and(has_table_privilege(t,'SELECT') AND has_table_privilege(t,'INSERT')
 AND NOT has_any_column_privilege(t,'UPDATE') AND NOT has_table_privilege(t,'DELETE,TRUNCATE'))
 FROM unnest(ARRAY['http_attempts','http_responses','search_results','app_versions','app_observations','search_receipts']) AS archive(t) WHERE to_regclass(t) IS NOT NULL`).Scan(&safe)
	if err != nil || !safe {
		return errors.New("unsafe restored permissions")
	}
	rows, err := tx.Query(ctx, "SELECT body_gzip, body_sha256 FROM http_responses")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var b, sum []byte
		if err = rows.Scan(&b, &sum); err != nil {
			return err
		}
		r, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = io.Copy(h, r)
		if errors.Join(err, r.Close()) != nil || !bytes.Equal(h.Sum(nil), sum) {
			return errors.New("damaged backup body")
		}
	}
	return rows.Err()
}
