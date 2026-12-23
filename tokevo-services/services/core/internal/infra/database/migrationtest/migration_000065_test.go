package migrationtest

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func Test000065_BreakerKeyIsCompleteOrRefused(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	for _, row := range []string{
		`('', 'anthropic', 'pv1-a')`,
		`('chat.completions', '', 'pv1-a')`,
		`('chat.completions', 'anthropic', '')`,
		`('chat.completions', '   ', 'pv1-a')`,
	} {
		h.ExecExpectError(t, `
			INSERT INTO billing_overage_breakers
			    (route_producer, provider_key, pricing_version, tripped_at, last_overage_at,
			     excess_total, reason)
			SELECT k.a, k.b, k.c, now(), now(), 0.25, 'x'
			  FROM (VALUES `+row+`) AS k(a, b, c)`,
			"billing_overage_breakers_key_not_blank")
	}
}

func Test000065_ALiveBreakerRequiresAGenuineOverage(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	for _, excess := range []string{"0", "-0.25"} {
		h.ExecExpectError(t, `
			INSERT INTO billing_overage_breakers
			    (route_producer, provider_key, pricing_version, tripped_at, last_overage_at,
			     excess_total, reason)
			VALUES ('chat.completions', 'anthropic', 'pv1-a', now(), now(), `+excess+`, 'x')`,
			"billing_overage_breakers_excess_positive")
	}
}

func Test000065_TrippedAtIsWriteOnceInTheDatabase(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	h.Exec(t, `
		INSERT INTO billing_overage_breakers
		    (route_producer, provider_key, pricing_version, tripped_at, last_overage_at,
		     excess_total, reason)
		VALUES ('chat.completions', 'anthropic', 'pv1-a',
		        now() - interval '1 hour', now() - interval '1 hour', 0.25, 'first overage')`)

	h.Exec(t, `
		UPDATE billing_overage_breakers
		   SET overages = overages + 1, excess_total = excess_total + 0.1, last_overage_at = now()`)
	require.Equal(t, int64(2), h.QueryInt(t, `SELECT overages FROM billing_overage_breakers`))

	h.ExecExpectError(t,
		`UPDATE billing_overage_breakers SET tripped_at = now()`,
		"write-once")

	h.Exec(t, `
		UPDATE billing_overage_breakers
		   SET cleared_at = now(), cleared_by = 'ops@example.com'`)
	h.ExecExpectError(t,
		`UPDATE billing_overage_breakers SET cleared_at = NULL, cleared_by = NULL`,
		"un-cleared by hand")
}

func Test000065_ClearRequiresAnActor(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	h.Exec(t, `
		INSERT INTO billing_overage_breakers
		    (route_producer, provider_key, pricing_version, tripped_at, last_overage_at,
		     excess_total, reason)
		VALUES ('chat.completions', 'anthropic', 'pv1-a', now(), now(), 0.25, 'overage')`)

	h.ExecExpectError(t,
		`UPDATE billing_overage_breakers SET cleared_at = now()`,
		"billing_overage_breakers_cleared_attribution")
	h.ExecExpectError(t,
		`UPDATE billing_overage_breakers SET cleared_at = now(), cleared_by = '  '`,
		"billing_overage_breakers_cleared_attribution")

	h.ExecExpectError(t, `
		UPDATE billing_overage_breakers
		   SET cleared_at = tripped_at - interval '1 second', cleared_by = 'ops@example.com'`,
		"billing_overage_breakers_cleared_after_trip")
}

func Test000065_ExposureQueryCountsOnlyLiveCreditAuthorizedAttempts(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	insert := func(kind, mode, state, amount string) {
		charge := "NULL"
		if kind == "CREDIT_AUTHORIZED" {
			charge = "gen_random_uuid()"
		}
		id := "seed_" + kind + "_" + state
		h.Exec(t, `
			INSERT INTO billing_attempts
			    (execution_id, charge_event_id, billing_subject_id, credential_id,
			     admission_kind, billing_mode, activation_epoch, currency,
			     route_producer, pricing_version, settlement_policy_version, state,
			     state_changed_at, created_at, updated_at)
			VALUES (gen_random_uuid(), `+charge+`, 'org_00000000000000ab', $1,
			        '`+kind+`', '`+mode+`', 1, 'USD', 'chat.completions', 'pv-1',
			        'bm-v1', 'CREATED', now(), now(), now())`, id)
		if state == "CREATED" {
			if amount != "NULL" {
				h.Exec(t, `UPDATE billing_attempts SET authorized_amount = `+amount+
					` WHERE credential_id = $1`, id)
			}
			return
		}
		h.Exec(t, `
			UPDATE billing_attempts
			   SET state = 'ADMITTED', state_changed_at = now(), authorized_amount = `+amount+`
			 WHERE credential_id = $1`, id)
		if state == "ADMITTED" {
			return
		}
		h.Exec(t, `
			UPDATE billing_attempts SET state = $2, state_changed_at = now()
			 WHERE credential_id = $1`, id, state)
	}

	insert("CREDIT_AUTHORIZED", "ENFORCED", "ADMITTED", "1.500000000000")
	insert("CREDIT_AUTHORIZED", "ENFORCED", "CREATED", "2.000000000000")
	insert("CREDIT_AUTHORIZED", "ENFORCED", "CANCELLED", "9.000000000000")
	insert("SHADOW", "SHADOW", "ADMITTED", "NULL")

	require.Equal(t, int64(2), h.QueryInt(t, `
		SELECT count(*) FROM billing_attempts
		 WHERE billing_subject_id = 'org_00000000000000ab'
		   AND admission_kind = 'CREDIT_AUTHORIZED'
		   AND state NOT IN ('SETTLED', 'CANCELLED')`))

	require.Equal(t, int64(350), h.QueryInt(t, `
		SELECT COALESCE(SUM(authorized_amount) * 100, 0)::bigint FROM billing_attempts
		 WHERE billing_subject_id = 'org_00000000000000ab'
		   AND admission_kind = 'CREDIT_AUTHORIZED'
		   AND state NOT IN ('SETTLED', 'CANCELLED')`))

	require.Equal(t, int64(0), h.QueryInt(t, `
		SELECT COALESCE(SUM(authorized_amount) * 100, 0)::bigint FROM billing_attempts
		 WHERE billing_subject_id = 'org_does_not_exist'
		   AND admission_kind = 'CREDIT_AUTHORIZED'
		   AND state NOT IN ('SETTLED', 'CANCELLED')`))
}
