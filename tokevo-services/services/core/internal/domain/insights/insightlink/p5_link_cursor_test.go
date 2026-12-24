package insightlink

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

func p5CursorRow(id int64, at time.Time) Request {
	return Request{ID: id, CreatedAt: at, OrganizationID: 7, UserID: 3}
}

func p5CursorTick(t *testing.T, svc *Service) Stats {
	t.Helper()
	stats, err := svc.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("tick: %v", err)
	}
	return stats
}

func p5Linked(repo *p5MemRepo, id int64) bool { _, ok := repo.links[id]; return ok }

func TestP5LinkCursorQuietTicksReadAboveTheFloor(t *testing.T) {
	clock := p5T0
	repo := newP5MemRepo(&clock)
	for i := int64(1); i <= 3; i++ {
		repo.usage = append(repo.usage, p5CursorRow(i, clock.Add(-time.Hour)))
	}
	svc := p5Service(repo, &clock, Config{})
	var full []bool
	for _, step := range []time.Duration{0, 2 * time.Minute, 9 * time.Minute, 2 * time.Minute, 2 * time.Minute} {
		clock = clock.Add(step)
		full = append(full, p5CursorTick(t, svc).FullScan)
	}
	if !reflect.DeepEqual(full, []bool{true, false, false, false, false}) {
		t.Fatalf("full scans: %v", full)
	}
	if want := []int64{0, 0, 0, 3, 3}; !reflect.DeepEqual(repo.unlinkedAfter, want) {
		t.Fatalf("id bounds: %v, want %v", repo.unlinkedAfter, want)
	}
	if repo.cursor.Floor != 3 || len(repo.links) != 3 {
		t.Fatalf("cursor %+v links %d", repo.cursor, len(repo.links))
	}
	clock = p5T0.Add(DefaultFullRescan)
	if !p5CursorTick(t, svc).FullScan || repo.unlinkedAfter[len(repo.unlinkedAfter)-1] != 0 {
		t.Fatalf("periodic rescan did not run: %v", repo.unlinkedAfter)
	}
}

func TestP5LinkCursorOutOfOrderCommits(t *testing.T) {
	clock := p5T0
	repo := newP5MemRepo(&clock)
	repo.usage = []Request{p5CursorRow(1, clock.Add(-time.Minute))}
	svc := p5Service(repo, &clock, Config{})
	p5CursorTick(t, svc)
	clock = clock.Add(11 * time.Minute)
	p5CursorTick(t, svc)
	repo.usage = append(repo.usage, p5CursorRow(4, clock))
	clock = clock.Add(2 * time.Minute)
	p5CursorTick(t, svc)
	repo.usage = append(repo.usage, p5CursorRow(2, clock))
	clock = clock.Add(9 * time.Minute)
	p5CursorTick(t, svc)
	if !p5Linked(repo, 2) || !p5Linked(repo, 4) {
		t.Fatalf("within the slack: links %v", repo.links)
	}

	clock = clock.Add(11 * time.Minute)
	p5CursorTick(t, svc)
	if repo.cursor.Floor != 4 {
		t.Fatalf("floor %d", repo.cursor.Floor)
	}
	repo.usage = append(repo.usage, p5CursorRow(3, clock))
	clock = clock.Add(2 * time.Minute)
	if st := p5CursorTick(t, svc); st.FullScan || p5Linked(repo, 3) {
		t.Fatalf("an incremental scan cannot see below the floor: %+v", st)
	}
	clock = repo.cursor.FullScanAt.Add(DefaultFullRescan)
	if st := p5CursorTick(t, svc); !st.FullScan || st.Linked != 1 || !p5Linked(repo, 3) {
		t.Fatalf("the full rescan must link the late commit: %+v", st)
	}
}

func TestP5LinkCursorBackdatedRows(t *testing.T) {
	clock := p5T0
	repo := newP5MemRepo(&clock)
	repo.usage = []Request{p5CursorRow(1, clock.Add(-time.Minute))}
	svc := p5Service(repo, &clock, Config{})
	p5CursorTick(t, svc)
	clock = clock.Add(11 * time.Minute)
	p5CursorTick(t, svc)
	clock = clock.Add(2 * time.Minute)
	repo.usage = append(repo.usage,
		p5CursorRow(2, clock.Add(-80*24*time.Hour)),
		p5CursorRow(3, clock.Add(-DefaultRetention-time.Hour)))
	if st := p5CursorTick(t, svc); st.FullScan || st.Linked != 1 || !p5Linked(repo, 2) || p5Linked(repo, 3) {
		t.Fatalf("backdated: %+v links %v", st, repo.links)
	}
}

