package insightlink

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/insights/clientidentity"
	"tokevo/core/internal/domain/insights/clientsessions"
)

type Service struct {
	repo Repository
	cfg  Config
	log  zerolog.Logger
	now  func() time.Time
}

func NewService(repo Repository, cfg Config, log zerolog.Logger) *Service {
	return &Service{repo: repo, cfg: cfg.withDefaults(), log: log.With().Str("component", "insights-link").Logger(), now: time.Now}
}

func (s *Service) Config() Config { return s.cfg }

func (s *Service) RunOnce(ctx context.Context) (Stats, error) {
	stats := Stats{ByTier: map[Tier]int{}}
	if s == nil || s.repo == nil {
		return stats, fmt.Errorf("insightlink: no repository")
	}
	ran, err := s.repo.Exclusive(ctx, func(repo Repository) (err error) {
		defer func() {
			if p := recover(); p != nil {
				s.log.Error().Interface("panic", p).Msg("insights link tick panicked")
				err = fmt.Errorf("insightlink: tick panicked: %v", p)
			}
		}()
		return s.tick(ctx, repo, &stats)
	})
	if err != nil {
		return stats, err
	}
	stats.Skipped = !ran
	return stats, nil
}

func (s *Service) tick(ctx context.Context, repo Repository, stats *Stats) error {
	now := s.now().UTC()
	retention := now.Add(-DefaultRetention)
	cur, front, err := repo.ScanState(ctx)
	if err != nil {
		return err
	}
	full := s.fullScanDue(cur, front)
	stats.FullScan = full
	var after int64
	if !full {
		after = cur.Floor
	}
	drained := false
	for pass := 0; pass < s.cfg.MaxPasses; pass++ {
		reqs, err := repo.Unlinked(ctx, retention, after, s.cfg.Batch)
		if err != nil {
			return err
		}
		if len(reqs) == 0 {
			drained = true
			break
		}
		res, err := s.resolve(ctx, repo, reqs)
		if err != nil {
			return err
		}
		if err := repo.Apply(ctx, res); err != nil {
			return err
		}
		stats.Linked += len(reqs)
		for _, l := range res.Links {
			stats.ByTier[l.Tier]++
		}
		if len(reqs) < s.cfg.Batch {
			drained = true
			break
		}
	}
	if drained {
		if next := s.advance(cur, front, full); !sameCursor(next, cur) {
			if err := repo.SaveScanCursor(ctx, next); err != nil {
				return err
			}
		}
	}
	stale, err := repo.Stale(ctx, now.Add(-s.cfg.Lookback), now.Add(-s.cfg.Interval), s.cfg.Batch)
	if err != nil {
		return err
	}
	if len(stale) > 0 {
		res, err := s.resolve(ctx, repo, stale)
		if err != nil {
			return err
		}
		if err := repo.Apply(ctx, res); err != nil {
			return err
		}
		stats.Reevaluated = len(stale)
		for _, l := range res.Links {
			stats.ByTier[l.Tier]++
			if l.Unchanged {
				stats.Unchanged++
			}
		}
	}
	swept, err := repo.Sweep(ctx, retention)
	if err != nil {
		return err
	}
	stats.Swept = swept
	return nil
}

func cursorReset(c ScanCursor, f ScanFrontier) bool {
	return c.Stored && (f.Top < c.Floor || f.Top < c.PendingFloor)
}

func (s *Service) fullScanDue(c ScanCursor, f ScanFrontier) bool {
	return !c.Stored || cursorReset(c, f) || c.OptIn != f.OptIn || c.FullScanAt.IsZero() ||
		f.Now.Before(c.FullScanAt) || f.Now.Sub(c.FullScanAt) >= s.cfg.FullRescan
}

func (s *Service) advance(c ScanCursor, f ScanFrontier, full bool) ScanCursor {
	next := c
	if !c.Stored || cursorReset(c, f) {
		next = ScanCursor{}
	}
	next.Stored = true
	if full {
		next.OptIn, next.FullScanAt = f.OptIn, f.Now
	}
	if f.Now.Before(next.PendingAt) {
		next.PendingAt = time.Time{}
	}
	ripe := !next.PendingAt.IsZero() && f.Now.Sub(next.PendingAt) >= s.cfg.CommitSlack
	if ripe && next.PendingFloor > next.Floor {
		next.Floor = next.PendingFloor
	}
	if next.PendingAt.IsZero() || ripe {
		next.PendingFloor, next.PendingAt = f.Top, f.Now
	}
	return next
}

