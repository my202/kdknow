package interfaces

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// ResourceScopeRepository persists visibility scopes and target grants for Agents and Knowledge Bases.
type ResourceScopeRepository interface {
	GetScope(ctx context.Context, tenantID uint64, resourceType types.ResourceScopeResourceType, resourceID string) (*types.ResourceAccessScope, []*types.ResourceAccessTarget, error)
	ListScopesByType(ctx context.Context, tenantID uint64, resourceType types.ResourceScopeResourceType) (map[string]*types.ResourceAccessScope, map[string][]*types.ResourceAccessTarget, error)
	SaveScope(ctx context.Context, scope *types.ResourceAccessScope, targets []*types.ResourceAccessTarget) error
	DeleteScope(ctx context.Context, tenantID uint64, resourceType types.ResourceScopeResourceType, resourceID string) error
}

// ResourceAccessService evaluates department/member union visibility for all Agents (custom + built-in)
// and all Knowledge Bases, and manages their scope configurations.
type ResourceAccessService interface {
	GetScopeView(ctx context.Context, tenantID uint64, resourceType types.ResourceScopeResourceType, resourceID string) (*types.ResourceAccessScopeView, error)
	UpdateScope(ctx context.Context, tenantID uint64, actorUserID string, resourceType types.ResourceScopeResourceType, resourceID string, req *types.UpdateResourceAccessScopeRequest) (*types.ResourceAccessScopeView, error)
	GetScopeModesMap(ctx context.Context, tenantID uint64, resourceType types.ResourceScopeResourceType) (map[string]types.ResourceScopeMode, error)

	// CanAccessAgent checks whether caller in tenantID can view/use the given Agent (custom or built-in).
	CanAccessAgent(ctx context.Context, tenantID uint64, callerID string, callerRole types.TenantRole, agent *types.CustomAgent) (bool, error)
	// CanWeComSenderAccessAgent checks whether an Enterprise WeChat IM sender (by wecom userid) can invoke the Agent.
	CanWeComSenderAccessAgent(ctx context.Context, tenantID uint64, wecomUserID string, agent *types.CustomAgent) (bool, error)
	// FilterAccessibleAgents filters a list of Agents to those accessible by the caller (union of all matched departments & personal grants).
	FilterAccessibleAgents(ctx context.Context, tenantID uint64, callerID string, callerRole types.TenantRole, agents []*types.CustomAgent) ([]*types.CustomAgent, error)

	// CanAccessKnowledgeBase checks whether caller in tenantID can view/use the given Knowledge Base.
	CanAccessKnowledgeBase(ctx context.Context, tenantID uint64, callerID string, callerRole types.TenantRole, kb *types.KnowledgeBase) (bool, error)
	// CanAccessKnowledgeBaseID checks same-tenant KB visibility by ID.
	CanAccessKnowledgeBaseID(ctx context.Context, tenantID uint64, callerID string, callerRole types.TenantRole, kbID string) (bool, error)
	// FilterAccessibleKnowledgeBases filters a list of Knowledge Bases to those accessible by the caller.
	FilterAccessibleKnowledgeBases(ctx context.Context, tenantID uint64, callerID string, callerRole types.TenantRole, kbs []*types.KnowledgeBase) ([]*types.KnowledgeBase, error)
}
