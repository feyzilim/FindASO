package search

import (
	"findaso/internal/jobs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"testing"
)

func TestOperationUpgrade(t *testing.T) {
	ctx := t.Context()
	p := databaseSeeded(t, func(owner *pgxpool.Pool) {
		seedDiscoverySchema(t, owner, "040_loop_target.sql")
		_, e := owner.Exec(ctx, `INSERT INTO apple_storefront_locales VALUES ('BR','BRA','Brazil','pt-BR',true,'pt_br',current_date);
 INSERT INTO tracked_apps(track_id) VALUES(91);
 INSERT INTO app_discovery_plans(track_id,country,locale,requested_locale,mode,batch_size,next_at) VALUES(91,'BR','pt-BR','pt-BR','daily',10,now());
 INSERT INTO river_job(kind,args,queue,max_attempts) VALUES('search_fetch','{"run_id":113}','fetch',3);`)
		check(t, e)
	})
	assertDB(t, p, `SELECT mode='off' AND EXISTS(SELECT FROM discoveries WHERE state='paused' AND legacy->>'mode'='daily') AND mcp_operation IS NULL AND approved_model IS NULL FROM app_discovery_plans WHERE track_id=91`)
	assertDB(t, p, `SELECT count(*)=1 FROM river_job WHERE kind='search_fetch' AND args->>'run_id'='113'`)
	assertDB(t, p, `SELECT count(*)=0 FROM mcp_operations`)
	for _, sql := range []string{"DELETE FROM mcp_operations", "UPDATE mcp_operations SET scope='{}'", "UPDATE mcp_operation_items SET target=0"} {
		if _, e := p.Exec(ctx, sql); e == nil {
			t.Fatal("unexpected grant", sql)
		}
	}
}

func TestApprovedPlanCannotAdoptActivePanelPlan(t *testing.T) {
	ctx := t.Context()
	s, d := aiFixture(t)
	p, e := d.PlanScope(ctx, s.pool)
	check(t, e)
	if p != nil {
		t.Fatal(p)
	}
	// A panel writer commits immediately after a preview found no row.
	check(t, s.ConfigureDiscoveryAI(ctx, "enable", d, true))
	d.Limit = 100
	_, e = jobs.Accept(ctx, s.pool, "ddc51255-a622-44c4-91e0-6ae83d812157", "manage_discovery", make([]byte, 32), map[string]string{}, func(tx pgx.Tx, op string) error {
		return s.ConfigureApprovedPlan(ctx, tx, "enable", d, true, op)
	})
	if e == nil {
		t.Fatal("adopted active plan")
	}
	assertDB(t, s.pool, "SELECT keyword_limit=2 AND mcp_operation IS NULL AND approved_model IS NULL FROM app_discovery_plans WHERE track_id=91")
	assertDB(t, s.pool, "SELECT count(*)=0 FROM mcp_operations")
}
