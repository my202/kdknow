package database

import (
	"context"
	"database/sql"
	"fmt"

	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/logger"
)

// kdknowPostgresAdvisoryLockID serializes KDKnow custom schema DDL across
// concurrent PostgreSQL replicas during rolling deployments.
const kdknowPostgresAdvisoryLockID int64 = 847291035

const kdknowPostgresSchemaDDL = `
ALTER TABLE users ADD COLUMN IF NOT EXISTS wecom_user_id VARCHAR(128);
ALTER TABLE users ADD COLUMN IF NOT EXISTS wecom_corp_id VARCHAR(64);

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_wecom_user_id
    ON users (wecom_user_id)
    WHERE wecom_user_id IS NOT NULL AND deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS wecom_auth_settings (
    id                        INTEGER      PRIMARY KEY,
    enabled                   BOOLEAN      NOT NULL DEFAULT FALSE,
    password_login_enabled    BOOLEAN      NOT NULL DEFAULT TRUE,
    corp_id                   VARCHAR(64)  NOT NULL DEFAULT '',
    agent_id                  VARCHAR(64)  NOT NULL DEFAULT '',
    corp_secret_encrypted     TEXT         NOT NULL DEFAULT '',
    contacts_secret_encrypted TEXT         NOT NULL DEFAULT '',
    api_base_url              VARCHAR(255) NOT NULL DEFAULT 'https://qyapi.weixin.qq.com',
    default_email_domain      VARCHAR(128) NOT NULL DEFAULT 'wecom.local',
    auto_link_by_email        BOOLEAN      NOT NULL DEFAULT TRUE,
    target_tenant_id          BIGINT       NOT NULL DEFAULT 0,
    default_role              VARCHAR(32)  NOT NULL DEFAULT 'viewer',
    sync_interval_minutes     INTEGER      NOT NULL DEFAULT 15,
    updated_by                VARCHAR(36)  NOT NULL DEFAULT '',
    updated_at                TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS wecom_departments (
    corp_id    VARCHAR(64)  NOT NULL,
    dept_id    BIGINT       NOT NULL,
    parent_id  BIGINT       NOT NULL DEFAULT 0,
    name       VARCHAR(255) NOT NULL DEFAULT '',
    order_num  BIGINT       NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    PRIMARY KEY (corp_id, dept_id)
);

CREATE INDEX IF NOT EXISTS idx_wecom_departments_parent
    ON wecom_departments (corp_id, parent_id);

CREATE TABLE IF NOT EXISTS wecom_members (
    corp_id        VARCHAR(64)  NOT NULL,
    wecom_user_id  VARCHAR(128) NOT NULL,
    name           VARCHAR(255) NOT NULL DEFAULT '',
    alias          VARCHAR(255) NOT NULL DEFAULT '',
    avatar         VARCHAR(500) NOT NULL DEFAULT '',
    email          VARCHAR(255) NOT NULL DEFAULT '',
    status         INTEGER      NOT NULL DEFAULT 1,
    department_ids JSONB        NOT NULL DEFAULT '[]'::jsonb,
    updated_at     TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    PRIMARY KEY (corp_id, wecom_user_id)
);

CREATE INDEX IF NOT EXISTS idx_wecom_members_name
    ON wecom_members (corp_id, name);

CREATE TABLE IF NOT EXISTS wecom_role_rules (
    id              VARCHAR(36)  PRIMARY KEY,
    tenant_id       BIGINT       NOT NULL,
    target_type     VARCHAR(32)  NOT NULL,
    target_id       VARCHAR(128) NOT NULL,
    target_name     VARCHAR(255) NOT NULL DEFAULT '',
    tenant_role     VARCHAR(32)  NOT NULL DEFAULT 'viewer',
    is_system_admin BOOLEAN      NOT NULL DEFAULT FALSE,
    created_by      VARCHAR(36)  NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, target_type, target_id)
);

CREATE INDEX IF NOT EXISTS idx_wecom_role_rules_tenant
    ON wecom_role_rules (tenant_id);

CREATE TABLE IF NOT EXISTS resource_access_scopes (
    tenant_id     BIGINT       NOT NULL,
    resource_type VARCHAR(32)  NOT NULL,
    resource_id   VARCHAR(128) NOT NULL,
    scope_mode    VARCHAR(32)  NOT NULL DEFAULT 'all',
    updated_by    VARCHAR(36)  NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, resource_type, resource_id)
);

CREATE TABLE IF NOT EXISTS resource_access_targets (
    tenant_id     BIGINT       NOT NULL,
    resource_type VARCHAR(32)  NOT NULL,
    resource_id   VARCHAR(128) NOT NULL,
    target_type   VARCHAR(32)  NOT NULL,
    target_id     VARCHAR(128) NOT NULL,
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, resource_type, resource_id, target_type, target_id)
);

CREATE INDEX IF NOT EXISTS idx_resource_access_targets_lookup
    ON resource_access_targets (tenant_id, resource_type, target_type, target_id);
`

