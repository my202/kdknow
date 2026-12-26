package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ResourceScopeHandler manages Enterprise WeChat department/member visibility scopes
// for all Agents (both custom and built-in) and all Knowledge Bases.
type ResourceScopeHandler struct {
	scopeSvc interfaces.ResourceAccessService
	agentSvc interfaces.CustomAgentService
	kbSvc    interfaces.KnowledgeBaseService
}

// NewResourceScopeHandler constructs a ResourceScopeHandler.
func NewResourceScopeHandler(
	scopeSvc interfaces.ResourceAccessService,
	agentSvc interfaces.CustomAgentService,
	kbSvc interfaces.KnowledgeBaseService,
) *ResourceScopeHandler {
	return &ResourceScopeHandler{
		scopeSvc: scopeSvc,
		agentSvc: agentSvc,
		kbSvc:    kbSvc,
	}
}

// GetAgentScope returns the visibility scope configuration for a custom or built-in Agent.
func (h *ResourceScopeHandler) GetAgentScope(c *gin.Context) {
	ctx := c.Request.Context()
	agentID := strings.TrimSpace(c.Param("id"))
	if agentID == "" {
		_ = c.Error(errors.NewBadRequestError("Agent ID cannot be empty"))
		return
	}
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		_ = c.Error(errors.NewUnauthorizedError("Missing workspace context"))
		return
	}
	if h.agentSvc != nil {
		if _, err := h.agentSvc.GetAgentByID(ctx, agentID); err != nil {
			if err == service.ErrAgentNotFound {
				_ = c.Error(errors.NewNotFoundError("Agent not found"))
				return
			}
			_ = c.Error(errors.NewInternalServerError("Failed to verify agent"))
			return
		}
	}
	view, err := h.scopeSvc.GetScopeView(ctx, tenantID, types.ResourceScopeTypeAgent, agentID)
	if err != nil {
		if appErr, ok := errors.IsAppError(err); ok {
			_ = c.Error(appErr)
			return
		}
		_ = c.Error(errors.NewInternalServerError("读取智能体使用范围失败"))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    view,
	})
}

// UpdateAgentScope updates the visibility scope configuration for a custom or built-in Agent.
func (h *ResourceScopeHandler) UpdateAgentScope(c *gin.Context) {
	ctx := c.Request.Context()
	agentID := strings.TrimSpace(c.Param("id"))
	if agentID == "" {
		_ = c.Error(errors.NewBadRequestError("Agent ID cannot be empty"))
		return
	}
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		_ = c.Error(errors.NewUnauthorizedError("Missing workspace context"))
		return
	}
	if h.agentSvc != nil {
		if _, err := h.agentSvc.GetAgentByID(ctx, agentID); err != nil {
			if err == service.ErrAgentNotFound {
				_ = c.Error(errors.NewNotFoundError("Agent not found"))
				return
			}
			_ = c.Error(errors.NewInternalServerError("Failed to verify agent"))
			return
		}
	}
	var req types.UpdateResourceAccessScopeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(errors.NewBadRequestError("请求参数格式不正确").WithDetails(err.Error()))
		return
	}
	actorID, _ := types.UserIDFromContext(ctx)
	view, err := h.scopeSvc.UpdateScope(ctx, tenantID, actorID, types.ResourceScopeTypeAgent, agentID, &req)
	if err != nil {
		if appErr, ok := errors.IsAppError(err); ok {
			_ = c.Error(appErr)
			return
		}
		_ = c.Error(errors.NewInternalServerError("更新智能体使用范围失败"))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    view,
	})
}

// GetKBScope returns the visibility scope configuration for a Knowledge Base.
func (h *ResourceScopeHandler) GetKBScope(c *gin.Context) {
	ctx := c.Request.Context()
	kbID := strings.TrimSpace(c.Param("id"))
	if kbID == "" {
		_ = c.Error(errors.NewBadRequestError("Knowledge base ID cannot be empty"))
		return
	}
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		_ = c.Error(errors.NewUnauthorizedError("Missing workspace context"))
		return
	}
	if h.kbSvc != nil {
		kb, err := h.kbSvc.GetKnowledgeBaseByIDOnly(ctx, kbID)
		if err != nil || kb == nil || kb.TenantID != tenantID {
			_ = c.Error(errors.NewNotFoundError("Knowledge base not found"))
			return
		}
	}
	view, err := h.scopeSvc.GetScopeView(ctx, tenantID, types.ResourceScopeTypeKnowledgeBase, kbID)
	if err != nil {
		if appErr, ok := errors.IsAppError(err); ok {
			_ = c.Error(appErr)
			return
		}
		_ = c.Error(errors.NewInternalServerError("读取知识库可见范围失败"))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    view,
	})
}

// UpdateKBScope updates the visibility scope configuration for a Knowledge Base.
func (h *ResourceScopeHandler) UpdateKBScope(c *gin.Context) {
	ctx := c.Request.Context()
	kbID := strings.TrimSpace(c.Param("id"))
	if kbID == "" {
		_ = c.Error(errors.NewBadRequestError("Knowledge base ID cannot be empty"))
		return
	}
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		_ = c.Error(errors.NewUnauthorizedError("Missing workspace context"))
		return
	}
	if h.kbSvc != nil {
		kb, err := h.kbSvc.GetKnowledgeBaseByIDOnly(ctx, kbID)
		if err != nil || kb == nil || kb.TenantID != tenantID {
			_ = c.Error(errors.NewNotFoundError("Knowledge base not found"))
			return
		}
	}
	var req types.UpdateResourceAccessScopeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(errors.NewBadRequestError("请求参数格式不正确").WithDetails(err.Error()))
		return
	}
	actorID, _ := types.UserIDFromContext(ctx)
	view, err := h.scopeSvc.UpdateScope(ctx, tenantID, actorID, types.ResourceScopeTypeKnowledgeBase, kbID, &req)
	if err != nil {
		if appErr, ok := errors.IsAppError(err); ok {
			_ = c.Error(appErr)
			return
		}
		_ = c.Error(errors.NewInternalServerError("更新知识库可见范围失败"))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    view,
	})
}