func sameCursor(a, b ScanCursor) bool {
	return a.Stored == b.Stored && a.Floor == b.Floor && a.PendingFloor == b.PendingFloor && a.PendingAt.Equal(b.PendingAt) &&
		a.OptIn == b.OptIn && a.FullScanAt.Equal(b.FullScanAt)
}

func (s *Service) Resolve(ctx context.Context, reqs []Request) (Resolution, error) {
	return s.resolve(ctx, s.repo, reqs)
}

func (s *Service) resolve(ctx context.Context, repo Repository, reqs []Request) (Resolution, error) {
	links := make(map[int64]Link, len(reqs))
	sessions := map[string]*APISession{}
	loaded := map[string]APISession{}
	touched := map[string]bool{}
	for _, r := range reqs {
		if r.PriorSession != "" {
			touched[r.PriorSession] = true
		}
	}
	link := func(r Request, rowID string, tier Tier) {
		links[r.ID] = Link{RequestID: r.ID, CreatedAt: r.CreatedAt, OrganizationID: r.OrganizationID, SessionRowID: rowID, Tier: tier}
		if rowID != "" {
			touched[rowID] = true
		}
	}
	unlinked := func() []Request {
		out := make([]Request, 0, len(reqs))
		for _, r := range reqs {
			if _, done := links[r.ID]; !done {
				out = append(out, r)
			}
		}
		return out
	}
	ensure := func(r Request, sessionID string) string {
		rowID := clientsessions.RowID(r.OrganizationID, r.UserID, sessionID)
		a := sessions[rowID]
		if a == nil {
			a = &APISession{RowID: rowID, OrganizationID: r.OrganizationID, UserID: r.UserID, TeamID: r.TeamID, APIKeyID: r.APIKeyID,
				SessionID: sessionID, ClientName: r.client(), LaunchID: r.LaunchID, StartedAt: r.CreatedAt, LastSeenAt: r.CreatedAt}
			sessions[rowID] = a
		}
		a.extend(r)
		return rowID
	}

	var withRef []Request
	for _, r := range reqs {
		if r.UpstreamRequestID != "" || r.RequestID != "" {
			withRef = append(withRef, r)
		}
	}
	if len(withRef) > 0 {
		m, err := repo.RequestMatches(ctx, withRef)
		if err != nil {
			return Resolution{}, err
		}
		for _, r := range withRef {
			if rowID := m[r.ID]; rowID != "" {
				link(r, rowID, TierRequest)
			}
		}
	}

	if err := s.byIdentity(ctx, repo, unlinked(), func(r Request) string {
		if r.conversation() {
			return ""
		}
		return r.ClientSessionID
	}, TierSession, link, ensure, true); err != nil {
		return Resolution{}, err
	}

	var withLaunch []Request
	for _, r := range unlinked() {
		if r.LaunchID != "" {
			withLaunch = append(withLaunch, r)
		}
	}
	if len(withLaunch) > 0 {
		m, err := repo.LaunchMatches(ctx, withLaunch)
		if err != nil {
			return Resolution{}, err
		}
		var rest []Request
		for _, r := range withLaunch {
			if rowID := m[r.ID]; rowID != "" {
				link(r, rowID, TierLaunch)
			} else {
				rest = append(rest, r)
			}
		}
		if err := s.byIdentity(ctx, repo, rest, func(r Request) string { return LaunchSessionPrefix + r.LaunchID }, TierLaunch, link, ensure, true); err != nil {
			return Resolution{}, err
		}
	}

	var withKey, conversations []Request
	for _, r := range unlinked() {
		if r.APIKeyID != "" {
			withKey = append(withKey, r)
		} else if r.conversation() {
			conversations = append(conversations, r)
		}
	}
	if len(withKey) > 0 {
		m, err := repo.WindowMatches(ctx, withKey, clientsessions.AttributionSlack)
		if err != nil {
			return Resolution{}, err
		}
		var leftover []Request
		earliest := time.Time{}
		owners := map[Owner]bool{}
		for _, r := range withKey {
			if rowID := m[r.ID]; rowID != "" {
				link(r, rowID, TierWindow)
				continue
			}
			if r.conversation() {
				conversations = append(conversations, r)
				continue
			}
			if r.client() == "unknown" {
				continue
			}
			leftover = append(leftover, r)
			owners[r.owner()] = true
			if earliest.IsZero() || r.CreatedAt.Before(earliest) {
				earliest = r.CreatedAt
			}
		}
		if len(leftover) > 0 {
			ownerList := make([]Owner, 0, len(owners))
			for o := range owners {
				ownerList = append(ownerList, o)
			}
			sort.Slice(ownerList, func(i, j int) bool {
				a, b := ownerList[i], ownerList[j]
				if a.UserID != b.UserID {
					return a.UserID < b.UserID
				}
				return a.APIKeyID < b.APIKeyID
			})
			existing, err := repo.APISessions(ctx, ownerList, earliest.Add(-s.cfg.SessionGap))
			if err != nil {
				return Resolution{}, err
			}
			for _, a := range existing {
				if _, built := sessions[a.RowID]; built {
					continue
				}
				a.Models = append([]string(nil), a.Models...)
				stored := a
				stored.Models = append([]string(nil), a.Models...)
				loaded[a.RowID] = stored
				sessions[a.RowID] = &a
			}
			for _, as := range Sessionize(leftover, existing, s.cfg.SessionGap) {
				for _, r := range as.Requests {
					rowID := ensure(r, as.SessionID)
					link(r, rowID, TierWindow)
				}
			}
		}
	}

	if err := s.byIdentity(ctx, repo, conversations, func(r Request) string { return r.ClientSessionID }, TierSession, link, ensure, true); err != nil {
		return Resolution{}, err
	}

	for _, r := range unlinked() {
		link(r, "", TierNone)
	}

	res := Resolution{Links: make([]Link, 0, len(links)), Sessions: make([]APISession, 0, len(sessions)), Touched: make([]string, 0, len(touched))}
	for _, r := range reqs {
		l := links[r.ID]
		l.Unchanged = r.PriorTier != "" && r.PriorTier == l.Tier && r.PriorSession == l.SessionRowID
		res.Links = append(res.Links, l)
	}
	for id, a := range sessions {
		if stored, ok := loaded[id]; ok && sameAPISession(stored, *a) {
			continue
		}
		sort.Strings(a.Models)
		res.Sessions = append(res.Sessions, *a)
	}
	sort.Slice(res.Sessions, func(i, j int) bool { return res.Sessions[i].RowID < res.Sessions[j].RowID })
	for id := range touched {
		res.Touched = append(res.Touched, id)
	}
	sort.Strings(res.Touched)
	return res, nil
}

