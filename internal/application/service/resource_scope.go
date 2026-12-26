package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/config"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type scopePrincipalKey struct {
	targetType string
	targetID   string
}

type resourceAccessService struct {
	scopeRepo interfaces.ResourceScopeRepository
	wecomRepo interfaces.WeComRepository
	wecomSvc  interfaces.WeComService
	userRepo  interfaces.UserRepository
	kbRepo    interfaces.KnowledgeBaseRepository
	cfg       *config.Config
}

// NewResourceAccessService constructs the unified Enterprise WeChat department/member
// and local-user scope service for all Agents (custom + built-in) and Knowledge Bases.
func NewResourceAccessService(
	scopeRepo interfaces.ResourceScopeRepository,
	wecomRepo interfaces.WeComRepository,
	wecomSvc interfaces.WeComService,
	userRepo interfaces.UserRepository,
	kbRepo interfaces.KnowledgeBaseRepository,
	cfg *config.Config,
) interfaces.ResourceAccessService {
	return &resourceAccessService{
		scopeRepo: scopeRepo,
		wecomRepo: wecomRepo,
		wecomSvc:  wecomSvc,
		userRepo:  userRepo,
		kbRepo:    kbRepo,
		cfg:       cfg,
	}
}

func (s *resourceAccessService) currentCorpID(ctx context.Context) string {
	if s.wecomSvc != nil {
		if st, err := s.wecomSvc.GetRuntimeSettings(ctx); err == nil && st != nil {
			return strings.TrimSpace(st.CorpID)
		}
	}
	if s.cfg != nil && s.cfg.WeComAuth != nil {
		return strings.TrimSpace(s.cfg.WeComAuth.CorpID)
	}
	return ""
}

// isWorkspaceCallerExempt reports whether the caller bypasses department/member
// visibility restrictions across the active workspace:
//   - Synthetic machine/API-key/IM/Embed principals or background workers without a human caller
//   - Workspace Admin or Owner
//   - Platform SystemAdmin or cross-tenant superuser
func (s *resourceAccessService) isWorkspaceCallerExempt(
	ctx context.Context,
	callerID string,
	callerRole types.TenantRole,
	loadedUser *types.User,
) bool {
	if _, isAPIKey := types.TenantAPIKeyScopeFromContext(ctx); isAPIKey {
		return true
	}
	if ctx != nil && ctx.Value(types.EmbedChannelContextKey) != nil {
		return true
	}
	if callerID == "" || types.IsSyntheticUserID(callerID) {
		return true
	}
	if callerRole.HasPermission(types.TenantRoleAdmin) {
		return true
	}
	if types.IsSystemAdminFromContext(ctx) {
		return true
	}
	if loadedUser != nil {
		if loadedUser.IsSystemAdmin {
			return true
		}
		if loadedUser.CanAccessAllTenants && s.cfg != nil && s.cfg.Tenant != nil && s.cfg.Tenant.EnableCrossTenantAccess {
			return true
		}
	}
	return false
}

func (s *resourceAccessService) loadUser(ctx context.Context, callerID string) *types.User {
	if callerID == "" || types.IsSyntheticUserID(callerID) {
		return nil
	}
	if ctx != nil {
		if ctxUser, ok := ctx.Value(types.UserContextKey).(*types.User); ok && ctxUser != nil && ctxUser.ID == callerID {
			// If WeComUserID is already populated on context user, use it; otherwise refresh from DB
			// so recently bound WeCom identities take effect immediately without re-issuing JWT.
			if ctxUser.WeComUserID != nil && strings.TrimSpace(*ctxUser.WeComUserID) != "" {
				return ctxUser
			}
		}
	}
	if s.userRepo == nil {
		return nil
	}
	u, err := s.userRepo.GetUserByID(ctx, callerID)
	if err != nil {
		return nil
	}
	return u
}

