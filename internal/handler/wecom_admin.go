package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// WeComAdminHandler serves Enterprise WeChat configuration, contacts sync, role rules,
// and workspace contacts picker APIs.
type WeComAdminHandler struct {
	wecomSvc   interfaces.WeComService
	tenantRepo interfaces.TenantRepository
	userSvc    interfaces.UserService
}

// NewWeComAdminHandler constructs the Enterprise WeChat admin & directory picker handler.
func NewWeComAdminHandler(
	wecomSvc interfaces.WeComService,
	tenantRepo interfaces.TenantRepository,
	userSvc interfaces.UserService,
) *WeComAdminHandler {
	return &WeComAdminHandler{
		wecomSvc:   wecomSvc,
		tenantRepo: tenantRepo,
		userSvc:    userSvc,
	}
}

// GetSettings returns the online Enterprise WeChat & password-login settings (SystemAdmin only).
func (h *WeComAdminHandler) GetSettings(c *gin.Context) {
	ctx := c.Request.Context()
	st, err := h.wecomSvc.GetRuntimeSettings(ctx)
	if err != nil {
		_ = c.Error(errors.NewInternalServerError("读取企业微信设置失败").WithDetails(err.Error()))
		return
	}
	var workspaces []gin.H
	if h.tenantRepo != nil {
		if list, tErr := h.tenantRepo.ListAllTenants(ctx); tErr == nil {
			for _, t := range list {
				if t != nil && (t.Status == "" || t.Status == "active") {
					workspaces = append(workspaces, gin.H{
						"id":   t.ID,
						"name": t.Name,
					})
				}
			}
		}
	}
	syncSt, _ := h.wecomSvc.GetSyncStatus(ctx)
	c.JSON(http.StatusOK, gin.H{
		"success":     true,
		"settings":    st,
		"sync_status": syncSt,
		"workspaces":  workspaces,
	})
}

// UpdateSettings saves Enterprise WeChat credentials and login switches with anti-lockout checks (SystemAdmin only).
func (h *WeComAdminHandler) UpdateSettings(c *gin.Context) {
	ctx := c.Request.Context()
	var req types.WeComAdminSettingsUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(errors.NewValidationError("参数格式错误").WithDetails(err.Error()))
		return
	}
	actorID, _ := types.UserIDFromContext(ctx)
	updated, err := h.wecomSvc.UpdateRuntimeSettings(ctx, actorID, &req)
	if err != nil {
		_ = c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success":  true,
		"settings": updated,
	})
}

// TestConnection verifies CorpID/AgentID/Secret connectivity and contacts visibility (SystemAdmin only).
func (h *WeComAdminHandler) TestConnection(c *gin.Context) {
	ctx := c.Request.Context()
	var req types.WeComConnectionTestRequest
	_ = c.ShouldBindJSON(&req)
	res, err := h.wecomSvc.TestConnection(ctx, &req)
	if err != nil {
		_ = c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, res)
}

// TriggerSync triggers an immediate Enterprise WeChat contacts directory synchronization (SystemAdmin only).
func (h *WeComAdminHandler) TriggerSync(c *gin.Context) {
	ctx := c.Request.Context()
	st, err := h.wecomSvc.TriggerSync(ctx)
	if err != nil {
		_ = c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success":     true,
		"sync_status": st,
	})
}

// GetSyncStatus returns the current contacts sync status (SystemAdmin only).
func (h *WeComAdminHandler) GetSyncStatus(c *gin.Context) {
	ctx := c.Request.Context()
	st, err := h.wecomSvc.GetSyncStatus(ctx)
	if err != nil {
		_ = c.Error(errors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success":     true,
		"sync_status": st,
	})
}

// ListRoleRules returns all WeCom department/user role union rules (SystemAdmin only).
func (h *WeComAdminHandler) ListRoleRules(c *gin.Context) {
	ctx := c.Request.Context()
	var tenantID uint64
	if raw := strings.TrimSpace(c.Query("tenant_id")); raw != "" {
		tenantID, _ = strconv.ParseUint(raw, 10, 64)
	}
	rules, err := h.wecomSvc.ListRoleRules(ctx, tenantID)
	if err != nil {
		_ = c.Error(errors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    rules,
	})
}

// SaveRoleRule creates or updates a WeCom department/user role rule (SystemAdmin only).
func (h *WeComAdminHandler) SaveRoleRule(c *gin.Context) {
	ctx := c.Request.Context()
	var req types.WeComRoleRule
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(errors.NewValidationError("角色规则参数无效").WithDetails(err.Error()))
		return
	}
	actorID, _ := types.UserIDFromContext(ctx)
	saved, err := h.wecomSvc.SaveRoleRule(ctx, actorID, &req)
	if err != nil {
		_ = c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    saved,
	})
}

// DeleteRoleRule removes a WeCom role rule (SystemAdmin only).
func (h *WeComAdminHandler) DeleteRoleRule(c *gin.Context) {
	ctx := c.Request.Context()
	ruleID := strings.TrimSpace(c.Param("rule_id"))
	if ruleID == "" {
		_ = c.Error(errors.NewValidationError("rule_id is required"))
		return
	}
	var tenantID uint64
	if raw := strings.TrimSpace(c.Query("tenant_id")); raw != "" {
		tenantID, _ = strconv.ParseUint(raw, 10, 64)
	}
	if err := h.wecomSvc.DeleteRoleRule(ctx, tenantID, ruleID); err != nil {
		_ = c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// GetContactsTree returns the synced WeCom department tree and optional local users
// for workspace Contributor+ configuring Agent / Knowledge Base visibility scopes.
func (h *WeComAdminHandler) GetContactsTree(c *gin.Context) {
	ctx := c.Request.Context()
	tree, err := h.wecomSvc.GetDepartmentTree(ctx)
	if err != nil {
		_ = c.Error(errors.NewInternalServerError(err.Error()))
		return
	}
	syncSt, _ := h.wecomSvc.GetSyncStatus(ctx)
	st, _ := h.wecomSvc.GetRuntimeSettings(ctx)
	wecomEnabled := st != nil && st.Enabled
	c.JSON(http.StatusOK, gin.H{
		"success":       true,
		"wecom_enabled": wecomEnabled,
		"departments":   tree,
		"sync_status":   syncSt,
	})
}

// SearchContactsMembers searches synced WeCom members (including employees who have not yet logged in)
// and optionally local users for the scope picker (Contributor+).
func (h *WeComAdminHandler) SearchContactsMembers(c *gin.Context) {
	ctx := c.Request.Context()
	query := strings.TrimSpace(c.Query("q"))
	var deptPtr *int64
	if rawDept := strings.TrimSpace(c.Query("dept_id")); rawDept != "" {
		if parsed, err := strconv.ParseInt(rawDept, 10, 64); err == nil && parsed > 0 {
			deptPtr = &parsed
		}
	}
	limit := 200
	if rawLimit := strings.TrimSpace(c.Query("limit")); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 && parsed <= 500 {
			limit = parsed
		}
	}
	members, err := h.wecomSvc.SearchMembers(ctx, deptPtr, query, limit)
	if err != nil {
		_ = c.Error(errors.NewInternalServerError(err.Error()))
		return
	}

	var localUsers []*types.UserInfo
	if h.userSvc != nil && strings.EqualFold(strings.TrimSpace(c.Query("include_local")), "true") {
		if users, uErr := h.userSvc.SearchUsers(ctx, query, 50); uErr == nil {
			for _, u := range users {
				if u != nil && u.IsActive {
					localUsers = append(localUsers, u.ToUserInfo())
				}
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success":     true,
		"members":     members,
		"local_users": localUsers,
	})
}
