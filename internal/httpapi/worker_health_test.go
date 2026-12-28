package httpapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"testing/fstest"
	"time"

	"findaso/internal/search"
)

// Long-running check of the same CLI that Docker invokes. No external traffic.
func TestWorkerHealthDuringDiskPause(t *testing.T) {
	if os.Getenv("FINDASO_LONG_HEALTH") != "1" {
		t.Skip("set FINDASO_LONG_HEALTH=1 for a full scheduler window")
	}
	pool := routeDatabase(t)
	dir := t.TempDir()
	binary := dir + "/findaso"
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, "../../cmd/findaso").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	cfg := pool.Config().ConnConfig
	t.Setenv("PGHOST", cfg.Host)
	t.Setenv("PGDATABASE", cfg.Database)
	t.Setenv("PGUSER", cfg.User)
	t.Setenv("PGSSLMODE", "disable")
	path := dir + "/free"
	if err := os.WriteFile(path, []byte("1024"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FINDASO_DISK_REPORT", path)
	service, err := search.New(pool, routeFixture{})
	if err != nil {
		t.Fatal(err)
	}
	h := New(pool, service, fstest.MapFS{"index.html": {Data: []byte("<html></html>")}})
	srv := httptest.NewServer(h)
	defer srv.Close()
	t.Setenv("FINDASO_HTTP_ADDR", srv.Listener.Addr().String())
	ctx, cancel := context.WithTimeout(t.Context(), 85*time.Second)
	defer cancel()
	health := func() error { return exec.CommandContext(ctx, binary, "health").Run() }
	if health() == nil {
		t.Fatal("ready before worker start")
	}
	stopped := make(chan error, 1)
	go func() { stopped <- service.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-stopped; err != nil {
			t.Error(err)
		}
	}()
	for !service.WorkerStatus().Ready {
		select {
		case <-ctx.Done():
			t.Fatal("startup timeout")
		case <-time.After(50 * time.Millisecond):
		}
	}
	check := func(paused bool) time.Time {
		var s struct {
			Workers search.WorkerStatus
			Paused  bool `json:"disk_paused"`
			Age     *int `json:"disk_report_age_seconds"`
		}
		w := routeCall(h, "GET", "/status", "")
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &s) != nil || s.Paused != paused || s.Age == nil || !s.Workers.Ready || s.Workers.LastSchedule == nil {
			t.Fatal(w.Body.String())
		}
		if err := health(); err != nil {
			t.Fatal(err)
		}
		t.Logf("ready during pause=%t report_age=%ds", paused, *s.Age)
		return *s.Workers.LastSchedule
	}
	first := check(true)
	time.Sleep(62 * time.Second)
	if !check(true).After(first) {
		t.Fatal("scheduler did not advance")
	}
	if err := os.WriteFile(path, []byte("4194304"), 0600); err != nil {
		t.Fatal(err)
	}
	check(false)
}
