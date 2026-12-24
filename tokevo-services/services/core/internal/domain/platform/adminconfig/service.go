package adminconfig

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/core/internal/config"
)

type Service struct {
	repo Repository
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) SyncFromConfig(ctx context.Context) error {
	if err := s.repo.RetireKeys(ctx, RetiredKeys); err != nil {
		return err
	}
	entries := make([]AdminConfigEntry, 0, len(Registry))
	for _, reg := range Registry {
		envVal := ""
		if cfg := config.Pristine(); cfg != nil && reg.Service == "core" {
			if field, ok := envField(cfg, reg.ConfigKey); ok && field.IsValid() && field.Kind() != reflect.Invalid {
				envVal = fmt.Sprint(field.Interface())
			}
		}
		entries = append(entries, AdminConfigEntry{
			ConfigKey:   reg.ConfigKey,
			ConfigValue: envVal,
			EnvValue:    envVal,
			Source:      SourceEnv,
			IsSensitive: reg.IsSensitive,
			Category:    reg.Category,
			Description: reg.Description,
		})
	}
	return s.repo.BulkUpsertEnvValues(ctx, entries)
}

var ErrSnapshotNotPublished = errors.New("runtime snapshot not published")

func (s *Service) ApplyOverrides(ctx context.Context, cfg *config.Config) error {
	entries, err := s.repo.List(ctx)
	if err != nil {
		return fmt.Errorf("list admin config: %w", err)
	}
	return applyStoredOverrides(cfg, entries)
}

func applyStoredOverrides(cfg *config.Config, entries []AdminConfigEntry) error {
	applicable := make([]AdminConfigEntry, 0, len(entries))
	var rejected []error
	for _, e := range entries {
		if e.Source != SourceAdmin {
			continue
		}
		reg, ok := RegistryMap[e.ConfigKey]
		if !ok || !reg.Editable {
			continue
		}
		if reg.Service != "core" {
			continue
		}
		if err := validateValue(e.ConfigKey, e.ConfigValue); err != nil {
			rejected = append(rejected, fmt.Errorf("admin override %s rejected: %w", e.ConfigKey, err))
			continue
		}
		if err := validateEffectiveOverride(cfg, e.ConfigKey, e.ConfigValue); err != nil {
			rejected = append(rejected, fmt.Errorf("admin override %s rejected: %w", e.ConfigKey, err))
			continue
		}
		applicable = append(applicable, e)
	}
	for _, e := range applicable {
		applyToConfig(cfg, e.ConfigKey, e.ConfigValue)
	}
	return errors.Join(rejected...)
}

func (s *Service) RebuildSnapshot(ctx context.Context) error {
	base := config.Pristine()
	if base == nil {
		return fmt.Errorf("%w: no configuration baseline available", ErrSnapshotNotPublished)
	}
	entries, err := s.repo.List(ctx)
	if err != nil {
		return fmt.Errorf("%w: list admin config: %w", ErrSnapshotNotPublished, err)
	}
	rejected := applyStoredOverrides(base, entries)
	config.PublishRuntime(base)
	return rejected
}

func (s *Service) List(ctx context.Context) ([]AdminConfigEntry, error) {
	entries, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]AdminConfigEntry, 0, len(entries)+len(ReadOnlyRegistry))
	for _, e := range entries {
		reg, ok := RegistryMap[e.ConfigKey]
		if !ok {
			continue
		}
		e.Status = computeStatus(e, reg)
		if e.IsSensitive {
			e.ConfigValue = MaskValue(e.ConfigValue)
			e.EnvValue = MaskValue(e.EnvValue)
		}
		s.decorate(&e, reg)
		result = append(result, e)
	}
	for _, reg := range ReadOnlyRegistry {
		result = append(result, s.readOnlyEntry(reg))
	}
	return result, nil
}

func (s *Service) decorate(e *AdminConfigEntry, reg RegistryEntry) {
	e.Service = reg.Service
	e.RuntimeName = reg.RuntimeName
	e.ValueType = reg.ValueType
	e.Options = reg.Options
	e.DefaultValue = reg.DefaultValue
	e.Reload = reg.Reload
	e.Editable = true
	e.Category = reg.Category
	e.Description = reg.Description

	applied := ""
	if reg.Service == "core" {
		var src *config.Config
		if reg.Reload == ReloadHot {
			src = config.Runtime()
		} else {
			src = config.GetGlobal()
		}
		if src != nil {
			if field, ok := envField(src, reg.ConfigKey); ok && field.IsValid() {
				applied = fmt.Sprint(field.Interface())
			}
		}
	} else if e.Source == SourceAdmin {
		applied = e.ConfigValue
	}
	e.AppliedValue = applied
	e.PendingRestart = pendingRestart(*e, reg, applied)
}

func pendingRestart(e AdminConfigEntry, reg RegistryEntry, applied string) bool {
	if reg.Service != "core" || reg.Reload != ReloadRestart {
		return false
	}
	next := e.EnvValue
	if e.Source == SourceAdmin {
		if next = e.ConfigValue; next == "" {
			return false
		}
	}
	return next != applied && !valuesEquivalent(reg.ValueType, next, applied)
}