// resolveCallerPrincipals computes the full union of principal keys held by callerID:
//   - (local_user, callerID)
//   - (wecom_user, wecom_user_id)
//   - (wecom_dept, dept_id) for EVERY direct and ancestor Enterprise WeChat department of the employee
func (s *resourceAccessService) resolveCallerPrincipals(
	ctx context.Context,
	callerID string,
	u *types.User,
) map[scopePrincipalKey]bool {
	principals := make(map[scopePrincipalKey]bool, 8)
	if callerID != "" {
		principals[scopePrincipalKey{targetType: types.ResourceScopeTargetLocalUser, targetID: callerID}] = true
	}
	if u == nil || u.WeComUserID == nil {
		return principals
	}
	wecomUID := strings.TrimSpace(*u.WeComUserID)
	if wecomUID == "" {
		return principals
	}
	principals[scopePrincipalKey{targetType: types.ResourceScopeTargetWeComUser, targetID: wecomUID}] = true

	var corpID string
	if u.WeComCorpID != nil {
		corpID = strings.TrimSpace(*u.WeComCorpID)
	}
	if corpID == "" {
		corpID = s.currentCorpID(ctx)
	}
	if corpID != "" && s.wecomSvc != nil {
		if deptSet, err := s.wecomSvc.ResolveUserDepartmentSet(ctx, corpID, wecomUID); err == nil {
			for deptID := range deptSet {
				principals[scopePrincipalKey{
					targetType: types.ResourceScopeTargetWeComDept,
					targetID:   strconv.FormatInt(deptID, 10),
				}] = true
			}
		}
	}
	return principals
}

func matchesTargets(principals map[scopePrincipalKey]bool, targets []*types.ResourceAccessTarget) bool {
	for _, t := range targets {
		if t == nil {
			continue
		}
		key := scopePrincipalKey{
			targetType: strings.TrimSpace(t.TargetType),
			targetID:   strings.TrimSpace(t.TargetID),
		}
		if principals[key] {
			return true
		}
	}
	return false
}

func effectiveScopeMode(scope *types.ResourceAccessScope) types.ResourceScopeMode {
	if scope != nil && scope.ScopeMode == types.ResourceScopeModeRestricted {
		return types.ResourceScopeModeRestricted
	}
	return types.ResourceScopeModeAll
}

func (s *resourceAccessService) GetScopeModesMap(
	ctx context.Context,
	tenantID uint64,
	resourceType types.ResourceScopeResourceType,
) (map[string]types.ResourceScopeMode, error) {
	out := make(map[string]types.ResourceScopeMode)
	if s.scopeRepo == nil || tenantID == 0 {
		return out, nil
	}
	scopes, _, err := s.scopeRepo.ListScopesByType(ctx, tenantID, resourceType)
	if err != nil {
		return nil, err
	}
	for resID, sc := range scopes {
		out[resID] = effectiveScopeMode(sc)
	}
	return out, nil
}

