package insightsummary

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/usage/tokenusage"
)

type Service struct {
	store        Store
	generator    Generator
	now          func() time.Time
	log          zerolog.Logger
	pendingBatch int
	sessionSlots chan struct{}
	claimLease   time.Duration
	renewTicks   func(time.Duration) (<-chan time.Time, func())
}

func NewService(store Store, generator Generator, log zerolog.Logger) *Service {
	return &Service{store: store, generator: generator, now: time.Now, log: log.With().Str("component", "insights-summary").Logger(),
		pendingBatch: MaxPendingBatch, sessionSlots: make(chan struct{}, SessionGenerationConcurrency), claimLease: SessionClaimLease,
		renewTicks: func(d time.Duration) (<-chan time.Time, func()) {
			ticker := time.NewTicker(d)
			return ticker.C, ticker.Stop
		}}
}

func (s *Service) Enabled() bool { return s != nil && s.generator != nil }

func (s *Service) EnabledFor(ctx context.Context, organizationID uint) bool {
	return s.Enabled() && s.generator.Available(ctx, organizationID)
}

func (s *Service) SessionSummary(ctx context.Context, organizationID uint, sessionID string) (*SessionSummary, error) {
	if !s.Enabled() {
		return nil, ErrUnavailable
	}
	out, err := s.store.GetSessionSummary(ctx, organizationID, sessionID)
	if err != nil {
		return nil, err
	}
	if out == nil {
		waiting, err := s.store.PromptsWaiting(ctx, organizationID, sessionID)
		if err == nil && !waiting {
			return nil, ErrNoPrompts
		}
		return nil, ErrNotFound
	}
	if out.Themes == nil {
		out.Themes = []string{}
	}
	if out.Requests == nil {
		out.Requests = []RequestSummary{}
	}
	out.Warnings = Warnings
	return out, nil
}

func (s *Service) Digest(ctx context.Context, req DigestRequest) (*Digest, error) {
	if !s.Enabled() {
		return nil, ErrUnavailable
	}
	switch req.ScopeKind {
	case ScopeOrg, ScopeMember, ScopeTeam:
	default:
		return nil, ErrScope
	}
	req.TZOffsetMinutes = max(-MaxTZOffsetMinutes, min(MaxTZOffsetMinutes, req.TZOffsetMinutes))
	now := s.now()
	if req.End.After(now) {
		req.End = now
	}
	if !req.End.After(req.Start) {
		return nil, ErrWindow
	}
	shift := tzShift(req.TZOffsetMinutes)
	req.Start = localDayStart(req.Start, shift)
	req.End = localDayStart(req.End, shift).Add(24 * time.Hour)
	if req.End.Sub(req.Start) > MaxWindow+24*time.Hour {
		return nil, ErrWindow
	}
	sessions, err := s.store.SessionsForDigest(ctx, req)
	if err != nil {
		return nil, err
	}
	d := &Digest{OrganizationID: req.OrganizationID, ScopeKind: req.ScopeKind, ScopeID: req.ScopeID,
		Period: tokenusage.Period{StartDate: req.Start, EndDate: req.End}, TZOffsetMinutes: req.TZOffsetMinutes,
		Highlights: []Highlight{}, Themes: []Theme{}, GeneratedAt: now, Fresh: true, Warnings: Warnings}
	summarised := make([]SessionForDigest, 0, len(sessions))
	for _, sess := range sessions {
		d.Sessions++
		d.Prompts += sess.Prompts
		if strings.TrimSpace(sess.Summary) != "" {
			summarised = append(summarised, sess)
		}
	}
	d.SummarisedSessions = int64(len(summarised))
	d.ByDay = dayFacts(req, sessions)
	if len(summarised) == 0 {
		return d, nil
	}
	if err := s.fillDays(ctx, req, d, sessions, now); err != nil {
		return nil, err
	}
	d.SourceFingerprint = dayFingerprint(d.ByDay)

	cached, err := s.store.GetDigest(ctx, req)
	if err != nil {
		return nil, err
	}
	if cached != nil && !req.Regenerate && !periodStale(cached, d.SourceFingerprint, now) {
		usePeriod(d, cached)
		d.Fresh = false
		return d, nil
	}
	if !hasDayText(d.ByDay) {
		d.Fresh = false
		if cached != nil {
			usePeriod(d, cached)
			d.Stale = true
		} else if d.Stale {
			d.Error = "The digest could not be generated right now; the counters below are current."
		}
		return d, nil
	}
	raw, model, err := s.generator.Complete(ctx, req.OrganizationID, periodSystemPrompt, buildPeriodPrompt(req, d))
	var parsed *periodOutput
	if err == nil {
		parsed, err = parsePeriodOutput(raw)
	}
	if err != nil {
		if errors.Is(err, ErrNoModel) {
			return nil, err
		}
		s.log.Warn().Err(err).Uint("organization", req.OrganizationID).Str("scope", string(req.ScopeKind)).Msg("period digest failed; serving what is cached")
		d.Fresh, d.Stale = false, true
		if cached != nil {
			usePeriod(d, cached)
		} else {
			d.Error = "The period summary could not be generated right now; the days below are current."
		}
		return d, nil
	}
	d.Model = model
	d.Headline = clip(strings.TrimSpace(parsed.Headline), 1000)
	d.Summary = d.Headline
	d.Highlights = normaliseHighlights(parsed.Highlights, d.ByDay)
	d.Themes = countThemes(summarised, parsed.Themes)
	if err := s.store.PutDigest(ctx, d); err != nil {
		return nil, err
	}
	return d, nil
}

