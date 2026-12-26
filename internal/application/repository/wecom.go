package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type wecomRepository struct {
	db *gorm.DB
}

// NewWeComRepository creates a repository for Enterprise WeChat directory cache and role rules.
func NewWeComRepository(db *gorm.DB) interfaces.WeComRepository {
	return &wecomRepository{db: db}
}

func (r *wecomRepository) GetAuthSettingsRow(ctx context.Context) (*types.WeComAuthSettingRow, error) {
	var row types.WeComAuthSettingRow
	if err := r.db.WithContext(ctx).Where("id = 1").First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (r *wecomRepository) SaveAuthSettingsRow(ctx context.Context, row *types.WeComAuthSettingRow) error {
	row.ID = 1
	row.UpdatedAt = time.Now().UTC()
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"enabled", "password_login_enabled", "corp_id", "agent_id",
			"corp_secret_encrypted", "contacts_secret_encrypted", "api_base_url",
			"default_email_domain", "auto_link_by_email", "target_tenant_id",
			"default_role", "sync_interval_minutes", "updated_by", "updated_at",
		}),
	}).Create(row).Error
}

func (r *wecomRepository) ReplaceDepartments(ctx context.Context, corpID string, depts []*types.WeComDepartment) error {
	now := time.Now().UTC()
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("corp_id = ?", corpID).Delete(&types.WeComDepartment{}).Error; err != nil {
			return err
		}
		if len(depts) == 0 {
			return nil
		}
		for _, d := range depts {
			d.CorpID = corpID
			d.UpdatedAt = now
		}
		return tx.CreateInBatches(depts, 200).Error
	})
}

func (r *wecomRepository) ListDepartments(ctx context.Context, corpID string) ([]*types.WeComDepartment, error) {
	var depts []*types.WeComDepartment
	q := r.db.WithContext(ctx)
	if corpID != "" {
		q = q.Where("corp_id = ?", corpID)
	}
	if err := q.Order("parent_id ASC, order_num DESC, dept_id ASC").Find(&depts).Error; err != nil {
		return nil, err
	}
	return depts, nil
}

func (r *wecomRepository) ReplaceMembers(ctx context.Context, corpID string, members []*types.WeComMember) error {
	now := time.Now().UTC()
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var prev []*types.WeComMember
		_ = tx.Where("corp_id = ?", corpID).Find(&prev).Error
		prevByUID := make(map[string]*types.WeComMember, len(prev))
		for _, pm := range prev {
			if pm != nil && pm.WeComUserID != "" {
				prevByUID[pm.WeComUserID] = pm
			}
		}

		if err := tx.Where("corp_id = ?", corpID).Delete(&types.WeComMember{}).Error; err != nil {
			return err
		}
		if len(members) == 0 {
			return nil
		}
		for _, m := range members {
			m.CorpID = corpID
			m.UpdatedAt = now
			if m.DepartmentIDs == nil {
				m.DepartmentIDs = types.Int64Slice{}
			}
			if old, ok := prevByUID[m.WeComUserID]; ok {
				if strings.TrimSpace(m.Email) == "" && strings.TrimSpace(old.Email) != "" {
					m.Email = old.Email
				}
				if strings.TrimSpace(m.Avatar) == "" && strings.TrimSpace(old.Avatar) != "" {
					m.Avatar = old.Avatar
				}
				if strings.TrimSpace(m.Alias) == "" && strings.TrimSpace(old.Alias) != "" {
					m.Alias = old.Alias
				}
			}
		}
		return tx.CreateInBatches(members, 200).Error
	})
}

func (r *wecomRepository) UpsertMember(ctx context.Context, member *types.WeComMember) error {
	if member == nil {
		return nil
	}
	member.UpdatedAt = time.Now().UTC()
	if member.DepartmentIDs == nil {
		member.DepartmentIDs = types.Int64Slice{}
	}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "corp_id"}, {Name: "wecom_user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"name", "alias", "avatar", "email", "status", "department_ids", "updated_at"}),
	}).Create(member).Error
}

