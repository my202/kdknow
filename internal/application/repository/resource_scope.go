package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type resourceScopeRepository struct {
	db *gorm.DB
}

// NewResourceScopeRepository creates a repository for Agent & Knowledge Base visibility scopes.
func NewResourceScopeRepository(db *gorm.DB) interfaces.ResourceScopeRepository {
	return &resourceScopeRepository{db: db}
}

func (r *resourceScopeRepository) GetScope(
	ctx context.Context,
	tenantID uint64,
	resourceType types.ResourceScopeResourceType,
	resourceID string,
) (*types.ResourceAccessScope, []*types.ResourceAccessTarget, error) {
	var scope types.ResourceAccessScope
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND resource_type = ? AND resource_id = ?", tenantID, resourceType, resourceID).
		First(&scope).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	var targets []*types.ResourceAccessTarget
	if err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND resource_type = ? AND resource_id = ?", tenantID, resourceType, resourceID).
		Order("target_type ASC, target_id ASC").
		Find(&targets).Error; err != nil {
		return nil, nil, err
	}
	return &scope, targets, nil
}

func (r *resourceScopeRepository) ListScopesByType(
	ctx context.Context,
	tenantID uint64,
	resourceType types.ResourceScopeResourceType,
) (map[string]*types.ResourceAccessScope, map[string][]*types.ResourceAccessTarget, error) {
	var scopes []*types.ResourceAccessScope
	if err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND resource_type = ?", tenantID, resourceType).
		Find(&scopes).Error; err != nil {
		return nil, nil, err
	}
	scopeMap := make(map[string]*types.ResourceAccessScope, len(scopes))
	for _, s := range scopes {
		scopeMap[s.ResourceID] = s
	}

	var targets []*types.ResourceAccessTarget
	if err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND resource_type = ?", tenantID, resourceType).
		Find(&targets).Error; err != nil {
		return nil, nil, err
	}
	targetMap := make(map[string][]*types.ResourceAccessTarget)
	for _, t := range targets {
		targetMap[t.ResourceID] = append(targetMap[t.ResourceID], t)
	}
	return scopeMap, targetMap, nil
}

func (r *resourceScopeRepository) SaveScope(
	ctx context.Context,
	scope *types.ResourceAccessScope,
	targets []*types.ResourceAccessTarget,
) error {
	now := time.Now().UTC()
	if scope.CreatedAt.IsZero() {
		scope.CreatedAt = now
	}
	scope.UpdatedAt = now

	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "resource_type"}, {Name: "resource_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"scope_mode", "updated_by", "updated_at"}),
		}).Create(scope).Error; err != nil {
			return err
		}

		if err := tx.Where("tenant_id = ? AND resource_type = ? AND resource_id = ?",
			scope.TenantID, scope.ResourceType, scope.ResourceID).
			Delete(&types.ResourceAccessTarget{}).Error; err != nil {
			return err
		}

		if scope.ScopeMode == types.ResourceScopeModeRestricted && len(targets) > 0 {
			for _, t := range targets {
				t.TenantID = scope.TenantID
				t.ResourceType = scope.ResourceType
				t.ResourceID = scope.ResourceID
				t.CreatedAt = now
			}
			if err := tx.CreateInBatches(targets, 200).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *resourceScopeRepository) DeleteScope(
	ctx context.Context,
	tenantID uint64,
	resourceType types.ResourceScopeResourceType,
	resourceID string,
) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND resource_type = ? AND resource_id = ?",
			tenantID, resourceType, resourceID).Delete(&types.ResourceAccessTarget{}).Error; err != nil {
			return err
		}
		return tx.Where("tenant_id = ? AND resource_type = ? AND resource_id = ?",
			tenantID, resourceType, resourceID).Delete(&types.ResourceAccessScope{}).Error
	})
}