func (s *Service) fillDays(ctx context.Context, req DigestRequest, d *Digest, sessions []SessionForDigest, now time.Time) error {
	dates := make([]string, 0, len(d.ByDay))
	for _, l := range d.ByDay {
		if l.SummarisedSessions > 0 {
			dates = append(dates, l.Date)
		}
	}
	cached, err := s.store.GetDayDigests(ctx, req, dates)
	if err != nil {
		s.log.Warn().Err(err).Msg("reading cached day digests failed; regenerating")
		cached = map[string]*DayDigest{}
	}
	byDate := sessionsByDay(req, sessions)
	status := func(date string) DayStatus {
		if dayFinal(date, req.TZOffsetMinutes, now) {
			return DayFinal
		}
		return DayLive
	}
	var todo []int
	for i := range d.ByDay {
		line := &d.ByDay[i]
		if line.SummarisedSessions == 0 {
			continue
		}
		c := cached[line.Date]
		if c != nil && !dayStale(c, line, byDate[line.Date], status(line.Date) == DayFinal, req.Regenerate, now) {
			applyDay(line, c, status(line.Date))
			continue
		}
		if len(todo) >= MaxDayGenerations {
			if c != nil {
				applyDay(line, c, status(line.Date))
			} else {
				line.Status = DayPending
			}
			continue
		}
		todo = append(todo, i)
	}
	if len(todo) == 0 {
		return nil
	}
	var noModel error
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, DayGenerationConcurrency)
	for _, i := range todo {
		line := &d.ByDay[i]
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			dd, err := s.generateDay(ctx, req, line, byDate[line.Date], now)
			if errors.Is(err, ErrNoModel) {
				mu.Lock()
				noModel = err
				mu.Unlock()
				return
			}
			if err != nil {
				s.log.Warn().Err(err).Str("day", line.Date).Uint("organization", req.OrganizationID).Msg("day digest failed; serving what is cached")
				mu.Lock()
				d.Stale = true
				mu.Unlock()
				if c := cached[line.Date]; c != nil {
					applyDay(line, c, status(line.Date))
				} else {
					line.Status = DayFailed
				}
				return
			}
			applyDay(line, dd, status(line.Date))
		}()
	}
	wg.Wait()
	return noModel
}

func dayFinal(date string, offsetMinutes int, now time.Time) bool {
	dayEnd := localDate(date).Add(24*time.Hour - tzShift(offsetMinutes))
	return !now.Before(dayEnd.Add(DaySettle))
}

