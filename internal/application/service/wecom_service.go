package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/config"
	infrawecom "github.com/Tencent/WeKnora/internal/infrastructure/wecom"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
)

const (
	wecomSyncRedisLockKey = "kdknow:wecom:contacts_sync_lock"
	wecomSettingsCacheTTL = 3 * time.Second
)

var nonUsernameCharRE = regexp.MustCompile(`[^a-zA-Z0-9_\p{Han}]+`)

type wecomService struct {
	cfg           *config.Config
	repo          interfaces.WeComRepository
	userRepo      interfaces.UserRepository
	tokenRepo     interfaces.AuthTokenRepository
	userService   interfaces.UserService
	tenantService interfaces.TenantService
	memberService interfaces.TenantMemberService
	tenantRepo    interfaces.TenantRepository
	redisClient   *redis.Client
	client        *infrawecom.Client

	settingsMu      sync.RWMutex
	cachedSettings  *types.WeComRuntimeSettings
	settingsCacheAt time.Time

	syncMu     sync.Mutex
	syncStatus types.WeComSyncStatus

	bgCancel context.CancelFunc
	bgWg     sync.WaitGroup
}

// NewWeComService constructs the Enterprise WeChat authentication, contacts sync, and role union service.
func NewWeComService(
	cfg *config.Config,
	repo interfaces.WeComRepository,
	userRepo interfaces.UserRepository,
	tokenRepo interfaces.AuthTokenRepository,
	userService interfaces.UserService,
	tenantService interfaces.TenantService,
	memberService interfaces.TenantMemberService,
	tenantRepo interfaces.TenantRepository,
	redisClient *redis.Client,
) interfaces.WeComService {
	svc := &wecomService{
		cfg:           cfg,
		repo:          repo,
		userRepo:      userRepo,
		tokenRepo:     tokenRepo,
		userService:   userService,
		tenantService: tenantService,
		memberService: memberService,
		tenantRepo:    tenantRepo,
		redisClient:   redisClient,
		client:        infrawecom.NewClient(),
	}
	svc.startBackgroundSync()
	return svc
}

// Stop terminates the background contacts sync loop cleanly.
func (s *wecomService) Stop() {
	if s.bgCancel != nil {
		s.bgCancel()
		s.bgWg.Wait()
	}
}

func encryptSecret(plain string) string {
	plain = strings.TrimSpace(plain)
	if plain == "" {
		return ""
	}
	if key := secutils.GetAESKey(); len(key) > 0 {
		if enc, err := secutils.EncryptAESGCM(plain, key); err == nil {
			return enc
		}
	}
	return plain
}

func decryptSecret(stored string) string {
	stored = strings.TrimSpace(stored)
	if stored == "" {
		return ""
	}
	if plain, ok := secutils.DecryptStoredSecretLenient(stored); ok {
		return plain
	}
	return stored
}

func forcePasswordLoginFromEnv(cfg *config.Config) bool {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("WEKNORA_FORCE_PASSWORD_LOGIN")), "true") {
		return true
	}
	return cfg != nil && cfg.WeComAuth != nil && cfg.WeComAuth.ForcePasswordLogin
}

func normalizeWeComDefaultRole(role types.TenantRole) types.TenantRole {
	switch role {
	case types.TenantRoleViewer, types.TenantRoleContributor, types.TenantRoleAdmin, types.TenantRoleOwner:
		return role
	default:
		return types.TenantRoleViewer
	}
}

func (s *wecomService) defaultSettingsFromConfig() *types.WeComRuntimeSettings {
	out := &types.WeComRuntimeSettings{
		Enabled:             false,
		PasswordLoginEnable: true,
		ForcePasswordEnv:    forcePasswordLoginFromEnv(s.cfg),
		APIBaseURL:          infrawecom.DefaultAPIBaseURL,
		DefaultEmailDomain:  "wecom.local",
		AutoLinkByEmail:     true,
		DefaultRole:         types.TenantRoleViewer,
		SyncIntervalMinutes: 15,
	}
	if s.cfg != nil && s.cfg.WeComAuth != nil {
		wc := s.cfg.WeComAuth
		out.Enabled = wc.Enable
		if wc.PasswordLoginEnabled != nil {
			out.PasswordLoginEnable = *wc.PasswordLoginEnabled
		}
		out.CorpID = strings.TrimSpace(wc.CorpID)
		out.AgentID = strings.TrimSpace(wc.AgentID)
		out.CorpSecret = strings.TrimSpace(wc.CorpSecret)
		out.HasCorpSecret = out.CorpSecret != ""
		out.ContactsSecret = strings.TrimSpace(wc.ContactsSecret)
		out.HasContactsSecret = out.ContactsSecret != ""
		if strings.TrimSpace(wc.APIBaseURL) != "" {
			out.APIBaseURL = strings.TrimSpace(wc.APIBaseURL)
		}
		if strings.TrimSpace(wc.DefaultEmailDomain) != "" {
			out.DefaultEmailDomain = strings.TrimSpace(wc.DefaultEmailDomain)
		}
		if wc.AutoLinkByEmail != nil {
			out.AutoLinkByEmail = *wc.AutoLinkByEmail
		}
		out.TargetTenantID = wc.TargetTenantID
		out.DefaultRole = normalizeWeComDefaultRole(types.TenantRole(strings.ToLower(strings.TrimSpace(wc.DefaultRole))))
		if wc.SyncIntervalMinutes > 0 {
			out.SyncIntervalMinutes = wc.SyncIntervalMinutes
		}
	}
	if out.ForcePasswordEnv {
		out.PasswordLoginEnable = true
	}
	return out
}

func cloneRuntimeSettings(in *types.WeComRuntimeSettings) *types.WeComRuntimeSettings {
	if in == nil {
		return nil
	}
	cp := *in
	return &cp
}

