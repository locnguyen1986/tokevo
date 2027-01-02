package capture

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	maxRules       = 50
	maxScopeValues = 200
	maxScopeValue  = 255
	maxRuleName    = 80
)

type Scope struct {
	APIKeyIDs []string `json:"api_key_ids,omitempty"`
	Models    []string `json:"models,omitempty"`
	UserIDs   []string `json:"user_ids,omitempty"`
	TeamIDs   []int64  `json:"team_ids,omitempty"`
	Tags      []string `json:"tags,omitempty"`
}

type Call struct {
	APIKeyID string
	UserID   string
	TeamID   int64
	Models   []string
	Tags     []string
	Session  string
}

type Rule struct {
	Name   string `json:"name,omitempty"`
	Record Mode   `json:"record"`
	Scope
}

type Rules struct {
	Items         []Rule `json:"items"`
	Rest          Mode   `json:"rest,omitempty"`
	SamplePercent int    `json:"sample_percent"`
}

func (s Scope) Empty() bool {
	return len(s.APIKeyIDs)+len(s.Models)+len(s.UserIDs)+len(s.TeamIDs)+len(s.Tags) == 0
}

func cleanList(field string, in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || slices.Contains(out, v) {
			continue
		}
		if len(v) > maxScopeValue || strings.ContainsRune(v, 0) {
			return nil, invalid(field + ": a value is too long or not text")
		}
		out = append(out, v)
	}
	if len(out) > maxScopeValues {
		return nil, invalid(fmt.Sprintf("%s: at most %d values", field, maxScopeValues))
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func (s Scope) Normalize() (Scope, error) {
	var err error
	if s.APIKeyIDs, err = cleanList("api_key_ids", s.APIKeyIDs); err != nil {
		return s, err
	}
	if s.Models, err = cleanList("models", s.Models); err != nil {
		return s, err
	}
	for _, m := range s.Models {
		if strings.Contains(strings.TrimSuffix(m, "*"), "*") {
			return s, invalid("models: * is allowed only at the end")
		}
	}
	if s.UserIDs, err = cleanList("user_ids", s.UserIDs); err != nil {
		return s, err
	}
	if s.Tags, err = cleanList("tags", s.Tags); err != nil {
		return s, err
	}
	teams := slices.Clone(s.TeamIDs)
	slices.Sort(teams)
	if s.TeamIDs = slices.Compact(teams); len(s.TeamIDs) > maxScopeValues {
		return s, invalid(fmt.Sprintf("team_ids: at most %d values", maxScopeValues))
	}
	return s, nil
}

func matchModel(pattern string, models []string) bool {
	pattern = strings.ToLower(pattern)
	prefix, wide := strings.CutSuffix(pattern, "*")
	return slices.ContainsFunc(models, func(m string) bool {
		m = strings.ToLower(m)
		return m != "" && (m == pattern || wide && strings.HasPrefix(m, prefix))
	})
}

func (s Scope) Matches(c Call) bool {
	return (len(s.APIKeyIDs) == 0 || slices.Contains(s.APIKeyIDs, c.APIKeyID)) &&
		(len(s.UserIDs) == 0 || slices.Contains(s.UserIDs, c.UserID)) &&
		(len(s.TeamIDs) == 0 || slices.Contains(s.TeamIDs, c.TeamID)) &&
		(len(s.Tags) == 0 || slices.ContainsFunc(s.Tags, func(t string) bool { return slices.Contains(c.Tags, t) })) &&
		(len(s.Models) == 0 || slices.ContainsFunc(s.Models, func(m string) bool { return matchModel(m, c.Models) }))
}

func validRecord(m Mode) bool { return m == ModeOff || m == ModeMetadataOnly || m == ModeFull }

func (r Rules) Normalize() (Rules, error) {
	if len(r.Items) > maxRules {
		return r, invalid(fmt.Sprintf("rules: at most %d", maxRules))
	}
	if r.Rest != "" && !validRecord(r.Rest) {
		return r, invalid("rules.rest must be off, metadata_only or full")
	}
	if r.SamplePercent == 0 {
		r.SamplePercent = 100
	}
	if r.SamplePercent < 1 || r.SamplePercent > 100 {
		return r, invalid("rules.sample_percent must be between 1 and 100")
	}
	items := make([]Rule, 0, len(r.Items))
	for n, it := range r.Items {
		if !validRecord(it.Record) {
			return r, invalid(fmt.Sprintf("rule %d: record must be off, metadata_only or full", n+1))
		}
		it.Name = clip(cleanText(strings.TrimSpace(it.Name)), maxRuleName)
		var err error
		if it.Scope, err = it.Normalize(); err != nil {
			return r, invalid(fmt.Sprintf("rule %d: %s", n+1, err))
		}
		if it.Empty() {
			return r, invalid(fmt.Sprintf("rule %d needs an API key, a model, a person, a team or a tag", n+1))
		}
		items = append(items, it)
	}
	r.Items = items
	return r, nil
}

func modeRank(m Mode) int {
	switch m {
	case ModeFull:
		return 2
	case ModeMetadataOnly:
		return 1
	case ModeOff:
	}
	return 0
}

func lower(a, b Mode) Mode {
	if modeRank(b) < modeRank(a) {
		return b
	}
	return a
}

func (r Rules) Active() bool {
	return len(r.Items) > 0 || r.RestMode() != ModeFull || !sampledAll(r.SamplePercent)
}

func sampledAll(percent int) bool { return percent <= 0 || percent >= 100 }

func (r Rules) RestMode() Mode {
	if r.Rest == "" {
		return ModeFull
	}
	return r.Rest
}

func sampled(session string, percent int) bool {
	if sampledAll(percent) {
		return true
	}
	sum := sha256.Sum256([]byte(session))
	return int(binary.BigEndian.Uint32(sum[:4])%100) < percent
}

func (r Rules) For(c Call) Mode {
	mode, matched := ModeFull, false
	for _, it := range r.Items {
		if it.Matches(c) {
			mode, matched = lower(mode, it.Record), true
		}
	}
	if matched {
		return mode
	}
	if !sampled(c.Session, r.SamplePercent) {
		return ModeOff
	}
	return r.RestMode()
}

func ApplyRules(d Decision, c Call) Decision {
	if !d.Capture {
		return d
	}
	return d.capped(d.Settings.Rules.For(c))
}

func (d Decision) capped(at Mode) Decision {
	switch {
	case at == ModeOff:
		return Decision{}
	case at == ModeMetadataOnly && d.Mode == ModeFull:
		d.Mode, d.ContentOmitted = ModeMetadataOnly, true
	}
	return d
}

const (
	StorageOK   = "ok"
	StorageNear = "near"
	StorageFull = "full"

	storageNearPercent = 90
)

type Storage struct {
	UsedBytes  int64  `json:"used_bytes"`
	LimitBytes int64  `json:"limit_bytes"`
	State      string `json:"state"`
}

func (s *Service) StorageOf(st Settings, orgDestination bool) Storage {
	limit := st.StorageLimitBytes
	if quota := s.cfg.PlatformQuotaBytes; !orgDestination && quota > 0 && (limit <= 0 || quota < limit) {
		limit = quota
	}
	out := Storage{UsedBytes: st.StorageUsedBytes, LimitBytes: max(limit, 0), State: StorageOK}
	switch {
	case limit <= 0:
	case out.UsedBytes >= limit:
		out.State = StorageFull
	case out.UsedBytes/storageNearPercent >= limit/100:
		out.State = StorageNear
	}
	return out
}

type RulesPreviewRequest struct {
	Mode       Mode
	Rules      Rules
	RequireTag bool
	Tags       []string
	Since      time.Time
}

type RulesPreview struct {
	Days        int      `json:"days"`
	Calls       int64    `json:"calls"`
	Full        int64    `json:"full"`
	Figures     int64    `json:"figures"`
	NotRecorded int64    `json:"not_recorded"`
	Bytes       int64    `json:"approx_bytes"`
	BytesKnown  bool     `json:"bytes_known"`
	Models      []string `json:"models"`
}

type RulesRepository interface {
	PreviewRules(ctx context.Context, orgID uint, req RulesPreviewRequest) (RulesPreview, error)
	MeasureStorage(ctx context.Context) ([]uint, error)
}

const rulesPreviewDays = 7

func (s *Service) PreviewRules(ctx context.Context, orgID uint, rules Rules) (RulesPreview, error) {
	r, ok := s.repo.(RulesRepository)
	if !ok || !s.Available() {
		return RulesPreview{}, ErrNotFound
	}
	rules, err := rules.Normalize()
	if err != nil {
		return RulesPreview{}, err
	}
	st, _, err := s.Settings(ctx, orgID)
	if err != nil {
		return RulesPreview{}, err
	}
	p, err := r.PreviewRules(ctx, orgID, RulesPreviewRequest{Mode: st.Mode, Rules: rules, RequireTag: st.RequireTag, Tags: st.DefaultTags,
		Since: time.Now().AddDate(0, 0, -rulesPreviewDays)})
	p.Days = rulesPreviewDays
	return p, err
}

const storageInterval = time.Minute

func (s *Service) watchStorage() {
	r, ok := s.repo.(RulesRepository)
	if !ok {
		return
	}
	t := time.NewTicker(storageInterval)
	defer t.Stop()
	for {
		s.measureStorage(r)
		select {
		case <-t.C:
		case <-s.stop:
			return
		}
	}
}

func (s *Service) measureStorage(r RulesRepository) {
	ctx, cancel := context.WithTimeout(context.Background(), storageInterval)
	defer cancel()
	orgs, err := r.MeasureStorage(ctx)
	if err != nil {
		s.log.Warn().Err(err).Msg("capture storage could not be measured; the last figure still applies")
		return
	}
	for _, org := range orgs {
		s.Invalidate(org)
	}
}
