package insightlinkrepo

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"
	"tokevo/core/internal/domain/insights/insightlink"
)

func p5LinkLockObserver(t testing.TB, db *gorm.DB) *sql.Conn {
	t.Helper()
	pool, err := db.DB()
	p5LinkOK(t, err, "get observer pool")
	observer, err := pool.Conn(context.Background())
	p5LinkOK(t, err, "pin lock observer")
	t.Cleanup(func() { _ = observer.Close() })
	return observer
}

func p5LinkLockReleasedWithin(t testing.TB, observer *sql.Conn, timeout time.Duration) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	retry := time.NewTicker(time.Millisecond)
	defer retry.Stop()
	for {
		var free bool
		err := observer.QueryRowContext(ctx, `SELECT pg_try_advisory_lock(`+tickLockKey+`)`).Scan(&free)
		if err != nil && ctx.Err() != nil {
			return false
		}
		p5LinkOK(t, err, "probe released tick lock")
		if free {
			unlockCtx, unlockCancel := context.WithTimeout(context.Background(), time.Second)
			defer unlockCancel()
			var released bool
			p5LinkOK(t, observer.QueryRowContext(unlockCtx, `SELECT pg_advisory_unlock(`+tickLockKey+`)`).Scan(&released), "release observer lock")
			if !released {
				t.Fatal("observer did not release its probe lock")
			}
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-retry.C:
		}
	}
}

func TestP5LinkDiscardReleasesSessionPostgres(t *testing.T) {
	db := p5LinkTestDB(t)
	negativeObserver := p5LinkLockObserver(t, db)

	release := p5LinkHold(t, db)
	falselyReleased := p5LinkLockReleasedWithin(t, negativeObserver, 25*time.Millisecond)
	release()
	_ = negativeObserver.Close()
	observer := p5LinkLockObserver(t, db)
	if falselyReleased {
		t.Fatal("release probe accepted a lock still held by a live session")
	}
	if !p5LinkLockReleasedWithin(t, observer, 2*time.Second) {
		t.Fatal("release probe did not observe the holder unlocking")
	}

	repo := NewRepository(db)
	for i := 0; i < 20; i++ {
		ran, err := repo.Exclusive(context.Background(), func(pinned insightlink.Repository) error {
			r := pinned.(*Repository)
			conn, ok := r.db.Statement.ConnPool.(*sql.Conn)
			if !ok {
				t.Fatal("tick did not pin a SQL connection")
			}
			discard(r.db)
			if err := conn.PingContext(context.Background()); !errors.Is(err, sql.ErrConnDone) {
				t.Fatalf("discard left the pinned connection usable: %v", err)
			}
			return nil
		})
		p5LinkOK(t, err, "tick with forced connection discard")
		if !ran {
			t.Fatalf("iteration %d: discarded tick still excludes the next owner", i)
		}
		if !p5LinkLockReleasedWithin(t, observer, 2*time.Second) {
			t.Fatalf("iteration %d: discarded session retained its tick lock", i)
		}
	}
}
