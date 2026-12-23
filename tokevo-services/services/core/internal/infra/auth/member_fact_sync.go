package auth

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/core/internal/domain/people/authsync"
	"tokevo/core/internal/domain/people/organization"
)

type MemberFactOutbox interface {
	EnqueueID(ctx context.Context, kind authsync.EventKind, payload any) (uint, error)
	FactState(ctx context.Context, id uint) (dispatched bool, lastError string, err error)
	MemberFactStates(ctx context.Context, orgID uint, userIDs []uint) (map[uint]string, error)
	LatestMemberStateFact(ctx context.Context, orgID, userID uint, disabled bool) (uint, error)
	OrgTeamIDs(ctx context.Context, orgID uint) ([]uint, error)
}

type FactDrainer interface {
	DispatchPending(ctx context.Context) (authsync.DispatchResult, error)
}

const DefaultMemberFactBound = 5 * time.Second

type MemberFactSync struct {
	outbox  MemberFactOutbox
	drainer FactDrainer
	bound   time.Duration
	poll    time.Duration
}

var _ organization.MemberSync = (*MemberFactSync)(nil)

func NewMemberFactSync(outbox MemberFactOutbox, drainer FactDrainer, bound time.Duration) *MemberFactSync {
	if bound <= 0 {
		bound = DefaultMemberFactBound
	}
	return &MemberFactSync{outbox: outbox, drainer: drainer, bound: bound, poll: 50 * time.Millisecond}
}

func (m *MemberFactSync) RecordMemberRole(ctx context.Context, orgID, userID uint, role string) (uint, error) {
	return m.outbox.EnqueueID(ctx, authsync.KindOrgMemberUpsert,
		authsync.OrgMemberUpsertPayload{OrgID: orgID, UserID: userID, Role: role})
}

func (m *MemberFactSync) RecordMemberState(ctx context.Context, orgID, userID uint, disabled bool) (uint, error) {
	teamIDs, err := m.outbox.OrgTeamIDs(ctx, orgID)
	if err != nil {
		return 0, err
	}
	payload := authsync.OrgMemberStatePayload(orgID, userID, disabled)
	payload.TeamIDs = teamIDs
	return m.outbox.EnqueueID(ctx, authsync.KindOrgMemberUpsert, payload)
}

func (m *MemberFactSync) RecordMemberRemoval(ctx context.Context, orgID, userID uint) (uint, error) {
	return m.outbox.EnqueueID(ctx, authsync.KindOrgMemberRemove,
		authsync.OrgMemberRemovePayload{OrgID: orgID, UserID: userID})
}

func (m *MemberFactSync) MemberSyncStates(ctx context.Context, orgID uint, userIDs []uint) (map[uint]string, error) {
	return m.outbox.MemberFactStates(ctx, orgID, userIDs)
}

func (m *MemberFactSync) LatestMemberStateFact(ctx context.Context, orgID, userID uint, disabled bool) (uint, error) {
	return m.outbox.LatestMemberStateFact(ctx, orgID, userID, disabled)
}

func (m *MemberFactSync) AwaitApplied(ctx context.Context, factID uint) (organization.FactOutcome, error) {
	deadline := time.Now().Add(m.bound)
	drainCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	for {
		dispatched, lastError, err := m.outbox.FactState(ctx, factID)
		if err != nil {
			return organization.FactOutcome{}, fmt.Errorf("read membership fact %d: %w", factID, err)
		}
		if dispatched {
			if lastError == "" {
				return organization.FactOutcome{State: organization.FactApplied}, nil
			}
			return organization.FactOutcome{State: organization.FactRejected, Code: refusalCode(lastError), Detail: lastError}, nil
		}
		if !time.Now().Before(deadline) {
			return organization.FactOutcome{State: organization.FactPending}, nil
		}
		res, derr := m.drainer.DispatchPending(drainCtx)
		if derr != nil && drainCtx.Err() == nil {
			log.Warn().Err(derr).Uint("fact_id", factID).Msg("[member-sync] drain failed; the background dispatcher retries")
		}
		if res.Ran && res.Stalled == nil && res.Sent+res.Rejected > 0 {
			continue
		}
		select {
		case <-drainCtx.Done():
		case <-time.After(m.poll):
		}
	}
}

var refusalCodePattern = regexp.MustCompile(`"code"\s*:\s*"([a-z_]+)"`)

func refusalCode(lastError string) string {
	if m := refusalCodePattern.FindStringSubmatch(lastError); len(m) == 2 {
		return m[1]
	}
	return ""
}
