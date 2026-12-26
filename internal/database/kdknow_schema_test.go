package database

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestEnsureKDKnowSchema_SQLiteIdempotent(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "kdknow_schema_test.db")
	migrateDSN := "sqlite3://" + dbPath

	require.NoError(t, RunMigrationsWithOptions(migrateDSN, MigrationOptions{
		SQLiteDBPath: dbPath,
	}))

	db, err := OpenSQLite(dbPath, &gorm.Config{})
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = CloseDB(db)
	})

	ctx := context.Background()
	// Run twice to verify full idempotency across restarts.
	require.NoError(t, EnsureKDKnowSchema(ctx, db))
	require.NoError(t, EnsureKDKnowSchema(ctx, db))

	sqlDB, err := db.DB()
	require.NoError(t, err)

	for _, col := range []string{"wecom_user_id", "wecom_corp_id"} {
		tblOK, colOK, err := legacySQLiteColumnExists(sqlDB, "users", col)
		require.NoError(t, err)
		require.True(t, tblOK, "users table should exist")
		require.Truef(t, colOK, "users.%s should exist", col)
	}

	expectedTables := []string{
		"wecom_auth_settings",
		"wecom_departments",
		"wecom_members",
		"wecom_role_rules",
		"resource_access_scopes",
		"resource_access_targets",
	}
	for _, tbl := range expectedTables {
		var count int
		err := sqlDB.QueryRow(
			`SELECT COUNT(1) FROM sqlite_master WHERE type = 'table' AND name = ?`,
			tbl,
		).Scan(&count)
		require.NoError(t, err)
		require.Equalf(t, 1, count, "expected table %s to exist", tbl)
	}
}
