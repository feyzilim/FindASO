package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CommandDB permits a command to run alone or under a receipt transaction.
// pgx uses savepoints for nested Begin. Never hold it across elicitation.
type CommandDB interface {
	Begin(context.Context) (pgx.Tx, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

type Operation struct {
	ID        string          `json:"operation_id"`
	RequestID string          `json:"request_id"`
	Tool      string          `json:"tool"`
	Scope     json.RawMessage `json:"scope"`
	Created   time.Time       `json:"created_at"`
	Planning  string          `json:"planning,omitempty"`
	Planned   *time.Time      `json:"planned_at,omitempty"`
	digest    []byte
}

var ErrConflict = errors.New("request_id_conflict")

func Receipt(ctx context.Context, db CommandDB, id string, byRequest bool, digest []byte) (Operation, error) {
	var op Operation
	key := "id"
	if byRequest {
		key = "request_id"
	}
	err := db.QueryRow(ctx, `SELECT id::text,request_id::text,tool,digest,scope,created_at,coalesce(planning,''),planned_at FROM mcp_operations WHERE `+key+`=$1`, id).Scan(&op.ID, &op.RequestID, &op.Tool, &op.digest, &op.Scope, &op.Created, &op.Planning, &op.Planned)
	if err == nil && digest != nil && !bytes.Equal(op.digest, digest) {
		return Operation{}, ErrConflict
	}
	return op, err
}

func Accept(ctx context.Context, p *pgxpool.Pool, request, tool string, digest []byte, scope any, apply func(pgx.Tx, string) error) (string, error) {
	var id string
	err := pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO mcp_operations(request_id,tool,digest,scope)
 VALUES($1,$2,$3,$4) ON CONFLICT(request_id) DO NOTHING RETURNING id::text`, request, tool, digest, scope).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			prior, e := Receipt(ctx, tx, request, true, digest)
			id = prior.ID
			return e
		}
		if err != nil {
			return err
		}
		return apply(tx, id)
	})
	return id, err
}

func Link(ctx context.Context, tx pgx.Tx, id, kind string, target, app int64, source string) error {
	_, err := tx.Exec(ctx, `INSERT INTO mcp_operation_items(operation_id,kind,target,app_id,source)
 VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, id, kind, target, app, source)
	return err
}

type Progress struct {
	Total     int `json:"total"`
	Pending   int `json:"pending"`
	Failed    int `json:"failed"`
	Cancelled int `json:"cancelled"`
	Missing   int `json:"missing_scores"`
}
type Item struct {
	Kind   string `json:"kind"`
	Target int64  `json:"target"`
	App    int64  `json:"app_id"`
	Source string `json:"source"`
	State  string `json:"state"`
}

func OperationPage(ctx context.Context, p *pgxpool.Pool, id string, opportunity bool, size, offset int) (Progress, []Item, error) {
	var v Progress
	items := []Item{}
	// Only IDs attached at acceptance or by that specific planning round.
	e := p.QueryRow(ctx, `WITH linked AS MATERIALIZED (
 SELECT i.*,coalesce(s.state,l.state,a.state,b.state,sub.state,'done') AS state,
 CASE WHEN ($2 AND i.kind='search') THEN
 EXISTS(SELECT FROM search_subtitles f JOIN subtitle_requests q ON q.id=f.request_id WHERE f.run_id=i.target AND q.state IN ('processing','queued')) OR
 EXISTS(SELECT FROM difficulty_pending WHERE run_id=i.target) ELSE false END scoring,
 $2 AND s.state='done' AND NOT EXISTS(SELECT FROM search_difficulty WHERE run_id=s.id) AS missing
 FROM mcp_operation_items i
 LEFT JOIN search_runs s ON i.kind='search' AND s.id=i.target
 LEFT JOIN lookup_runs l ON i.kind='lookup' AND l.id=i.target
 LEFT JOIN discovery_ai_runs a ON i.kind='ai' AND a.id=i.target
 LEFT JOIN subtitle_requests sub ON i.kind='subtitles' AND sub.id=i.target
 LEFT JOIN ads_runs b ON i.kind='ads' AND b.id=i.target
 WHERE i.operation_id=$1
 )
 SELECT count(*),count(*) FILTER(WHERE state IN ('queued','processing','fetching') OR scoring),
 count(*) FILTER(WHERE state IN ('failed','invalid')),count(*) FILTER(WHERE state='cancelled'),
 count(*) FILTER(WHERE missing),coalesce((SELECT json_agg(v) FROM (
 SELECT kind,target,app_id,source,state FROM linked ORDER BY seq LIMIT $3 OFFSET $4) v),'[]')
 FROM linked`, id, opportunity, size, offset).Scan(&v.Total, &v.Pending, &v.Failed, &v.Cancelled, &v.Missing, &items)
	return v, items, e
}