const kdknowSQLiteSchemaDDL = `
CREATE TABLE IF NOT EXISTS wecom_auth_settings (
    id                        INTEGER      PRIMARY KEY,
    enabled                   BOOLEAN      NOT NULL DEFAULT FALSE,
    password_login_enabled    BOOLEAN      NOT NULL DEFAULT TRUE,
    corp_id                   VARCHAR(64)  NOT NULL DEFAULT '',
    agent_id                  VARCHAR(64)  NOT NULL DEFAULT '',
    corp_secret_encrypted     TEXT         NOT NULL DEFAULT '',
    contacts_secret_encrypted TEXT         NOT NULL DEFAULT '',
    api_base_url              VARCHAR(255) NOT NULL DEFAULT 'https://qyapi.weixin.qq.com',
    default_email_domain      VARCHAR(128) NOT NULL DEFAULT 'wecom.local',
    auto_link_by_email        BOOLEAN      NOT NULL DEFAULT TRUE,
    target_tenant_id          INTEGER      NOT NULL DEFAULT 0,
    default_role              VARCHAR(32)  NOT NULL DEFAULT 'viewer',
    sync_interval_minutes     INTEGER      NOT NULL DEFAULT 15,
    updated_by                VARCHAR(36)  NOT NULL DEFAULT '',
    updated_at                DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS wecom_departments (
    corp_id    VARCHAR(64)  NOT NULL,
    dept_id    INTEGER      NOT NULL,
    parent_id  INTEGER      NOT NULL DEFAULT 0,
    name       VARCHAR(255) NOT NULL DEFAULT '',
    order_num  INTEGER      NOT NULL DEFAULT 0,
    updated_at DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (corp_id, dept_id)
);

CREATE INDEX IF NOT EXISTS idx_wecom_departments_parent
    ON wecom_departments (corp_id, parent_id);

CREATE TABLE IF NOT EXISTS wecom_members (
    corp_id        VARCHAR(64)  NOT NULL,
    wecom_user_id  VARCHAR(128) NOT NULL,
    name           VARCHAR(255) NOT NULL DEFAULT '',
    alias          VARCHAR(255) NOT NULL DEFAULT '',
    avatar         VARCHAR(500) NOT NULL DEFAULT '',
    email          VARCHAR(255) NOT NULL DEFAULT '',
    status         INTEGER      NOT NULL DEFAULT 1,
    department_ids TEXT         NOT NULL DEFAULT '[]',
    updated_at     DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (corp_id, wecom_user_id)
);

CREATE INDEX IF NOT EXISTS idx_wecom_members_name
    ON wecom_members (corp_id, name);

CREATE TABLE IF NOT EXISTS wecom_role_rules (
    id              VARCHAR(36)  PRIMARY KEY,
    tenant_id       INTEGER      NOT NULL,
    target_type     VARCHAR(32)  NOT NULL,
    target_id       VARCHAR(128) NOT NULL,
    target_name     VARCHAR(255) NOT NULL DEFAULT '',
    tenant_role     VARCHAR(32)  NOT NULL DEFAULT 'viewer',
    is_system_admin BOOLEAN      NOT NULL DEFAULT FALSE,
    created_by      VARCHAR(36)  NOT NULL DEFAULT '',
    created_at      DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (tenant_id, target_type, target_id)
);

CREATE INDEX IF NOT EXISTS idx_wecom_role_rules_tenant
    ON wecom_role_rules (tenant_id);

CREATE TABLE IF NOT EXISTS resource_access_scopes (
    tenant_id     INTEGER      NOT NULL,
    resource_type VARCHAR(32)  NOT NULL,
    resource_id   VARCHAR(128) NOT NULL,
    scope_mode    VARCHAR(32)  NOT NULL DEFAULT 'all',
    updated_by    VARCHAR(36)  NOT NULL DEFAULT '',
    created_at    DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at    DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, resource_type, resource_id)
);

CREATE TABLE IF NOT EXISTS resource_access_targets (
    tenant_id     INTEGER      NOT NULL,
    resource_type VARCHAR(32)  NOT NULL,
    resource_id   VARCHAR(128) NOT NULL,
    target_type   VARCHAR(32)  NOT NULL,
    target_id     VARCHAR(128) NOT NULL,
    created_at    DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, resource_type, resource_id, target_type, target_id)
);

CREATE INDEX IF NOT EXISTS idx_resource_access_targets_lookup
    ON resource_access_targets (tenant_id, resource_type, target_type, target_id);
`

