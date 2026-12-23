package insightlink

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"time"
)

type GapSession struct {
	SessionID string
	Owner     Owner
	Requests  []Request
}

func Sessionize(reqs []Request, existing []APISession, gap time.Duration) []GapSession {
	if gap <= 0 {
		gap = DefaultSessionGap
	}
	type window struct {
		id         string
		start, end time.Time
		reqs       []Request
	}
	byOwner := map[Owner][]*window{}
	for _, a := range existing {
		o := Owner{OrganizationID: a.OrganizationID, UserID: a.UserID, APIKeyID: a.APIKeyID}
		byOwner[o] = append(byOwner[o], &window{id: a.SessionID, start: a.StartedAt, end: a.LastSeenAt})
	}
	sorted := append([]Request(nil), reqs...)
	sort.Slice(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.UserID != b.UserID {
			return a.UserID < b.UserID
		}
		if a.APIKeyID != b.APIKeyID {
			return a.APIKeyID < b.APIKeyID
		}
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.Before(b.CreatedAt)
		}
		return a.ID < b.ID
	})
	var order []*window
	for _, r := range sorted {
		o := r.owner()
		var best *window
		for _, w := range byOwner[o] {
			if !r.CreatedAt.Before(w.start.Add(-gap)) && !r.CreatedAt.After(w.end.Add(gap)) {
				if best == nil || w.end.After(best.end) {
					best = w
				}
			}
		}
		if best == nil {
			best = &window{id: gapSessionID(o, r.CreatedAt), start: r.CreatedAt, end: r.CreatedAt}
			byOwner[o] = append(byOwner[o], best)
		}
		if len(best.reqs) == 0 {
			order = append(order, best)
		}
		best.reqs = append(best.reqs, r)
		if r.CreatedAt.Before(best.start) {
			best.start = r.CreatedAt
		}
		if r.CreatedAt.After(best.end) {
			best.end = r.CreatedAt
		}
	}
	out := make([]GapSession, 0, len(order))
	for _, w := range order {
		out = append(out, GapSession{SessionID: w.id, Owner: w.reqs[0].owner(), Requests: w.reqs})
	}
	return out
}

func gapSessionID(o Owner, first time.Time) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d|%d|%s|%d", o.OrganizationID, o.UserID, o.APIKeyID, first.Unix())))
	return GapSessionPrefix + hex.EncodeToString(sum[:])[:24]
}
