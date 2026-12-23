package trafficlimitrepo

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"tokevo/core/internal/domain/limits/trafficlimit"
)

func legacyAcquire(r *Repository, ctx context.Context, id string, buckets []trafficlimit.Bucket, tokens int64, ttl time.Duration) error {
	buckets = append([]trafficlimit.Bucket(nil), buckets...)
	sort.Slice(buckets, func(i, j int) bool { return buckets[i].Key < buckets[j].Key })
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for i, b := range buckets {
			if i > 0 && b.Key == buckets[i-1].Key {
				return fmt.Errorf("duplicate traffic bucket")
			}
			if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,731))`, b.Key).Error; err != nil {
				return err
			}
		}
		for _, b := range buckets {
			var state struct {
				Active   int64
				Requests int64
				Tokens   int64
				Cooldown int64
			}
			if err := tx.Raw(`SELECT (SELECT count(*) FROM inference_capacity_leases WHERE scope_key=? AND expires_at>clock_timestamp()) AS active,
    COALESCE((SELECT requests FROM inference_capacity_windows WHERE scope_key=? AND window_start=date_trunc('minute',now())),0) AS requests,
    COALESCE((SELECT tokens FROM inference_capacity_windows WHERE scope_key=? AND window_start=date_trunc('minute',now())),0) AS tokens,
    COALESCE((SELECT CEIL(EXTRACT(EPOCH FROM (cooldown_until-clock_timestamp()))) FROM inference_capacity_cooldowns WHERE scope_key=?),0) AS cooldown`, b.Key, b.Key, b.Key, b.Key).Scan(&state).Error; err != nil {
				return err
			}
			if !b.Enforcement.DisableCooldown && state.Cooldown > 0 {
				return &trafficlimit.Refusal{Code: "upstream_cooldown", RetryAfter: int(state.Cooldown)}
			}
			if !b.Enforcement.DisableConcurrency && b.Limit.Concurrent > 0 && state.Active >= b.Limit.Concurrent {
				return &trafficlimit.Refusal{Code: "concurrency_limit", RetryAfter: 2}
			}
			if !b.Enforcement.DisableRate &&
				((b.Limit.RPM > 0 && state.Requests >= b.Limit.RPM) || (b.Limit.TPM > 0 && (tokens > b.Limit.TPM || state.Tokens > b.Limit.TPM-tokens))) {
				var seconds int
				if err := tx.Raw(`SELECT CEIL(EXTRACT(EPOCH FROM (date_trunc('minute',now())+interval '1 minute'-clock_timestamp())))::int`).Scan(&seconds).Error; err != nil {
					return err
				}
				if seconds < 1 {
					seconds = 1
				}
				return &trafficlimit.Refusal{Code: "rate_limit", RetryAfter: seconds}
			}
		}
		for _, b := range buckets {
			if err := tx.Exec(`DELETE FROM inference_capacity_leases WHERE scope_key=? AND expires_at<=clock_timestamp()`, b.Key).Error; err != nil {
				return err
			}
			if err := tx.Exec(`DELETE FROM inference_capacity_windows WHERE scope_key=? AND window_start<date_trunc('minute',now())`, b.Key).Error; err != nil {
				return err
			}
			if err := tx.Exec(`INSERT INTO inference_capacity_leases(lease_id,scope_key,expires_at) VALUES (?::uuid,?,clock_timestamp()+(? * interval '1 second'))`, id, b.Key, int64(ttl.Seconds())).Error; err != nil {
				return err
			}
			if err := tx.Exec(`INSERT INTO inference_capacity_windows(scope_key,window_start,requests,tokens) VALUES (?,date_trunc('minute',now()),1,?) ON CONFLICT(scope_key,window_start) DO UPDATE SET requests=inference_capacity_windows.requests+1,tokens=inference_capacity_windows.tokens+EXCLUDED.tokens`, b.Key, tokens).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

type outcome struct {
	code  string
	retry int
}

func outcomeOf(err error) (outcome, error) {
	if err == nil {
		return outcome{}, nil
	}
	var r *trafficlimit.Refusal
	if errors.As(err, &r) {
		return outcome{code: r.Code, retry: r.RetryAfter}, nil
	}
	return outcome{}, err
}

type scopeState struct {
	Key      string
	Live     int64
	Requests int64
	Tokens   int64
}

func snapshot(t *testing.T, db *gorm.DB) []scopeState {
	t.Helper()
	var out []scopeState
	if err := db.Raw(`SELECT k AS key,
    (SELECT count(*) FROM inference_capacity_leases l WHERE l.scope_key=k AND l.expires_at>clock_timestamp()) AS live,
    COALESCE((SELECT sum(requests) FROM inference_capacity_windows w WHERE w.scope_key=k),0) AS requests,
    COALESCE((SELECT sum(tokens) FROM inference_capacity_windows w WHERE w.scope_key=k),0) AS tokens
  FROM (SELECT scope_key AS k FROM inference_capacity_leases UNION SELECT scope_key FROM inference_capacity_windows) s ORDER BY k`).Scan(&out).Error; err != nil {
		t.Fatal(err)
	}
	return out
}

func awayFromMinuteBoundary(t *testing.T, db *gorm.DB) {
	t.Helper()
	var left float64
	if err := db.Raw(`SELECT EXTRACT(EPOCH FROM (date_trunc('minute', clock_timestamp()) + interval '1 minute' - clock_timestamp()))`).Scan(&left).Error; err != nil {
		t.Fatal(err)
	}
	if left < 1 {
		time.Sleep(time.Duration(left*float64(time.Second)) + 50*time.Millisecond)
	}
}

func awayFromCooldownEnd(t *testing.T, dbs ...*gorm.DB) {
	t.Helper()
	for {
		var ending float64
		for _, db := range dbs {
			var left float64
			if err := db.Raw(`SELECT COALESCE(MAX(s),0) FROM (SELECT EXTRACT(EPOCH FROM (cooldown_until-clock_timestamp())) AS s FROM inference_capacity_cooldowns) c WHERE s BETWEEN 0 AND 0.2`).Scan(&left).Error; err != nil {
				t.Fatal(err)
			}
			ending = max(ending, left)
		}
		if ending == 0 {
			return
		}
		time.Sleep(time.Duration(ending*float64(time.Second)) + 5*time.Millisecond)
	}
}

func TestSetBasedAcquireMatchesTheStatementPerBucketOne(t *testing.T) {
	legacyDB, currentDB := testDB(t), testDB(t)
	legacy, current := New(legacyDB), New(currentDB)
	ctx := context.Background()
	rng := rand.New(rand.NewSource(383))
	keys := []string{"organization:1", "organization:2", "user:1:1", "user:1:2", "team:1:3", "key:k1", `key:we"ird\\,{key}`, "provider:p", "account:a", "model:m"}
	var held []string
	seen := map[string]int{}
	for step := 0; step < 800; step++ {
		switch op := rng.Intn(10); {
		case op < 6:
			n := 1 + rng.Intn(4)
			perm := rng.Perm(len(keys))[:n]
			buckets := make([]trafficlimit.Bucket, 0, n)
			for _, i := range perm {
				b := trafficlimit.Bucket{Key: keys[i]}
				switch rng.Intn(4) {
				case 0:
					b.Limit.Concurrent = int64(1 + rng.Intn(3))
				case 1:
					b.Limit.RPM = int64(1 + rng.Intn(20))
				case 2:
					b.Limit.TPM = int64(50 + rng.Intn(400))
				}
				b.Enforcement = trafficlimit.Enforcement{
					DisableCooldown: rng.Intn(2) == 0, DisableConcurrency: rng.Intn(5) == 0, DisableRate: rng.Intn(5) == 0,
				}
				buckets = append(buckets, b)
			}
			tokens := int64(rng.Intn(120))
			id := uuid.NewString()
			awayFromCooldownEnd(t, legacyDB, currentDB)
			awayFromMinuteBoundary(t, legacyDB)
			a, errA := outcomeOf(legacyAcquire(legacy, ctx, id, buckets, tokens, time.Minute))
			b, errB := outcomeOf(current.Acquire(ctx, id, buckets, tokens, time.Minute))
			if errA != nil || errB != nil {
				t.Fatalf("step %d: errors legacy=%v current=%v", step, errA, errB)
			}
			if a.code != b.code {
				t.Fatalf("step %d: legacy %q, set-based %q for %+v tokens=%d", step, a.code, b.code, buckets, tokens)
			}
			if d := a.retry - b.retry; d < -1 || d > 1 {
				t.Fatalf("step %d: retry-after legacy %d, set-based %d", step, a.retry, b.retry)
			}
			seen[a.code]++
			if a.code == "" {
				held = append(held, id)
			}
		case op < 8:
			if len(held) == 0 {
				continue
			}
			i := rng.Intn(len(held))
			id := held[i]
			held = append(held[:i], held[i+1:]...)
			if err := legacy.Release(ctx, id); err != nil {
				t.Fatal(err)
			}
			if err := current.Release(ctx, id); err != nil {
				t.Fatal(err)
			}
		case op == 8:
			if rng.Intn(4) != 0 {
				continue
			}
			key := keys[rng.Intn(len(keys))]
			d := time.Second
			_ = legacy.Cooldown(ctx, []string{key}, d)
			_ = current.Cooldown(ctx, []string{key}, d)
		default:
			if len(held) == 0 {
				continue
			}
			id := held[rng.Intn(len(held))]
			for _, db := range []*gorm.DB{legacyDB, currentDB} {
				db.Exec(`UPDATE inference_capacity_leases SET expires_at=clock_timestamp()-interval '1 second' WHERE lease_id=?::uuid`, id)
			}
		}
		if step%25 == 0 {
			if a, b := snapshot(t, legacyDB), snapshot(t, currentDB); fmt.Sprint(a) != fmt.Sprint(b) {
				t.Fatalf("step %d: state diverged\nlegacy  %v\ncurrent %v", step, a, b)
			}
		}
	}
	t.Logf("outcomes (\"\" = admitted): %v", seen)
	for _, code := range []string{"", "upstream_cooldown", "concurrency_limit", "rate_limit"} {
		if seen[code] == 0 {
			t.Fatalf("the sequence never produced %q; it does not cover that branch", code)
		}
	}
	if a, b := snapshot(t, legacyDB), snapshot(t, currentDB); fmt.Sprint(a) != fmt.Sprint(b) {
		t.Fatalf("final state diverged\nlegacy  %v\ncurrent %v", a, b)
	}
}

func TestSetBasedAcquireRefusesDuplicates(t *testing.T) {
	db := testDB(t)
	err := New(db).Acquire(context.Background(), uuid.NewString(), []trafficlimit.Bucket{{Key: "a"}, {Key: "a"}}, 0, time.Minute)
	if err == nil || err.Error() != "duplicate traffic bucket" {
		t.Fatalf("duplicate buckets: %v", err)
	}
}

func TestArrayLiterals(t *testing.T) {
	if got := textArray([]string{"a", `b"c`, `d\\e`, "f,g", "{h}", ""}); got != `{"a","b\"c","d\\\\e","f,g","{h}",""}` {
		t.Fatalf("textArray = %s", got)
	}
	if got := int64Array([]int64{0, -1, 1 << 40}); got != "{0,-1,1099511627776}" {
		t.Fatalf("int64Array = %s", got)
	}
	if got := boolArray([]bool{true, false}); got != "{true,false}" {
		t.Fatalf("boolArray = %s", got)
	}
}