func (s *wecomService) GetRuntimeSettings(ctx context.Context) (*types.WeComRuntimeSettings, error) {
	s.settingsMu.RLock()
	if s.cachedSettings != nil && time.Since(s.settingsCacheAt) < wecomSettingsCacheTTL {
		cp := cloneRuntimeSettings(s.cachedSettings)
		s.settingsMu.RUnlock()
		if forcePasswordLoginFromEnv(s.cfg) {
			cp.ForcePasswordEnv = true
			cp.PasswordLoginEnable = true
		}
		return cp, nil
	}
	s.settingsMu.RUnlock()

	base := s.defaultSettingsFromConfig()
	if s.repo != nil {
		row, err := s.repo.GetAuthSettingsRow(ctx)
		if err != nil {
			logger.Warnf(ctx, "[WeCom] failed to read wecom_auth_settings row, using config fallback: %v", err)
		} else if row != nil {
			base.Enabled = row.Enabled
			base.PasswordLoginEnable = row.PasswordLoginEnabled
			base.CorpID = strings.TrimSpace(row.CorpID)
			base.AgentID = strings.TrimSpace(row.AgentID)
			base.CorpSecret = decryptSecret(row.CorpSecretEncrypted)
			base.HasCorpSecret = base.CorpSecret != ""
			base.ContactsSecret = decryptSecret(row.ContactsSecretEncrypted)
			base.HasContactsSecret = base.ContactsSecret != ""
			if strings.TrimSpace(row.APIBaseURL) != "" {
				base.APIBaseURL = strings.TrimSpace(row.APIBaseURL)
			}
			if strings.TrimSpace(row.DefaultEmailDomain) != "" {
				base.DefaultEmailDomain = strings.TrimSpace(row.DefaultEmailDomain)
			}
			base.AutoLinkByEmail = row.AutoLinkByEmail
			base.TargetTenantID = row.TargetTenantID
			base.DefaultRole = normalizeWeComDefaultRole(row.DefaultRole)
			if row.SyncIntervalMinutes > 0 {
				base.SyncIntervalMinutes = row.SyncIntervalMinutes
			}
		}
	}
	if forcePasswordLoginFromEnv(s.cfg) {
		base.ForcePasswordEnv = true
		base.PasswordLoginEnable = true
	}

	s.settingsMu.Lock()
	s.cachedSettings = cloneRuntimeSettings(base)
	s.settingsCacheAt = time.Now()
	s.settingsMu.Unlock()
	return base, nil
}

func (s *wecomService) IsPasswordLoginEnabled(ctx context.Context) bool {
	if forcePasswordLoginFromEnv(s.cfg) {
		return true
	}
	st, err := s.GetRuntimeSettings(ctx)
	if err != nil || st == nil {
		return true
	}
	return st.PasswordLoginEnable
}

func (s *wecomService) UpdateRuntimeSettings(
	ctx context.Context,
	actorUserID string,
	req *types.WeComAdminSettingsUpdateRequest,
) (*types.WeComRuntimeSettings, error) {
	if req == nil {
		return s.GetRuntimeSettings(ctx)
	}
	cur, err := s.GetRuntimeSettings(ctx)
	if err != nil {
		return nil, err
	}

	if req.Enabled != nil {
		cur.Enabled = *req.Enabled
	}
	if req.PasswordLoginEnable != nil {
		cur.PasswordLoginEnable = *req.PasswordLoginEnable
	}
	if req.CorpID != nil {
		cur.CorpID = strings.TrimSpace(*req.CorpID)
	}
	if req.AgentID != nil {
		cur.AgentID = strings.TrimSpace(*req.AgentID)
	}
	if req.CorpSecret != nil && strings.TrimSpace(*req.CorpSecret) != "" {
		cur.CorpSecret = strings.TrimSpace(*req.CorpSecret)
		cur.HasCorpSecret = true
	}
	if req.ClearContactsSecret != nil && *req.ClearContactsSecret {
		cur.ContactsSecret = ""
		cur.HasContactsSecret = false
	} else if req.ContactsSecret != nil && strings.TrimSpace(*req.ContactsSecret) != "" {
		cur.ContactsSecret = strings.TrimSpace(*req.ContactsSecret)
		cur.HasContactsSecret = true
	}
	if req.APIBaseURL != nil {
		v := strings.TrimSpace(*req.APIBaseURL)
		if v == "" {
			v = infrawecom.DefaultAPIBaseURL
		}
		cur.APIBaseURL = v
	}
	if req.DefaultEmailDomain != nil {
		d := strings.TrimPrefix(strings.TrimSpace(*req.DefaultEmailDomain), "@")
		if d == "" {
			d = "wecom.local"
		}
		cur.DefaultEmailDomain = d
	}
	if req.AutoLinkByEmail != nil {
		cur.AutoLinkByEmail = *req.AutoLinkByEmail
	}
	if req.TargetTenantID != nil {
		cur.TargetTenantID = *req.TargetTenantID
	}
	if req.DefaultRole != nil {
		cur.DefaultRole = normalizeWeComDefaultRole(*req.DefaultRole)
	}
	if req.SyncIntervalMinutes != nil {
		interval := *req.SyncIntervalMinutes
		if interval < 1 {
			interval = 1
		}
		if interval > 1440 {
			interval = 1440
		}
		cur.SyncIntervalMinutes = interval
	}

	if cur.Enabled {
		if cur.CorpID == "" || cur.AgentID == "" || cur.CorpSecret == "" {
			return nil, errors.New("启用企业微信扫码登录前，必须填写完整的 CorpID、AgentID 和应用 Secret")
		}
	}

	// Anti-lockout safety check before disabling password login
	if !cur.PasswordLoginEnable && !forcePasswordLoginFromEnv(s.cfg) {
		if !cur.Enabled || cur.CorpID == "" || cur.AgentID == "" || cur.CorpSecret == "" {
			return nil, errors.New("不能在未启用并完整配置企业微信登录时关闭账号密码登录")
		}
		adminCount, _ := s.repo.CountActiveWeComSystemAdmins(ctx)
		ruleAdminCount, _ := s.repo.CountSystemAdminRoleRules(ctx)
		if adminCount == 0 && ruleAdminCount == 0 {
			return nil, errors.New("防锁死保护：当前没有任何已绑定企业微信的系统管理员，也未在「角色映射规则」中指定任何企业微信成员/部门为系统管理员。请先添加一条系统管理员规则或使用企微扫码绑定管理员后再关闭账号密码登录")
		}
	}

	// Resolve default target workspace if still 0 and actor has a workspace
	if cur.TargetTenantID == 0 {
		if tid, ok := types.TenantIDFromContext(ctx); ok && tid > 0 {
			cur.TargetTenantID = tid
		}
	}

	row := &types.WeComAuthSettingRow{
		ID:                      1,
		Enabled:                 cur.Enabled,
		PasswordLoginEnabled:    cur.PasswordLoginEnable,
		CorpID:                  cur.CorpID,
		AgentID:                 cur.AgentID,
		CorpSecretEncrypted:     encryptSecret(cur.CorpSecret),
		ContactsSecretEncrypted: encryptSecret(cur.ContactsSecret),
		APIBaseURL:              cur.APIBaseURL,
		DefaultEmailDomain:      cur.DefaultEmailDomain,
		AutoLinkByEmail:         cur.AutoLinkByEmail,
		TargetTenantID:          cur.TargetTenantID,
		DefaultRole:             cur.DefaultRole,
		SyncIntervalMinutes:     cur.SyncIntervalMinutes,
		UpdatedBy:               actorUserID,
	}
	if err := s.repo.SaveAuthSettingsRow(ctx, row); err != nil {
		return nil, fmt.Errorf("保存企业微信配置失败: %w", err)
	}

	s.settingsMu.Lock()
	s.cachedSettings = nil
	s.settingsMu.Unlock()

	return s.GetRuntimeSettings(ctx)
}

