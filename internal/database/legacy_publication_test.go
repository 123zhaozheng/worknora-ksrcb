package database

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	sqlite3migrate "github.com/golang-migrate/migrate/v4/database/sqlite3"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type publicationFixture struct {
	db       *sql.DB
	dialect  string
	dsn      string
	options  MigrationOptions
	dir      string
	boundary int
}

func newPublicationFixture(t *testing.T, dialect string) publicationFixture {
	t.Helper()
	fixture := publicationFixture{dialect: dialect, dir: "migrations/sqlite", boundary: 62}
	fixture.options.AutoRecoverDirty = true
	if dialect == "sqlite" {
		path := filepath.Join(t.TempDir(), "legacy publications.db")
		fixture.db = openSQLiteDB(t, path)
		fixture.options.SQLiteDBPath = path
		fixture.dsn = "sqlite3://unused"
	} else {
		dsn := os.Getenv("WEKNORA_MIGRATION_TEST_POSTGRES_DSN")
		if dsn == "" {
			t.Skip("set WEKNORA_MIGRATION_TEST_POSTGRES_DSN to a disposable local PostgreSQL instance")
		}
		parsed, err := url.Parse(dsn)
		require.NoError(t, err)
		require.Contains(t, []string{"127.0.0.1", "localhost", "::1"}, parsed.Hostname())
		admin, err := sql.Open("postgres", dsn)
		require.NoError(t, err)
		t.Cleanup(func() { _ = admin.Close() })
		schema := "legacy_pub_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		_, err = admin.Exec("CREATE SCHEMA " + schema)
		require.NoError(t, err)
		t.Cleanup(func() {
			_, err := admin.Exec("DROP SCHEMA " + schema + " CASCADE")
			require.NoError(t, err)
		})
		query := parsed.Query()
		query.Set("search_path", schema)
		parsed.RawQuery = query.Encode()
		fixture.dir, fixture.boundary, fixture.dsn = "migrations/versioned", 146, parsed.String()
		fixture.db, err = sql.Open("postgres", fixture.dsn)
		require.NoError(t, err)
		t.Cleanup(func() { _ = fixture.db.Close() })
		var current string
		require.NoError(t, fixture.db.QueryRow("SELECT current_schema()").Scan(&current))
		require.Equal(t, schema, current)
	}
	fixture.db.SetMaxOpenConns(1)
	fixture.exec(t, `CREATE TABLE users(id TEXT PRIMARY KEY, tenant_id BIGINT, is_active BOOLEAN, deleted_at TIMESTAMP);
		CREATE TABLE tenant_members(user_id TEXT, tenant_id BIGINT, status TEXT, deleted_at TIMESTAMP);
		CREATE TABLE knowledge_bases(id TEXT PRIMARY KEY);
		CREATE TABLE audit_logs(id BIGINT PRIMARY KEY);
		CREATE TABLE knowledges(id TEXT PRIMARY KEY, tenant_id BIGINT, knowledge_base_id TEXT, channel TEXT, deleted_at TIMESTAMP);
		CREATE TABLE chunks(id TEXT PRIMARY KEY, knowledge_id TEXT, content TEXT);
		CREATE TABLE schema_migrations(version BIGINT PRIMARY KEY, dirty BOOLEAN NOT NULL);`)
	fixture.exec(t, fmt.Sprintf("INSERT INTO schema_migrations VALUES (%d, false)", fixture.boundary-1))
	for version := fixture.boundary - 8; version < fixture.boundary; version++ {
		fixture.exec(t, fixture.script(t, version))
	}
	return fixture
}

func (fixture publicationFixture) script(t *testing.T, version int) string {
	t.Helper()
	files, err := filepath.Glob(fmt.Sprintf("%s/%06d_*.up.sql", fixture.dir, version))
	require.NoError(t, err)
	require.Len(t, files, 1)
	script, err := os.ReadFile(files[0])
	require.NoError(t, err)
	return string(script)
}

func (fixture publicationFixture) exec(t *testing.T, query string) {
	t.Helper()
	_, err := fixture.db.Exec(query)
	require.NoError(t, err)
}

func (fixture publicationFixture) blocked(t *testing.T, version int, dirty bool) {
	t.Helper()
	require.ErrorIs(t, CheckLegacyPublications(t.Context(), fixture.db, fixture.dialect), ErrLegacyPublicationBlocked)
	for _, recoverDirty := range []bool{true, false} {
		fixture.options.AutoRecoverDirty = recoverDirty
		err := RunMigrationsWithOptions(fixture.dsn, fixture.options)
		require.ErrorIs(t, err, ErrLegacyPublicationBlocked)
		require.NotContains(t, err.Error(), "sensitive")
		require.Contains(t, CachedMigrationError(), "legacy_publication_blocked")
		actual, actualDirty := sqliteMigrationState(t, fixture.db)
		require.Equal(t, version, actual)
		require.Equal(t, dirty, actualDirty)
	}
}

