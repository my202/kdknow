package types

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"time"
)

// WeComMemberStatus constants as returned by Enterprise WeChat cgi-bin/user/get.
const (
	WeComMemberStatusActive      = 1 // 已激活
	WeComMemberStatusDisabled    = 2 // 已禁用
	WeComMemberStatusUnactivated = 4 // 未激活
	WeComMemberStatusExited      = 5 // 退出企业
)

// WeComTargetType identifies a role-mapping or access-scope target in Enterprise WeChat.
const (
	WeComTargetTypeDepartment = "wecom_dept"
	WeComTargetTypeUser       = "wecom_user"
)

// Int64Slice persists []int64 as JSON (jsonb on PostgreSQL, TEXT on SQLite).
type Int64Slice []int64

func (s Int64Slice) Value() (driver.Value, error) {
	if s == nil {
		return "[]", nil
	}
	b, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

func (s *Int64Slice) Scan(value interface{}) error {
	if value == nil {
		*s = Int64Slice{}
		return nil
	}
	var raw []byte
	switch v := value.(type) {
	case []byte:
		raw = v
	case string:
		raw = []byte(v)
	default:
		return errors.New("Int64Slice.Scan: unsupported type")
	}
	if len(raw) == 0 {
		*s = Int64Slice{}
		return nil
	}
	var out []int64
	if err := json.Unmarshal(raw, &out); err != nil {
		return err
	}
	if out == nil {
		out = []int64{}
	}
	*s = Int64Slice(out)
	return nil
}

// WeComDepartment caches one department node from Enterprise WeChat contacts.
type WeComDepartment struct {
	CorpID    string    `json:"corp_id"    gorm:"type:varchar(64);primaryKey"`
	DeptID    int64     `json:"dept_id"    gorm:"primaryKey"`
	ParentID  int64     `json:"parent_id"  gorm:"not null;default:0"`
	Name      string    `json:"name"       gorm:"type:varchar(255);not null;default:''"`
	OrderNum  int64     `json:"order_num"  gorm:"not null;default:0"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (WeComDepartment) TableName() string { return "wecom_departments" }

// WeComDepartmentNode represents a hierarchical department tree node for UI pickers.
type WeComDepartmentNode struct {
	DeptID      int64                  `json:"dept_id"`
	ParentID    int64                  `json:"parent_id"`
	Name        string                 `json:"name"`
	OrderNum    int64                  `json:"order_num"`
	MemberCount int                    `json:"member_count"`
	Children    []*WeComDepartmentNode `json:"children,omitempty"`
}

// WeComMember caches an Enterprise WeChat member within the app's visible range.
type WeComMember struct {
	CorpID        string     `json:"corp_id"        gorm:"type:varchar(64);primaryKey"`
	WeComUserID   string     `json:"wecom_user_id"  gorm:"column:wecom_user_id;type:varchar(128);primaryKey"`
	Name          string     `json:"name"           gorm:"type:varchar(255);not null;default:''"`
	Alias         string     `json:"alias"          gorm:"type:varchar(255);not null;default:''"`
	Avatar        string     `json:"avatar"         gorm:"type:varchar(500);not null;default:''"`
	Email         string     `json:"email"          gorm:"type:varchar(255);not null;default:''"`
	Status        int        `json:"status"         gorm:"not null;default:1"`
	DepartmentIDs Int64Slice `json:"department_ids" gorm:"type:jsonb;not null;default:'[]'"`
	UpdatedAt     time.Time  `json:"updated_at"`

	// Transient enrichment fields for UI display
	DepartmentNames []string `json:"department_names,omitempty" gorm:"-"`
	LocalUserID     string   `json:"local_user_id,omitempty"    gorm:"-"`
}

func (WeComMember) TableName() string { return "wecom_members" }

// IsAllowedToLogin reports whether the WeCom member status allows active sign-in.
// Status 2 (disabled) and 5 (exited enterprise) are strictly denied; status 1
// (active) and 4 (unactivated but in visible contacts) are allowed upon QR scan.
func (m *WeComMember) IsAllowedToLogin() bool {
	if m == nil {
		return false
	}
	return m.Status != WeComMemberStatusDisabled && m.Status != WeComMemberStatusExited
}

// WeComRoleRule maps a WeCom department (including descendants) or specific WeCom user
// to a workspace TenantRole and/or platform IsSystemAdmin. Multiple matching rules
// evaluate as a union of permissions.
type WeComRoleRule struct {
	ID            string     `json:"id"              gorm:"type:varchar(36);primaryKey"`
	TenantID      uint64     `json:"tenant_id"       gorm:"not null;index"`
	TargetType    string     `json:"target_type"     gorm:"type:varchar(32);not null"`
	TargetID      string     `json:"target_id"       gorm:"type:varchar(128);not null"`
	TargetName    string     `json:"target_name"     gorm:"type:varchar(255);not null;default:''"`
	TenantRole    TenantRole `json:"tenant_role"     gorm:"type:varchar(32);not null;default:'viewer'"`
	IsSystemAdmin bool       `json:"is_system_admin" gorm:"not null;default:false"`
	CreatedBy     string     `json:"created_by"      gorm:"type:varchar(36);not null;default:''"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

func (WeComRoleRule) TableName() string { return "wecom_role_rules" }

// WeComAuthSettingRow persists singleton (id=1) online Enterprise WeChat & login switch settings.
type WeComAuthSettingRow struct {
	ID                      int        `json:"id"                 gorm:"primaryKey"`
	Enabled                 bool       `json:"enabled"            gorm:"not null;default:false"`
	PasswordLoginEnabled    bool       `json:"password_login_enabled" gorm:"not null;default:true"`
	CorpID                  string     `json:"corp_id"            gorm:"type:varchar(64);not null;default:''"`
	AgentID                 string     `json:"agent_id"           gorm:"type:varchar(64);not null;default:''"`
	CorpSecretEncrypted     string     `json:"-"                  gorm:"type:text;not null;default:''"`
	ContactsSecretEncrypted string     `json:"-"                  gorm:"type:text;not null;default:''"`
	APIBaseURL              string     `json:"api_base_url"       gorm:"type:varchar(255);not null;default:'https://qyapi.weixin.qq.com'"`
	DefaultEmailDomain      string     `json:"default_email_domain" gorm:"type:varchar(128);not null;default:'wecom.local'"`
	AutoLinkByEmail         bool       `json:"auto_link_by_email" gorm:"not null;default:true"`
	TargetTenantID          uint64     `json:"target_tenant_id"   gorm:"not null;default:0"`
	DefaultRole             TenantRole `json:"default_role"       gorm:"type:varchar(32);not null;default:'viewer'"`
	SyncIntervalMinutes     int        `json:"sync_interval_minutes" gorm:"not null;default:15"`
	UpdatedBy               string     `json:"updated_by"         gorm:"type:varchar(36);not null;default:''"`
	UpdatedAt               time.Time  `json:"updated_at"`
}

func (WeComAuthSettingRow) TableName() string { return "wecom_auth_settings" }

// WeComRuntimeSettings holds the live configuration for Enterprise WeChat login & sync,
// persisted encrypted in system_settings or initialized from config/environment.
type WeComRuntimeSettings struct {
	Enabled             bool       `json:"enabled"`
	PasswordLoginEnable bool       `json:"password_login_enabled"`
	ForcePasswordEnv    bool       `json:"force_password_env"`
	CorpID              string     `json:"corp_id"`
	AgentID             string     `json:"agent_id"`
	CorpSecret          string     `json:"-"`
	HasCorpSecret       bool       `json:"has_corp_secret"`
	ContactsSecret      string     `json:"-"`
	HasContactsSecret   bool       `json:"has_contacts_secret"`
	APIBaseURL          string     `json:"api_base_url"`
	DefaultEmailDomain  string     `json:"default_email_domain"`
	AutoLinkByEmail     bool       `json:"auto_link_by_email"`
	TargetTenantID      uint64     `json:"target_tenant_id"`
	DefaultRole         TenantRole `json:"default_role"`
	SyncIntervalMinutes int        `json:"sync_interval_minutes"`
}

// WeComAdminSettingsUpdateRequest is the payload for SystemAdmin updating WeCom & login settings.
type WeComAdminSettingsUpdateRequest struct {
	Enabled             *bool       `json:"enabled"`
	PasswordLoginEnable *bool       `json:"password_login_enabled"`
	CorpID              *string     `json:"corp_id"`
	AgentID             *string     `json:"agent_id"`
	CorpSecret          *string     `json:"corp_secret"`
	ClearContactsSecret *bool       `json:"clear_contacts_secret"`
	ContactsSecret      *string     `json:"contacts_secret"`
	APIBaseURL          *string     `json:"api_base_url"`
	DefaultEmailDomain  *string     `json:"default_email_domain"`
	AutoLinkByEmail     *bool       `json:"auto_link_by_email"`
	TargetTenantID      *uint64     `json:"target_tenant_id"`
	DefaultRole         *TenantRole `json:"default_role"`
	SyncIntervalMinutes *int        `json:"sync_interval_minutes"`
}

// WeComPublicAuthConfigResponse is returned by GET /api/v1/auth/wecom/config for Login.vue.
type WeComPublicAuthConfigResponse struct {
	Success             bool   `json:"success"`
	Enabled             bool   `json:"enabled"`
	PasswordLoginEnable bool   `json:"password_login_enabled"`
	CorpID              string `json:"corp_id,omitempty"`
	AgentID             string `json:"agent_id,omitempty"`
	RedirectURI         string `json:"redirect_uri,omitempty"`
	State               string `json:"state,omitempty"`
	Nonce               string `json:"-"`
}

// WeComLoginRequest is posted by the embedded WeCom QR panel callback.
type WeComLoginRequest struct {
	Code  string `json:"code"  binding:"required"`
	State string `json:"state" binding:"required"`
}

// WeComSyncStatus reports the latest Enterprise WeChat contacts sync status.
type WeComSyncStatus struct {
	Running         bool       `json:"running"`
	LastSyncAt      *time.Time `json:"last_sync_at,omitempty"`
	LastSyncSuccess bool       `json:"last_sync_success"`
	LastSyncError   string     `json:"last_sync_error,omitempty"`
	LastWarning     string     `json:"last_warning,omitempty"`
	DepartmentCount int        `json:"department_count"`
	MemberCount     int        `json:"member_count"`
}

// WeComConnectionTestRequest allows testing either saved or draft credentials before saving.
type WeComConnectionTestRequest struct {
	CorpID         string `json:"corp_id"`
	AgentID        string `json:"agent_id"`
	CorpSecret     string `json:"corp_secret"`
	ContactsSecret string `json:"contacts_secret"`
	APIBaseURL     string `json:"api_base_url"`
}

// WeComConnectionTestResponse summarizes connectivity and contacts visibility check.
type WeComConnectionTestResponse struct {
	Success         bool   `json:"success"`
	AgentName       string `json:"agent_name,omitempty"`
	DepartmentCount int    `json:"department_count"`
	Warning         string `json:"warning,omitempty"`
	Message         string `json:"message,omitempty"`
}