func (r *wecomRepository) GetMember(ctx context.Context, corpID, wecomUserID string) (*types.WeComMember, error) {
	var m types.WeComMember
	q := r.db.WithContext(ctx).Where("wecom_user_id = ?", wecomUserID)
	if corpID != "" {
		q = q.Where("corp_id = ?", corpID)
	}
	if err := q.First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

func (r *wecomRepository) ListMembers(ctx context.Context, corpID string, deptID *int64, query string, limit int) ([]*types.WeComMember, error) {
	var all []*types.WeComMember
	q := r.db.WithContext(ctx)
	if corpID != "" {
		q = q.Where("corp_id = ?", corpID)
	}
	trimmed := strings.TrimSpace(query)
	if trimmed != "" {
		like := "%" + strings.ToLower(trimmed) + "%"
		q = q.Where("LOWER(name) LIKE ? OR LOWER(wecom_user_id) LIKE ? OR LOWER(alias) LIKE ? OR LOWER(email) LIKE ?",
			like, like, like, like)
	}
	if err := q.Order("name ASC, wecom_user_id ASC").Find(&all).Error; err != nil {
		return nil, err
	}
	if deptID != nil {
		targetDept := *deptID
		filtered := make([]*types.WeComMember, 0, len(all))
		for _, m := range all {
			for _, id := range m.DepartmentIDs {
				if id == targetDept {
					filtered = append(filtered, m)
					break
				}
			}
		}
		all = filtered
	}
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all, nil
}

func (r *wecomRepository) CountContacts(ctx context.Context, corpID string) (int, int, error) {
	var deptCount, memberCount int64
	dq := r.db.WithContext(ctx).Model(&types.WeComDepartment{})
	mq := r.db.WithContext(ctx).Model(&types.WeComMember{})
	if corpID != "" {
		dq = dq.Where("corp_id = ?", corpID)
		mq = mq.Where("corp_id = ?", corpID)
	}
	if err := dq.Count(&deptCount).Error; err != nil {
		return 0, 0, err
	}
	if err := mq.Count(&memberCount).Error; err != nil {
		return 0, 0, err
	}
	return int(deptCount), int(memberCount), nil
}

func (r *wecomRepository) ListRoleRules(ctx context.Context, tenantID uint64) ([]*types.WeComRoleRule, error) {
	var rules []*types.WeComRoleRule
	q := r.db.WithContext(ctx)
	if tenantID > 0 {
		q = q.Where("tenant_id = ?", tenantID)
	}
	if err := q.Order("created_at ASC").Find(&rules).Error; err != nil {
		return nil, err
	}
	return rules, nil
}

func (r *wecomRepository) UpsertRoleRule(ctx context.Context, rule *types.WeComRoleRule) error {
	now := time.Now().UTC()
	if rule.CreatedAt.IsZero() {
		rule.CreatedAt = now
	}
	rule.UpdatedAt = now
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "target_type"}, {Name: "target_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"target_name", "tenant_role", "is_system_admin", "updated_at"}),
	}).Create(rule).Error
}

func (r *wecomRepository) DeleteRoleRule(ctx context.Context, tenantID uint64, ruleID string) error {
	q := r.db.WithContext(ctx).Where("id = ?", ruleID)
	if tenantID > 0 {
		q = q.Where("tenant_id = ?", tenantID)
	}
	return q.Delete(&types.WeComRoleRule{}).Error
}

func (r *wecomRepository) GetUserByWeComUserID(ctx context.Context, wecomUserID string) (*types.User, error) {
	var user types.User
	if err := r.db.WithContext(ctx).Where("wecom_user_id = ?", wecomUserID).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrUserNotFound
		}
		return nil, err
	}
	return &user, nil
}

func (r *wecomRepository) ListWeComBoundUsers(ctx context.Context) ([]*types.User, error) {
	var users []*types.User
	if err := r.db.WithContext(ctx).
		Where("wecom_user_id IS NOT NULL AND wecom_user_id <> ''").
		Find(&users).Error; err != nil {
		return nil, err
	}
	return users, nil
}

func (r *wecomRepository) CountActiveWeComSystemAdmins(ctx context.Context) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&types.User{}).
		Where("is_system_admin = ? AND is_active = ? AND wecom_user_id IS NOT NULL AND wecom_user_id <> ''", true, true).
		Count(&count).Error
	return count, err
}

func (r *wecomRepository) CountSystemAdminRoleRules(ctx context.Context) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&types.WeComRoleRule{}).
		Where("is_system_admin = ?", true).
		Count(&count).Error
	return count, err
}
