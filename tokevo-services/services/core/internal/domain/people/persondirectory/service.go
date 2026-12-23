package persondirectory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"time"
)

type Repository interface {
	RecordLogin(ctx context.Context, ev LoginEvent, window time.Duration) (bool, error)
	EarliestLogin(ctx context.Context) (*time.Time, error)
	ListLoginEvents(ctx context.Context, userID uint, from, to time.Time, limit int) ([]LoginEvent, error)
	LoginCounts(ctx context.Context, userIDs []uint, from, to time.Time) (map[uint]int64, error)

	List(ctx context.Context, q ListQuery) (ListResult, error)
	Find(ctx context.Context, userID uint) (*Person, error)
	Stats(ctx context.Context, now time.Time) (Stats, error)

	Memberships(ctx context.Context, userIDs []uint) (map[uint][]Membership, error)
	UsageStats(ctx context.Context, userIDs []uint, w Window) (map[uint]UsageStat, error)
	ErrorStats(ctx context.Context, userIDs []uint, since time.Time) (map[uint]ErrorStat, error)
	Sparklines(ctx context.Context, userIDs []uint, days int) (map[uint][]int64, error)
	Daily(ctx context.Context, userID uint, w Window) ([]DayPoint, error)
	Breakdown(ctx context.Context, userID uint, w Window) (Breakdown, error)

	RequestEvents(ctx context.Context, userID uint, w Window, limit int) ([]ActivityEvent, error)
	SessionEvents(ctx context.Context, userID uint, w Window, limit int) ([]ActivityEvent, error)
	AuditEvents(ctx context.Context, userID uint, w Window, limit int) ([]ActivityEvent, error)
	MembershipEvents(ctx context.Context, userID uint, w Window, limit int) ([]ActivityEvent, error)

	ListAudit(ctx context.Context, q AuditQuery) ([]AuditEntry, int64, error)

	ResolveOrganization(ctx context.Context, ref string) (uint, error)
	ResolveTeam(ctx context.Context, orgID uint, ref string) (uint, error)
	OrgTeams(ctx context.Context, orgID uint) ([]OrgTeam, error)
	TeamsForUsers(ctx context.Context, orgID uint, userIDs []uint) (map[uint][]TeamRef, error)
}

type Service struct {
	repo Repository
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

func HashIP(ip string) string {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(ip))
	return hex.EncodeToString(sum[:])[:16]
}

func (s *Service) RecordLogin(ctx context.Context, in RecordLoginInput) (bool, error) {
	if s == nil || s.repo == nil || in.UserID == 0 {
		return false, nil
	}
	method := strings.TrimSpace(in.Method)
	if method == "" {
		method = MethodSession
	}
	ua := strings.TrimSpace(in.UserAgent)
	if len(ua) > 400 {
		ua = ua[:400]
	}
	ev := LoginEvent{
		UserID:      in.UserID,
		OccurredAt:  time.Now().UTC(),
		Method:      method,
		Provider:    strings.TrimSpace(in.Provider),
		ClientName:  strings.TrimSpace(in.ClientName),
		IPHash:      HashIP(in.IP),
		UserAgent:   ua,
		ActorUserID: in.ActorUserID,
	}
	window := DedupeWindow
	if method == MethodImpersonation {
		window = 0
	}
	return s.repo.RecordLogin(ctx, ev, window)
}