func (s *resourceAccessService) GetScopeView(
	ctx context.Context,
	tenantID uint64,
	resourceType types.ResourceScopeResourceType,
	resourceID string,
) (*types.ResourceAccessScopeView, error) {
	if !resourceType.IsValid() || strings.TrimSpace(resourceID) == "" {
		return nil, apperrors.NewBadRequestError("invalid resource scope identifier")
	}
	view := &types.ResourceAccessScopeView{
		ResourceType: resourceType,
		ResourceID:   resourceID,
		ScopeMode:    types.ResourceScopeModeAll,
		Targets:      []types.ResourceScopeTargetView{},
	}
	if s.scopeRepo == nil {
		return view, nil
	}
	scope, targets, err := s.scopeRepo.GetScope(ctx, tenantID, resourceType, resourceID)
	if err != nil {
		return nil, err
	}
	view.ScopeMode = effectiveScopeMode(scope)
	if len(targets) == 0 {
		return view, nil
	}

	corpID := s.currentCorpID(ctx)
	deptNames := make(map[string]string)
	if corpID != "" && s.wecomRepo != nil {
		if depts, dErr := s.wecomRepo.ListDepartments(ctx, corpID); dErr == nil {
			for _, d := range depts {
				if d != nil {
					deptNames[strconv.FormatInt(d.DeptID, 10)] = d.Name
				}
			}
		}
	}

	var localUserIDs []string
	for _, t := range targets {
		if t != nil && t.TargetType == types.ResourceScopeTargetLocalUser && t.TargetID != "" {
			localUserIDs = append(localUserIDs, t.TargetID)
		}
	}
	localUserMap := make(map[string]*types.User)
	if len(localUserIDs) > 0 && s.userRepo != nil {
		if users, uErr := s.userRepo.GetUsersByIDs(ctx, localUserIDs); uErr == nil {
			for _, u := range users {
				if u != nil {
					localUserMap[u.ID] = u
				}
			}
		}
	}

	view.Targets = make([]types.ResourceScopeTargetView, 0, len(targets))
	for _, t := range targets {
		if t == nil {
			continue
		}
		tv := types.ResourceScopeTargetView{
			TargetType: t.TargetType,
			TargetID:   t.TargetID,
		}
		switch t.TargetType {
		case types.ResourceScopeTargetWeComDept:
			if name, ok := deptNames[t.TargetID]; ok && name != "" {
				tv.TargetName = name
			} else {
				tv.TargetName = fmt.Sprintf("企微部门 #%s", t.TargetID)
			}
		case types.ResourceScopeTargetWeComUser:
			if corpID != "" && s.wecomRepo != nil {
				if m, mErr := s.wecomRepo.GetMember(ctx, corpID, t.TargetID); mErr == nil && m != nil {
					tv.TargetName = m.Name
					tv.Extra = m.Alias
					if tv.Extra == "" {
						tv.Extra = m.Email
					}
				}
			}
			if tv.TargetName == "" && s.wecomRepo != nil {
				if u, uErr := s.wecomRepo.GetUserByWeComUserID(ctx, t.TargetID); uErr == nil && u != nil {
					tv.TargetName = u.Username
					tv.Extra = u.Email
				}
			}
			if tv.TargetName == "" {
				tv.TargetName = t.TargetID
			}
		case types.ResourceScopeTargetLocalUser:
			if u, ok := localUserMap[t.TargetID]; ok && u != nil {
				tv.TargetName = u.Username
				tv.Extra = u.Email
			} else {
				tv.TargetName = t.TargetID
			}
		}
		view.Targets = append(view.Targets, tv)
	}
	return view, nil
}

func (s *resourceAccessService) UpdateScope(
	ctx context.Context,
	tenantID uint64,
	actorUserID string,
	resourceType types.ResourceScopeResourceType,
	resourceID string,
	req *types.UpdateResourceAccessScopeRequest,
) (*types.ResourceAccessScopeView, error) {
	if tenantID == 0 {
		return nil, apperrors.NewUnauthorizedError("missing workspace context")
	}
	if !resourceType.IsValid() || strings.TrimSpace(resourceID) == "" {
		return nil, apperrors.NewBadRequestError("invalid resource identifier")
	}
	if req == nil || !req.ScopeMode.IsValid() {
		return nil, apperrors.NewBadRequestError("scope_mode 必须为 all 或 restricted")
	}

	var targetRows []*types.ResourceAccessTarget
	if req.ScopeMode == types.ResourceScopeModeRestricted {
		seen := make(map[scopePrincipalKey]bool, len(req.Targets))
		for _, item := range req.Targets {
			tt := strings.TrimSpace(item.TargetType)
			tid := strings.TrimSpace(item.TargetID)
			if !types.IsValidResourceScopeTargetType(tt) {
				return nil, apperrors.NewBadRequestError(fmt.Sprintf("不支持的范围对象类型: %s", tt))
			}
			if tid == "" {
				continue
			}
			key := scopePrincipalKey{targetType: tt, targetID: tid}
			if seen[key] {
				continue
			}
			seen[key] = true
			targetRows = append(targetRows, &types.ResourceAccessTarget{
				TenantID:     tenantID,
				ResourceType: resourceType,
				ResourceID:   resourceID,
				TargetType:   tt,
				TargetID:     tid,
			})
		}
	}

	scopeRow := &types.ResourceAccessScope{
		TenantID:     tenantID,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		ScopeMode:    req.ScopeMode,
		UpdatedBy:    actorUserID,
	}
	if err := s.scopeRepo.SaveScope(ctx, scopeRow, targetRows); err != nil {
		return nil, err
	}
	return s.GetScopeView(ctx, tenantID, resourceType, resourceID)
}

