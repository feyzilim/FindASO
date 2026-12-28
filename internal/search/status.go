package search

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Docker injects the source digest. Standalone builds may have no identifier.
var buildID string

// The DB container publishes one timestamp beside the disk report on the
// read-only client volume. Never return file contents or paths on error.
func restoreVerification(diskReport string) (string, *string) {
	if diskReport == "" {
		return "unavailable", nil
	}
	path := filepath.Join(filepath.Dir(diskReport), "restore-verified-at")
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "missing", nil
	case errors.Is(err, syscall.ELOOP):
		return "invalid", nil
	case err != nil:
		return "unavailable", nil
	}
	defer f.Close()
	const layout = "2006-01-02T15:04:05Z"
	info, err := f.Stat()
	if err != nil {
		return "unavailable", nil
	}
	if !info.Mode().IsRegular() || info.Size() != int64(len(layout)+1) {
		return "invalid", nil
	}
	raw, err := io.ReadAll(io.LimitReader(f, int64(len(layout)+2)))
	if err != nil {
		return "unavailable", nil
	}
	if len(raw) != len(layout)+1 || raw[len(layout)] != '\n' {
		return "invalid", nil
	}
	stamp := string(raw[:len(layout)])
	at, err := time.Parse(layout, stamp)
	if err != nil || at.IsZero() || at.After(time.Now()) {
		return "invalid", nil
	}
	return "verified", &stamp
}