func (s *wecomService) TestConnection(
	ctx context.Context,
	req *types.WeComConnectionTestRequest,
) (*types.WeComConnectionTestResponse, error) {
	cur, err := s.GetRuntimeSettings(ctx)
	if err != nil {
		return nil, err
	}
	corpID := strings.TrimSpace(req.CorpID)
	if corpID == "" {
		corpID = cur.CorpID
	}
	agentID := strings.TrimSpace(req.AgentID)
	if agentID == "" {
		agentID = cur.AgentID
	}
	corpSecret := strings.TrimSpace(req.CorpSecret)
	if corpSecret == "" {
		corpSecret = cur.CorpSecret
	}
	contactsSecret := strings.TrimSpace(req.ContactsSecret)
	if contactsSecret == "" {
		contactsSecret = cur.ContactsSecret
	}
	apiBase := strings.TrimSpace(req.APIBaseURL)
	if apiBase == "" {
		apiBase = cur.APIBaseURL
	}
	if corpID == "" || agentID == "" || corpSecret == "" {
		return nil, errors.New("请填写 CorpID、AgentID 和应用 Secret")
	}

	agentInfo, err := s.client.GetAgentInfo(ctx, apiBase, corpID, corpSecret, agentID)
	if err != nil {
		return &types.WeComConnectionTestResponse{
			Success: false,
			Message: err.Error(),
		}, nil
	}

	depts, _, warning, dErr := s.client.FetchContactsDirectory(ctx, apiBase, corpID, agentID, corpSecret, contactsSecret)
	if dErr != nil {
		return &types.WeComConnectionTestResponse{
			Success:   true,
			AgentName: agentInfo.Name,
			Warning:   "应用凭证验证成功，但拉取通讯录受限：" + dErr.Error(),
			Message:   "企业微信应用连接成功",
		}, nil
	}
	return &types.WeComConnectionTestResponse{
		Success:         true,
		AgentName:       agentInfo.Name,
		DepartmentCount: len(depts),
		Warning:         warning,
		Message:         fmt.Sprintf("连接成功（应用：%s，可见部门：%d 个）", agentInfo.Name, len(depts)),
	}, nil
}

func (s *wecomService) startBackgroundSync() {
	ctx, cancel := context.WithCancel(context.Background())
	s.bgCancel = cancel
	s.bgWg.Add(1)
	go func() {
		defer s.bgWg.Done()
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()

		var lastAttempt time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				st, err := s.GetRuntimeSettings(ctx)
				if err != nil || st == nil || !st.Enabled || st.CorpID == "" || st.CorpSecret == "" {
					continue
				}
				interval := time.Duration(st.SyncIntervalMinutes) * time.Minute
				if interval < time.Minute {
					interval = 15 * time.Minute
				}
				if !lastAttempt.IsZero() && time.Since(lastAttempt) < interval {
					continue
				}
				lastAttempt = time.Now()
				if s.redisClient != nil {
					ok, rErr := s.redisClient.SetNX(ctx, wecomSyncRedisLockKey, "1", interval/2+15*time.Second).Result()
					if rErr == nil && !ok {
						continue
					}
				}
				if _, sErr := s.TriggerSync(ctx); sErr != nil {
					logger.Warnf(ctx, "[WeCom] periodic contacts sync failed: %v", sErr)
				}
			}
		}
	}()
}

func (s *wecomService) GetSyncStatus(ctx context.Context) (*types.WeComSyncStatus, error) {
	st, _ := s.GetRuntimeSettings(ctx)
	corpID := ""
	if st != nil {
		corpID = st.CorpID
	}
	deptCount, memberCount := 0, 0
	if s.repo != nil {
		deptCount, memberCount, _ = s.repo.CountContacts(ctx, corpID)
	}
	s.syncMu.Lock()
	cp := s.syncStatus
	s.syncMu.Unlock()
	cp.DepartmentCount = deptCount
	cp.MemberCount = memberCount
	return &cp, nil
}

