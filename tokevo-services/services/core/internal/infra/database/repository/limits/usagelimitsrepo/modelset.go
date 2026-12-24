package usagelimitsrepo

import (
	"strings"

	"gorm.io/gorm"

	"tokevo/core/internal/domain/limits/usagelimits"
)

func resolveModelSetTx(tx *gorm.DB, policy *usagelimits.Policy) error {
	if !policy.HasModelSet() {
		return nil
	}
	var unknown []string
	resolved := make([]string, 0, len(policy.ModelIDs))
	for _, id := range policy.ModelIDs {
		canonical, ok, err := canonicalModelID(tx, id)
		if err != nil {
			return err
		}
		if !ok {
			unknown = append(unknown, id)
			continue
		}
		resolved = append(resolved, canonical)
	}
	for _, pattern := range policy.ModelPatterns {
		var count int64
		if err := tx.Table("model_catalogs").
			Where("deleted_at IS NULL AND starts_with(LOWER(public_id), ?)", usagelimits.PatternPrefix(pattern)).
			Limit(1).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			unknown = append(unknown, pattern)
		}
	}
	if len(unknown) > 0 {
		return &usagelimits.UnknownModelsError{Models: unknown}
	}
	policy.ModelIDs = resolved
	usagelimits.NormalizeModelSet(policy)
	return nil
}

func canonicalModelID(tx *gorm.DB, id string) (string, bool, error) {
	var ids []string
	if err := tx.Table("model_catalogs").Where("deleted_at IS NULL AND LOWER(public_id) = ?", id).Limit(1).Pluck("public_id", &ids).Error; err != nil {
		return "", false, err
	}
	if len(ids) == 1 {
		return strings.ToLower(ids[0]), true, nil
	}
	if err := tx.Table("model_aliases a").
		Joins("JOIN model_catalogs c ON LOWER(c.public_id) = LOWER(a.model_public_id) AND c.deleted_at IS NULL").
		Where("a.alias = ?", id).Limit(1).Pluck("a.model_public_id", &ids).Error; err != nil {
		return "", false, err
	}
	if len(ids) == 1 {
		return strings.ToLower(ids[0]), true, nil
	}
	return "", false, nil
}