func (s *resourceAccessService) CanAccessAgent(
	ctx context.Context,
	tenantID uint64,
	callerID string,
	callerRole types.TenantRole,
	agent *types.CustomAgent,
) (bool, error) {
	if agent == nil {
		return false, nil
	}
	if s.scopeRepo == nil || tenantID == 0 {
		return true, nil
	}
	scope, targets, err := s.scopeRepo.GetScope(ctx, tenantID, types.ResourceScopeTypeAgent, agent.ID)
	if err != nil {
		return false, err
	}
	mode := effectiveScopeMode(scope)
	agent.ScopeMode = mode
	if mode != types.ResourceScopeModeRestricted {
		return true, nil
	}
	if !agent.IsBuiltin && agent.CreatedBy != "" && agent.CreatedBy == callerID {
		return true, nil
	}
	u := s.loadUser(ctx, callerID)
	if s.isWorkspaceCallerExempt(ctx, callerID, callerRole, u) {
		return true, nil
	}
	principals := s.resolveCallerPrincipals(ctx, callerID, u)
	return matchesTargets(principals, targets), nil
}

func (s *resourceAccessService) CanWeComSenderAccessAgent(
	ctx context.Context,
	tenantID uint64,
	wecomUserID string,
	agent *types.CustomAgent,
) (bool, error) {
	if agent == nil {
		return false, nil
	}
	wecomUserID = strings.TrimSpace(wecomUserID)
	if s.scopeRepo == nil || tenantID == 0 || wecomUserID == "" {
		return true, nil
	}
	scope, targets, err := s.scopeRepo.GetScope(ctx, tenantID, types.ResourceScopeTypeAgent, agent.ID)
	if err != nil {
		return false, err
	}
	if effectiveScopeMode(scope) != types.ResourceScopeModeRestricted {
		return true, nil
	}

	principals := map[scopePrincipalKey]bool{
		{targetType: types.ResourceScopeTargetWeComUser, targetID: wecomUserID}: true,
	}
	corpID := s.currentCorpID(ctx)

	if s.wecomRepo != nil {
		if boundUser, uErr := s.wecomRepo.GetUserByWeComUserID(ctx, wecomUserID); uErr == nil && boundUser != nil {
			if boundUser.IsSystemAdmin || (!agent.IsBuiltin && agent.CreatedBy != "" && agent.CreatedBy == boundUser.ID) {
				return true, nil
			}
			principals[scopePrincipalKey{targetType: types.ResourceScopeTargetLocalUser, targetID: boundUser.ID}] = true
			if boundUser.WeComCorpID != nil && strings.TrimSpace(*boundUser.WeComCorpID) != "" {
				corpID = strings.TrimSpace(*boundUser.WeComCorpID)
			}
		}
	}
	if corpID != "" && s.wecomSvc != nil {
		if deptSet, dErr := s.wecomSvc.ResolveUserDepartmentSet(ctx, corpID, wecomUserID); dErr == nil {
			for deptID := range deptSet {
				principals[scopePrincipalKey{
					targetType: types.ResourceScopeTargetWeComDept,
					targetID:   strconv.FormatInt(deptID, 10),
				}] = true
			}
		}
	}
	return matchesTargets(principals, targets), nil
}

func (s *resourceAccessService) FilterAccessibleAgents(
	ctx context.Context,
	tenantID uint64,
	callerID string,
	callerRole types.TenantRole,
	agents []*types.CustomAgent,
) ([]*types.CustomAgent, error) {
	if len(agents) == 0 || s.scopeRepo == nil || tenantID == 0 {
		return agents, nil
	}
	scopes, targetsByID, err := s.scopeRepo.ListScopesByType(ctx, tenantID, types.ResourceScopeTypeAgent)
	if err != nil {
		return nil, err
	}
	for _, ag := range agents {
		if ag != nil {
			ag.ScopeMode = effectiveScopeMode(scopes[ag.ID])
		}
	}

	u := s.loadUser(ctx, callerID)
	if s.isWorkspaceCallerExempt(ctx, callerID, callerRole, u) {
		return agents, nil
	}
	principals := s.resolveCallerPrincipals(ctx, callerID, u)
	filtered := make([]*types.CustomAgent, 0, len(agents))
	for _, ag := range agents {
		if ag == nil {
			continue
		}
		if ag.ScopeMode != types.ResourceScopeModeRestricted {
			filtered = append(filtered, ag)
			continue
		}
		if !ag.IsBuiltin && ag.CreatedBy != "" && ag.CreatedBy == callerID {
			filtered = append(filtered, ag)
			continue
		}
		if matchesTargets(principals, targetsByID[ag.ID]) {
			filtered = append(filtered, ag)
		}
	}
	return filtered, nil
}