func (s *wecomService) TriggerSync(ctx context.Context) (*types.WeComSyncStatus, error) {
	st, err := s.GetRuntimeSettings(ctx)
	if err != nil {
		return nil, err
	}
	if st.CorpID == "" || st.CorpSecret == "" {
		return nil, errors.New("请先配置企业微信 CorpID 与应用 Secret")
	}

	s.syncMu.Lock()
	if s.syncStatus.Running {
		cp := s.syncStatus
		s.syncMu.Unlock()
		return &cp, nil
	}
	s.syncStatus.Running = true
	s.syncMu.Unlock()

	depts, members, warning, fetchErr := s.client.FetchContactsDirectory(
		ctx, st.APIBaseURL, st.CorpID, st.AgentID, st.CorpSecret, st.ContactsSecret,
	)

	now := time.Now().UTC()
	if fetchErr != nil {
		s.syncMu.Lock()
		s.syncStatus.Running = false
		s.syncStatus.LastSyncAt = &now
		s.syncStatus.LastSyncSuccess = false
		s.syncStatus.LastSyncError = fetchErr.Error()
		s.syncMu.Unlock()
		return s.GetSyncStatus(ctx)
	}

	if err := s.repo.ReplaceDepartments(ctx, st.CorpID, depts); err != nil {
		s.recordSyncFailure(now, err)
		return nil, err
	}
	if err := s.repo.ReplaceMembers(ctx, st.CorpID, members); err != nil {
		s.recordSyncFailure(now, err)
		return nil, err
	}

	// Reconcile existing WeCom-bound local users: offboard disabled/exited employees & recalculate role union!
	s.reconcileBoundUsersAfterSync(ctx, st, depts, members)

	s.syncMu.Lock()
	s.syncStatus.Running = false
	s.syncStatus.LastSyncAt = &now
	s.syncStatus.LastSyncSuccess = true
	s.syncStatus.LastSyncError = ""
	s.syncStatus.LastWarning = warning
	s.syncMu.Unlock()

	return s.GetSyncStatus(ctx)
}

func (s *wecomService) recordSyncFailure(now time.Time, err error) {
	s.syncMu.Lock()
	s.syncStatus.Running = false
	s.syncStatus.LastSyncAt = &now
	s.syncStatus.LastSyncSuccess = false
	s.syncStatus.LastSyncError = err.Error()
	s.syncMu.Unlock()
}

// buildParentMap builds dept_id -> parent_id lookup from synced departments.
func buildParentMap(depts []*types.WeComDepartment) map[int64]int64 {
	parents := make(map[int64]int64, len(depts))
	for _, d := range depts {
		parents[d.DeptID] = d.ParentID
	}
	return parents
}

// expandDepartmentsWithAncestors returns the union of directDepts and all their ancestor departments.
func expandDepartmentsWithAncestors(directDepts []int64, parentMap map[int64]int64) map[int64]bool {
	out := make(map[int64]bool, len(directDepts)*2)
	for _, id := range directDepts {
		cur := id
		for steps := 0; cur > 0 && steps < 64; steps++ {
			if out[cur] {
				break
			}
			out[cur] = true
			p, ok := parentMap[cur]
			if !ok || p == 0 || p == cur {
				break
			}
			cur = p
		}
	}
	return out
}

func (s *wecomService) ResolveUserDepartmentSet(ctx context.Context, corpID, wecomUserID string) (map[int64]bool, error) {
	if strings.TrimSpace(wecomUserID) == "" {
		return map[int64]bool{}, nil
	}
	if corpID == "" {
		if st, _ := s.GetRuntimeSettings(ctx); st != nil {
			corpID = st.CorpID
		}
	}
	member, err := s.repo.GetMember(ctx, corpID, wecomUserID)
	if err != nil || member == nil {
		return map[int64]bool{}, err
	}
	depts, err := s.repo.ListDepartments(ctx, corpID)
	if err != nil {
		return expandDepartmentsWithAncestors(member.DepartmentIDs, nil), nil
	}
	return expandDepartmentsWithAncestors(member.DepartmentIDs, buildParentMap(depts)), nil
}

// computeRoleUnion evaluates the union of capabilities across defaultRole and all matching
// department (including ancestor departments) and user role rules.
func computeRoleUnion(
	defaultRole types.TenantRole,
	wecomUserID string,
	deptSet map[int64]bool,
	rules []*types.WeComRoleRule,
) (types.TenantRole, bool) {
	effectiveRole := normalizeWeComDefaultRole(defaultRole)
	isSysAdmin := false
	for _, r := range rules {
		if r == nil {
			continue
		}
		matched := false
		switch r.TargetType {
		case types.WeComTargetTypeUser:
			matched = strings.EqualFold(strings.TrimSpace(r.TargetID), strings.TrimSpace(wecomUserID))
		case types.WeComTargetTypeDepartment:
			if deptID, err := strconv.ParseInt(strings.TrimSpace(r.TargetID), 10, 64); err == nil {
				matched = deptSet[deptID]
			}
		}
		if !matched {
			continue
		}
		if r.TenantRole.IsValid() && r.TenantRole.Level() > effectiveRole.Level() {
			effectiveRole = r.TenantRole
		}
		if r.IsSystemAdmin {
			isSysAdmin = true
		}
	}
	return effectiveRole, isSysAdmin
}

func (s *wecomService) resolveTargetTenantID(ctx context.Context, st *types.WeComRuntimeSettings) uint64 {
	if st != nil && st.TargetTenantID > 0 {
		if t, err := s.tenantService.GetTenantByID(ctx, st.TargetTenantID); err == nil && t != nil {
			return t.ID
		}
	}
	if s.tenantRepo != nil {
		if tenants, err := s.tenantRepo.ListTenants(ctx); err == nil {
			for _, t := range tenants {
				if t != nil && (t.Status == "" || t.Status == "active") {
					return t.ID
				}
			}
		}
	}
	return 0
}

