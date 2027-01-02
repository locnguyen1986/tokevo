package capture

import (
	"context"
	"errors"
	"strconv"
	"time"
)

var (
	ErrSelfExportDisabled = errors.New("capture: members cannot export their own data in this organization")
	ErrExportInProgress   = errors.New("capture: an export of yours is already queued or running")
	ErrNotMember          = errors.New("capture: not a member of this organization")
)

type MemberChecker interface {
	IsMember(ctx context.Context, orgID, userID uint) (bool, error)
}

func (s *Service) requireMember(ctx context.Context, orgID, userID uint) error {
	if orgID == 0 || userID == 0 {
		return ErrNotMember
	}
	mc, ok := s.repo.(MemberChecker)
	if !ok || mc == nil {
		return ErrNotMember
	}
	member, err := mc.IsMember(ctx, orgID, userID)
	if err != nil {
		return err
	}
	if !member {
		return ErrNotMember
	}
	return nil
}

const MaxActiveSelfExports = 1

type SelfCounts struct {
	Sessions       int64 `json:"sessions"`
	Records        int64 `json:"records"`
	ContentRecords int64 `json:"content_records"`
	ActiveExports  int64 `json:"active_exports"`
}

type SentTo struct {
	Address string `json:"address"`
	Content string `json:"content"`
	People  string `json:"people"`
}

type SelfSummary struct {
	Enabled       bool        `json:"enabled"`
	Mode          Mode        `json:"mode"`
	MemberExport  bool        `json:"member_export"`
	CanExport     bool        `json:"can_export"`
	RetentionDays int         `json:"retention_days"`
	Redact        bool        `json:"redact"`
	From          time.Time   `json:"from"`
	To            time.Time   `json:"to"`
	Counts        *SelfCounts `json:"counts"`
	SentTo        *SentTo     `json:"sent_to"`
}

func subjectOf(userID uint) string { return strconv.FormatUint(uint64(userID), 10) }

func (s *Service) selfExportAllowed(ctx context.Context, orgID uint) error {
	st, on, err := s.Settings(ctx, orgID)
	if err != nil {
		return err
	}
	if !on || st.Mode != ModeFull || !st.MemberSelfExport {
		return ErrSelfExportDisabled
	}
	return nil
}

func selfRequest(req ExportRequest, userID uint) (ExportRequest, error) {
	if err := req.Validate(); err != nil {
		return ExportRequest{}, err
	}
	me := subjectOf(userID)
	for _, u := range req.UserIDs {
		if u != me {
			return ExportRequest{}, invalid("user_ids: a member exports only their own requests")
		}
	}
	if req.Annotations {
		return ExportRequest{}, invalid("annotations are available to organization administrators only")
	}
	req.UserIDs = []string{}
	req.SubjectUserID = me
	return req, nil
}

func (s *Service) requireOwnSessions(ctx context.Context, orgID uint, req ExportRequest) error {
	if len(req.SessionKeys) == 0 {
		return nil
	}
	br, err := s.browse()
	if err != nil {
		return err
	}
	foreign, err := br.ForeignSessionKeys(ctx, orgID, req.SubjectUserID, req.SessionKeys)
	if err != nil {
		return err
	}
	if len(foreign) > 0 {
		return invalid("session_keys: a member exports only sessions they sent requests in")
	}
	return nil
}

func (s *Service) SelfSummary(ctx context.Context, orgID, userID uint, from, to time.Time) (SelfSummary, error) {
	if err := s.requireMember(ctx, orgID, userID); err != nil {
		return SelfSummary{}, err
	}
	if to.IsZero() {
		to = time.Now().UTC()
	}
	if from.IsZero() {
		from = to.AddDate(0, 0, -30)
	}
	if !to.After(from) {
		return SelfSummary{}, invalid("to must be after from")
	}
	out := SelfSummary{From: from, To: to, Mode: ModeOff}
	if !s.Available() {
		return out, nil
	}
	st, on, err := s.Settings(ctx, orgID)
	if err != nil {
		return SelfSummary{}, err
	}
	out.Enabled, out.Mode, out.MemberExport = on, st.Mode, st.MemberSelfExport
	out.RetentionDays, out.Redact = st.RetentionDays, st.Redact
	out.CanExport = on && st.Mode == ModeFull && st.MemberSelfExport
	if !on {
		out.Mode = ModeOff
		return out, nil
	}
	br, err := s.browse()
	if err != nil {
		return SelfSummary{}, err
	}
	counts, err := br.SelfCounts(ctx, orgID, subjectOf(userID), from, to)
	if err != nil {
		return SelfSummary{}, err
	}
	out.Counts = &counts
	if r, err := s.syncs(); err == nil {
		y, err := r.GetSync(ctx, orgID)
		switch {
		case err == nil && y.State == SyncOn:
			out.SentTo = &SentTo{Address: y.BaseURL, Content: y.Content, People: y.People}
		case err != nil && !errors.Is(err, ErrNotFound):
			return SelfSummary{}, err
		}
	}
	return out, nil
}