func (s *Service) List(ctx context.Context, q ListQuery) (ListResult, error) {
	if s == nil || s.repo == nil {
		return ListResult{}, nil
	}
	q = normalizeListQuery(q)
	res, err := s.repo.List(ctx, q)
	if err != nil {
		return ListResult{}, err
	}
	if len(res.People) == 0 {
		return res, nil
	}

	ids := make([]uint, 0, len(res.People))
	for i := range res.People {
		ids = append(ids, res.People[i].ID)
	}

	usage, _ := s.repo.UsageStats(ctx, ids, q.Window)
	errs, _ := s.repo.ErrorStats(ctx, ids, time.Now().UTC().Add(-24*time.Hour))
	logins, _ := s.repo.LoginCounts(ctx, ids, q.Window.Start, q.Window.End)
	spark, _ := s.repo.Sparklines(ctx, ids, 7)
	members, _ := s.repo.Memberships(ctx, ids)
	var teams map[uint][]TeamRef
	if q.OrgID > 0 {
		teams, _ = s.repo.TeamsForUsers(ctx, q.OrgID, ids)
	}

	for i := range res.People {
		id := res.People[i].ID
		if v, ok := usage[id]; ok {
			res.People[i].Usage = v
		}
		if v, ok := errs[id]; ok {
			res.People[i].Errors = v
		}
		if v, ok := logins[id]; ok {
			res.People[i].LoginCount = v
		}
		if v, ok := spark[id]; ok {
			res.People[i].Spark = v
		}
		if v, ok := members[id]; ok {
			res.People[i].Memberships = v
		}
		if q.OrgID > 0 {
			res.People[i].OrgTeams = teams[id]
		}
	}
	return res, nil
}

func (s *Service) ResolveOrganization(ctx context.Context, ref string) (uint, error) {
	if s == nil || s.repo == nil {
		return 0, nil
	}
	return s.repo.ResolveOrganization(ctx, strings.TrimSpace(ref))
}

func (s *Service) ResolveTeam(ctx context.Context, orgID uint, ref string) (uint, error) {
	if s == nil || s.repo == nil || orgID == 0 {
		return 0, nil
	}
	return s.repo.ResolveTeam(ctx, orgID, strings.TrimSpace(ref))
}

func (s *Service) OrgTeams(ctx context.Context, orgID uint) ([]OrgTeam, error) {
	if s == nil || s.repo == nil || orgID == 0 {
		return []OrgTeam{}, nil
	}
	return s.repo.OrgTeams(ctx, orgID)
}

func (s *Service) Detail(ctx context.Context, userID uint, w Window) (*Detail, error) {
	if s == nil || s.repo == nil {
		return nil, nil
	}
	person, err := s.repo.Find(ctx, userID)
	if err != nil || person == nil {
		return nil, err
	}
	ids := []uint{userID}

	if usage, uerr := s.repo.UsageStats(ctx, ids, w); uerr == nil {
		person.Usage = usage[userID]
	}
	if errs, eerr := s.repo.ErrorStats(ctx, ids, time.Now().UTC().Add(-24*time.Hour)); eerr == nil {
		person.Errors = errs[userID]
	}
	if logins, lerr := s.repo.LoginCounts(ctx, ids, w.Start, w.End); lerr == nil {
		person.LoginCount = logins[userID]
	}
	if spark, serr := s.repo.Sparklines(ctx, ids, 7); serr == nil {
		person.Spark = spark[userID]
	}

	out := &Detail{Person: *person}
	if m, merr := s.repo.Memberships(ctx, ids); merr == nil && len(m[userID]) > 0 {
		out.Memberships = m[userID]
		out.Person.Memberships = m[userID]
	}
	out.Daily, _ = s.repo.Daily(ctx, userID, w)
	out.Breakdown, _ = s.repo.Breakdown(ctx, userID, w)
	out.LoginHistoryFrom, _ = s.repo.EarliestLogin(ctx)
	return out, nil
}