func (s *Service) byIdentity(ctx context.Context, repo Repository, reqs []Request, identity func(Request) string, tier Tier,
	link func(Request, string, Tier), ensure func(Request, string) string, build bool) error {
	var need []string
	byRow := map[string][]Request{}
	for _, r := range reqs {
		id := identity(r)
		if id == "" {
			continue
		}
		rowID := clientsessions.RowID(r.OrganizationID, r.UserID, id)
		if _, seen := byRow[rowID]; !seen {
			need = append(need, rowID)
		}
		byRow[rowID] = append(byRow[rowID], r)
	}
	if len(need) == 0 {
		return nil
	}
	sources, err := repo.SessionSources(ctx, need)
	if err != nil {
		return err
	}
	for _, rowID := range need {
		source, exists := sources[rowID]
		for _, r := range byRow[rowID] {
			switch {
			case exists && source != clientsessions.SourceAPI:
				link(r, rowID, tier)
			case exists || build:
				link(r, ensure(r, identity(r)), tier)
			}
		}
	}
	return nil
}

func (a *APISession) extend(r Request) {
	if r.CreatedAt.Before(a.StartedAt) {
		a.StartedAt = r.CreatedAt
	}
	if r.CreatedAt.After(a.LastSeenAt) {
		a.LastSeenAt = r.CreatedAt
	}
	if a.ClientName == "unknown" && r.client() != "unknown" {
		a.ClientName = r.client()
	}
	if a.LaunchID == "" {
		a.LaunchID = r.LaunchID
	}
	if a.TeamID == nil {
		a.TeamID = r.TeamID
	}
	if r.Model != "" && !hasString(a.Models, r.Model) {
		a.Models = append(a.Models, r.Model)
	}
}

func (r Request) conversation() bool {
	return strings.HasPrefix(r.ClientSessionID, clientsessions.ConversationSessionPrefix)
}

func (r Request) client() string {
	if r.ClientName != "" && r.ClientName != "unknown" {
		return r.ClientName
	}
	return clientidentity.FromUserAgent(r.UserAgent)
}

func sameAPISession(a, b APISession) bool {
	if !a.StartedAt.Equal(b.StartedAt) || !a.LastSeenAt.Equal(b.LastSeenAt) || a.ClientName != b.ClientName ||
		a.LaunchID != b.LaunchID || a.APIKeyID != b.APIKeyID || (a.TeamID == nil) != (b.TeamID == nil) ||
		(a.TeamID != nil && *a.TeamID != *b.TeamID) {
		return false
	}
	for _, m := range b.Models {
		if !hasString(a.Models, m) {
			return false
		}
	}
	return true
}

func hasString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
