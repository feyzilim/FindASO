package search

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"
)

// Candidate generation only. Never use this spelling for storage, Search or Ads.
func loose(term string) string {
	return norm.NFC.String(strings.Map(func(r rune) rune {
		switch {
		case r == 'ı':
			return 'i'
		case r == 'ـ' || unicode.Is(unicode.Mn, r) && (r <= 0x036f || r >= 0x064b && r <= 0x065f):
			return -1
		case r >= 0x30a1 && r <= 0x30f6:
			return r - 0x60
		}
		return r
	}, norm.NFD.String(term)))
}

// Share a small deletion index for nearby spellings. Verify actual edit
// distance separately so two independent edits never qualify.
func signatures(term string) []string {
	keys := []string{loose(term)}
	r := []rune(term)
	if len(r) >= 5 && len(r) <= 40 {
		keys = append(keys, term)
		for i := range r {
			keys = append(keys, string(r[:i])+string(r[i+1:]))
		}
	}
	slices.Sort(keys)
	return slices.Compact(keys)
}
func nearby(a, b string) bool {
	if a == b || a == "" || b == "" {
		return false
	}
	if loose(a) == loose(b) {
		return true
	}
	x, y := []rune(a), []rune(b)
	if len(x) < len(y) {
		x, y = y, x
	}
	if len(y) < 5 || len(x) > 40 || len(x) > len(y)+1 {
		return false
	}
	for i := range y {
		if x[i] == y[i] {
			continue
		}
		if len(x) > len(y) {
			return slices.Equal(x[i+1:], y[i:])
		}
		return slices.Equal(x[i+1:], y[i+1:]) ||
			i+1 < len(y) && x[i] == y[i+1] && x[i+1] == y[i] && slices.Equal(x[i+2:], y[i+2:])
	}
	return true
}

func overlap(x, y []int64) bool {
	if len(x) != 10 || len(y) != 10 {
		return false
	}
	n, top := 0, 0
	for i, id := range x {
		if j := slices.Index(y, id); j >= 0 {
			n++
			if i < 3 && j < 3 {
				top++
			}
		}
	}
	return n >= 8 && top >= 2
}

// Each side contributes at most one complete sample per UTC day. Use the
// nearest pair (within one hour) on each of the three latest comparable days.
func (m measurement) variants(ctx context.Context, tx pgx.Tx) ([]string, error) {
	term := words(m.term, m.locale)
	ids := make([]int64, 0, 10)
	for _, a := range m.rivals[:min(10, len(m.rivals))] {
		if slices.Contains(ids, a.ID) {
			return nil, nil
		}
		ids = append(ids, a.ID)
	}
	if len(ids) != 10 || term == "" || len(term) > 1024 {
		return nil, nil
	}
	keys := signatures(term)
	inserted, err := tx.Exec(ctx, `INSERT INTO difficulty_samples(run_id,country,locale,term,observed_at,signatures,apps)
        VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, m.id, m.country, m.locale, term, m.at, keys, ids)
	if err != nil {
		return nil, err
	}
	// A slow parser or a delayed response can arrive out of order. Only a
	// newly indexed sample can invalidate a later spelling comparison.
	if inserted.RowsAffected() == 1 {
		_, err = tx.Exec(ctx, `INSERT INTO difficulty_pending(run_id)
            SELECT run_id FROM difficulty_samples WHERE country=$1 AND locale=$2
            AND signatures && $3 AND observed_at BETWEEN $4::timestamptz AND $4::timestamptz+interval '90 days'
            AND run_id<>$5 ORDER BY run_id ON CONFLICT DO NOTHING`, m.country, m.locale, keys, m.at, m.id)
		if err != nil {
			return nil, err
		}
	}
	rows, err := tx.Query(ctx, `WITH pairs AS (
        SELECT DISTINCT ON (b.term,day) b.term, (a.observed_at AT TIME ZONE 'UTC')::date AS day,
            a.apps AS x,b.apps AS y
        FROM difficulty_samples a JOIN difficulty_samples b ON b.country=a.country AND b.locale=a.locale
          AND b.signatures && $5 AND b.term<>a.term
          AND b.observed_at BETWEEN a.observed_at-interval '1 hour' AND a.observed_at+interval '1 hour'
          AND (a.observed_at AT TIME ZONE 'UTC')::date=(b.observed_at AT TIME ZONE 'UTC')::date
        WHERE a.country=$1 AND a.locale=$2 AND a.term=$3 AND a.observed_at BETWEEN $4::timestamptz-interval '90 days' AND $4
          AND b.observed_at<=$4
        ORDER BY b.term,day DESC,abs(extract(epoch FROM a.observed_at-b.observed_at)),a.run_id DESC,b.run_id DESC
    ) SELECT term,day,x,y FROM pairs ORDER BY term,day DESC`, m.country, m.locale, term, m.at, keys)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var accepted []string
	var previous string
	count, passed := 0, 0
	for rows.Next() {
		var v string
		var day time.Time
		var x, y []int64
		if err := rows.Scan(&v, &day, &x, &y); err != nil {
			return nil, err
		}
		if previous != v {
			previous, count, passed = v, 0, 0
		}
		count++
		if count <= 3 && overlap(x, y) {
			passed++
		}
		if count == 3 && passed == 3 && nearby(term, v) {
			accepted = append(accepted, v)
		}
	}
	return accepted, rows.Err()
}
