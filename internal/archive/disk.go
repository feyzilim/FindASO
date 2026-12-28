package archive

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

// FreeMiB reads the DB volume's health report, not the application filesystem.
func FreeMiB(path string) (int64, error) {
	mib, _, err := DiskReport(path)
	return mib, err
}

// DiskReport keeps the timestamp even when the report is stale or malformed.
func DiskReport(path string) (int64, time.Time, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, time.Time{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, time.Time{}, err
	}
	if time.Since(info.ModTime()) > time.Minute {
		return 0, info.ModTime(), errors.New("stale database disk report")
	}
	var buf [64]byte
	n, err := f.Read(buf[:])
	if err != nil {
		return 0, info.ModTime(), err
	}
	kib, err := strconv.ParseUint(strings.TrimSpace(string(buf[:n])), 10, 63)
	if err != nil {
		return 0, info.ModTime(), err
	}
	mib := int64(kib / 1024)
	if mib < 1024 {
		return mib, info.ModTime(), errors.New("less than 1 GiB free on PostgreSQL volume")
	}
	return mib, info.ModTime(), nil
}
