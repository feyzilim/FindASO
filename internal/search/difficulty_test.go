package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"math"
	"os"
	"testing"
	"time"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/catalog"
	"github.com/jackc/pgx/v5"
)

func TestDifficultyMatching(t *testing.T) {
	for _, tc := range []struct {
		q, title, sub string
		want          float64
	}{
		{"ia", "galeria", "", 0}, {"galeria", "✨ Galeria", "", 100}, {"galeria", "GALERİA: demo", "", 95},
		{"galeria", "sua galeria", "", 85}, {"galeria", "x", "galeria online", 75}, {"galeria", "x", "sua galeria", 65},
		{"galeria ia", "ia", "galeria", 50}, {"galeria ia ia", "galeria", "", 17.5},
		{"カメラ", "ｶﾒﾗの写真", "", 95}, {"車", "電車", "", 0}, {"i", "İ", "", 100}, {"ı", "I", "", 100},
		{"industry", "ındustry", "", 0}, {"fotografo", "fotógrafo", "", 0}, {"إملاء", "املاء", "", 0},
	} {
		m, _ := metadata(words(tc.q, "tr"), words(tc.title, "tr"), words(tc.sub, "tr"))
		if m != tc.want {
			t.Error(tc, m)
		}
	}
	for _, v := range [][2]string{{"industry", "ındustry"}, {"fotografo", "fotógrafo"}, {"إملاء", "املاء"}, {"カメラ", "かめら"}, {"industry", "indutsry"}} {
		if !nearby(v[0], v[1]) {
			t.Error(v)
		}
	}
	if nearby("a", "b") || nearby("abcde", "axcdy") {
		t.Fatal("false variant")
	}
	a := contender{Name: "industry"}
	a.measure("ındustry", "tr", []string{"industry"})
	if a.M != 80 || a.Variant == "" {
		t.Fatal(a)
	}
}

func TestDifficultyScores(t *testing.T) {
	n, stars := int64(0), 5.
	if strength(nil, &stars) != nil || *strength(&n, &stars) != 0 {
		t.Fatal("missing ratings")
	}
	n = 11
	if math.Round(*competition(95, *strength(&n, nil))) != 62 {
		t.Fatal("prefix")
	}
	if math.Round(*competition(95, 20)) != 61 || *competition(0, 90) != 27 {
		t.Fatal("interaction")
	}
	rivals := make([]contender, 11)
	for i := range rivals {
		rivals[i] = contender{ID: int64(i + 1), Name: "Other", Count: &n}
	}
	rivals[0].Name = "Gallery"
	a := analyze("gallery", "en-US", rivals, nil)
	if a.Signal != "name" || *a.Max <= *a.Difficulty || *a.First <= *a.Difficulty || a.Covered != 1 || a.Without[1].First == nil || *a.Without[1].First >= *a.First {
		t.Fatal(a)
	}
	empty := ""
	for i := range rivals {
		rivals[i].Subtitle = &empty
	}
	rivals[0].Name = "none"
	a = analyze("gallery", "en-US", rivals, nil)
	if a.Signal != "gap" || *a.Max != *a.Difficulty {
		t.Fatal(a)
	}
	rivals[4].Count = nil
	if analyze("gallery", "en-US", rivals, nil).Difficulty != nil {
		t.Fatal("missing count")
	}
	rivals[4] = rivals[3]
	if analyze("gallery", "en-US", rivals, nil).First != nil {
		t.Fatal("duplicate")
	}
	if analyze("gallery", "en-US", rivals[:3], nil).Difficulty != nil {
		t.Fatal("short")
	}
	for i := range rivals {
		v := float64(i * 10)
		rivals[i] = contender{ID: int64(i + 5), C: &v, MaxC: &v}
	}
	s := aggregate(rivals)
	if *s.Difficulty != 30 || *s.First != 20 {
		t.Fatal(s)
	}
}

type productMock struct {
	fetchFunc
	product func() (apple.Response, error)
}

func (f productMock) Product(context.Context, apple.ProductPage) (apple.Response, error) {
	return f.product()
}

