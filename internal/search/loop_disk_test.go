package search

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"findaso/internal/apple"
	"findaso/internal/archive"
)

func TestLoopDiskChangesWhileWaiting(t *testing.T) {
	ctx, p := t.Context(), database(t)
	path := t.TempDir() + "/disk"
	t.Setenv("FINDASO_DISK_REPORT", path)
	healthy := func() { check(t, os.WriteFile(path, []byte("2097152"), 0600)) }
	low := func() { check(t, os.WriteFile(path, []byte("1047552"), 0600)) }
	healthy()
	// Force the disk report to change exactly as a connection becomes free.
	cfg := p.Config()
	cfg.BeforeAcquire = func(context.Context, *pgx.Conn) bool { low(); return true }
	waiting, err := pgxpool.NewWithConfig(ctx, cfg)
	check(t, err)
	defer waiting.Close()
	err = writeLoopPage(ctx, waiting, func(pgx.Tx) error {
		t.Fatal("page started with low space after acquiring connection")
		return nil
	})
	if !errors.Is(err, errLoopDisk) {
		t.Fatal(err)
	}
	healthy()
	err = writeLoopPage(ctx, p, func(tx pgx.Tx) error {
		_, _, err := syncLoopPage(ctx, tx, 1)
		low()
		return err
	})
	if !errors.Is(err, errLoopDisk) {
		t.Fatal(err)
	}
	assertDB(t, p, "SELECT bool_and(NOT done AND ceiling IS NULL) FROM loop_backfill")
}

func TestLoopDiskBackfill(t *testing.T) {
	ctx, s := t.Context(), detailService(t, 0)
	p := s.pool
	trackedSearch(t, s, apple.Query{Country: "BR", Term: "one"}, 1, detailBody(detailIDs(2), "1"))
	check(t, pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		_, _, err := syncLoopPage(ctx, tx, 1)
		return err
	}))
	switchLoop(t, p, true)
	path := t.TempDir() + "/disk"
	t.Setenv("FINDASO_DISK_REPORT", path)
	for _, report := range []string{"missing", "1047552", "broken", "stale"} {
		t.Run(report, func(t *testing.T) {
			if report == "stale" {
				check(t, os.WriteFile(path, []byte("2097152"), 0600))
				old := time.Now().Add(-2 * time.Minute)
				check(t, os.Chtimes(path, old, old))
			} else if report != "missing" {
				check(t, os.WriteFile(path, []byte(report), 0600))
			}
			busy, err := s.loopTick(ctx)
			check(t, err)
			if busy {
				t.Fatal("scheduler kept working during disk pause")
			}
			if progress, err := SyncLoop(ctx, p, 10); !errors.Is(err, errLoopDisk) || progress.Pages != 0 {
				t.Fatal(progress, err)
			}
			assertDB(t, p, "SELECT after_track=1 AND NOT done FROM loop_backfill WHERE kind='apps'")
			assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM loop_rounds)")
		})
	}
	check(t, os.WriteFile(path, []byte("1048576"), 0600))
	_, err := s.loopTick(ctx)
	check(t, err)
	assertDB(t, p, "SELECT after_track=2 AND done FROM loop_backfill WHERE kind='apps'")
	loopSynced(t, p)
	assertDB(t, p, "SELECT count(*)=2 FROM catalog_loop_inputs")
}

func TestLoopDiskPauseAndResume(t *testing.T) {
	ctx, s := t.Context(), detailService(t, 0)
	p := s.pool
	loopSynced(t, p)
	switchLoop(t, p, true)
	ticket, err := s.Start(ctx, apple.Query{Country: "BR", Term: "one"}, Options{})
	check(t, err)
	req, _, err := s.begin(ctx, ticket.RunID)
	check(t, err)

	// The request was admitted before the report fell to 1023 MiB.
	path := t.TempDir() + "/disk"
	t.Setenv("FINDASO_DISK_REPORT", path)
	check(t, os.WriteFile(path, []byte("1047552"), 0600))
	rec := archive.Response{ReceivedAt: time.Now(), Status: 200, Body: []byte(detailBody([]int64{12}, "1"))}
	for range 2 {
		_, err = s.save(ctx, ticket.RunID, req, rec, false, 0)
		check(t, err)
	}
	assertDB(t, p, "SELECT count(*)=1 FROM http_responses")
	assertDB(t, p, "SELECT count(*)=1 FROM river_job WHERE queue='parse'")
	check(t, s.Process(ctx, ticket.RunID))
	check(t, s.Process(ctx, ticket.RunID))
	assertDB(t, p, "SELECT count(*)=1 FROM search_results")
	_, err = s.loopTick(ctx)
	check(t, err)
	if _, err = AdvanceLoop(ctx, p, "BR", "", 10, 100); !errors.Is(err, errLoopDisk) {
		t.Fatal(err)
	}
	assertDB(t, p, "SELECT count(*)=1 AND bool_and(indexed_at IS NULL) FROM loop_detail_events")
	assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM loop_rounds) AND NOT EXISTS(SELECT FROM loop_candidates)")
	status, err := LoopProgress(ctx, p, "BR", "pt-BR")
	check(t, err)
	if !status.Enabled || status.Round != 0 {
		t.Fatal(status)
	}
	switchLoop(t, p, false)

	// Stage part of a page, then interrupt before both dispatch and generation.
	check(t, os.WriteFile(path, []byte("2097152"), 0600))
	switchLoop(t, p, true)
	details(t, s)
	first, err := AdvanceLoop(ctx, p, "BR", "", 4, 2)
	check(t, err)
	var cursor string
	check(t, p.QueryRow(ctx, "SELECT cursor FROM loop_rounds WHERE id=$1", first.Round).Scan(&cursor))
	check(t, os.WriteFile(path, []byte("1047552"), 0600))
	_, err = s.loopTick(ctx)
	check(t, err)
	if _, err = s.dispatchLoop(ctx); !errors.Is(err, errLoopDisk) {
		t.Fatal(err)
	}
	if _, err = s.prepareLoop(ctx); !errors.Is(err, errLoopDisk) {
		t.Fatal(err)
	}
	if _, err = AdvanceLoop(ctx, p, "BR", "", 10, 100); !errors.Is(err, errLoopDisk) {
		t.Fatal(err)
	}
	paused, err := ReadLoop(ctx, p, "BR", "", 0, 10)
	check(t, err)
	if paused.Revision != first.Revision || paused.Counts["ready"] != 2 {
		t.Fatal(paused)
	}
	assertDB(t, p, "SELECT cursor<>'' AND cursor=$2 FROM loop_rounds WHERE id=$1", first.Round, cursor)
	assertDB(t, p, "SELECT NOT EXISTS(SELECT FROM loop_requests)")
	check(t, os.WriteFile(path, []byte("2097152"), 0600))
	_, err = s.loopTick(ctx)
	check(t, err)
	assertDB(t, p, "SELECT count(*)=3 FROM loop_candidates WHERE round_id=$1 AND depth=1", first.Round)
	assertDB(t, p, "SELECT count(*)=1 FROM loop_requests")
}