func valuesEquivalent(valueType, stored, applied string) bool {
	s, a := strings.TrimSpace(stored), strings.TrimSpace(applied)
	switch valueType {
	case "duration":
		sd, serr := time.ParseDuration(s)
		ad, aerr := time.ParseDuration(a)
		return serr == nil && aerr == nil && sd == ad
	case "bool":
		sb, serr := strconv.ParseBool(s)
		ab, aerr := strconv.ParseBool(a)
		return serr == nil && aerr == nil && sb == ab
	case "int":
		si, serr := strconv.ParseInt(s, 10, 64)
		ai, aerr := strconv.ParseInt(a, 10, 64)
		return serr == nil && aerr == nil && si == ai
	case "float":
		sf, serr := strconv.ParseFloat(s, 64)
		af, aerr := strconv.ParseFloat(a, 64)
		return serr == nil && aerr == nil && sf == af
	default:
		return s == a
	}
}

func (s *Service) readOnlyEntry(reg RegistryEntry) AdminConfigEntry {
	e := AdminConfigEntry{
		ConfigKey:    reg.ConfigKey,
		Source:       SourceEnv,
		Category:     reg.Category,
		Description:  reg.Description,
		Service:      reg.Service,
		RuntimeName:  reg.RuntimeName,
		ValueType:    reg.ValueType,
		Options:      reg.Options,
		DefaultValue: reg.DefaultValue,
	}
	if reg.Service == "core" {
		if cfg := config.GetGlobal(); cfg != nil {
			if field, ok := envField(cfg, reg.ConfigKey); ok && field.IsValid() {
				v := fmt.Sprint(field.Interface())
				if reg.MaskDisplay {
					v = MaskValue(v)
				}
				e.EnvValue = v
				e.AppliedValue = v
				e.ConfigValue = v
			}
		}
	}
	return e
}

func (s *Service) GetEntry(ctx context.Context, key string) (*AdminConfigEntry, error) {
	if _, ok := RegistryMap[key]; !ok {
		return nil, fmt.Errorf("config key is not admin-configurable")
	}
	return s.repo.GetByKey(ctx, key)
}

func (s *Service) GetValue(ctx context.Context, key string) (string, error) {
	entry, err := s.GetEntry(ctx, key)
	if err != nil || entry == nil {
		return "", err
	}
	return strings.TrimSpace(entry.ConfigValue), nil
}

func computeStatus(e AdminConfigEntry, reg RegistryEntry) ConfigStatus {
	if e.ConfigValue == "" {
		if reg.Service == "core" {
			return StatusMissing
		}
		return StatusSynced
	}
	if e.Source == SourceAdmin {
		return StatusOverridden
	}
	return StatusSynced
}

func (s *Service) UpdateEntry(ctx context.Context, key, value, updatedBy string) (*AdminConfigEntry, error) {
	reg, ok := RegistryMap[key]
	if !ok || !reg.Editable {
		return nil, fmt.Errorf("config key %q is not in the admin-visible registry", key)
	}

	value = strings.TrimSpace(value)
	if err := validateValue(key, value); err != nil {
		return nil, err
	}
	if err := validateEffectiveOverride(config.Pristine(), key, value); err != nil {
		return nil, err
	}
	existing, err := s.repo.GetByKey(ctx, key)
	if err != nil {
		return nil, err
	}

	entry := &AdminConfigEntry{
		ConfigKey:   key,
		ConfigValue: value,
		Source:      SourceAdmin,
		IsSensitive: reg.IsSensitive,
		Category:    reg.Category,
		Description: reg.Description,
		UpdatedBy:   updatedBy,
	}
	if existing != nil {
		entry.EnvValue = existing.EnvValue
		entry.ID = existing.ID
	}

	saved, err := s.repo.Upsert(ctx, entry)
	if err != nil {
		return nil, err
	}
	s.rebuildAfterWrite(ctx, key)
	saved.Status = computeStatus(*saved, reg)
	s.decorate(saved, reg)
	return saved, nil
}

func (s *Service) rebuildAfterWrite(ctx context.Context, key string) {
	if err := s.RebuildSnapshot(ctx); err != nil {
		log.Warn().Err(err).Str("config_key", key).
			Msg("platform settings: snapshot rebuild after durable write")
	}
}

func (s *Service) ResetEntry(ctx context.Context, key string) (*AdminConfigEntry, error) {
	reg, ok := RegistryMap[key]
	if !ok || !reg.Editable {
		return nil, fmt.Errorf("config key %q is not in the admin-visible registry", key)
	}
	existing, err := s.repo.GetByKey(ctx, key)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, fmt.Errorf("config key %q has no stored override row to reset", key)
	}
	if err := s.repo.ResetKeyToEnv(ctx, key); err != nil {
		return nil, err
	}
	s.rebuildAfterWrite(ctx, key)
	entry, err := s.repo.GetByKey(ctx, key)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		return nil, fmt.Errorf("config key %q has no stored override row to reset", key)
	}
	entry.Status = computeStatus(*entry, reg)
	s.decorate(entry, reg)
	return entry, nil
}

func (s *Service) ReloadFromEnv(ctx context.Context) error {
	if err := s.repo.ResetAllToEnv(ctx); err != nil {
		return err
	}
	s.rebuildAfterWrite(ctx, "all")
	return nil
}

func (s *Service) Fingerprint(ctx context.Context) (string, error) {
	return s.repo.Fingerprint(ctx)
}

func MaskValue(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if len(v) <= 5 {
		return "****"
	}
	return v[:4] + "..." + string(v[len(v)-1])
}
