package interfaces

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// WeComRepository manages persisted Enterprise WeChat departments, members, and role rules.
type WeComRepository interface {
	GetAuthSettingsRow(ctx context.Context) (*types.WeComAuthSettingRow, error)
	SaveAuthSettingsRow(ctx context.Context, row *types.WeComAuthSettingRow) error

	ReplaceDepartments(ctx context.Context, corpID string, depts []*types.WeComDepartment) error
	ListDepartments(ctx context.Context, corpID string) ([]*types.WeComDepartment, error)
	ReplaceMembers(ctx context.Context, corpID string, members []*types.WeComMember) error
	UpsertMember(ctx context.Context, member *types.WeComMember) error
	GetMember(ctx context.Context, corpID, wecomUserID string) (*types.WeComMember, error)
	ListMembers(ctx context.Context, corpID string, deptID *int64, query string, limit int) ([]*types.WeComMember, error)
	CountContacts(ctx context.Context, corpID string) (deptCount int, memberCount int, err error)

	ListRoleRules(ctx context.Context, tenantID uint64) ([]*types.WeComRoleRule, error)
	UpsertRoleRule(ctx context.Context, rule *types.WeComRoleRule) error
	DeleteRoleRule(ctx context.Context, tenantID uint64, ruleID string) error

	GetUserByWeComUserID(ctx context.Context, wecomUserID string) (*types.User, error)
	ListWeComBoundUsers(ctx context.Context) ([]*types.User, error)
	CountActiveWeComSystemAdmins(ctx context.Context) (int64, error)
	CountSystemAdminRoleRules(ctx context.Context) (int64, error)
}

// WeComService handles runtime settings, contacts directory sync, role union resolution,
// and Enterprise WeChat QR code / SSO authentication.
type WeComService interface {
	GetRuntimeSettings(ctx context.Context) (*types.WeComRuntimeSettings, error)
	UpdateRuntimeSettings(ctx context.Context, actorUserID string, req *types.WeComAdminSettingsUpdateRequest) (*types.WeComRuntimeSettings, error)
	IsPasswordLoginEnabled(ctx context.Context) bool

	TestConnection(ctx context.Context, req *types.WeComConnectionTestRequest) (*types.WeComConnectionTestResponse, error)
	TriggerSync(ctx context.Context) (*types.WeComSyncStatus, error)
	GetSyncStatus(ctx context.Context) (*types.WeComSyncStatus, error)

	GetDepartmentTree(ctx context.Context) ([]*types.WeComDepartmentNode, error)
	SearchMembers(ctx context.Context, deptID *int64, query string, limit int) ([]*types.WeComMember, error)

	ListRoleRules(ctx context.Context, tenantID uint64) ([]*types.WeComRoleRule, error)
	SaveRoleRule(ctx context.Context, actorUserID string, rule *types.WeComRoleRule) (*types.WeComRoleRule, error)
	DeleteRoleRule(ctx context.Context, tenantID uint64, ruleID string) error

	// ResolveUserAncestorsAndDepts returns all department IDs the WeCom user belongs to,
	// expanded with every ancestor department ID from the live department tree.
	ResolveUserDepartmentSet(ctx context.Context, corpID, wecomUserID string) (map[int64]bool, error)

	// AuthenticateCode exchanges a WeCom OAuth2/QR code, syncs the member's live departments
	// immediately (so new hires get department permissions on first scan with zero delay),
	// provisions or links the local user, applies role-rule union & target workspace membership,
	// and issues local JWT tokens.
	AuthenticateCode(ctx context.Context, code string) (*types.OIDCCallbackResponse, error)
}