func (s *resourceAccessService) CanAccessKnowledgeBase(
	ctx context.Context,
	tenantID uint64,
	callerID string,
	callerRole types.TenantRole,
	kb *types.KnowledgeBase,
) (bool, error) {
	if kb == nil {
		return false, nil
	}
	if s.scopeRepo == nil || tenantID == 0 {
		return true, nil
	}
	scope, targets, err := s.scopeRepo.GetScope(ctx, tenantID, types.ResourceScopeTypeKnowledgeBase, kb.ID)
	if err != nil {
		return false, err
	}
	mode := effectiveScopeMode(scope)
	kb.ScopeMode = mode
	if mode != types.ResourceScopeModeRestricted {
		return true, nil
	}
	if kb.CreatorID != "" && kb.CreatorID == callerID {
		return true, nil
	}
	u := s.loadUser(ctx, callerID)
	if s.isWorkspaceCallerExempt(ctx, callerID, callerRole, u) {
		return true, nil
	}
	principals := s.resolveCallerPrincipals(ctx, callerID, u)
	return matchesTargets(principals, targets), nil
}

// CanAccessKnowledgeBaseID checks same-tenant KB visibility by ID (used by access.KBPermissions.Check).
func (s *resourceAccessService) CanAccessKnowledgeBaseID(
	ctx context.Context,
	tenantID uint64,
	callerID string,
	callerRole types.TenantRole,
	kbID string,
) (bool, error) {
	if kbID == "" {
		return false, nil
	}
	if s.scopeRepo == nil || tenantID == 0 {
		return true, nil
	}
	scope, targets, err := s.scopeRepo.GetScope(ctx, tenantID, types.ResourceScopeTypeKnowledgeBase, kbID)
	if err != nil {
		return false, err
	}
	if effectiveScopeMode(scope) != types.ResourceScopeModeRestricted {
		return true, nil
	}
	u := s.loadUser(ctx, callerID)
	if s.isWorkspaceCallerExempt(ctx, callerID, callerRole, u) {
		return true, nil
	}
	if s.kbRepo != nil && callerID != "" {
		if kb, kbErr := s.kbRepo.GetKnowledgeBaseByID(ctx, kbID); kbErr == nil && kb != nil {
			if kb.CreatorID != "" && kb.CreatorID == callerID {
				return true, nil
			}
		}
	}
	principals := s.resolveCallerPrincipals(ctx, callerID, u)
	return matchesTargets(principals, targets), nil
}

func (s *resourceAccessService) FilterAccessibleKnowledgeBases(
	ctx context.Context,
	tenantID uint64,
	callerID string,
	callerRole types.TenantRole,
	kbs []*types.KnowledgeBase,
) ([]*types.KnowledgeBase, error) {
	if len(kbs) == 0 || s.scopeRepo == nil || tenantID == 0 {
		return kbs, nil
	}
	scopes, targetsByID, err := s.scopeRepo.ListScopesByType(ctx, tenantID, types.ResourceScopeTypeKnowledgeBase)
	if err != nil {
		return nil, err
	}
	for _, kb := range kbs {
		if kb != nil {
			kb.ScopeMode = effectiveScopeMode(scopes[kb.ID])
		}
	}

	u := s.loadUser(ctx, callerID)
	if s.isWorkspaceCallerExempt(ctx, callerID, callerRole, u) {
		return kbs, nil
	}
	principals := s.resolveCallerPrincipals(ctx, callerID, u)
	filtered := make([]*types.KnowledgeBase, 0, len(kbs))
	for _, kb := range kbs {
		if kb == nil {
			continue
		}
		if kb.ScopeMode != types.ResourceScopeModeRestricted {
			filtered = append(filtered, kb)
			continue
		}
		if kb.CreatorID != "" && kb.CreatorID == callerID {
			filtered = append(filtered, kb)
			continue
		}
		if matchesTargets(principals, targetsByID[kb.ID]) {
			filtered = append(filtered, kb)
		}
	}
	return filtered, nil
}