var kdknowSQLiteUserColumns = []legacySQLiteColumnSpec{
	{table: "users", col: "wecom_user_id", defn: "VARCHAR(128)"},
	{table: "users", col: "wecom_corp_id", defn: "VARCHAR(64)"},
}

// EnsureKDKnowSchema idempotently initializes KDKnow's Enterprise WeChat (WeCom)
// authentication, contacts directory, role mapping, and unified resource scope
// tables and columns outside golang-migrate's sequential migration numbering.
// Keeping these objects decoupled from migrations/versioned and migrations/sqlite
// prevents sequence collisions when merging future upstream WeKnora migrations.
func EnsureKDKnowSchema(ctx context.Context, db *gorm.DB) error {
	if db == nil {
		return nil
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("resolve sql.DB for KDKnow schema init: %w", err)
	}

	switch {
	case IsPostgres(db):
		if err := ensureKDKnowPostgresSchema(ctx, sqlDB); err != nil {
			return err
		}
	case IsSQLite(db):
		if err := ensureKDKnowSQLiteSchema(ctx, sqlDB); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported dialect %q for KDKnow schema init", DialectName(db))
	}

	logger.Infof(ctx, "KDKnow WeCom & resource scope schema verified (%s)", DialectName(db))
	return nil
}

func ensureKDKnowPostgresSchema(ctx context.Context, sqlDB *sql.DB) error {
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire postgres connection for KDKnow schema init: %w", err)
	}
	defer func() { _ = conn.Close() }()

	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", kdknowPostgresAdvisoryLockID); err != nil {
		return fmt.Errorf("acquire KDKnow schema advisory lock: %w", err)
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), "SELECT pg_advisory_unlock($1)", kdknowPostgresAdvisoryLockID)
	}()

	if _, err := conn.ExecContext(ctx, kdknowPostgresSchemaDDL); err != nil {
		return fmt.Errorf("apply KDKnow PostgreSQL schema DDL: %w", err)
	}
	return nil
}

func ensureKDKnowSQLiteSchema(ctx context.Context, sqlDB *sql.DB) error {
	hasUsersTable := false
	for _, spec := range kdknowSQLiteUserColumns {
		tableExists, colExists, err := legacySQLiteColumnExists(sqlDB, spec.table, spec.col)
		if err != nil {
			return fmt.Errorf("inspect SQLite %s.%s: %w", spec.table, spec.col, err)
		}
		if !tableExists {
			continue
		}
		hasUsersTable = true
		if colExists {
			continue
		}
		ddl := fmt.Sprintf(`ALTER TABLE "%s" ADD COLUMN "%s" %s`, spec.table, spec.col, spec.defn)
		if _, err := sqlDB.ExecContext(ctx, ddl); err != nil {
			return fmt.Errorf("add SQLite column %s.%s: %w", spec.table, spec.col, err)
		}
	}

	if hasUsersTable {
		const userIdxDDL = `CREATE UNIQUE INDEX IF NOT EXISTS idx_users_wecom_user_id ` +
			`ON users (wecom_user_id) WHERE wecom_user_id IS NOT NULL AND deleted_at IS NULL`
		if _, err := sqlDB.ExecContext(ctx, userIdxDDL); err != nil {
			return fmt.Errorf("create SQLite index idx_users_wecom_user_id: %w", err)
		}
	}

	if _, err := sqlDB.ExecContext(ctx, kdknowSQLiteSchemaDDL); err != nil {
		return fmt.Errorf("apply KDKnow SQLite schema DDL: %w", err)
	}
	return nil
}