func TestDifficultyLifecycle(t *testing.T) {
	ctx := t.Context()
	pool := database(t)
	const link = "https://apps.apple.com/br/app/app/id1"
	const html = `<html lang="pt-BR"><link rel="canonical" href="` + link + `"><h1>Other</h1><p class="subtitle">galeria online</p>`
	fixture := []map[string]any{}
	for i := 1; i <= 11; i++ {
		app := map[string]any{"trackId": i, "trackName": "Galeria online", "userRatingCount": 100, "version": "1", "trackViewUrl": fmt.Sprintf("https://apps.apple.com/br/app/app/id%d", i)}
		if i == 1 || i == 11 {
			app["trackName"] = "Other"
		}
		fixture = append(fixture, app)
	}
	raw, err := json.Marshal(map[string]any{"resultCount": 11, "results": fixture})
	check(t, err)
	calls := 0
	svc, err := New(pool, productMock{func(context.Context, apple.Query) (apple.Response, error) {
		return apple.Response{Status: 200, Body: raw}, nil
	}, func() (apple.Response, error) {
		calls++
		if calls == 1 {
			return apple.Response{Status: 429, Body: []byte("wait")}, nil
		}
		return apple.Response{Status: 200, Body: []byte(html)}, nil
	}})
	check(t, err)
	reset := func() { _, err := pool.Exec(ctx, "UPDATE apple_budget SET next_at=now()"); check(t, err) }
	start := func(term string) int64 {
		reset()
		ticket, err := svc.Start(ctx, apple.Query{Term: term, Country: "BR"}, Options{})
		check(t, err)
		_, err = svc.fetch(ctx, ticket.RunID)
		check(t, err)
		check(t, svc.Process(ctx, ticket.RunID))
		check(t, svc.scoreNext(ctx))
		return ticket.RunID
	}
	id := start("galeria")
	second := start("online")
	if calls != 0 {
		t.Fatal("automatic product fetch")
	}
	assertDB(t, pool, `SELECT count(*)=2 AND bool_and(evidence->>'covered'='9') FROM search_difficulty`)
	for _, run := range []int64{id, id, second} {
		_, err = svc.Subtitles(ctx, run)
		check(t, err)
	}
	assertDB(t, pool, `SELECT count(*)=1 AND min(track_id)=1 FROM subtitle_requests`)
	assertDB(t, pool, `SELECT count(*)=2 FROM search_subtitles`)
	reset()
	delay, err := svc.fetchSubtitle(ctx, 1)
	check(t, err)
	if delay < time.Minute {
		t.Fatal(delay)
	}
	assertDB(t, pool, "SELECT next_at>now()+interval '50 seconds' FROM apple_budget")
	reset()
	_, err = pool.Exec(ctx, "UPDATE subtitle_requests SET retry_at=now()")
	check(t, err)
	_, err = svc.fetchSubtitle(ctx, 1)
	check(t, err)
	_, err = pool.Exec(ctx, "DELETE FROM river_job WHERE kind='product_subtitle'")
	check(t, err)
	check(t, svc.repairSubtitles(ctx))
	assertDB(t, pool, `SELECT count(*)=1 AND bool_and(queue='parse') FROM river_job WHERE kind='product_subtitle'`)
	_, err = svc.fetchSubtitle(ctx, 1)
	check(t, err)
	// Hold a product write open while a scorer tries to consume a marker.
	_, err = pool.Exec(ctx, "INSERT INTO difficulty_pending(run_id) VALUES ($1)", id)
	check(t, err)
	check(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		ok, err := catalog.ParseSubtitle(ctx, tx, 1)
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		if err = rescoreSubtitles(ctx, tx, 0, 1); err != nil {
			return err
		}
		if err = svc.scoreNext(ctx); err != pgx.ErrNoRows {
			t.Fatal("scorer consumed uncommitted updates", err)
		}
		return nil
	}))
	check(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := rescoreSubtitles(ctx, tx, id, 0); err != nil {
			return err
		}
		// Only the other run can be scored until this link commits.
		check(t, svc.scoreNext(ctx))
		assertDB(t, pool, "SELECT count(*)=1 AND min(run_id)=$1 FROM difficulty_pending", id)
		return nil
	}))
	check(t, svc.parseSubtitle(ctx, 1))
	check(t, svc.scoreNext(ctx))
	check(t, svc.Process(ctx, id))
	check(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return recordDifficulty(ctx, tx, id) }))
	assertDB(t, pool, "SELECT count(*)=4 AND count(*) FILTER (WHERE evidence->>'covered'='10')=2 FROM search_difficulty")
	assertDB(t, pool, "SELECT count(*)=2 FROM http_attempts a JOIN http_responses h ON h.attempt_id=a.id WHERE a.subtitle_id=1")
	var buf bytes.Buffer
	check(t, Results(ctx, pool, &buf, id))
	var detail struct {
		Score *int `json:"difficulty_score"`
	}
	check(t, json.Unmarshal(buf.Bytes(), &detail))
	// Nine title prefixes and one verified subtitle. The eleventh result
	// belongs only to personal estimates, never the public keyword score.
	count := int64(100)
	g := *strength(&count, nil)
	expected := int(math.Round((9**competition(95, g) + *competition(75, g)) / 10))
	if detail.Score == nil || *detail.Score != expected {
		t.Fatalf("detail score %v, expected %d", detail, expected)
	}
	if !bytes.Contains(buf.Bytes(), []byte("subtitle_start")) || calls != 2 {
		t.Fatal(buf.String(), calls)
	}
	buf.Reset()
	check(t, List(ctx, pool, &buf))
	if !bytes.Contains(buf.Bytes(), []byte(fmt.Sprintf("\"difficulty_score\":%d", expected))) || !bytes.Contains(buf.Bytes(), []byte("top1_difficulty")) {
		t.Fatal(buf.String())
	}
	assertDB(t, pool, `SELECT count(*)=2 FROM difficulty_samples`)
	validation, err := os.ReadFile("testdata/difficulty-validation.sql")
	check(t, err)
	// psql quotes the two variables for CLI users. Use bound parameters
	// for the same query when running it directly through pgx.
	validation = bytes.ReplaceAll(validation, []byte(":'country'"), []byte("$1"))
	validation = bytes.ReplaceAll(validation, []byte(":'locale'"), []byte("$2"))
	for _, market := range [][2]string{{"US", "pt-BR"}, {"BR", "en-GB"}} {
		tag, err := pool.Exec(ctx, string(validation), market[0], market[1])
		check(t, err)
		if tag.RowsAffected() != 0 {
			t.Fatal("unexpected comparison outside selected market", market)
		}
	}
	tag, err := pool.Exec(ctx, string(validation), "br", "pt-BR")
	check(t, err)
	if tag.RowsAffected() == 0 {
		t.Fatal("missing comparison cohorts")
	}
	for _, key := range []string{"-difficulty_score", "difficulty_score", "-difficulty", "top1_difficulty", "-opportunity"} {
		check(t, svc.SortedDiscoveryHistoryPage(ctx, Discovery{TrackID: 1, Country: "BR", Locale: "pt-BR", Limit: 10}, 0, 0, key, &buf))
	}
}

