package search

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"

	"findaso/internal/apple"
)

var (
	ErrReceiptID       = errors.New("invalid one-off search request ID")
	ErrReceiptConflict = errors.New("search request ID already used with other parameters")
	receiptID          = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
)

type Receipt struct {
	Found   bool   `json:"found"`
	Term    string `json:"term,omitempty"`
	Country string `json:"country,omitempty"`
	Locale  string `json:"locale,omitempty"`
	Lookup  bool   `json:"lookup"`
	RunID   int64  `json:"run_id,omitempty"`
}

const receiptSQL = `SELECT a.term,w.country,w.locale,a.requested_lookup,a.run_id,
    a.auto_lookup,a.watch_id,a.source,a.reuse_until
    FROM search_receipts a JOIN search_watches w ON w.id=a.watch_id WHERE request_id=$1`

func readReceipt(row pgx.Row) (Receipt, Ticket, error) {
	var r Receipt
	var t Ticket
	var until *time.Time
	err := row.Scan(&r.Term, &r.Country, &r.Locale, &r.Lookup, &r.RunID, &t.AutoLookup, &t.WatchID, &t.Source, &until)
	if errors.Is(err, pgx.ErrNoRows) {
		return Receipt{}, Ticket{}, nil
	}
	if err != nil {
		return Receipt{}, Ticket{}, err
	}
	r.Found = true
	t.RunID, t.RequestedLookup = r.RunID, r.Lookup
	if until != nil {
		t.ReuseUntil = until.UTC()
	}
	return r, t, nil
}

func (s *Service) SearchReceipt(ctx context.Context, id string) (Receipt, error) {
	if !receiptID.MatchString(id) {
		return Receipt{}, ErrReceiptID
	}
	r, _, err := readReceipt(s.pool.QueryRow(ctx, receiptSQL, id))
	return r, err
}

// Lock before touching watches. A retry can arrive before the first HTTP
// request finishes committing, even if its preceding receipt GET missed it.
func priorTicket(ctx context.Context, tx pgx.Tx, q apple.Query, opts Options) (Ticket, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('search-receipt:' || $1::text,0))`, opts.RequestID); err != nil {
		return Ticket{}, err
	}
	r, t, err := readReceipt(tx.QueryRow(ctx, receiptSQL, opts.RequestID))
	if err != nil || !r.Found {
		return Ticket{}, err
	}
	if r.Term != q.Term || r.Country != q.Country || r.Locale != q.Locale || r.Lookup != opts.Lookup {
		return Ticket{}, ErrReceiptConflict
	}
	return t, nil
}

func recordReceipt(ctx context.Context, tx pgx.Tx, id, term string, t Ticket) error {
	var until *time.Time
	if !t.ReuseUntil.IsZero() {
		until = &t.ReuseUntil
	}
	_, err := tx.Exec(ctx, `INSERT INTO search_receipts(request_id,term,watch_id,run_id,requested_lookup,auto_lookup,source,reuse_until)
	VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, term, t.WatchID, t.RunID, t.RequestedLookup, t.AutoLookup, t.Source, until)
	return err
}