func dayStale(c *DayDigest, line *DayLine, day []SessionForDigest, final, regenerate bool, now time.Time) bool {
	age := now.Sub(c.GeneratedAt)
	if final {
		return c.SummarisedSessions != line.SummarisedSessions && age >= DigestMinAge
	}
	if regenerate {
		return true
	}
	if c.SummarisedSessions != line.SummarisedSessions {
		return age >= DayMinAge
	}
	newest := time.Time{}
	for _, s := range day {
		if strings.TrimSpace(s.Summary) != "" && s.GeneratedAt.After(newest) {
			newest = s.GeneratedAt
		}
	}
	return newest.After(c.GeneratedAt) && age >= DigestStaleAfter
}

func (s *Service) generateDay(ctx context.Context, req DigestRequest, line *DayLine, day []SessionForDigest, now time.Time) (*DayDigest, error) {
	summarised := make([]SessionForDigest, 0, len(day))
	for _, sess := range day {
		if strings.TrimSpace(sess.Summary) != "" {
			summarised = append(summarised, sess)
		}
	}
	if len(summarised) > MaxDaySessions {
		sort.SliceStable(summarised, func(i, j int) bool { return summarised[i].Prompts > summarised[j].Prompts })
		summarised = summarised[:MaxDaySessions]
		sort.SliceStable(summarised, func(i, j int) bool { return summarised[i].StartedAt.Before(summarised[j].StartedAt) })
	}
	raw, model, err := s.generator.Complete(ctx, req.OrganizationID, daySystemPrompt, buildDayPrompt(req, line, summarised))
	if err != nil {
		return nil, fmt.Errorf("day digest generation: %w", err)
	}
	parsed, err := parseDayOutput(raw)
	if err != nil {
		return nil, fmt.Errorf("day digest parse: %w", err)
	}
	dd := &DayDigest{OrganizationID: req.OrganizationID, ScopeKind: req.ScopeKind, ScopeID: req.ScopeID, TZOffsetMinutes: req.TZOffsetMinutes,
		Day: line.Date, Headline: clip(strings.TrimSpace(parsed.Headline), 1000), Bullets: normaliseBullets(parsed.Bullets),
		Themes: normaliseThemes(parsed.Themes, 4), Sessions: line.Sessions, SummarisedSessions: line.SummarisedSessions, Model: model, GeneratedAt: now}
	if err := s.store.PutDayDigest(ctx, dd); err != nil {
		return nil, err
	}
	return dd, nil
}

func applyDay(line *DayLine, dd *DayDigest, status DayStatus) {
	line.Headline, line.Summary = dd.Headline, dd.Headline
	line.Bullets, line.Themes = nonNil(dd.Bullets), nonNil(dd.Themes)
	line.Model = dd.Model
	at := dd.GeneratedAt
	line.GeneratedAt = &at
	line.Status = status
}

func hasDayText(days []DayLine) bool {
	for _, l := range days {
		if l.Headline != "" {
			return true
		}
	}
	return false
}

func periodStale(cached *Digest, fingerprint string, now time.Time) bool {
	if now.Sub(cached.GeneratedAt) < DigestMinAge {
		return false
	}
	return cached.SourceFingerprint != fingerprint
}

func usePeriod(d, cached *Digest) {
	d.Headline, d.Summary, d.Model, d.GeneratedAt = cached.Headline, cached.Summary, cached.Model, cached.GeneratedAt
	d.Highlights = cached.Highlights
	if d.Highlights == nil {
		d.Highlights = []Highlight{}
	}
	if d.Headline == "" {
		d.Headline = cached.Summary
	}
	if len(cached.Themes) > 0 {
		d.Themes = cached.Themes
	}
}

