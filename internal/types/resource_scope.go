package types

import "time"

// ResourceScopeResourceType enumerates resources governed by Enterprise WeChat / user visibility scopes.
type ResourceScopeResourceType string

const (
	ResourceScopeTypeAgent         ResourceScopeResourceType = "agent"
	ResourceScopeTypeKnowledgeBase ResourceScopeResourceType = "knowledge_base"
)

func (t ResourceScopeResourceType) IsValid() bool {
	return t == ResourceScopeTypeAgent || t == ResourceScopeTypeKnowledgeBase
}

// ResourceScopeMode determines whether a resource is open to all workspace members or restricted.
type ResourceScopeMode string

const (
	ResourceScopeModeAll        ResourceScopeMode = "all"
	ResourceScopeModeRestricted ResourceScopeMode = "restricted"
)

func (m ResourceScopeMode) IsValid() bool {
	return m == ResourceScopeModeAll || m == ResourceScopeModeRestricted
}

// ResourceScopeTargetType identifies a principal granted access to a restricted resource.
const (
	ResourceScopeTargetWeComDept = "wecom_dept"
	ResourceScopeTargetWeComUser = "wecom_user"
	ResourceScopeTargetLocalUser = "local_user"
)

func IsValidResourceScopeTargetType(t string) bool {
	return t == ResourceScopeTargetWeComDept ||
		t == ResourceScopeTargetWeComUser ||
		t == ResourceScopeTargetLocalUser
}

// ResourceAccessScope persists the visibility mode for an Agent (custom or built-in) or Knowledge Base.
type ResourceAccessScope struct {
	TenantID     uint64                    `json:"tenant_id"     gorm:"primaryKey"`
	ResourceType ResourceScopeResourceType `json:"resource_type" gorm:"type:varchar(32);primaryKey"`
	ResourceID   string                    `json:"resource_id"   gorm:"type:varchar(128);primaryKey"`
	ScopeMode    ResourceScopeMode         `json:"scope_mode"    gorm:"type:varchar(32);not null;default:'all'"`
	UpdatedBy    string                    `json:"updated_by"    gorm:"type:varchar(36);not null;default:''"`
	CreatedAt    time.Time                 `json:"created_at"`
	UpdatedAt    time.Time                 `json:"updated_at"`
}

func (ResourceAccessScope) TableName() string { return "resource_access_scopes" }

// ResourceAccessTarget persists one granted department/member target under a restricted resource.
type ResourceAccessTarget struct {
	TenantID     uint64                    `json:"tenant_id"     gorm:"primaryKey"`
	ResourceType ResourceScopeResourceType `json:"resource_type" gorm:"type:varchar(32);primaryKey"`
	ResourceID   string                    `json:"resource_id"   gorm:"type:varchar(128);primaryKey"`
	TargetType   string                    `json:"target_type"   gorm:"type:varchar(32);primaryKey"`
	TargetID     string                    `json:"target_id"     gorm:"type:varchar(128);primaryKey"`
	CreatedAt    time.Time                 `json:"created_at"`
}

func (ResourceAccessTarget) TableName() string { return "resource_access_targets" }

// ResourceScopeTargetView enriches a target with its live display name for the editor UI.
type ResourceScopeTargetView struct {
	TargetType string `json:"target_type"`
	TargetID   string `json:"target_id"`
	TargetName string `json:"target_name,omitempty"`
	Extra      string `json:"extra,omitempty"`
}

// ResourceAccessScopeView is the API representation of a resource's visibility configuration.
type ResourceAccessScopeView struct {
	ResourceType ResourceScopeResourceType `json:"resource_type"`
	ResourceID   string                    `json:"resource_id"`
	ScopeMode    ResourceScopeMode         `json:"scope_mode"`
	Targets      []ResourceScopeTargetView `json:"targets"`
}

// UpdateResourceAccessScopeRequest updates the scope mode and target list for an Agent or KB.
type UpdateResourceAccessScopeRequest struct {
	ScopeMode ResourceScopeMode         `json:"scope_mode" binding:"required"`
	Targets   []ResourceScopeTargetItem `json:"targets"`
}

type ResourceScopeTargetItem struct {
	TargetType string `json:"target_type" binding:"required"`
	TargetID   string `json:"target_id"   binding:"required"`
}
