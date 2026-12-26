package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/config"
	infrawecom "github.com/Tencent/WeKnora/internal/infrastructure/wecom"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type fakeWeComRepo struct {
	interfaces.WeComRepository
	settingsRow         *types.WeComAuthSettingRow
	depts               map[string][]*types.WeComDepartment
	members             map[string]map[string]*types.WeComMember
	roleRules           map[uint64][]*types.WeComRoleRule
	boundUsers          []*types.User
	activeWeComAdmins   int64
	sysAdminRoleRules   int64
}

func newFakeWeComRepo() *fakeWeComRepo {
	return &fakeWeComRepo{
		depts:     make(map[string][]*types.WeComDepartment),
		members:   make(map[string]map[string]*types.WeComMember),
		roleRules: make(map[uint64][]*types.WeComRoleRule),
	}
}

func (f *fakeWeComRepo) GetAuthSettingsRow(_ context.Context) (*types.WeComAuthSettingRow, error) {
	return f.settingsRow, nil
}

func (f *fakeWeComRepo) SaveAuthSettingsRow(_ context.Context, row *types.WeComAuthSettingRow) error {
	cp := *row
	f.settingsRow = &cp
	return nil
}

func (f *fakeWeComRepo) ListDepartments(_ context.Context, corpID string) ([]*types.WeComDepartment, error) {
	return f.depts[corpID], nil
}

func (f *fakeWeComRepo) GetMember(_ context.Context, corpID, wecomUserID string) (*types.WeComMember, error) {
	if m := f.members[corpID]; m != nil {
		return m[wecomUserID], nil
	}
	return nil, nil
}

func (f *fakeWeComRepo) UpsertMember(_ context.Context, member *types.WeComMember) error {
	if f.members[member.CorpID] == nil {
		f.members[member.CorpID] = make(map[string]*types.WeComMember)
	}
	cp := *member
	f.members[member.CorpID][member.WeComUserID] = &cp
	return nil
}

func (f *fakeWeComRepo) ListRoleRules(_ context.Context, tenantID uint64) ([]*types.WeComRoleRule, error) {
	return f.roleRules[tenantID], nil
}

func (f *fakeWeComRepo) ListWeComBoundUsers(_ context.Context) ([]*types.User, error) {
	return f.boundUsers, nil
}

func (f *fakeWeComRepo) GetUserByWeComUserID(_ context.Context, wecomUserID string) (*types.User, error) {
	for _, u := range f.boundUsers {
		if u != nil && u.WeComUserID != nil && *u.WeComUserID == wecomUserID {
			return u, nil
		}
	}
	return nil, nil
}

func (f *fakeWeComRepo) CountActiveWeComSystemAdmins(_ context.Context) (int64, error) {
	return f.activeWeComAdmins, nil
}

func (f *fakeWeComRepo) CountSystemAdminRoleRules(_ context.Context) (int64, error) {
	return f.sysAdminRoleRules, nil
}

type fakeScopeRepo struct {
	scopes  map[string]*types.ResourceAccessScope
	targets map[string][]*types.ResourceAccessTarget
}

func newFakeScopeRepo() *fakeScopeRepo {
	return &fakeScopeRepo{
		scopes:  make(map[string]*types.ResourceAccessScope),
		targets: make(map[string][]*types.ResourceAccessTarget),
	}
}

func scopeKey(tenantID uint64, rt types.ResourceScopeResourceType, id string) string {
	return string(rt) + ":" + id
}

func (r *fakeScopeRepo) GetScope(
	_ context.Context,
	tenantID uint64,
	rt types.ResourceScopeResourceType,
	id string,
) (*types.ResourceAccessScope, []*types.ResourceAccessTarget, error) {
	k := scopeKey(tenantID, rt, id)
	return r.scopes[k], r.targets[k], nil
}