func dayFingerprint(days []DayLine) string {
	h := sha256.New()
	for _, l := range days {
		if l.GeneratedAt != nil {
			fmt.Fprintf(h, "%s|%d;", l.Date, l.GeneratedAt.UnixMicro())
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}

func tzShift(offsetMinutes int) time.Duration { return time.Duration(offsetMinutes) * time.Minute }

func localDayStart(t time.Time, shift time.Duration) time.Time {
	return t.UTC().Add(shift).Truncate(24 * time.Hour).Add(-shift)
}

func localDate(date string) time.Time {
	t, _ := time.Parse("2006-01-02", date)
	return t
}

func sessionDay(req DigestRequest, s SessionForDigest) string {
	at := s.StartedAt
	if at.Before(req.Start) {
		at = req.Start
	}
	return at.UTC().Add(tzShift(req.TZOffsetMinutes)).Format("2006-01-02")
}

func sessionsByDay(req DigestRequest, sessions []SessionForDigest) map[string][]SessionForDigest {
	out := map[string][]SessionForDigest{}
	for _, s := range sessions {
		day := sessionDay(req, s)
		out[day] = append(out[day], s)
	}
	return out
}

func dayFacts(req DigestRequest, sessions []SessionForDigest) []DayLine {
	type person struct {
		DayPerson
		id uint
	}
	byDate := map[string]*DayLine{}
	people := map[string]map[uint]*person{}
	teams := map[string]map[string]int64{}
	for _, s := range sessions {
		date := sessionDay(req, s)
		d := byDate[date]
		if d == nil {
			d = &DayLine{Date: date, Bullets: []string{}, Themes: []string{}, TopPeople: []DayPerson{}, Teams: []string{}}
			byDate[date] = d
			people[date] = map[uint]*person{}
			teams[date] = map[string]int64{}
		}
		d.Sessions++
		if strings.TrimSpace(s.Summary) != "" {
			d.SummarisedSessions++
		}
		d.Prompts += s.Prompts
		d.Commits += s.Commits
		d.PullRequests += s.PullRequests
		d.LinesAdded += s.LinesAdded
		d.LinesRemoved += s.LinesRemoved
		d.ActiveSeconds += s.ActiveSeconds
		p := people[date][s.UserID]
		if p == nil {
			p = &person{DayPerson: DayPerson{Name: or(s.UserName, "unknown"), Team: s.TeamName}, id: s.UserID}
			people[date][s.UserID] = p
		}
		p.Sessions++
		p.ActiveSeconds += s.ActiveSeconds
		if s.TeamName != "" {
			teams[date][s.TeamName]++
		}
	}
	out := make([]DayLine, 0, len(byDate))
	for date, d := range byDate {
		d.People = int64(len(people[date]))
		ranked := make([]*person, 0, len(people[date]))
		for _, p := range people[date] {
			ranked = append(ranked, p)
		}
		sort.Slice(ranked, func(i, j int) bool {
			if ranked[i].ActiveSeconds != ranked[j].ActiveSeconds {
				return ranked[i].ActiveSeconds > ranked[j].ActiveSeconds
			}
			if ranked[i].Sessions != ranked[j].Sessions {
				return ranked[i].Sessions > ranked[j].Sessions
			}
			return ranked[i].id < ranked[j].id
		})
		for _, p := range ranked[:min(3, len(ranked))] {
			d.TopPeople = append(d.TopPeople, p.DayPerson)
		}
		names := make([]string, 0, len(teams[date]))
		for t := range teams[date] {
			names = append(names, t)
		}
		sort.Slice(names, func(i, j int) bool {
			if teams[date][names[i]] != teams[date][names[j]] {
				return teams[date][names[i]] > teams[date][names[j]]
			}
			return names[i] < names[j]
		})
		d.Teams = names[:min(4, len(names))]
		d.Status = DayUnsummarised
		if d.SummarisedSessions > 0 {
			d.Status = DayPending
		}
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date > out[j].Date })
	return out
}

func (s *Service) SweepCaptures(ctx context.Context, retention time.Duration) (int64, error) {
	if retention <= 0 {
		retention = DefaultCaptureRetention
	}
	return s.store.SweepCaptures(ctx, s.now().Add(-retention))
}