func TestLegacyPublication(t *testing.T) {
	chdirAndRestore(t, sqliteRepoRoot(t))
	const native = `INSERT INTO knowledges(id, tenant_id, knowledge_base_id, channel) VALUES ('native', 1, 'kb', 'bank_publication');
		INSERT INTO chunks VALUES ('chunk', 'native', 'sensitive chunk');`
	const record = `INSERT INTO bank_publication_records VALUES (1, 'kb', 'rec', 'author', 1, 0);`
	for _, dialect := range []string{"sqlite", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			t.Run("preserveHistory", func(t *testing.T) {
				fixture := newPublicationFixture(t, dialect)
				fixture.exec(t, record+native+`
					INSERT INTO bank_publication_versions
						(tenant_id,kb_id,record_id,number,native_id,author_id,reviewer_id,title,content,status,revision)
						VALUES (1,'kb','rec',1,'native','author','reviewer','title','sensitive text','withdrawn',2);
					INSERT INTO bank_publication_requests VALUES (1,'kb','author','request','hash','rec',1);
					INSERT INTO bank_publication_events VALUES (1,'kb','rec',1,2,'actor','withdraw',CURRENT_TIMESTAMP);
					INSERT INTO bank_access_libraries VALUES (1,'kb');
					INSERT INTO users (id) VALUES ('reader');
					INSERT INTO bank_departments VALUES ('dept','dept',true);
					INSERT INTO bank_enrolled_readers VALUES ('kb','reader','dept');
					INSERT INTO bank_connector_grants (id,tenant_id,user_id,kb_id,app_name,tools,token_hash,expires_at,scope_kind)
						VALUES ('grant',1,'reader','kb','app','[]','hash',CURRENT_TIMESTAMP,'published');
					INSERT INTO bank_connector_reader_bindings VALUES ('grant','kb','reader');`)
				fixture.blocked(t, fixture.boundary-1, false)
				_, err := fixture.db.Exec(fixture.script(t, fixture.boundary))
				require.ErrorContains(t, err, "legacy_publication_blocked")
				var count int
				require.NoError(t, fixture.db.QueryRow(`SELECT COUNT(*) FROM bank_publication_versions version
					JOIN bank_publication_records USING (tenant_id,kb_id,record_id)
					JOIN bank_publication_requests USING (tenant_id,kb_id,record_id,number)
					JOIN bank_publication_events USING (tenant_id,kb_id,record_id,number)
					JOIN knowledges knowledge ON knowledge.id=version.native_id
					JOIN chunks chunk ON chunk.knowledge_id=knowledge.id
					JOIN bank_connector_reader_bindings binding ON binding.kb_id=version.kb_id
					JOIN bank_connector_grants grant_row ON grant_row.id=binding.grant_id
					WHERE version.content='sensitive text' AND chunk.content='sensitive chunk'
						AND grant_row.revoked_at IS NULL`).Scan(&count))
				require.Equal(t, 1, count)
				_, err = fixture.db.Exec("SELECT 1 FROM bank_settings")
				require.Error(t, err)
			})

			for name, seed := range map[string]string{
				"recordOnly": record,
				"draft": record + `INSERT INTO bank_publication_versions
					(tenant_id,kb_id,record_id,number,native_id,author_id,reviewer_id,title,content,status,revision)
					VALUES (1,'kb','rec',1,'absent','author','reviewer','title','sensitive draft','draft',1);`,
				"orphan":      native,
				"softDeleted": native + `UPDATE knowledges SET deleted_at=CURRENT_TIMESTAMP;`,
				"versionOnly": `ALTER TABLE bank_publication_versions RENAME TO saved_versions;
					CREATE TABLE bank_publication_versions(id INT); INSERT INTO bank_publication_versions VALUES (1);`,
				"eventOnly": `ALTER TABLE bank_publication_events RENAME TO saved_events;
					CREATE TABLE bank_publication_events(id INT); INSERT INTO bank_publication_events VALUES (1);`,
				"requestOnly": `ALTER TABLE bank_publication_requests RENAME TO saved_requests;
					CREATE TABLE bank_publication_requests(id INT); INSERT INTO bank_publication_requests VALUES (1);`,
			} {
				t.Run(name, func(t *testing.T) {
					fixture := newPublicationFixture(t, dialect)
					fixture.exec(t, seed)
					fixture.blocked(t, fixture.boundary-1, false)
					_, err := fixture.db.Exec(fixture.script(t, fixture.boundary))
					require.ErrorContains(t, err, "legacy_publication_blocked")
				})
			}

			t.Run("dirtyAfterExternalMigration", func(t *testing.T) {
				fixture := newPublicationFixture(t, dialect)
				fixture.exec(t, native)
				var migrator *migrate.Migrate
				var err error
				if dialect == "sqlite" {
					driver, openErr := sqlite3migrate.WithInstance(openSQLiteDB(t, fixture.options.SQLiteDBPath), &sqlite3migrate.Config{})
					require.NoError(t, openErr)
					migrator, err = migrate.NewWithDatabaseInstance("file://"+fixture.dir, "sqlite3", driver)
				} else {
					migrator, err = migrate.New("file://"+fixture.dir, fixture.dsn)
				}
				require.NoError(t, err)
				defer migrator.Close()
				require.ErrorContains(t, migrator.Steps(1), "legacy_publication_blocked")
				fixture.blocked(t, fixture.boundary, true)
			})

			t.Run("alreadyAtSpaces", func(t *testing.T) {
				fixture := newPublicationFixture(t, dialect)
				fixture.exec(t, fixture.script(t, fixture.boundary))
				fixture.exec(t, `UPDATE schema_migrations SET version=version+1;`+native)
				fixture.blocked(t, fixture.boundary, false)
				_, err := fixture.db.Exec(fixture.script(t, fixture.boundary+1))
				require.ErrorContains(t, err, "legacy_publication_blocked")
				_, err = fixture.db.Exec("SELECT document_state FROM knowledges")
				require.Error(t, err)
			})

			t.Run("cleanUpgradeAndAlreadyCurrent", func(t *testing.T) {
				fixture := newPublicationFixture(t, dialect)
				fixture.exec(t, `INSERT INTO knowledges VALUES ('ordinary',1,'kb','web',NULL);`)
				require.NoError(t, RunMigrationsWithOptions(fixture.dsn, fixture.options))
				require.NoError(t, RunMigrationsWithOptions(fixture.dsn, fixture.options))
				var state string
				require.NoError(t, fixture.db.QueryRow(`SELECT document_state FROM knowledges WHERE id='ordinary'`).Scan(&state))
				require.Empty(t, state)
				fixture.exec(t, native)
				current, dirty := sqliteMigrationState(t, fixture.db)
				require.False(t, dirty)
				fixture.blocked(t, current, false)
			})

			t.Run("dirtyWithoutNative", func(t *testing.T) {
				fixture := newPublicationFixture(t, dialect)
				for _, version := range []int{fixture.boundary, fixture.boundary + 1} {
					fixture.exec(t, fmt.Sprintf("UPDATE schema_migrations SET version=%d, dirty=true", version))
					fixture.blocked(t, version, true)
				}
			})

			t.Run("guardInspectionFailure", func(t *testing.T) {
				fixture := newPublicationFixture(t, dialect)
				fixture.exec(t, `ALTER TABLE knowledges RENAME COLUMN channel TO unknown_channel;`)
				fixture.blocked(t, fixture.boundary-1, false)
				_, err := fixture.db.Exec(fixture.script(t, fixture.boundary))
				require.Error(t, err)
			})

			t.Run("missingHistory", func(t *testing.T) {
				fixture := newPublicationFixture(t, dialect)
				fixture.exec(t, `ALTER TABLE bank_publication_events RENAME TO missing_events;`)
				fixture.blocked(t, fixture.boundary-1, false)
				fixture.exec(t, `UPDATE schema_migrations SET dirty=true;`)
				fixture.blocked(t, fixture.boundary-1, true)
			})

			t.Run("ambiguousVersion", func(t *testing.T) {
				fixture := newPublicationFixture(t, dialect)
				fixture.exec(t, `INSERT INTO schema_migrations SELECT version+1,true FROM schema_migrations;`)
				err := RunMigrationsWithOptions(fixture.dsn, fixture.options)
				require.ErrorIs(t, err, ErrLegacyPublicationBlocked)
				var count int
				require.NoError(t, fixture.db.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&count))
				require.Equal(t, 2, count)
			})

			t.Run("failureDuringUp", func(t *testing.T) {
				fixture := newPublicationFixture(t, dialect)
				fixture.exec(t, `CREATE TABLE bank_settings (id INTEGER);`)
				err := RunMigrationsWithOptions(fixture.dsn, fixture.options)
				require.ErrorIs(t, err, ErrLegacyPublicationBlocked)
				fixture.blocked(t, fixture.boundary, true)
			})
		})
	}
}