func (s *wecomService) reconcileBoundUsersAfterSync(
	ctx context.Context,
	st *types.WeComRuntimeSettings,
	depts []*types.WeComDepartment,
	members []*types.WeComMember,
) {
	boundUsers, err := s.repo.ListWeComBoundUsers(ctx)
	if err != nil || len(boundUsers) == 0 {
		return
	}
	memberByID := make(map[string]*types.WeComMember, len(members))
	for _, m := range members {
		memberByID[m.WeComUserID] = m
	}
	parentMap := buildParentMap(depts)
	targetTenantID := s.resolveTargetTenantID(ctx, st)
	var rules []*types.WeComRoleRule
	if targetTenantID > 0 {
		rules, _ = s.repo.ListRoleRules(ctx, targetTenantID)
	}

	for _, u := range boundUsers {
		if u == nil || u.WeComUserID == nil || *u.WeComUserID == "" {
			continue
		}
		wid := *u.WeComUserID
		m, exists := memberByID[wid]
		if !exists || !m.IsAllowedToLogin() {
			// Offboarded or disabled in Enterprise WeChat -> revoke active sessions & disable local login
			if u.IsActive {
				if _, sErr := s.userRepo.SetUserActive(ctx, u.ID, "", false); sErr != nil {
					logger.Warnf(ctx, "[WeCom] skip auto-disabling offboarded user %s (%s): %v", u.Username, wid, sErr)
				} else if s.tokenRepo != nil {
					_ = s.tokenRepo.RevokeTokensByUserID(ctx, u.ID)
				}
			}
			continue
		}

		// Re-apply union role and backfill real contacts email if user previously had a placeholder email
		deptSet := expandDepartmentsWithAncestors(m.DepartmentIDs, parentMap)
		unionRole, grantSysAdmin := computeRoleUnion(st.DefaultRole, wid, deptSet, rules)
		userChanged := false
		if grantSysAdmin && !u.IsSystemAdmin {
			u.IsSystemAdmin = true
			userChanged = true
		}
		if s.maybeUpdateBoundUserEmail(ctx, u, m.Email) {
			userChanged = true
		}
		if userChanged {
			_ = s.userRepo.UpdateUser(ctx, u)
		}
		if targetTenantID > 0 && s.memberService != nil {
			s.ensureWorkspaceRole(ctx, u.ID, targetTenantID, unionRole)
		}
	}
}

func (s *wecomService) ensureWorkspaceRole(
	ctx context.Context,
	userID string,
	tenantID uint64,
	targetRole types.TenantRole,
) {
	if tenantID == 0 || s.memberService == nil {
		return
	}
	existing, err := s.memberService.GetMembership(ctx, userID, tenantID)
	if err != nil {
		logger.Warnf(ctx, "[WeCom] GetMembership failed user=%s tenant=%d: %v", userID, tenantID, err)
		return
	}
	if existing == nil {
		if _, addErr := s.memberService.AddMember(ctx, userID, tenantID, targetRole, nil); addErr != nil {
			logger.Warnf(ctx, "[WeCom] AddMember failed user=%s tenant=%d: %v", userID, tenantID, addErr)
		}
		return
	}
	// Never demote an existing workspace Owner via automated sync
	if existing.Role == types.TenantRoleOwner {
		return
	}
	if existing.Role != targetRole {
		if uErr := s.memberService.UpdateRole(ctx, userID, tenantID, targetRole); uErr != nil {
			logger.Warnf(ctx, "[WeCom] UpdateRole failed user=%s tenant=%d: %v", userID, tenantID, uErr)
		}
	}
}

func (s *wecomService) GetDepartmentTree(ctx context.Context) ([]*types.WeComDepartmentNode, error) {
	st, _ := s.GetRuntimeSettings(ctx)
	corpID := ""
	if st != nil {
		corpID = st.CorpID
	}
	depts, err := s.repo.ListDepartments(ctx, corpID)
	if err != nil {
		return nil, err
	}
	members, _ := s.repo.ListMembers(ctx, corpID, nil, "", 0)
	directCounts := make(map[int64]int)
	for _, m := range members {
		if !m.IsAllowedToLogin() {
			continue
		}
		for _, dID := range m.DepartmentIDs {
			directCounts[dID]++
		}
	}

	nodes := make(map[int64]*types.WeComDepartmentNode, len(depts))
	for _, d := range depts {
		nodes[d.DeptID] = &types.WeComDepartmentNode{
			DeptID:      d.DeptID,
			ParentID:    d.ParentID,
			Name:        d.Name,
			OrderNum:    d.OrderNum,
			MemberCount: directCounts[d.DeptID],
		}
	}

	var roots []*types.WeComDepartmentNode
	for _, d := range depts {
		node := nodes[d.DeptID]
		if d.ParentID != 0 && d.ParentID != d.DeptID {
			if parent, ok := nodes[d.ParentID]; ok {
				parent.Children = append(parent.Children, node)
				continue
			}
		}
		roots = append(roots, node)
	}
	return roots, nil
}