func (r *fakeScopeRepo) ListScopesByType(
	_ context.Context,
	tenantID uint64,
	rt types.ResourceScopeResourceType,
) (map[string]*types.ResourceAccessScope, map[string][]*types.ResourceAccessTarget, error) {
	scOut := make(map[string]*types.ResourceAccessScope)
	tgOut := make(map[string][]*types.ResourceAccessTarget)
	prefix := string(rt) + ":"
	for k, sc := range r.scopes {
		if len(k) > len(prefix) && k[:len(prefix)] == prefix {
			resID := k[len(prefix):]
			scOut[resID] = sc
			tgOut[resID] = r.targets[k]
		}
	}
	return scOut, tgOut, nil
}

func (r *fakeScopeRepo) SaveScope(
	_ context.Context,
	sc *types.ResourceAccessScope,
	targets []*types.ResourceAccessTarget,
) error {
	k := scopeKey(sc.TenantID, sc.ResourceType, sc.ResourceID)
	cp := *sc
	r.scopes[k] = &cp
	r.targets[k] = targets
	return nil
}

func (r *fakeScopeRepo) DeleteScope(
	_ context.Context,
	tenantID uint64,
	rt types.ResourceScopeResourceType,
	id string,
) error {
	k := scopeKey(tenantID, rt, id)
	delete(r.scopes, k)
	delete(r.targets, k)
	return nil
}

type fakeScopeUserRepo struct {
	interfaces.UserRepository
	users   map[string]*types.User
	revoked map[string]bool
}

func (u *fakeScopeUserRepo) GetUserByID(_ context.Context, id string) (*types.User, error) {
	return u.users[id], nil
}

func (u *fakeScopeUserRepo) GetUserByEmail(_ context.Context, email string) (*types.User, error) {
	for _, usr := range u.users {
		if usr != nil && strings.EqualFold(usr.Email, email) {
			return usr, nil
		}
	}
	return nil, nil
}

func (u *fakeScopeUserRepo) GetUsersByIDs(_ context.Context, ids []string) (map[string]*types.User, error) {
	out := make(map[string]*types.User)
	for _, id := range ids {
		if usr, ok := u.users[id]; ok {
			out[id] = usr
		}
	}
	return out, nil
}

func (u *fakeScopeUserRepo) SetUserActive(_ context.Context, userID, _ string, active bool) (*types.User, error) {
	usr := u.users[userID]
	if usr != nil {
		usr.IsActive = active
	}
	return usr, nil
}

func (u *fakeScopeUserRepo) UpdateUser(_ context.Context, usr *types.User) error {
	u.users[usr.ID] = usr
	return nil
}

type fakeScopeTokenRepo struct {
	interfaces.AuthTokenRepository
	revokedUsers map[string]bool
}

func (t *fakeScopeTokenRepo) RevokeTokensByUserID(_ context.Context, userID string) error {
	if t.revokedUsers == nil {
		t.revokedUsers = make(map[string]bool)
	}
	t.revokedUsers[userID] = true
	return nil
}

func wecomStrPtr(s string) *string { return &s }
func wecomBoolPtr(b bool) *bool    { return &b }

