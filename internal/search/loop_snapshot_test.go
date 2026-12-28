package search

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/catalog"
)

func TestLoopRankReplayAfterFreeze(t *testing.T) {
	ctx := t.Context()
	var db *pgxpool.Pool
	p := databaseSeeded(t, func(owner *pgxpool.Pool) { db = owner })
	s, err := New(p, detailClient{})
	check(t, err)
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "legacy"}, 1, `{"resultCount":1,"results":[{"trackId":91,"trackName":"cores","version":"1","description":"later"}]}`)
	// Model a pre-007 rank followed by replay of that receipt in the next intake.
	_, err = db.Exec(ctx, `UPDATE catalog_loop_inputs SET generation=2 WHERE kind='app';
 INSERT INTO catalog_loop_inputs(attempt_id,track_id,country,locale,generation,observed_at,kind)
 SELECT attempt_id,track_id,country,locale,1,observed_at,'rank' FROM catalog_loop_inputs WHERE kind='app'`)
	check(t, err)
	check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		for i, desc := range []string{"", "later"} {
			docs, _, err := catalog.LoopSources(ctx, tx, "BR", "pt-BR", int64(i+1), 0, 1)
			if err != nil {
				return err
			}
			if len(docs) != 1 || docs[0].Description != desc || docs[0].Title != "cores" {
				t.Fatalf("generation %d: %+v", i+1, docs)
			}
		}
		return nil
	}))
}

func TestLoopPausedSubtitleSharesParserCommit(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	var db *pgxpool.Pool
	p := databaseSeeded(t, func(owner *pgxpool.Pool) { db = owner })
	page := apple.ProductPage{ID: 91, Country: "BR", Locale: "pt-BR", Title: "cores", Link: "https://apps.apple.com/br/app/cores/id91"}
	var original int64
	check(t, pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		id, _, err := catalog.RequestLoopSubtitle(ctx, tx, page, "1", nil)
		if err != nil {
			return err
		}
		original = id
		a, err := archive.BeginSubtitle(ctx, tx, id, page.URL())
		if err != nil {
			return err
		}
		body := `<html lang="pt-BR"><link rel="canonical" href="` + page.URL() + `"><h1>cores</h1><p class="subtitle">now</p>`
		if err = archive.Save(ctx, tx, a, archive.Response{Status: 200, Body: []byte(body)}); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE subtitle_requests SET state='processing',attempt_id=$2,created_at=now()-interval '25 hours' WHERE id=$1", id, a)
		return err
	}))
	parser, err := p.Begin(ctx)
	check(t, err)
	defer parser.Rollback(context.Background())
	ok, err := catalog.ParseSubtitle(ctx, parser, original)
	check(t, err)
	if !ok {
		t.Fatal("parse failed")
	}
	var shared int64
	var created bool
	done := make(chan error, 1)
	go func() {
		done <- pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
			var e error
			shared, created, e = catalog.RequestSubtitle(ctx, tx, page, "1")
			return e
		})
	}()
	for {
		var blocked bool
		check(t, db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE datname=current_database() AND $1=ANY(pg_blocking_pids(pid)))", int32(parser.Conn().PgConn().PID())).Scan(&blocked))
		if blocked {
			break
		}
		select {
		case e := <-done:
			t.Fatal("expected parser wait", e)
		case <-time.After(5 * time.Millisecond):
		}
	}
	check(t, parser.Commit(ctx))
	check(t, <-done)
	if shared != original || created {
		t.Fatalf("new request %d instead of shared %d", shared, original)
	}
	assertDB(t, p, "SELECT count(*)=1 FROM subtitle_requests")
}
