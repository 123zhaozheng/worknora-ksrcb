package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/golang-migrate/migrate/v4"
)

var ErrLegacyPublicationBlocked = errors.New("legacy_publication_blocked: keep offline and reconcile using docs/bank/legacy-publication-migration.md")

func publicationVersions(dialect string) (first, spaces uint) {
	if dialect == "sqlite" || dialect == "sqlite3" {
		return 55, 62
	}
	return 139, 146
}

func publicationDirtyError(dialect string, version uint) error {
	_, spaces := publicationVersions(dialect)
	if version == spaces || version == spaces+1 {
		return fmt.Errorf("%w: dirty migration %d requires manual verification", ErrLegacyPublicationBlocked, version)
	}
	return nil
}

func CheckLegacyPublications(ctx context.Context, db *sql.DB, dialect string) error {
	err := checkLegacyPublications(ctx, db, dialect)
	if err != nil && !errors.Is(err, ErrLegacyPublicationBlocked) {
		return fmt.Errorf("%w: %w", ErrLegacyPublicationBlocked, err)
	}
	return err
}

func checkLegacyPublications(ctx context.Context, db *sql.DB, dialect string) error {
	var catalog string
	switch dialect {
	case "sqlite", "sqlite3":
		catalog = `SELECT lower(name) FROM sqlite_master WHERE lower(name)`
	case "postgres", "postgresql":
		catalog = `SELECT relname FROM pg_catalog.pg_class WHERE pg_catalog.pg_table_is_visible(oid) AND relname`
	default:
		return fmt.Errorf("unknown publication database dialect %q", dialect)
	}
	rows, err := db.QueryContext(ctx, catalog+` IN ('schema_migrations', 'knowledges',
		'bank_publication_records', 'bank_publication_versions', 'bank_publication_requests', 'bank_publication_events')`)
	if err != nil {
		return err
	}
	defer rows.Close()
	present := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		present[name] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}

	var version uint
	if present["schema_migrations"] {
		var dirty bool
		var entries int
		err := db.QueryRowContext(ctx, `SELECT version, dirty, (SELECT COUNT(*) FROM schema_migrations)
			FROM schema_migrations`).Scan(&version, &dirty, &entries)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if entries > 1 {
			return errors.New("ambiguous schema_migrations history")
		}
		if dirty {
			if err := publicationDirtyError(dialect, version); err != nil {
				return err
			}
		}
	}

	first, spaces := publicationVersions(dialect)
	for _, table := range []string{
		"bank_publication_records", "bank_publication_versions", "bank_publication_requests", "bank_publication_events",
	} {
		if !present[table] {
			if version >= first && version < spaces {
				return fmt.Errorf("missing %s before space migration", table)
			}
			continue
		}
		var found bool
		if err := db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM "+table+")").Scan(&found); err != nil {
			return err
		}
		if found {
			return fmt.Errorf("rows in %s", table)
		}
	}
	if !present["knowledges"] {
		if version >= first {
			return errors.New("missing knowledges table")
		}
		return nil
	}
	if (dialect == "postgres" || dialect == "postgresql") && version < 25 {
		var hasChannel bool
		err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_attribute
			WHERE attrelid = 'knowledges'::regclass AND attname = 'channel' AND NOT attisdropped)`).Scan(&hasChannel)
		if err != nil || !hasChannel {
			return err
		}
	}
	var found bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM knowledges WHERE channel = 'bank_publication')`).Scan(&found); err != nil {
		return err
	}
	if found {
		return errors.New("bank_publication rows in knowledges")
	}
	return nil
}

func checkPublicationDSN(ctx context.Context, dsn, dialect string) error {
	parsed, err := url.Parse(dsn)
	if err != nil {
		return fmt.Errorf("%w: invalid migration URL", ErrLegacyPublicationBlocked)
	}
	databaseURL := strings.TrimPrefix(migrate.FilterCustomQuery(parsed).String(), "sqlite3://")
	db, err := sql.Open(dialect, databaseURL)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrLegacyPublicationBlocked, err)
	}
	defer db.Close()
	return CheckLegacyPublications(ctx, db, dialect)
}