func (s *Service) PreviewSelfExport(ctx context.Context, orgID, userID uint, req ExportRequest) (ExportPreview, error) {
	if !s.Available() {
		return ExportPreview{}, ErrSelfExportDisabled
	}
	if err := s.requireMember(ctx, orgID, userID); err != nil {
		return ExportPreview{}, err
	}
	if err := s.selfExportAllowed(ctx, orgID); err != nil {
		return ExportPreview{}, err
	}
	req, err := selfRequest(req, userID)
	if err != nil {
		return ExportPreview{}, err
	}
	if err := s.requireOwnSessions(ctx, orgID, req); err != nil {
		return ExportPreview{}, err
	}
	return s.PreviewExport(ctx, orgID, req)
}

func (s *Service) CreateSelfExport(ctx context.Context, orgID, userID uint, req ExportRequest) (Export, error) {
	if !s.Available() {
		return Export{}, ErrSelfExportDisabled
	}
	if err := s.requireMember(ctx, orgID, userID); err != nil {
		return Export{}, err
	}
	br, err := s.browse()
	if err != nil {
		return Export{}, err
	}
	if err := s.selfExportAllowed(ctx, orgID); err != nil {
		return Export{}, err
	}
	req, err = selfRequest(req, userID)
	if err != nil {
		return Export{}, err
	}
	if err := s.requireOwnSessions(ctx, orgID, req); err != nil {
		return Export{}, err
	}
	by := userID
	e, err := s.newExport(ctx, orgID, req, &by)
	if err != nil {
		return Export{}, err
	}
	queued, err := br.CreateSelfExport(ctx, e)
	if err != nil {
		return Export{}, err
	}
	if !queued {
		return Export{}, ErrExportInProgress
	}
	return e, nil
}

func (s *Service) SelfExports(ctx context.Context, orgID, userID uint) ([]Export, error) {
	if !s.Available() {
		return nil, ErrSelfExportDisabled
	}
	if err := s.requireMember(ctx, orgID, userID); err != nil {
		return nil, err
	}
	br, err := s.browse()
	if err != nil {
		return nil, err
	}
	return br.SelfExports(ctx, orgID, subjectOf(userID), 50)
}

func (s *Service) SelfExportWithLinks(ctx context.Context, orgID, userID uint, id string, ttl time.Duration) (Export, error) {
	e, err := s.selfExport(ctx, orgID, userID, id)
	if err != nil {
		return Export{}, err
	}
	return s.withLinks(ctx, orgID, e, ttl), nil
}

func (s *Service) selfExport(ctx context.Context, orgID, userID uint, id string) (Export, error) {
	if !s.Available() {
		return Export{}, ErrSelfExportDisabled
	}
	if err := s.requireMember(ctx, orgID, userID); err != nil {
		return Export{}, err
	}
	br, err := s.browse()
	if err != nil {
		return Export{}, err
	}
	e, err := br.Export(ctx, orgID, id)
	if err != nil {
		return Export{}, err
	}
	if e.Scope != ExportScopeSelf || e.SubjectUserID != subjectOf(userID) {
		return Export{}, ErrNotFound
	}
	return e, nil
}

func (s *Service) selfExportStillAllowed(ctx context.Context, e *Export) error {
	subject := e.Request.SubjectUserID
	if subject == "" {
		return nil
	}
	uid, err := strconv.ParseUint(subject, 10, 64)
	if err != nil || uid == 0 {
		return ErrNotMember
	}
	if err := s.requireMember(ctx, e.OrganizationID, uint(uid)); err != nil {
		return err
	}
	return s.selfExportAllowed(ctx, e.OrganizationID)
}

func ownSession(se SessionRow, recs []Row, subject string, shared bool) SessionRow {
	if !shared && se.UserID == subject && se.RecordCount == len(recs) {
		return se
	}
	out := se
	out.UserID, out.UserEmail, out.UserName, out.CostUSD = subject, "", "", nil
	out.RecordCount, out.PromptTokens, out.CompletionTokens = len(recs), 0, 0
	if shared {
		out.Title = ""
		out.Labels, out.Resolved, out.Reward, out.LabelSource, out.Note, out.LabelTime = []string{}, nil, nil, nil, nil, nil
	}
	tags, models := map[string]bool{}, map[string]bool{}
	out.Tags, out.Models = []string{}, []string{}
	for i, r := range recs {
		if i == 0 {
			out.FirstAt, out.UserEmail, out.UserName, out.ClientName = r.CreatedAt, r.UserEmail, r.UserName, r.ClientName
		}
		out.LastAt = r.CreatedAt
		out.PromptTokens += int64(r.PromptTokens)
		out.CompletionTokens += int64(r.CompletionTokens)
		for _, t := range r.Tags {
			if !tags[t] {
				tags[t] = true
				out.Tags = append(out.Tags, t)
			}
		}
		if m := r.ModelRequested; m != "" && !models[m] {
			models[m] = true
			out.Models = append(out.Models, m)
		}
	}
	return out
}

func exportScope(e *Export) string {
	if e.Scope == "" {
		return ExportScopeOrg
	}
	return e.Scope
}