func TestDifficultyEvidence(t *testing.T) {
	ctx := t.Context()
	svc, err := New(database(t), nil)
	check(t, err)
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for day := range 4 {
		for i, term := range []string{"ındustry", "industry"} {
			ticket, err := svc.Start(ctx, apple.Query{Term: fmt.Sprintf("fixture%d%d", day, i), Country: "TR"}, Options{})
			check(t, err)
			m := measurement{id: ticket.RunID, term: term, country: "TR", locale: "tr", at: start.Add(time.Duration(day)*24*time.Hour + time.Duration(i)*time.Minute)}
			for id := int64(1); id <= 10; id++ {
				m.rivals = append(m.rivals, contender{ID: id})
			}
			if day == 3 && i == 0 {
				m.rivals[0].ID = 22
				m.rivals[1].ID = 21
			}
			check(t, pgx.BeginFunc(ctx, svc.pool, func(tx pgx.Tx) error {
				v, err := m.variants(ctx, tx)
				if err == nil && (len(v) > 0) != (day == 2 && i == 1 || day == 3 && i == 0) {
					t.Fatalf("day %d spelling %s: %v", day, term, v)
				}
				return err
			}))
		}
	}
}

func TestDifficultyUpgrade(t *testing.T) {
	ctx := t.Context()
	var owner *pgxpool.Pool
	pool := databaseSeeded(t, func(db *pgxpool.Pool) {
		owner = db
		seedDiscoverySchema(t, db, "023_search_list_visibility.sql")
		_, err := db.Exec(ctx, `
            INSERT INTO apple_storefront_locales VALUES ('US','USA','United States','en-US',true,'en_us',current_date);
            INSERT INTO search_watches(term,country,language,result_limit,interval_seconds,active,keyword_key,locale)
            VALUES ('empty','US','en_us',200,0,false,'empty','en-US');
            INSERT INTO search_runs(watch_id,scheduled_at,language,result_limit) VALUES(1,now(),'en_us',200);
            INSERT INTO http_attempts(run_id,url) VALUES (1,'test');
            INSERT INTO http_responses(attempt_id,received_at,status,content_type,body_gzip,body_sha256,error_message)
            VALUES (1,now()-interval '2 days',200,'application/json','x',decode(repeat('00',32),'hex'),'');
            UPDATE search_runs SET attempt_id=1,state='done',result_count=0;
            INSERT INTO search_runs(watch_id,scheduled_at,language,result_limit) VALUES(1,now()-interval '1 day','en_us',200);
            INSERT INTO http_attempts(run_id,url) VALUES (2,'test');
            INSERT INTO http_responses(attempt_id,received_at,status,content_type,body_gzip,body_sha256,error_message)
            VALUES (2,now()-interval '3 days',200,'application/json','x',decode(repeat('00',32),'hex'),'');
            UPDATE search_runs SET attempt_id=2,state='done',result_count=0 WHERE id=2;`)
		check(t, err)
	})
	svc, err := New(pool, productMock{})
	check(t, err)
	check(t, svc.scoreNext(ctx))
	assertDB(t, pool, "SELECT count(*)=1 AND min(run_id)=2 AND bool_and(difficulty IS NULL) FROM search_difficulty")
	if _, err = svc.Subtitles(ctx, 1); err != ErrSubtitleWindow {
		t.Fatal(err)
	}
	assertDB(t, pool, "SELECT count(*)=2 FROM http_attempts")
	check(t, svc.scoreNext(ctx))
	// A late parse indexes an earlier sample after the newer one.
	now := time.Now().UTC()
	m := measurement{id: 1, term: "industry", country: "US", locale: "en-US", at: now}
	for i := range 10 {
		m.rivals = append(m.rivals, contender{ID: int64(i + 1)})
	}
	for range 2 {
		check(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { _, err := m.variants(ctx, tx); return err }))
		m.id = 2
		m.term = "ındustry"
		m.at = now.Add(-time.Minute)
	}
	assertDB(t, pool, "SELECT count(*)=1 AND min(run_id)=1 FROM difficulty_pending")
	// Hold a writer lock so a score step times out after claiming the marker.
	lock, err := owner.Begin(ctx)
	check(t, err)
	defer lock.Rollback(ctx)
	_, err = lock.Exec(ctx, "LOCK TABLE search_difficulty IN SHARE MODE")
	check(t, err)
	step, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if err = svc.scoreNext(step); err == nil || step.Err() != context.DeadlineExceeded {
		t.Fatal(err)
	}
	check(t, lock.Rollback(ctx))
	assertDB(t, pool, "SELECT due_at>now()+interval '4 minutes' FROM difficulty_pending WHERE run_id=1")
}