func (s *wecomService) SearchMembers(ctx context.Context, deptID *int64, query string, limit int) ([]*types.WeComMember, error) {
	st, _ := s.GetRuntimeSettings(ctx)
	corpID := ""
	if st != nil {
		corpID = st.CorpID
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	depts, _ := s.repo.ListDepartments(ctx, corpID)
	deptNames := make(map[int64]string, len(depts))
	childrenMap := make(map[int64][]int64)
	for _, d := range depts {
		deptNames[d.DeptID] = d.Name
		if d.ParentID != 0 && d.ParentID != d.DeptID {
			childrenMap[d.ParentID] = append(childrenMap[d.ParentID], d.DeptID)
		}
	}

	// If deptID is provided, expand to include all descendant departments!
	var allowedDepts map[int64]bool
	if deptID != nil && *deptID > 0 {
		allowedDepts = make(map[int64]bool)
		queue := []int64{*deptID}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			if allowedDepts[cur] {
				continue
			}
			allowedDepts[cur] = true
			queue = append(queue, childrenMap[cur]...)
		}
	}

	members, err := s.repo.ListMembers(ctx, corpID, nil, query, 0)
	if err != nil {
		return nil, err
	}
	out := make([]*types.WeComMember, 0, len(members))
	for _, m := range members {
		if !m.IsAllowedToLogin() {
			continue
		}
		if allowedDepts != nil {
			hit := false
			for _, id := range m.DepartmentIDs {
				if allowedDepts[id] {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
		}
		names := make([]string, 0, len(m.DepartmentIDs))
		for _, id := range m.DepartmentIDs {
			if n := deptNames[id]; n != "" {
				names = append(names, n)
			}
		}
		m.DepartmentNames = names
		out = append(out, m)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (s *wecomService) ListRoleRules(ctx context.Context, tenantID uint64) ([]*types.WeComRoleRule, error) {
	if tenantID == 0 {
		st, _ := s.GetRuntimeSettings(ctx)
		tenantID = s.resolveTargetTenantID(ctx, st)
	}
	rules, err := s.repo.ListRoleRules(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	st, _ := s.GetRuntimeSettings(ctx)
	corpID := ""
	if st != nil {
		corpID = st.CorpID
	}
	depts, _ := s.repo.ListDepartments(ctx, corpID)
	deptMap := make(map[string]string, len(depts))
	for _, d := range depts {
		deptMap[strconv.FormatInt(d.DeptID, 10)] = d.Name
	}
	for _, r := range rules {
		if r.TargetType == types.WeComTargetTypeDepartment {
			if n := deptMap[r.TargetID]; n != "" {
				r.TargetName = n
			}
		} else if r.TargetType == types.WeComTargetTypeUser && r.TargetName == "" {
			if m, _ := s.repo.GetMember(ctx, corpID, r.TargetID); m != nil && m.Name != "" {
				r.TargetName = m.Name
			}
		}
	}
	return rules, nil
}

func (s *wecomService) SaveRoleRule(ctx context.Context, actorUserID string, rule *types.WeComRoleRule) (*types.WeComRoleRule, error) {
	if rule == nil {
		return nil, errors.New("invalid role rule")
	}
	if rule.TargetType != types.WeComTargetTypeDepartment && rule.TargetType != types.WeComTargetTypeUser {
		return nil, errors.New("target_type must be wecom_dept or wecom_user")
	}
	rule.TargetID = strings.TrimSpace(rule.TargetID)
	if rule.TargetID == "" {
		return nil, errors.New("target_id is required")
	}
	if !rule.TenantRole.IsValid() {
		rule.TenantRole = types.TenantRoleViewer
	}
	st, _ := s.GetRuntimeSettings(ctx)
	if rule.TenantID == 0 {
		rule.TenantID = s.resolveTargetTenantID(ctx, st)
	}
	if rule.ID == "" {
		rule.ID = uuid.New().String()
	}
	rule.CreatedBy = actorUserID
	if err := s.repo.UpsertRoleRule(ctx, rule); err != nil {
		return nil, err
	}

	// Reconcile bound users right away so adding/changing a department or personal rule takes effect immediately!
	if st != nil && st.CorpID != "" {
		depts, _ := s.repo.ListDepartments(ctx, st.CorpID)
		members, _ := s.repo.ListMembers(ctx, st.CorpID, nil, "", 0)
		s.reconcileBoundUsersAfterSync(ctx, st, depts, members)
	}
	return rule, nil
}

func (s *wecomService) DeleteRoleRule(ctx context.Context, tenantID uint64, ruleID string) error {
	st, _ := s.GetRuntimeSettings(ctx)
	if tenantID == 0 {
		tenantID = s.resolveTargetTenantID(ctx, st)
	}
	if err := s.repo.DeleteRoleRule(ctx, tenantID, ruleID); err != nil {
		return err
	}
	// Anti-lockout safety: if password login was disabled and deleting this rule leaves zero WeCom system admins, warn/keep safe
	if st != nil && st.CorpID != "" {
		depts, _ := s.repo.ListDepartments(ctx, st.CorpID)
		members, _ := s.repo.ListMembers(ctx, st.CorpID, nil, "", 0)
		s.reconcileBoundUsersAfterSync(ctx, st, depts, members)
	}
	return nil
}

// mergeWeComMemberFields supplements missing profile fields (especially Email, Name, Avatar,
// Alias, and DepartmentIDs) on dst from src so redacted self-built app responses never wipe
// out fields previously obtained from Contacts Sync.
func mergeWeComMemberFields(dst, src *types.WeComMember) {
	if dst == nil || src == nil {
		return
	}
	if strings.TrimSpace(dst.Email) == "" && strings.TrimSpace(src.Email) != "" {
		dst.Email = strings.TrimSpace(src.Email)
	}
	if (strings.TrimSpace(dst.Name) == "" || dst.Name == dst.WeComUserID) &&
		strings.TrimSpace(src.Name) != "" && src.Name != src.WeComUserID {
		dst.Name = strings.TrimSpace(src.Name)
	}
	if strings.TrimSpace(dst.Alias) == "" && strings.TrimSpace(src.Alias) != "" {
		dst.Alias = strings.TrimSpace(src.Alias)
	}
	if strings.TrimSpace(dst.Avatar) == "" && strings.TrimSpace(src.Avatar) != "" {
		dst.Avatar = strings.TrimSpace(src.Avatar)
	}
	if len(dst.DepartmentIDs) == 0 && len(src.DepartmentIDs) > 0 {
		dst.DepartmentIDs = src.DepartmentIDs
	}
}

// maybeUpdateBoundUserEmail updates a WeCom-bound user's local Email to realContactsEmail
// when WeCom Contacts provides a valid email address that differs from user.Email and is
// not already occupied by another user account.
func (s *wecomService) maybeUpdateBoundUserEmail(ctx context.Context, user *types.User, realContactsEmail string) bool {
	if user == nil || s.userRepo == nil {
		return false
	}
	realEmail := strings.TrimSpace(realContactsEmail)
	if realEmail == "" || !strings.Contains(realEmail, "@") {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(user.Email), realEmail) {
		return false
	}
	existing, err := s.userRepo.GetUserByEmail(ctx, realEmail)
	if err == nil && existing != nil && existing.ID != user.ID {
		return false
	}
	user.Email = realEmail
	return true
}

// resolveLiveMemberForLogin fetches the logging-in employee's latest departments and contacts
// email, preferring ContactsSecret (which has full Contacts email read permission) over
// CorpSecret (which Enterprise WeChat redacts email on by default), enriching via OAuth
// user_ticket when available, and preserving any already-synced wecom_members email.
func (s *wecomService) resolveLiveMemberForLogin(
	ctx context.Context,
	st *types.WeComRuntimeSettings,
	ident *infrawecom.AuthUserIdentity,
) *types.WeComMember {
	var cached *types.WeComMember
	if s.repo != nil {
		cached, _ = s.repo.GetMember(ctx, st.CorpID, ident.UserID)
	}

	var member *types.WeComMember
	contactsSecret := strings.TrimSpace(st.ContactsSecret)
	corpSecret := strings.TrimSpace(st.CorpSecret)

	if s.client != nil {
		// 1. Prefer ContactsSecret first so cgi-bin/user/get returns unredacted Contacts email
		if contactsSecret != "" {
			if m, err := s.client.GetMemberDetail(ctx, st.APIBaseURL, st.CorpID, contactsSecret, ident.UserID); err == nil && m != nil {
				member = m
			}
		}
		// 2. Query CorpSecret if ContactsSecret was unset/failed, or to supplement any missing fields
		if corpSecret != "" && (member == nil || strings.TrimSpace(member.Email) == "" || len(member.DepartmentIDs) == 0) {
			if m, err := s.client.GetMemberDetail(ctx, st.APIBaseURL, st.CorpID, corpSecret, ident.UserID); err == nil && m != nil {
				if member == nil {
					member = m
				} else {
					mergeWeComMemberFields(member, m)
				}
			}
		}
		// 3. Enrich via OAuth2 user_ticket (cgi-bin/auth/getuserdetail) if email is still empty
		if (member == nil || strings.TrimSpace(member.Email) == "") && ident.UserTicket != "" && corpSecret != "" {
			if sens, err := s.client.GetAuthUserDetail(ctx, st.APIBaseURL, st.CorpID, corpSecret, ident.UserTicket); err == nil && sens != nil {
				if member == nil {
					member = &types.WeComMember{
						CorpID:        st.CorpID,
						WeComUserID:   ident.UserID,
						Name:          ident.UserID,
						Status:        types.WeComMemberStatusActive,
						DepartmentIDs: types.Int64Slice{},
					}
				}
				if strings.TrimSpace(member.Email) == "" && sens.Email != "" {
					member.Email = sens.Email
				}
				if strings.TrimSpace(member.Avatar) == "" && sens.Avatar != "" {
					member.Avatar = sens.Avatar
				}
			}
		}
	}

	// 4. Preserve email/name/avatar/departments from cached contacts sync so redacted user/get never wipes them out
	if member == nil {
		if cached != nil {
			cp := *cached
			member = &cp
		} else {
			member = &types.WeComMember{
				CorpID:        st.CorpID,
				WeComUserID:   ident.UserID,
				Name:          ident.UserID,
				Status:        types.WeComMemberStatusActive,
				DepartmentIDs: types.Int64Slice{},
			}
		}
	} else if cached != nil {
		mergeWeComMemberFields(member, cached)
	}
	return member
}

func (s *wecomService) AuthenticateCode(ctx context.Context, code string) (*types.OIDCCallbackResponse, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, errors.New("授权码 code 不能为空")
	}
	st, err := s.GetRuntimeSettings(ctx)
	if err != nil {
		return nil, err
	}
	if !st.Enabled || st.CorpID == "" || st.CorpSecret == "" {
		return nil, errors.New("企业微信扫码登录未启用或配置不完整")
	}

	// 1. Exchange code for enterprise member userid
	ident, err := s.client.GetAuthUserInfo(ctx, st.APIBaseURL, st.CorpID, st.CorpSecret, code)
	if err != nil {
		return nil, err
	}

	// 2. Immediately fetch live member profile, contacts email & current department list
	member := s.resolveLiveMemberForLogin(ctx, st, ident)
	if !member.IsAllowedToLogin() {
		return nil, errors.New("您的企业微信账号已停用或已离职，无法登录系统")
	}

	// Persist live department membership & preserved contacts email right away!
	_ = s.repo.UpsertMember(ctx, member)

	// 3. Match or auto-provision local User
	isNewUser := false
	user, err := s.repo.GetUserByWeComUserID(ctx, member.WeComUserID)
	if err != nil && !errors.Is(err, repository.ErrUserNotFound) {
		return nil, fmt.Errorf("查询企业微信绑定用户失败: %w", err)
	}

	if user == nil && st.AutoLinkByEmail && strings.TrimSpace(member.Email) != "" {
		if byEmail, eErr := s.userRepo.GetUserByEmail(ctx, strings.TrimSpace(member.Email)); eErr == nil && byEmail != nil {
			if byEmail.WeComUserID == nil || *byEmail.WeComUserID == "" || *byEmail.WeComUserID == member.WeComUserID {
				user = byEmail
				wid := member.WeComUserID
				cid := st.CorpID
				user.WeComUserID = &wid
				user.WeComCorpID = &cid
				if user.Avatar == "" && member.Avatar != "" {
					user.Avatar = member.Avatar
				}
				_ = s.userRepo.UpdateUser(ctx, user)
			}
		}
	}

	targetTenantID := s.resolveTargetTenantID(ctx, st)

	if user == nil {
		provisioned, pErr := s.provisionWeComUser(ctx, st, member, targetTenantID)
		if pErr != nil {
			return nil, pErr
		}
		user = provisioned
		isNewUser = true
		if targetTenantID == 0 && user.TenantID > 0 {
			targetTenantID = user.TenantID
		}
	} else {
		// Keep email (replacing any old placeholder email with real contacts email), avatar & corp_id fresh
		updated := false
		if user.WeComCorpID == nil || *user.WeComCorpID != st.CorpID {
			cid := st.CorpID
			user.WeComCorpID = &cid
			updated = true
		}
		if s.maybeUpdateBoundUserEmail(ctx, user, member.Email) {
			updated = true
		}
		if user.Avatar == "" && member.Avatar != "" {
			user.Avatar = member.Avatar
			updated = true
		}
		if updated {
			_ = s.userRepo.UpdateUser(ctx, user)
		}
	}

	if !user.IsActive {
		return &types.OIDCCallbackResponse{
			Success: false,
			Message: "当前账号已被系统管理员停用",
		}, nil
	}

	// 4. Compute union of department + personal role rules and ensure target workspace membership
	depts, _ := s.repo.ListDepartments(ctx, st.CorpID)
	deptSet := expandDepartmentsWithAncestors(member.DepartmentIDs, buildParentMap(depts))
	var rules []*types.WeComRoleRule
	if targetTenantID > 0 {
		rules, _ = s.repo.ListRoleRules(ctx, targetTenantID)
	}
	unionRole, grantSysAdmin := computeRoleUnion(st.DefaultRole, member.WeComUserID, deptSet, rules)

	userDirty := false
	if grantSysAdmin && !user.IsSystemAdmin {
		user.IsSystemAdmin = true
		userDirty = true
	}
	if targetTenantID > 0 {
		s.ensureWorkspaceRole(ctx, user.ID, targetTenantID, unionRole)
		if user.TenantID == 0 {
			user.TenantID = targetTenantID
			userDirty = true
		}
		if user.Preferences.LastActiveTenantID == nil {
			tid := targetTenantID
			user.Preferences.LastActiveTenantID = &tid
			userDirty = true
		}
	}
	if userDirty {
		_ = s.userRepo.UpdateUser(ctx, user)
	}

	// 5. Issue standard local JWT pair & memberships
	accessToken, refreshToken, err := s.userService.GenerateTokens(ctx, user)
	if err != nil {
		return nil, fmt.Errorf("签发本地登录令牌失败: %w", err)
	}

	activeTenantID := targetTenantID
	if user.Preferences.LastActiveTenantID != nil && *user.Preferences.LastActiveTenantID > 0 {
		activeTenantID = *user.Preferences.LastActiveTenantID
	} else if activeTenantID == 0 {
		activeTenantID = user.TenantID
	}

	var activeTenant *types.Tenant
	if activeTenantID > 0 {
		activeTenant, _ = s.tenantService.GetTenantByID(ctx, activeTenantID)
	}
	memberships := s.userService.BuildLoginMemberships(ctx, user, activeTenant)

	return &types.OIDCCallbackResponse{
		Success:      true,
		Message:      "企业微信登录成功",
		User:         user,
		Tenant:       activeTenant,
		Memberships:  memberships,
		Token:        accessToken,
		RefreshToken: refreshToken,
		IsNewUser:    isNewUser,
	}, nil
}

func (s *wecomService) provisionWeComUser(
	ctx context.Context,
	st *types.WeComRuntimeSettings,
	member *types.WeComMember,
	targetTenantID uint64,
) (*types.User, error) {
	email := strings.TrimSpace(member.Email)
	domain := strings.TrimPrefix(strings.TrimSpace(st.DefaultEmailDomain), "@")
	if domain == "" {
		domain = "wecom.local"
	}
	if email == "" || !strings.Contains(email, "@") {
		email = fmt.Sprintf("%s@%s", sanitizeEmailLocalPart(member.WeComUserID), domain)
	} else {
		// If AutoLinkByEmail is disabled or email is already owned by another WeCom account, fall back to unique placeholder
		if existing, err := s.userRepo.GetUserByEmail(ctx, email); err == nil && existing != nil {
			email = fmt.Sprintf("%s@%s", sanitizeEmailLocalPart(member.WeComUserID), domain)
		}
	}

	username := s.generateUniqueUsername(ctx, member.Name, member.WeComUserID)
	randomBytes := make([]byte, 24)
	_, _ = rand.Read(randomBytes)
	randomPassword := "Wk1!" + base64.RawURLEncoding.EncodeToString(randomBytes)[:20]

	provMode := types.TenantProvisioningTenantless
	if targetTenantID == 0 {
		provMode = types.TenantProvisioningCreatePersonal
	}
	user, err := s.userService.Register(ctx, &types.RegisterRequest{
		Username:           username,
		Email:              email,
		Password:           randomPassword,
		TenantProvisioning: provMode,
	})
	if err != nil {
		return nil, fmt.Errorf("自动创建企业微信本地账号失败: %w", err)
	}

	wid := member.WeComUserID
	cid := st.CorpID
	oidcOnly := true
	user.WeComUserID = &wid
	user.WeComCorpID = &cid
	if member.Avatar != "" {
		user.Avatar = member.Avatar
	}
	if targetTenantID > 0 && user.TenantID == 0 {
		user.TenantID = targetTenantID
	}
	user.Preferences.OidcOnlyLogin = &oidcOnly
	if err := s.userRepo.UpdateUser(ctx, user); err != nil {
		return nil, fmt.Errorf("绑定企业微信用户身份失败: %w", err)
	}
	return user, nil
}

func sanitizeEmailLocalPart(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	res := strings.Trim(b.String(), "._-")
	if res == "" {
		return "wecom_user"
	}
	return res
}

func (s *wecomService) generateUniqueUsername(ctx context.Context, name, wecomUserID string) string {
	base := strings.TrimSpace(nonUsernameCharRE.ReplaceAllString(strings.TrimSpace(name), "_"))
	base = strings.Trim(base, "_")
	if len([]rune(base)) < 2 {
		base = strings.TrimSpace(nonUsernameCharRE.ReplaceAllString(strings.TrimSpace(wecomUserID), "_"))
	}
	if len([]rune(base)) < 2 {
		base = "企微用户"
	}
	runes := []rune(base)
	if len(runes) > 36 {
		base = string(runes[:36])
	}

	candidate := base
	for i := 0; i < 30; i++ {
		existing, err := s.userRepo.GetUserByUsername(ctx, candidate)
		if errors.Is(err, repository.ErrUserNotFound) || (err == nil && existing == nil) {
			return candidate
		}
		candidate = fmt.Sprintf("%s_%d", base, i+1)
	}
	return fmt.Sprintf("%s_%d", base, time.Now().Unix()%100000)
}

var _ = sort.Ints
