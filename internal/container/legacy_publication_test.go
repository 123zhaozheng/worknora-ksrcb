package container

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/database"
	"github.com/stretchr/testify/require"
)

func TestLegacyPublicationStopsStartup(t *testing.T) {
	t.Chdir("../..")
	t.Setenv("DB_DRIVER", "sqlite")
	for _, automatic := range []string{"false", "true"} {
		t.Run(automatic, func(t *testing.T) {
			t.Setenv("AUTO_MIGRATE", automatic)
			path := filepath.Join(t.TempDir(), "legacy.sqlite")
			t.Setenv("DB_PATH", path)
			store, err := sql.Open("sqlite3", path)
			require.NoError(t, err)
			_, err = store.Exec(`CREATE TABLE knowledges(channel TEXT);
				INSERT INTO knowledges VALUES ('bank_publication')`)
			require.NoError(t, err)
			require.NoError(t, store.Close())
			db, err := initDatabase(&config.Config{})
			require.Nil(t, db)
			require.ErrorIs(t, err, database.ErrLegacyPublicationBlocked)
		})
	}
}