func TestDifficultyLateSubtitle(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	pool := database(t)
	var first, latest catalog.PageAttempt
	check(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		id, _, err := catalog.RequestSubtitle(ctx, tx, apple.ProductPage{ID: 1, Country: "BR", Locale: "pt-BR", Title: "App", Link: "https://apps.apple.com/br/app/app/id1"}, "1")
		if err != nil {
			return err
		}
		_, err = first.Begin(ctx, tx, id)
		return err
	}))
	tx, err := pool.Begin(ctx)
	check(t, err)
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, "UPDATE subtitle_requests SET retry_at=now();UPDATE apple_budget SET next_at=now()")
	check(t, err)
	_, err = latest.Begin(ctx, tx, 1)
	check(t, err)
	if latest.Attempt == 0 || latest.Attempt == first.Attempt {
		t.Fatal(latest)
	}
	waiting := make(chan error, 1)
	go func() {
		waiting <- pgx.BeginFunc(ctx, pool, func(other pgx.Tx) error {
			parse, _, err := first.Save(ctx, other, 1, archive.Response{Status: 200, Body: []byte("late")}, false, 0)
			if parse {
				return fmt.Errorf("late response replaced the newer attempt")
			}
			return err
		})
	}()
	for {
		var blocked bool
		check(t, pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE datname=current_database() AND $1=ANY(pg_blocking_pids(pid)))", int32(tx.Conn().PgConn().PID())).Scan(&blocked))
		if blocked {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	check(t, tx.Commit(ctx))
	check(t, <-waiting)
	assertDB(t, pool, "SELECT state='queued' AND attempt_id IS NULL FROM subtitle_requests WHERE id=1")
	assertDB(t, pool, "SELECT count(*)=1 FROM http_responses WHERE attempt_id=$1", first.Attempt)
}

func TestDifficultyScoreUpgrade(t *testing.T) {
	ctx := t.Context()
	pool := databaseSeeded(t, func(owner *pgxpool.Pool) {
		seedDiscoverySchema(t, owner, "024_search_difficulty.sql")
		_, err := owner.Exec(ctx, `
        INSERT INTO apple_storefront_locales VALUES ('US','USA','United States','en-US',true,'en_us',current_date);
        INSERT INTO search_watches(term,country,language,result_limit,interval_seconds,active,keyword_key,locale)
        VALUES ('book','US','en_us',200,0,false,'book','en-US');
        INSERT INTO search_runs(watch_id,scheduled_at,language,result_limit) VALUES(1,now(),'en_us',200);
        INSERT INTO search_difficulty(run_id,formula,difficulty,difficulty_max,evidence)
        SELECT 1,2,0,41,jsonb_build_object('rivals',jsonb_agg(jsonb_build_object(
            'track_id',i,'competition',CASE WHEN i=11 THEN 100 WHEN i=1 THEN 65 ELSE 0 END,
            'competition_max',80) ORDER BY i)) FROM generate_series(1,11) i;`)
		check(t, err)
	})
	// Average 6.5 rounds to 7. Existing bounds and evidence remain intact.
	assertDB(t, pool, `SELECT difficulty_score=7 AND difficulty=0 AND difficulty_max=41
        AND jsonb_array_length(evidence->'rivals')=11 FROM search_difficulty WHERE run_id=1`)
	_, err := pool.Exec(ctx, `INSERT INTO search_difficulty(run_id,formula,difficulty,difficulty_max,evidence)
        SELECT 1,2,0,100,jsonb_build_object('rivals',jsonb_agg(jsonb_build_object(
            'track_id',CASE WHEN kind='duplicate' THEN 1 ELSE i END,
            'competition',CASE WHEN kind='missing' AND i=10 THEN NULL WHEN kind='high' THEN 100 ELSE 0 END) ORDER BY i))
        FROM unnest(ARRAY['zero','high','duplicate','missing','short']) kind
        CROSS JOIN generate_series(1,10) i WHERE kind<>'short' OR i<10 GROUP BY kind`)
	check(t, err)
	assertDB(t, pool, `SELECT count(*)=6 AND count(difficulty_score)=3 AND min(difficulty_score)=0
        AND max(difficulty_score)=100 FROM search_difficulty`)
}