func TestWeComMultiDepartmentUnionAndNewHireDynamicActivation(t *testing.T) {
	ctx := context.Background()
	corpID := "ww1234567890"
	tenantID := uint64(1)

	wRepo := newFakeWeComRepo()
	// Org tree:
	// 1 (总公司) -> 2 (供应链中心) -> 10 (采购部)
	// 1 (总公司) -> 20 (销售部)
	// 1 (总公司) -> 30 (财务部)
	wRepo.depts[corpID] = []*types.WeComDepartment{
		{CorpID: corpID, DeptID: 1, ParentID: 0, Name: "总公司"},
		{CorpID: corpID, DeptID: 2, ParentID: 1, Name: "供应链中心"},
		{CorpID: corpID, DeptID: 10, ParentID: 2, Name: "采购部"},
		{CorpID: corpID, DeptID: 20, ParentID: 1, Name: "销售部"},
		{CorpID: corpID, DeptID: 30, ParentID: 1, Name: "财务部"},
	}

	// Employee zhangsan belongs to BOTH 采购部 (10) AND 销售部 (20)
	_ = wRepo.UpsertMember(ctx, &types.WeComMember{
		CorpID:        corpID,
		WeComUserID:   "zhangsan",
		Name:          "张三",
		DepartmentIDs: []int64{10, 20},
		Status:        1,
	})

	uZhangsan := &types.User{
		ID:          "u-zhangsan",
		Username:    "zhangsan",
		WeComUserID: wecomStrPtr("zhangsan"),
		WeComCorpID: wecomStrPtr(corpID),
		IsActive:    true,
	}
	uNewHire := &types.User{
		ID:          "u-newhire",
		Username:    "newhire",
		WeComUserID: wecomStrPtr("lisi"),
		WeComCorpID: wecomStrPtr(corpID),
		IsActive:    true,
	}
	uRepo := &fakeScopeUserRepo{
		users: map[string]*types.User{
			uZhangsan.ID: uZhangsan,
			uNewHire.ID:  uNewHire,
		},
	}
	tRepo := &fakeScopeTokenRepo{}
	wRepo.boundUsers = []*types.User{uZhangsan, uNewHire}

	cfg := &config.Config{
		WeComAuth: &config.WeComAuthConfig{
			Enable:               true,
			PasswordLoginEnabled: wecomBoolPtr(true),
			CorpID:               corpID,
			AgentID:              "1000002",
			CorpSecret:           "secret-xyz",
		},
	}
	wSvc := &wecomService{
		cfg:       cfg,
		repo:      wRepo,
		userRepo:  uRepo,
		tokenRepo: tRepo,
	}

	// 1. Verify ancestor-expanded department set & multi-rule role union
	deptSet, err := wSvc.ResolveUserDepartmentSet(ctx, corpID, "zhangsan")
	require.NoError(t, err)
	require.True(t, deptSet[10], "direct dept 采购部")
	require.True(t, deptSet[2], "parent dept 供应链中心")
	require.True(t, deptSet[1], "root dept 总公司")
	require.True(t, deptSet[20], "second dept 销售部")
	require.False(t, deptSet[30], "unrelated dept 财务部")

	rules := []*types.WeComRoleRule{
		{TargetType: types.WeComTargetTypeDepartment, TargetID: "10", TenantRole: types.TenantRoleViewer},
		{TargetType: types.WeComTargetTypeDepartment, TargetID: "20", TenantRole: types.TenantRoleContributor},
	}
	roleUnion, isSysAdmin := computeRoleUnion(types.TenantRoleViewer, "zhangsan", deptSet, rules)
	require.Equal(t, types.TenantRoleContributor, roleUnion, "union of Viewer + Contributor must elevate to Contributor")
	require.False(t, isSysAdmin)

	// 2. Configure visibility scopes on built-in agents, custom agents, and knowledge bases
	sRepo := newFakeScopeRepo()
	scopeSvc := NewResourceAccessService(sRepo, wRepo, wSvc, uRepo, nil, cfg)

	// Built-in Smart Reasoning restricted to 采购部 (10)
	_, err = scopeSvc.UpdateScope(ctx, tenantID, "admin", types.ResourceScopeTypeAgent, types.BuiltinSmartReasoningID,
		&types.UpdateResourceAccessScopeRequest{
			ScopeMode: types.ResourceScopeModeRestricted,
			Targets: []types.ResourceScopeTargetItem{
				{TargetType: types.ResourceScopeTargetWeComDept, TargetID: "10"},
			},
		})
	require.NoError(t, err)

	// Custom Sales Agent restricted to 销售部 (20)
	_, err = scopeSvc.UpdateScope(ctx, tenantID, "admin", types.ResourceScopeTypeAgent, "agent-sales",
		&types.UpdateResourceAccessScopeRequest{
			ScopeMode: types.ResourceScopeModeRestricted,
			Targets: []types.ResourceScopeTargetItem{
				{TargetType: types.ResourceScopeTargetWeComDept, TargetID: "20"},
			},
		})
	require.NoError(t, err)

	// Custom Finance Agent restricted to 财务部 (30)
	_, err = scopeSvc.UpdateScope(ctx, tenantID, "admin", types.ResourceScopeTypeAgent, "agent-finance",
		&types.UpdateResourceAccessScopeRequest{
			ScopeMode: types.ResourceScopeModeRestricted,
			Targets: []types.ResourceScopeTargetItem{
				{TargetType: types.ResourceScopeTargetWeComDept, TargetID: "30"},
			},
		})
	require.NoError(t, err)

	// Supply Chain KB restricted to ancestor dept 供应链中心 (2)
	_, err = scopeSvc.UpdateScope(ctx, tenantID, "admin", types.ResourceScopeTypeKnowledgeBase, "kb-supply-chain",
		&types.UpdateResourceAccessScopeRequest{
			ScopeMode: types.ResourceScopeModeRestricted,
			Targets: []types.ResourceScopeTargetItem{
				{TargetType: types.ResourceScopeTargetWeComDept, TargetID: "2"},
			},
		})
	require.NoError(t, err)

	allAgents := []*types.CustomAgent{
		{ID: types.BuiltinQuickAnswerID, Name: "快速问答", IsBuiltin: true},
		{ID: types.BuiltinSmartReasoningID, Name: "智能推理", IsBuiltin: true},
		{ID: "agent-sales", Name: "销售助手"},
		{ID: "agent-finance", Name: "财务助手"},
	}

	// Zhangsan (in 采购部 + 销售部) gets the UNION: 快速问答 (all) + 智能推理 (采购部) + 销售助手 (销售部), but NOT 财务助手
	visibleToZhangsan, err := scopeSvc.FilterAccessibleAgents(ctx, tenantID, uZhangsan.ID, types.TenantRoleViewer, allAgents)
	require.NoError(t, err)
	var ids []string
	for _, a := range visibleToZhangsan {
		ids = append(ids, a.ID)
	}
	require.Equal(t, []string{types.BuiltinQuickAnswerID, types.BuiltinSmartReasoningID, "agent-sales"}, ids)

	// Zhangsan also inherits access to kb-supply-chain because 采购部 (10) is a child of 供应链中心 (2)
	canReadKB, err := scopeSvc.CanAccessKnowledgeBase(ctx, tenantID, uZhangsan.ID, types.TenantRoleViewer,
		&types.KnowledgeBase{ID: "kb-supply-chain", TenantID: tenantID})
	require.NoError(t, err)
	require.True(t, canReadKB)

	// 3. New hire lisi joins 采购部 (10) today -> synced into wecom_members -> automatically gets 采购部 agent & 供应链中心 KB!
	_ = wRepo.UpsertMember(ctx, &types.WeComMember{
		CorpID:        corpID,
		WeComUserID:   "lisi",
		Name:          "李四（今日新入职采购）",
		DepartmentIDs: []int64{10},
		Status:        1,
	})
	allowedBuiltinForNewHire, err := scopeSvc.CanAccessAgent(ctx, tenantID, uNewHire.ID, types.TenantRoleViewer,
		&types.CustomAgent{ID: types.BuiltinSmartReasoningID, IsBuiltin: true})
	require.NoError(t, err)
	require.True(t, allowedBuiltinForNewHire, "new hire in 采购部 must immediately gain access to 采购部 agent")

	allowedSalesForNewHire, err := scopeSvc.CanAccessAgent(ctx, tenantID, uNewHire.ID, types.TenantRoleViewer,
		&types.CustomAgent{ID: "agent-sales"})
	require.NoError(t, err)
	require.False(t, allowedSalesForNewHire, "new hire in 采购部 must not access 销售部 agent")

	// 4. Offboarding sync: lisi leaves company -> reconcileBoundUsersAfterSync disables account and revokes tokens
	wSvc.reconcileBoundUsersAfterSync(ctx, &types.WeComRuntimeSettings{
		CorpID:      corpID,
		DefaultRole: types.TenantRoleViewer,
	}, wRepo.depts[corpID], []*types.WeComMember{
		wRepo.members[corpID]["zhangsan"],
	})
	require.False(t, uNewHire.IsActive, "offboarded WeCom member must be automatically disabled")
	require.True(t, tRepo.revokedUsers[uNewHire.ID], "offboarded WeCom member tokens must be revoked")
}

