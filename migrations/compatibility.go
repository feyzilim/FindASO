package migrations

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

// Pending compares the complete installed prefix before a desktop upgrade.
// Apply alone checks known checksums, but cannot detect a newer installation.
func Pending(ctx context.Context, p *pgxpool.Pool) (bool, error) {
	filesOnDisk, err := files.ReadDir(".")
	if err != nil {
		return false, err
	}
	rows, err := p.Query(ctx, "SELECT filename,checksum FROM openaso_migrations ORDER BY filename COLLATE \"C\"")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var name, sum string
		if err := rows.Scan(&name, &sum); err != nil {
			return false, err
		}
		if n >= len(filesOnDisk) || filesOnDisk[n].Name() != name {
			return false, errors.New("unknown or discontinuous schema")
		}
		b, err := files.ReadFile(name)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != sum {
			return false, errors.New("migration checksum mismatch")
		}
		n++
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	if n == 0 {
		return false, errors.New("missing schema history")
	}
	m, err := rivermigrate.New(riverpgxv5.New(p), nil)
	if err != nil {
		return false, err
	}
	known := m.AllVersions()
	rows, err = p.Query(ctx, "SELECT version FROM river_migration WHERE line='main' ORDER BY version")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			return false, err
		}
		if count >= len(known) || known[count].Version != v {
			return false, errors.New("incompatible River schema")
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	if count == 0 {
		return false, errors.New("missing River history")
	}
	return count != len(known) || n != len(filesOnDisk), nil
}