func (s *Service) Timeline(ctx context.Context, userID uint, w Window, kinds []string, limit int) ([]ActivityEvent, error) {
	if s == nil || s.repo == nil {
		return nil, nil
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	want := kindSet(kinds)

	var merged []ActivityEvent
	if want[KindLogin] {
		events, err := s.repo.ListLoginEvents(ctx, userID, w.Start, w.End, limit)
		if err == nil {
			merged = append(merged, loginEventsToActivity(events)...)
		}
	}
	if want[KindRequest] {
		if ev, err := s.repo.RequestEvents(ctx, userID, w, limit); err == nil {
			merged = append(merged, ev...)
		}
	}
	if want[KindSession] {
		if ev, err := s.repo.SessionEvents(ctx, userID, w, limit); err == nil {
			merged = append(merged, ev...)
		}
	}
	if want[KindAdmin] {
		if ev, err := s.repo.AuditEvents(ctx, userID, w, limit); err == nil {
			merged = append(merged, ev...)
		}
	}
	if want[KindMembership] {
		if ev, err := s.repo.MembershipEvents(ctx, userID, w, limit); err == nil {
			merged = append(merged, ev...)
		}
	}

	sort.SliceStable(merged, func(i, j int) bool {
		return merged[i].At.After(merged[j].At)
	})
	if len(merged) > limit {
		merged = merged[:limit]
	}
	return merged, nil
}

func (s *Service) Stats(ctx context.Context) (Stats, error) {
	if s == nil || s.repo == nil {
		return Stats{}, nil
	}
	return s.repo.Stats(ctx, time.Now().UTC())
}

func (s *Service) ListAudit(ctx context.Context, q AuditQuery) ([]AuditEntry, int64, error) {
	if s == nil || s.repo == nil {
		return nil, 0, nil
	}
	if q.Limit <= 0 || q.Limit > 200 {
		q.Limit = 50
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	return s.repo.ListAudit(ctx, q)
}

func (s *Service) ListLoginEvents(ctx context.Context, userID uint, w Window, limit int) ([]LoginEvent, error) {
	if s == nil || s.repo == nil {
		return nil, nil
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	return s.repo.ListLoginEvents(ctx, userID, w.Start, w.End, limit)
}

func normalizeListQuery(q ListQuery) ListQuery {
	if q.Limit <= 0 || q.Limit > 200 {
		q.Limit = 20
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	switch q.Sort {
	case SortCreated, SortRequests, SortName, SortLastActive:
	default:
		q.Sort = SortLastActive
	}
	if q.Window.End.IsZero() {
		q.Window.End = time.Now().UTC()
	}
	if q.Window.Start.IsZero() {
		q.Window.Start = q.Window.End.AddDate(0, 0, -30)
	}
	if q.Window.End.Sub(q.Window.Start) > 92*24*time.Hour {
		q.Window.Start = q.Window.End.AddDate(0, 0, -92)
	}
	return q
}

func kindSet(kinds []string) map[string]bool {
	all := map[string]bool{
		KindLogin: true, KindRequest: true, KindAdmin: true,
		KindSession: true, KindMembership: true,
	}
	if len(kinds) == 0 {
		return all
	}
	out := map[string]bool{}
	any := false
	for _, k := range kinds {
		k = strings.TrimSpace(strings.ToLower(k))
		if all[k] {
			out[k] = true
			any = true
		}
	}
	if !any {
		return all
	}
	return out
}

func loginEventsToActivity(events []LoginEvent) []ActivityEvent {
	out := make([]ActivityEvent, 0, len(events))
	for _, e := range events {
		title := "Signed in"
		switch e.Method {
		case MethodImpersonation:
			title = "Impersonated by an operator"
		case MethodCLI:
			title = "Signed in from the CLI"
		}
		detail := strings.TrimSpace(strings.Join(nonEmpty(
			e.Provider,
			e.ClientName,
			e.UserAgent,
		), " · "))
		ref := map[string]string{}
		if e.IPHash != "" {
			ref["ip_hash"] = e.IPHash
		}
		if len(ref) == 0 {
			ref = nil
		}
		out = append(out, ActivityEvent{
			At:       e.OccurredAt,
			Kind:     KindLogin,
			Title:    title,
			Detail:   detail,
			Severity: SeverityInfo,
			Ref:      ref,
		})
	}
	return out
}

func nonEmpty(values ...string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			out = append(out, strings.TrimSpace(v))
		}
	}
	return out
}