func TestWeComPasswordDisableAntiLockoutGuard(t *testing.T) {
	ctx := context.Background()
	wRepo := newFakeWeComRepo()
	wSvc := &wecomService{
		cfg: &config.Config{
			WeComAuth: &config.WeComAuthConfig{
				Enable:               false,
				PasswordLoginEnabled: wecomBoolPtr(true),
			},
		},
		repo: wRepo,
	}

	// Attempt 1: disable password login while WeCom is not enabled -> rejected
	_, err := wSvc.UpdateRuntimeSettings(ctx, "admin-1", &types.WeComAdminSettingsUpdateRequest{
		Enabled:             wecomBoolPtr(false),
		PasswordLoginEnable: wecomBoolPtr(false),
	})
	require.Error(t, err)

	// Attempt 2: enable WeCom & disable password login, but 0 WeCom SystemAdmin exists -> rejected by anti-lockout
	_, err = wSvc.UpdateRuntimeSettings(ctx, "admin-1", &types.WeComAdminSettingsUpdateRequest{
		Enabled:             wecomBoolPtr(true),
		PasswordLoginEnable: wecomBoolPtr(false),
		CorpID:              wecomStrPtr("ww123"),
		AgentID:             wecomStrPtr("1000002"),
		CorpSecret:          wecomStrPtr("secret"),
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "防锁死保护")

	// Attempt 3: configure a WeCom SystemAdmin role rule -> disabling password login now succeeds!
	wRepo.sysAdminRoleRules = 1
	st, err := wSvc.UpdateRuntimeSettings(ctx, "admin-1", &types.WeComAdminSettingsUpdateRequest{
		Enabled:             wecomBoolPtr(true),
		PasswordLoginEnable: wecomBoolPtr(false),
		CorpID:              wecomStrPtr("ww123"),
		AgentID:             wecomStrPtr("1000002"),
		CorpSecret:          wecomStrPtr("secret"),
	})
	require.NoError(t, err)
	require.True(t, st.Enabled)
	require.False(t, st.PasswordLoginEnable)
	require.False(t, wSvc.IsPasswordLoginEnabled(ctx))
}

func TestWeComContactsEmailPriorityAndPlaceholderAutoHeal(t *testing.T) {
	ctx := context.Background()
	const (
		corpID         = "ww_test_corp"
		corpSecret     = "app_secret_redacted"
		contactsSecret = "contacts_secret_full"
	)

	// Mock Enterprise WeChat OpenAPI:
	// - CorpSecret token ("tok_app") returns errcode=0 on user/get WITH email & biz_mail REDACTED ("")
	// - ContactsSecret token ("tok_contacts") returns errcode=0 on user/get WITH real Contacts email AND biz_mail
	// - OAuth getuserdetail returns real email when user_ticket is provided
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			sec := r.URL.Query().Get("corpsecret")
			switch sec {
			case contactsSecret:
				_ = json.NewEncoder(w).Encode(map[string]any{"errcode": 0, "access_token": "tok_contacts", "expires_in": 7200})
			case corpSecret:
				_ = json.NewEncoder(w).Encode(map[string]any{"errcode": 0, "access_token": "tok_app", "expires_in": 7200})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"errcode": 40001, "errmsg": "invalid secret"})
			}
		case "/cgi-bin/user/get":
			tok := r.URL.Query().Get("access_token")
			uid := r.URL.Query().Get("userid")
			if tok == "tok_contacts" {
				// ContactsSecret sees both email and biz_mail; Contacts "email" must win over biz_mail!
				_ = json.NewEncoder(w).Encode(map[string]any{
					"errcode":    0,
					"userid":     uid,
					"name":       "张三",
					"department": []int64{10},
					"email":      "zhangsan@realcorp.com",
					"biz_mail":   "zhangsan@qyycs.wecom.work",
					"status":     1,
				})
				return
			}
			// Self-built app CorpSecret returns errcode=0 with sensitive email fields redacted to ""
			_ = json.NewEncoder(w).Encode(map[string]any{
				"errcode":    0,
				"userid":     uid,
				"name":       "张三",
				"department": []int64{10},
				"email":      "",
				"biz_mail":   "",
				"status":     1,
			})
		case "/cgi-bin/auth/getuserdetail":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"errcode":  0,
				"userid":   "wangwu",
				"email":    "",
				"biz_mail": "wangwu@exmail.realcorp.com",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	wRepo := newFakeWeComRepo()
	uExistingPlaceholder := &types.User{
		ID:          "u-zhangsan",
		Username:    "张三",
		Email:       "zhangsan@placeholder.local", // previously generated placeholder email!
		WeComUserID: wecomStrPtr("zhangsan"),
		WeComCorpID: wecomStrPtr(corpID),
		IsActive:    true,
	}
	uRepo := &fakeScopeUserRepo{
		users: map[string]*types.User{
			uExistingPlaceholder.ID: uExistingPlaceholder,
		},
	}
	wRepo.boundUsers = []*types.User{uExistingPlaceholder}

	wSvc := &wecomService{
		repo:     wRepo,
		userRepo: uRepo,
		client:   infrawecom.NewTestClient(srv.Client()),
	}

	stWithContacts := &types.WeComRuntimeSettings{
		Enabled:            true,
		CorpID:             corpID,
		AgentID:            "1000002",
		CorpSecret:         corpSecret,
		ContactsSecret:     contactsSecret,
		APIBaseURL:         srv.URL,
		DefaultEmailDomain: "placeholder.local",
		DefaultRole:        types.TenantRoleViewer,
	}

	// 1. With ContactsSecret configured, login member resolution MUST get "zhangsan@realcorp.com" (preferring email over biz_mail), NOT ""
	m1 := wSvc.resolveLiveMemberForLogin(ctx, stWithContacts, &infrawecom.AuthUserIdentity{UserID: "zhangsan"})
	require.Equal(t, "zhangsan@realcorp.com", m1.Email)

	// 2. Without ContactsSecret, if wecom_members already has a synced email, redacted CorpSecret user/get MUST NOT overwrite it with ""
	_ = wRepo.UpsertMember(ctx, &types.WeComMember{
		CorpID:        corpID,
		WeComUserID:   "lisi",
		Name:          "李四",
		Email:         "lisi@realcorp.com",
		Status:        1,
		DepartmentIDs: []int64{10},
	})
	stNoContacts := *stWithContacts
	stNoContacts.ContactsSecret = ""
	m2 := wSvc.resolveLiveMemberForLogin(ctx, &stNoContacts, &infrawecom.AuthUserIdentity{UserID: "lisi"})
	require.Equal(t, "lisi@realcorp.com", m2.Email, "cached contacts email must be preserved when CorpSecret redacts email")

	// 3. OAuth2 user_ticket enriches email via cgi-bin/auth/getuserdetail (falling back to biz_mail when email is empty)
	m3 := wSvc.resolveLiveMemberForLogin(ctx, &stNoContacts, &infrawecom.AuthUserIdentity{
		UserID:     "wangwu",
		UserTicket: "ticket_xyz",
	})
	require.Equal(t, "wangwu@exmail.realcorp.com", m3.Email)

	// 4. Existing user whose email was previously generated as "zhangsan@placeholder.local" is auto-healed to real contacts email!
	wSvc.reconcileBoundUsersAfterSync(ctx, stWithContacts, nil, []*types.WeComMember{m1})
	require.Equal(t, "zhangsan@realcorp.com", uExistingPlaceholder.Email)
}
