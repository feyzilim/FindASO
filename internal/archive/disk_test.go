package archive

import (
	"os"
	"testing"
	"time"
)

func TestFreeMiB(t *testing.T) {
	path := t.TempDir() + "/free"
	for _, value := range []string{"invalid", "1000", "-1", ""} {
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := FreeMiB(path); err == nil {
			t.Fatal(value)
		}
	}
	if err := os.WriteFile(path, []byte("2097152\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if free, err := FreeMiB(path); free != 2048 || err != nil {
		t.Fatal(free, err)
	}
	ago := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, ago, ago); err != nil {
		t.Fatal(err)
	}
	if _, at, err := DiskReport(path); err == nil || at.IsZero() || time.Since(at) < time.Minute {
		t.Fatal("stale report")
	}
}