func TestP5LinkCursorOptInChangeForcesFullScan(t *testing.T) {
	clock := p5T0
	repo := newP5MemRepo(&clock)
	repo.off = map[uint]bool{8: true}
	repo.optIn = "orgs:7"
	repo.usage = []Request{p5CursorRow(1, clock.Add(-time.Hour)), {ID: 2, CreatedAt: clock.Add(-time.Hour), OrganizationID: 8, UserID: 4}}
	svc := p5Service(repo, &clock, Config{})
	p5CursorTick(t, svc)
	clock = clock.Add(11 * time.Minute)
	p5CursorTick(t, svc)
	clock = clock.Add(2 * time.Minute)
	if st := p5CursorTick(t, svc); st.FullScan || p5Linked(repo, 2) || repo.cursor.Floor != 2 {
		t.Fatalf("before opt-in: %+v cursor %+v", st, repo.cursor)
	}
	repo.off, repo.optIn = nil, "orgs:7,8"
	clock = clock.Add(2 * time.Minute)
	if st := p5CursorTick(t, svc); !st.FullScan || !p5Linked(repo, 2) {
		t.Fatalf("opt-in backfill: %+v", st)
	}
	if repo.cursor.OptIn != "orgs:7,8" {
		t.Fatalf("fingerprint not stored: %+v", repo.cursor)
	}

	repo.off, repo.optIn = map[uint]bool{8: true}, "orgs:7"
	clock = clock.Add(2 * time.Minute)
	if !p5CursorTick(t, svc).FullScan {
		t.Fatal("opt-out is a change too")
	}
	repo.usage = append(repo.usage, Request{ID: 3, CreatedAt: clock, OrganizationID: 8, UserID: 4})
	clock = clock.Add(2 * time.Minute)
	p5CursorTick(t, svc)
	repo.off, repo.optIn = nil, "orgs:7,8"
	clock = clock.Add(2 * time.Minute)
	if st := p5CursorTick(t, svc); !st.FullScan || !p5Linked(repo, 3) {
		t.Fatalf("re-opt-in: %+v", st)
	}
}

func TestP5LinkCursorBacklogKeepsTheCursor(t *testing.T) {
	clock := p5T0
	repo := newP5MemRepo(&clock)
	for i := int64(1); i <= 5; i++ {
		repo.usage = append(repo.usage, p5CursorRow(i, clock.Add(-time.Hour)))
	}
	svc := p5Service(repo, &clock, Config{Batch: 2, MaxPasses: 1})
	for tick := 0; tick < 2; tick++ {
		if st := p5CursorTick(t, svc); !st.FullScan || st.Linked != 2 || repo.cursorSaves != 0 {
			t.Fatalf("backlog tick %d: %+v saves %d", tick, st, repo.cursorSaves)
		}
	}
	if st := p5CursorTick(t, svc); st.Linked != 1 || repo.cursorSaves != 1 {
		t.Fatalf("drain: %+v saves %d", st, repo.cursorSaves)
	}
	clock = clock.Add(11 * time.Minute)
	p5CursorTick(t, svc)
	for i := int64(6); i <= 10; i++ {
		repo.usage = append(repo.usage, p5CursorRow(i, clock))
	}
	saves := repo.cursorSaves
	clock = clock.Add(2 * time.Minute)
	for tick := 0; tick < 2; tick++ {
		if st := p5CursorTick(t, svc); st.FullScan || st.Linked != 2 || repo.cursorSaves != saves {
			t.Fatalf("incremental backlog tick %d: %+v saves %d", tick, st, repo.cursorSaves)
		}
	}
	p5CursorTick(t, svc)
	if len(repo.links) != 10 || repo.cursorSaves != saves {
		t.Fatalf("after drain: links %d saves %d", len(repo.links), repo.cursorSaves)
	}
	clock = clock.Add(11 * time.Minute)
	p5CursorTick(t, svc)
	if repo.cursor.Floor != 5 || repo.cursor.PendingFloor != 10 {
		t.Fatalf("after the slack: %+v", repo.cursor)
	}
	if after := repo.unlinkedAfter[len(repo.unlinkedAfter)-3:]; !reflect.DeepEqual(after, []int64{5, 5, 5}) {
		t.Fatalf("backlog bounds: %v", after)
	}
}

func TestP5LinkCursorResetAndClockSkew(t *testing.T) {
	clock := p5T0
	repo := newP5MemRepo(&clock)
	repo.usage = []Request{p5CursorRow(1, clock.Add(-time.Hour))}
	repo.cursor = ScanCursor{Stored: true, Floor: 100, PendingFloor: 100, PendingAt: clock.Add(-time.Hour), FullScanAt: clock.Add(-time.Minute)}
	svc := p5Service(repo, &clock, Config{})
	if st := p5CursorTick(t, svc); !st.FullScan || !p5Linked(repo, 1) || repo.cursor.Floor != 0 || repo.cursor.PendingFloor != 1 {
		t.Fatalf("reset: %+v cursor %+v", st, repo.cursor)
	}
	repo.cursor.FullScanAt = clock.Add(time.Hour)
	repo.cursor.PendingAt = clock.Add(time.Hour)
	clock = clock.Add(time.Minute)
	if st := p5CursorTick(t, svc); !st.FullScan || !repo.cursor.PendingAt.Equal(clock) || repo.cursor.Floor != 0 {
		t.Fatalf("clock skew: %+v cursor %+v", st, repo.cursor)
	}
}

func TestP5LinkTickPanicIsAnError(t *testing.T) {
	clock := p5T0
	repo := newP5MemRepo(&clock)
	repo.usage = []Request{p5CursorRow(1, clock.Add(-time.Hour))}
	repo.panicUnlinked = true
	_, err := p5Service(repo, &clock, Config{}).RunOnce(context.Background())
	if err == nil || !strings.Contains(err.Error(), "panicked") || repo.cursorSaves != 0 || repo.sweepCalls != 0 {
		t.Fatalf("panic: %v saves %d", err, repo.cursorSaves)
	}
}
