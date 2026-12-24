package migrationtest

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func seedOutbox(t *testing.T, h *Harness, execID, chargeEvent, resolution string, fence int64) {
	t.Helper()
	_, err := h.DB.Exec(`
		INSERT INTO billing_charge_outbox
		    (execution_id, charge_event_id, billing_subject_id, resolution, envelope, fence_token)
		VALUES ($1, $2, 'org_0123456789abcdef', $3, '{"v":1}'::jsonb, $4)`,
		execID, chargeEvent, resolution, fence)
	require.NoError(t, err)
}

const resolutionInsertSQL = `
	INSERT INTO billing_settlement_resolutions
	    (execution_id, charge_event_id, resolution, rated_actual_known, evidence_kind,
	     rated_actual, customer_charge, authorized_amount, loss_kind, currency,
	     pricing_version, settlement_policy_version, fence_token, operation_epoch,
	     occurred_at)
	VALUES ($1, $2, 'CAPTURE', true, '', $3, $4, $5, 'NONE', 'USD',
	        'pv1', 'bm-v1', 1, now(), now())`

func Test000077_OneEnvelopePerAttempt(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	exec := "aaaaaaaa-0000-4000-8000-000000000001"
	charge := "bbbbbbbb-0000-4000-8000-000000000001"
	seedAttempt(t, h, exec, "CREATED", "CREDIT_AUTHORIZED", charge, "1.000000000000")
	seedOutbox(t, h, exec, charge, "CAPTURE", 1)

	h.ExecExpectError(t, `
		INSERT INTO billing_charge_outbox
		    (execution_id, charge_event_id, billing_subject_id, resolution, envelope, fence_token)
		VALUES ($1, $2, 'org_0123456789abcdef', 'RELEASE', '{"v":1}'::jsonb, 2)`,
		"billing_charge_outbox_pkey", exec, "bbbbbbbb-0000-4000-8000-000000000002")

	exec2 := "aaaaaaaa-0000-4000-8000-000000000002"
	seedAttempt(t, h, exec2, "CREATED", "CREDIT_AUTHORIZED",
		"bbbbbbbb-0000-4000-8000-000000000003", "1.000000000000")
	h.ExecExpectError(t, `
		INSERT INTO billing_charge_outbox
		    (execution_id, charge_event_id, billing_subject_id, resolution, envelope, fence_token)
		VALUES ($1, $2, 'org_0123456789abcdef', 'CAPTURE', '{"v":1}'::jsonb, 1)`,
		"uq_billing_charge_outbox_charge_event", exec2, charge)
}

func Test000077_TheEnvelopeIsImmutableAndDispatchStateIsNot(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	exec := "aaaaaaaa-0000-4000-8000-000000000010"
	charge := "bbbbbbbb-0000-4000-8000-000000000010"
	seedAttempt(t, h, exec, "CREATED", "CREDIT_AUTHORIZED", charge, "1.000000000000")
	seedOutbox(t, h, exec, charge, "CAPTURE", 3)

	for _, tc := range []struct{ name, sql string }{
		{"the envelope bytes", `UPDATE billing_charge_outbox SET envelope = '{"v":2}'::jsonb WHERE execution_id = $1`},
		{"the resolution kind", `UPDATE billing_charge_outbox SET resolution = 'RELEASE' WHERE execution_id = $1`},
		{"the fence token", `UPDATE billing_charge_outbox SET fence_token = 9 WHERE execution_id = $1`},
		{"the charge event", `UPDATE billing_charge_outbox SET charge_event_id = gen_random_uuid() WHERE execution_id = $1`},
		{"the subject", `UPDATE billing_charge_outbox SET billing_subject_id = 'org_fedcba9876543210' WHERE execution_id = $1`},
	} {
		t.Run(tc.name+" is immutable", func(t *testing.T) {
			h.ExecExpectError(t, tc.sql, "envelope is immutable", exec)
		})
	}

	h.Exec(t, `
		UPDATE billing_charge_outbox
		SET attempts = attempts + 1, next_attempt_at = now() + interval '5 seconds',
		    last_error = 'peer 503', claim_generation = claim_generation + 1,
		    claimed_by = 'worker-1', claim_until = now() + interval '2 minutes'
		WHERE execution_id = $1`, exec)
	require.Equal(t, int64(1),
		h.QueryInt(t, "SELECT attempts FROM billing_charge_outbox WHERE execution_id = $1", exec))

	h.Exec(t, `UPDATE billing_charge_outbox SET dispatched_at = now() WHERE execution_id = $1`, exec)
	h.ExecExpectError(t,
		`UPDATE billing_charge_outbox SET dispatched_at = NULL WHERE execution_id = $1`,
		"delivery happened once", exec)
	h.ExecExpectError(t, `
		UPDATE billing_charge_outbox
		SET dispatched_at = now() - interval '90 days' WHERE execution_id = $1`,
		"delivery happened once", exec)

	h.ExecExpectError(t,
		`UPDATE billing_charge_outbox SET claim_generation = 0 WHERE execution_id = $1`,
		"must be monotone", exec)
}

func Test000077_ARowIsDeliveredOrDeadLetteredNeverBoth(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	exec := "aaaaaaaa-0000-4000-8000-000000000020"
	charge := "bbbbbbbb-0000-4000-8000-000000000020"
	seedAttempt(t, h, exec, "CREATED", "CREDIT_AUTHORIZED", charge, "1.000000000000")
	seedOutbox(t, h, exec, charge, "CAPTURE", 1)

	h.ExecExpectError(t, `
		UPDATE billing_charge_outbox
		SET dispatched_at = now(), dead_lettered_at = now(), dead_letter_reason = 'both'
		WHERE execution_id = $1`,
		"billing_charge_outbox_terminal_chk", exec)

	h.ExecExpectError(t, `
		UPDATE billing_charge_outbox SET dead_lettered_at = now() WHERE execution_id = $1`,
		"billing_charge_outbox_dlq_reason_chk", exec)
	h.ExecExpectError(t, `
		UPDATE billing_charge_outbox SET dead_letter_reason = 'orphan' WHERE execution_id = $1`,
		"billing_charge_outbox_dlq_reason_chk", exec)
	h.Exec(t, `
		UPDATE billing_charge_outbox
		SET dead_lettered_at = now(), dead_letter_reason = 'the peer refused 12 times'
		WHERE execution_id = $1`, exec)
}

func Test000077_TheEnvelopeRequiresAPositiveFenceAndAKnownResolution(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	exec := "aaaaaaaa-0000-4000-8000-000000000030"
	charge := "bbbbbbbb-0000-4000-8000-000000000030"
	seedAttempt(t, h, exec, "CREATED", "CREDIT_AUTHORIZED", charge, "1.000000000000")

	h.ExecExpectError(t, `
		INSERT INTO billing_charge_outbox
		    (execution_id, charge_event_id, billing_subject_id, resolution, envelope, fence_token)
		VALUES ($1, $2, 'org_0123456789abcdef', 'CAPTURE', '{"v":1}'::jsonb, 0)`,
		"billing_charge_outbox_fence_chk", exec, charge)

	h.ExecExpectError(t, `
		INSERT INTO billing_charge_outbox
		    (execution_id, charge_event_id, billing_subject_id, resolution, envelope, fence_token)
		VALUES ($1, $2, 'org_0123456789abcdef', 'SHADOW_OBSERVATION', '{"v":1}'::jsonb, 1)`,
		"billing_charge_outbox_resolution_chk", exec, charge)

	h.ExecExpectError(t, `
		INSERT INTO billing_charge_outbox
		    (execution_id, charge_event_id, billing_subject_id, resolution, envelope, fence_token)
		VALUES ($1, $2, 'user_42', 'CAPTURE', '{"v":1}'::jsonb, 1)`,
		"billing_charge_outbox_subject_shape_chk", exec, charge)
}

func Test000077_AnEnvelopeCannotOutliveItsAttempt(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	exec := "aaaaaaaa-0000-4000-8000-000000000040"
	charge := "bbbbbbbb-0000-4000-8000-000000000040"
	seedAttempt(t, h, exec, "CREATED", "CREDIT_AUTHORIZED", charge, "1.000000000000")
	seedOutbox(t, h, exec, charge, "CAPTURE", 1)

	h.ExecExpectError(t, `DELETE FROM billing_attempts WHERE execution_id = $1`,
		"billing_charge_outbox", exec)
}

func Test000077_ShadowObservationsCannotClaimAnUnknownFigure(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	exec := "aaaaaaaa-0000-4000-8000-000000000050"
	seedAttempt(t, h, exec, "CREATED", "SHADOW", nil, nil)

	h.ExecExpectError(t, `
		INSERT INTO billing_shadow_observations
		    (execution_id, billing_subject_id, admission_kind, route_producer,
		     rated_actual_known, rated_actual, would_have_charged,
		     pricing_version, settlement_policy_version)
		VALUES ($1, 'org_0123456789abcdef', 'SHADOW', 'chat.completions',
		        false, 0, 0.5, 'pv1', 'spv1')`,
		"billing_shadow_observations_known_chk", exec)

	h.ExecExpectError(t, `
		INSERT INTO billing_shadow_observations
		    (execution_id, billing_subject_id, admission_kind, route_producer,
		     rated_actual_known, rated_actual, would_have_charged,
		     pricing_version, settlement_policy_version)
		VALUES ($1, 'org_0123456789abcdef', 'CREDIT_AUTHORIZED', 'chat.completions',
		        true, 1, 1, 'pv1', 'spv1')`,
		"billing_shadow_observations_kind_chk", exec)

	h.Exec(t, `
		INSERT INTO billing_shadow_observations
		    (execution_id, billing_subject_id, admission_kind, route_producer,
		     rated_actual_known, rated_actual, would_have_charged,
		     pricing_version, settlement_policy_version)
		VALUES ($1, 'org_0123456789abcdef', 'SHADOW', 'chat.completions',
		        true, 0.25, 0.25, 'pv1', 'spv1')`, exec)
	require.Equal(t, int64(1),
		h.QueryInt(t, "SELECT COUNT(*) FROM billing_shadow_observations WHERE execution_id = $1", exec))
}

func Test000077_TheRepairLogIsAppendOnlyAndAttributed(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	exec := "aaaaaaaa-0000-4000-8000-000000000060"
	seedAttempt(t, h, exec, "CREATED", "CREDIT_AUTHORIZED",
		"bbbbbbbb-0000-4000-8000-000000000060", "1.000000000000")

	h.ExecExpectError(t, `
		INSERT INTO billing_settlement_repairs (execution_id, action, actor, reason)
		VALUES ($1, 'redrive', '', 'because')`,
		"billing_settlement_repairs_actor_chk", exec)
	h.ExecExpectError(t, `
		INSERT INTO billing_settlement_repairs (execution_id, action, actor, reason)
		VALUES ($1, 'redrive', 'ops@example.com', '')`,
		"billing_settlement_repairs_reason_chk", exec)
	h.ExecExpectError(t, `
		INSERT INTO billing_settlement_repairs (execution_id, action, actor, reason)
		VALUES ($1, 'delete_the_evidence', 'ops@example.com', 'because')`,
		"billing_settlement_repairs_action_chk", exec)

	h.Exec(t, `
		INSERT INTO billing_settlement_repairs (execution_id, action, actor, reason)
		VALUES ($1, 'redrive', 'ops@example.com', 'the peer was down for an hour')`, exec)
	h.ExecExpectError(t,
		`UPDATE billing_settlement_repairs SET reason = 'nothing happened' WHERE execution_id = $1`,
		"append-only", exec)
	h.ExecExpectError(t,
		`DELETE FROM billing_settlement_repairs WHERE execution_id = $1`,
		"append-only", exec)
}

func Test000077_TheReconcileWatermarkIsASingleton(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	h.ExecExpectError(t,
		`INSERT INTO billing_reconcile_watermark (id) VALUES (false)`,
		"billing_reconcile_watermark_singleton_chk")
	h.ExecExpectError(t,
		`INSERT INTO billing_reconcile_watermark (id) VALUES (true)`,
		"billing_reconcile_watermark_pkey")
	require.Equal(t, int64(1), h.QueryInt(t, "SELECT COUNT(*) FROM billing_reconcile_watermark"))

	require.Equal(t, int64(1), h.QueryInt(t, `
		SELECT COUNT(*) FROM billing_reconcile_watermark
		WHERE watermark_settled_at = '1970-01-01 00:00:00+00'::timestamptz`))
}

func Test000077_AnUnresolvedEnvelopeCannotBeDeleted(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	exec := "aaaaaaaa-0000-4000-8000-000000000070"
	charge := "bbbbbbbb-0000-4000-8000-000000000070"
	seedAttempt(t, h, exec, "CREATED", "CREDIT_AUTHORIZED", charge, "1.000000000000")
	seedOutbox(t, h, exec, charge, "CAPTURE", 1)

	h.ExecExpectError(t,
		`DELETE FROM billing_charge_outbox WHERE execution_id = $1`,
		"never been delivered", exec)

	h.Exec(t, `
		UPDATE billing_charge_outbox
		SET dead_lettered_at = now(), dead_letter_reason = 'the peer refused'
		WHERE execution_id = $1`, exec)
	h.ExecExpectError(t,
		`DELETE FROM billing_charge_outbox WHERE execution_id = $1`,
		"never been delivered", exec)

	h.Exec(t, `
		UPDATE billing_charge_outbox
		SET dead_lettered_at = NULL, dead_letter_reason = '', dispatched_at = now()
		WHERE execution_id = $1`, exec)
	h.ExecExpectError(t,
		`DELETE FROM billing_charge_outbox WHERE execution_id = $1`,
		"replay window", exec)

	old := "aaaaaaaa-0000-4000-8000-000000000071"
	oldCharge := "bbbbbbbb-0000-4000-8000-000000000071"
	seedAttempt(t, h, old, "CREATED", "CREDIT_AUTHORIZED", oldCharge, "1.000000000000")
	seedOutbox(t, h, old, oldCharge, "CAPTURE", 1)
	h.Exec(t, `ALTER TABLE billing_charge_outbox DISABLE TRIGGER trg_billing_charge_outbox_envelope_immutable`)
	h.Exec(t, `
		UPDATE billing_charge_outbox
		SET dispatched_at = now() - interval '31 days' WHERE execution_id = $1`, old)
	h.Exec(t, `ALTER TABLE billing_charge_outbox ENABLE TRIGGER trg_billing_charge_outbox_envelope_immutable`)
	h.Exec(t, `DELETE FROM billing_charge_outbox WHERE execution_id = $1`, old)
	require.Equal(t, int64(0),
		h.QueryInt(t, "SELECT COUNT(*) FROM billing_charge_outbox WHERE execution_id = $1", old))
}

func Test000077_TheDeliveryInstantComesFromTheDatabaseClock(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	exec := "aaaaaaaa-0000-4000-8000-0000000000e0"
	charge := "bbbbbbbb-0000-4000-8000-0000000000e0"
	seedAttempt(t, h, exec, "CREATED", "CREDIT_AUTHORIZED", charge, "1.000000000000")
	seedOutbox(t, h, exec, charge, "CAPTURE", 1)

	h.Exec(t, `
		UPDATE billing_charge_outbox
		SET dispatched_at = now() - interval '365 days' WHERE execution_id = $1`, exec)
	require.Equal(t, int64(1), h.QueryInt(t, `
		SELECT COUNT(*) FROM billing_charge_outbox
		 WHERE execution_id = $1 AND dispatched_at > now() - interval '1 minute'`, exec))

	h.ExecExpectError(t,
		`DELETE FROM billing_charge_outbox WHERE execution_id = $1`,
		"replay window", exec)
}

func Test000077_ASettledUsageRowIsSealed(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	exec := "aaaaaaaa-0000-4000-8000-0000000000f0"
	charge := "bbbbbbbb-0000-4000-8000-0000000000f0"
	seedAttempt(t, h, exec, "CREATED", "CREDIT_AUTHORIZED", charge, "1.000000000000")
	h.Exec(t, `
		INSERT INTO token_usage
		    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		     estimated_cost_usd, execution_id, source, created_at)
		VALUES ('42', 'gpt-5', 'openai', 10, 5, 15, 0.5, $1, 'proxy', now())`, exec)
	h.DeriveRollups(t)

	h.ExecExpectError(t, `
		UPDATE token_usage SET estimated_cost_usd = 1.25, settled_at = now()
		WHERE execution_id = $1`,
		"has no settlement resolution", exec)

	h.ExecTxExpectError(t, "EXACTLY one sealed token_usage row",
		S(resolutionInsertSQL, exec, charge, 1.25, 1.25, 2))

	h.ExecTx(t,
		S(resolutionInsertSQL, exec, charge, 1.25, 1.25, 2),
		S(`UPDATE token_usage SET estimated_cost_usd = 1.25, settled_at = now()
		   WHERE execution_id = $1`, exec))

	h.ExecExpectError(t,
		`UPDATE token_usage SET estimated_cost_usd = 99 WHERE execution_id = $1`,
		"sealed by a settlement", exec)
	h.ExecExpectError(t,
		`UPDATE token_usage SET prompt_tokens = 9999 WHERE execution_id = $1`,
		"sealed by a settlement", exec)
	h.ExecExpectError(t,
		`DELETE FROM token_usage WHERE execution_id = $1`,
		"financial record", exec)
}

func Test000077_AnUnsettledUsageRowOfALiveAttemptIsNotDeletable(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	exec := "aaaaaaaa-0000-4000-8000-0000000000f1"
	seedAttempt(t, h, exec, "CREATED", "CREDIT_AUTHORIZED",
		"bbbbbbbb-0000-4000-8000-0000000000f1", "1.000000000000")
	h.Exec(t, `
		INSERT INTO token_usage
		    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		     estimated_cost_usd, execution_id, source, created_at)
		VALUES ('42', 'gpt-5', 'openai', 10, 5, 15, 0.5, $1, 'proxy', now())`, exec)
	h.DeriveRollups(t)

	h.ExecExpectError(t,
		`DELETE FROM token_usage WHERE execution_id = $1`,
		"still resolvable", exec)

	orphan := "aaaaaaaa-0000-4000-8000-0000000000f2"
	h.Exec(t, `
		INSERT INTO token_usage
		    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		     execution_id, source, created_at)
		VALUES ('42', 'gpt-5', 'openai', 1, 1, 2, $1, 'otlp', now())`, orphan)
	h.DeriveRollups(t)
	h.Exec(t, `DELETE FROM token_usage WHERE execution_id = $1`, orphan)
}

func Test000077_ARollupBucketCannotBeDeleted(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	h.Exec(t, `
		INSERT INTO token_usage
		    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		     estimated_cost_usd, execution_id, source, created_at)
		VALUES ('42', 'gpt-5', 'openai', 10, 5, 15, 0.5,
		        'aaaaaaaa-0000-4000-8000-0000000000f3', 'proxy', now())`)
	h.DeriveRollups(t)

	h.ExecExpectError(t, `DELETE FROM token_usage_5min WHERE user_id = '42'`,
		"cannot be recomputed")
	h.ExecExpectError(t, `DELETE FROM token_usage_daily WHERE user_id = '42'`,
		"cannot be recomputed")
}

func Test000077_ASettledUsageRowIsPartOfTheFinancialRecord(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	exec := "aaaaaaaa-0000-4000-8000-0000000000b0"
	charge := "bbbbbbbb-0000-4000-8000-0000000000b0"
	seedAttempt(t, h, exec, "CREATED", "CREDIT_AUTHORIZED", charge, "1.000000000000")
	h.Exec(t, `
		INSERT INTO token_usage
		    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		     estimated_cost_usd, execution_id, source, created_at)
		VALUES ('42', 'gpt-5', 'openai', 10, 5, 15, 0.5, $1, 'proxy', now())`, exec)
	h.DeriveRollups(t)

	plain := "aaaaaaaa-0000-4000-8000-0000000000b1"
	h.Exec(t, `
		INSERT INTO token_usage
		    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		     execution_id, source, created_at)
		VALUES ('42', 'gpt-5', 'openai', 1, 1, 2, $1, 'proxy', now())`, plain)
	h.DeriveRollups(t)
	h.Exec(t, `DELETE FROM token_usage WHERE execution_id = $1`, plain)

	h.ExecTx(t,
		S(resolutionInsertSQL, exec, charge, 0.5, 0.5, 1),
		S(`UPDATE token_usage SET settled_at = now() WHERE execution_id = $1`, exec))
	h.ExecExpectError(t,
		`DELETE FROM token_usage WHERE execution_id = $1`,
		"financial record", exec)
}

func Test000077_AUsageRowCannotBeMovedBetweenRollupBuckets(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	exec := "aaaaaaaa-0000-4000-8000-0000000000c0"
	h.Exec(t, `
		INSERT INTO token_usage
		    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		     estimated_cost_usd, execution_id, source, created_at)
		VALUES ('42', 'gpt-5', 'openai', 10, 5, 15, 0.5, $1, 'proxy', now())`, exec)
	h.DeriveRollups(t)

	for _, mutation := range []string{
		`SET model = 'gpt-4'`,
		`SET provider = 'anthropic'`,
		`SET user_id = '43'`,
		`SET organization_id = 99`,
		`SET created_at = now() - interval '2 days'`,
		`SET execution_id = gen_random_uuid()`,
	} {
		h.ExecExpectError(t,
			`UPDATE token_usage `+mutation+` WHERE execution_id = $1`,
			"cannot be moved between buckets", exec)
	}

	before5 := h.QueryInt(t, `
		SELECT (estimated_cost_usd * 1000000)::bigint FROM token_usage_5min
		 WHERE user_id = '42' AND model = 'gpt-5' AND provider = 'openai'`)
	h.Exec(t, `
		UPDATE token_usage SET estimated_cost_usd = 1.25 WHERE execution_id = $1`, exec)
	after5 := h.QueryInt(t, `
		SELECT (estimated_cost_usd * 1000000)::bigint FROM token_usage_5min
		 WHERE user_id = '42' AND model = 'gpt-5' AND provider = 'openai'`)
	require.Equal(t, int64(750000), after5-before5,
		"the 5-minute bucket must receive the delta, or the row and the aggregate "+
			"disagree permanently")

	afterDaily := h.QueryInt(t, `
		SELECT (estimated_cost_usd * 1000000)::bigint FROM token_usage_daily
		 WHERE user_id = '42' AND model = 'gpt-5' AND provider = 'openai'`)
	require.Equal(t, int64(1250000), afterDaily)

	h.Exec(t, `ALTER TABLE token_usage_5min DISABLE TRIGGER trg_token_usage_5min_no_delete`)
	h.Exec(t, `DELETE FROM token_usage_5min WHERE user_id = '42'`)
	h.Exec(t, `ALTER TABLE token_usage_5min ENABLE TRIGGER trg_token_usage_5min_no_delete`)
	h.ExecExpectError(t,
		`UPDATE token_usage SET estimated_cost_usd = 2 WHERE execution_id = $1`,
		"rollup bucket for this row is missing", exec)
}

func Test000077_AnUnsettleableAuthorizationCannotBeStored(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	h.ExecExpectError(t, `
		INSERT INTO billing_attempts
		    (execution_id, charge_event_id, billing_subject_id, credential_id,
		     admission_kind, billing_mode, activation_epoch, authorized_amount,
		     route_producer, pricing_version, settlement_policy_version, state)
		VALUES ('aaaaaaaa-0000-4000-8000-0000000000d0',
		        'bbbbbbbb-0000-4000-8000-0000000000d0', 'org_0123456789abcdef', 'key_1',
		        'CREDIT_AUTHORIZED', 'ENFORCED', 1, 9223373,
		        'chat.completions', 'pv1', 'spv1', 'CREATED')`,
		"billing_attempts_authorized_settleable_chk")

	h.Exec(t, `
		INSERT INTO billing_attempts
		    (execution_id, charge_event_id, billing_subject_id, credential_id,
		     admission_kind, billing_mode, activation_epoch, authorized_amount,
		     route_producer, pricing_version, settlement_policy_version, state)
		VALUES ('aaaaaaaa-0000-4000-8000-0000000000d1',
		        'bbbbbbbb-0000-4000-8000-0000000000d1', 'org_0123456789abcdef', 'key_1',
		        'CREDIT_AUTHORIZED', 'ENFORCED', 1, 9223372.036854775807,
		        'chat.completions', 'pv1', 'spv1', 'CREATED')`)
}

func Test000077_SettlementFactsCannotBeDeleted(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	exec := "aaaaaaaa-0000-4000-8000-000000000090"
	charge := "bbbbbbbb-0000-4000-8000-000000000090"
	seedAttempt(t, h, exec, "CREATED", "CREDIT_AUTHORIZED", charge, "1.000000000000")
	h.ExecTx(t,
		S(resolutionInsertSQL, exec, charge, 0.5, 0.5, 1),
		S(`INSERT INTO token_usage
		       (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		        estimated_cost_usd, execution_id, source, created_at, settled_at)
		   VALUES ('42', 'gpt-5', 'openai', 10, 5, 15, 0.5, $1, 'proxy', now(), now())`, exec))
	h.ExecExpectError(t,
		`DELETE FROM billing_settlement_resolutions WHERE execution_id = $1`,
		"immutable", exec)

	shadow := "aaaaaaaa-0000-4000-8000-000000000091"
	seedAttempt(t, h, shadow, "CREATED", "SHADOW", nil, nil)
	h.Exec(t, `
		INSERT INTO billing_shadow_observations
		    (execution_id, billing_subject_id, admission_kind, route_producer,
		     rated_actual_known, rated_actual, would_have_charged,
		     pricing_version, settlement_policy_version)
		VALUES ($1, 'org_0123456789abcdef', 'SHADOW', 'chat.completions',
		        true, 0.25, 0.25, 'pv1', 'spv1')`, shadow)
	h.ExecExpectError(t,
		`DELETE FROM billing_shadow_observations WHERE execution_id = $1`,
		"financial history", shadow)
}

func Test000077_APostDispatchAttemptMustCarryItsStaleAfter(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	exec := "aaaaaaaa-0000-4000-8000-0000000000a0"
	seedAttempt(t, h, exec, "CREATED", "CREDIT_AUTHORIZED",
		"bbbbbbbb-0000-4000-8000-0000000000a0", "1.000000000000")

	h.Exec(t, `UPDATE billing_attempts SET state = 'ADMITTED' WHERE execution_id = $1`, exec)

	h.ExecExpectError(t,
		`UPDATE billing_attempts SET state = 'DISPATCHING' WHERE execution_id = $1`,
		"billing_attempts_post_dispatch_stale_after_chk", exec)

	h.Exec(t, `
		UPDATE billing_attempts
		SET state = 'DISPATCHING', stale_after = now() + interval '10 minutes'
		WHERE execution_id = $1`, exec)
	h.ExecExpectError(t,
		`UPDATE billing_attempts SET stale_after = NULL WHERE execution_id = $1`,
		"billing_attempts_post_dispatch_stale_after_chk", exec)
}

func Test000077_TheLegacyMergeIsTheOneDeclaredException(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	exec := "aaaaaaaa-0000-4000-8000-000000000100"
	charge := "bbbbbbbb-0000-4000-8000-000000000100"
	seedAttempt(t, h, exec, "CREATED", "CREDIT_AUTHORIZED", charge, "1.000000000000")
	h.ExecTx(t,
		S(resolutionInsertSQL, exec, charge, 0.5, 0.5, 1),
		S(`INSERT INTO token_usage
		       (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		        estimated_cost_usd, execution_id, source, created_at, settled_at)
		   VALUES ('900', 'gpt-5', 'openai', 10, 5, 15, 0.5, $1, 'proxy', now(), now())`, exec))

	h.Exec(t, `
		INSERT INTO token_usage
		    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		     estimated_cost_usd, execution_id, source, created_at)
		VALUES ('901', 'gpt-5', 'openai', 2, 1, 3, 0.25,
		        'aaaaaaaa-0000-4000-8000-000000000101', 'proxy', now())`)
	h.DeriveRollups(t)

	h.Exec(t, `
		INSERT INTO token_usage
		    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		     estimated_cost_usd, execution_id, source, created_at)
		VALUES ('900', 'gpt-4', 'openai', 4, 2, 6, 0.1,
		        'aaaaaaaa-0000-4000-8000-000000000102', 'proxy', now())`)
	h.DeriveRollups(t)

	h.ExecExpectError(t,
		`UPDATE token_usage SET user_id = '901' WHERE execution_id = $1`,
		"sealed by a settlement", exec)
	h.ExecExpectError(t,
		`DELETE FROM token_usage_5min WHERE user_id = '900'`,
		"cannot be recomputed")

	tx, err := h.DB.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`SET LOCAL tokevo.usage_maintenance = 'on'`)
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE token_usage SET user_id = '901' WHERE execution_id = $1`, exec)
	require.NoError(t, err, "the merge must be able to re-point a settled row's owner")
	_, err = tx.Exec(`
		UPDATE token_usage_daily dst
		SET total_prompt_tokens = dst.total_prompt_tokens + src.total_prompt_tokens,
		    total_completion_tokens = dst.total_completion_tokens + src.total_completion_tokens,
		    total_tokens = dst.total_tokens + src.total_tokens,
		    request_count = dst.request_count + src.request_count,
		    estimated_cost_usd = COALESCE(dst.estimated_cost_usd, 0) + COALESCE(src.estimated_cost_usd, 0)
		FROM token_usage_daily src
		WHERE src.user_id = '900' AND dst.user_id = '901'
		  AND dst.usage_date = src.usage_date AND dst.model = src.model
		  AND dst.provider = src.provider
		  AND dst.organization_id = src.organization_id`)
	require.NoError(t, err, "the merge adds the source bucket's totals into the destination")
	_, err = tx.Exec(`
		DELETE FROM token_usage_daily legacy
		USING token_usage_daily surviving
		WHERE legacy.user_id = '900' AND surviving.user_id = '901'
		  AND legacy.usage_date = surviving.usage_date
		  AND legacy.model = surviving.model AND legacy.provider = surviving.provider
		  AND legacy.organization_id = surviving.organization_id`)
	require.NoError(t, err, "the merge removes a source bucket after folding it into the "+
		"destination")
	_, err = tx.Exec(`UPDATE token_usage_daily SET user_id = '901' WHERE user_id = '900'`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())

	require.Equal(t, int64(18), h.QueryInt(t, `
		SELECT total_tokens FROM token_usage_daily
		 WHERE user_id = '901' AND model = 'gpt-5'`))
	require.Equal(t, int64(1), h.QueryInt(t, `
		SELECT COUNT(*) FROM token_usage_daily WHERE user_id = '901' AND model = 'gpt-4'`))
	require.Equal(t, int64(0), h.QueryInt(t, `
		SELECT COUNT(*) FROM token_usage_daily WHERE user_id = '900'`))

	h.ExecExpectError(t,
		`UPDATE token_usage SET user_id = '902' WHERE execution_id = $1`,
		"sealed by a settlement", exec)
}

func Test000077_TheDeclaredWindowGrantsOwnershipAndNothingElse(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	exec := "aaaaaaaa-0000-4000-8000-000000000130"
	charge := "bbbbbbbb-0000-4000-8000-000000000130"
	seedAttempt(t, h, exec, "CREATED", "CREDIT_AUTHORIZED", charge, "1.000000000000")
	h.ExecTx(t,
		S(resolutionInsertSQL, exec, charge, 0.5, 0.5, 1),
		S(`INSERT INTO token_usage
		       (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		        estimated_cost_usd, execution_id, source, created_at, settled_at)
		   VALUES ('700', 'gpt-5', 'openai', 10, 5, 15, 0.5, $1, 'proxy', now(), now())`, exec))
	h.DeriveRollups(t)

	declared := func(sql string, args ...any) []Stmt {
		return []Stmt{S(`SET LOCAL tokevo.usage_maintenance = 'on'`), S(sql, args...)}
	}

	for _, mutation := range []string{
		`SET model = 'gpt-4'`,
		`SET provider = 'anthropic'`,
		`SET project_id = 'other'`,
		`SET bucket_time = bucket_time - interval '1 day'`,
	} {
		h.ExecTxExpectError(t, "a rollup bucket's identity",
			declared(`UPDATE token_usage_5min `+mutation+` WHERE user_id = '700'`)...)
	}

	h.ExecTxExpectError(t, "may only grow inside it",
		declared(`UPDATE token_usage_daily SET total_tokens = 0 WHERE user_id = '700'`)...)
	h.ExecTxExpectError(t, "may only grow inside it",
		declared(`UPDATE token_usage_daily SET estimated_cost_usd = 0 WHERE user_id = '700'`)...)

	h.ExecTxExpectError(t, "a fold must CONSERVE",
		declared(`DELETE FROM token_usage_daily WHERE user_id = '700'`)...)

	h.ExecTxExpectError(t, "re-points a row's OWNER",
		declared(`UPDATE token_usage SET id = id + 100000 WHERE execution_id = $1`, exec)...)
	h.ExecTxExpectError(t, "re-points a row's OWNER",
		declared(`UPDATE token_usage SET conversation_id = 'c-9' WHERE execution_id = $1`, exec)...)
	h.ExecTxExpectError(t, "re-points a row's OWNER",
		declared(`UPDATE token_usage SET estimated_cost_usd = 9 WHERE execution_id = $1`, exec)...)
}

func Test000077_AFoldMustConserve(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	h.Exec(t, `
		INSERT INTO token_usage
		    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		     estimated_cost_usd, execution_id, source, created_at)
		VALUES ('600', 'gpt-5', 'openai', 10, 5, 15, 0.5,
		        'aaaaaaaa-0000-4000-8000-000000000150', 'proxy', now()),
		       ('601', 'gpt-5', 'openai', 2, 1, 3, 0.25,
		        'aaaaaaaa-0000-4000-8000-000000000151', 'proxy', now())`)
	h.DeriveRollups(t)

	fold := func(setClause string) []Stmt {
		return []Stmt{
			S(`SET LOCAL tokevo.usage_maintenance = 'on'`),
			S(`UPDATE token_usage_daily dst SET ` + setClause + `
			   FROM token_usage_daily src
			   WHERE src.user_id = '600' AND dst.user_id = '601'
			     AND dst.usage_date = src.usage_date AND dst.model = src.model
			     AND dst.provider = src.provider
			     AND dst.organization_id = src.organization_id`),
			S(`DELETE FROM token_usage_daily legacy
			   USING token_usage_daily surviving
			   WHERE legacy.user_id = '600' AND surviving.user_id = '601'
			     AND legacy.usage_date = surviving.usage_date
			     AND legacy.model = surviving.model
			     AND legacy.provider = surviving.provider
			     AND legacy.organization_id = surviving.organization_id`),
		}
	}

	h.ExecTxExpectError(t, "a fold must CONSERVE", fold(`
		total_prompt_tokens = dst.total_prompt_tokens + src.total_prompt_tokens,
		total_completion_tokens = dst.total_completion_tokens + src.total_completion_tokens,
		total_tokens = dst.total_tokens + src.total_tokens,
		request_count = dst.request_count + src.request_count`)...)

	h.ExecTxExpectError(t, "a fold must CONSERVE", fold(`
		total_prompt_tokens = dst.total_prompt_tokens + src.total_prompt_tokens - 1,
		total_completion_tokens = dst.total_completion_tokens + src.total_completion_tokens,
		total_tokens = dst.total_tokens + src.total_tokens,
		request_count = dst.request_count + src.request_count,
		estimated_cost_usd = COALESCE(dst.estimated_cost_usd, 0) + COALESCE(src.estimated_cost_usd, 0)`)...)

	h.ExecTxExpectError(t, "a fold must CONSERVE",
		S(`SET LOCAL tokevo.usage_maintenance = 'on'`),
		S(`UPDATE token_usage_daily SET total_tokens = total_tokens + 1000,
		       estimated_cost_usd = COALESCE(estimated_cost_usd, 0) + 50
		   WHERE user_id = '601'`))

	h.ExecTx(t, fold(`
		total_prompt_tokens = dst.total_prompt_tokens + src.total_prompt_tokens,
		total_completion_tokens = dst.total_completion_tokens + src.total_completion_tokens,
		total_tokens = dst.total_tokens + src.total_tokens,
		request_count = dst.request_count + src.request_count,
		estimated_cost_usd = COALESCE(dst.estimated_cost_usd, 0) + COALESCE(src.estimated_cost_usd, 0)`)...)

	require.Equal(t, int64(18), h.QueryInt(t, `
		SELECT total_tokens FROM token_usage_daily WHERE user_id = '601'`))
	require.Equal(t, int64(750000), h.QueryInt(t, `
		SELECT (estimated_cost_usd * 1000000)::bigint FROM token_usage_daily
		 WHERE user_id = '601'`), "0.5 + 0.25 — the cost crosses with the counts")
	require.Equal(t, int64(0), h.QueryInt(t, `
		SELECT COUNT(*) FROM token_usage_daily WHERE user_id = '600'`))

	require.Equal(t, int64(2), h.QueryInt(t,
		`SELECT COUNT(*) FROM token_usage_rollup_folds`))
	h.ExecExpectError(t, `DELETE FROM token_usage_rollup_folds`, "append-only")
	h.ExecExpectError(t, `UPDATE token_usage_rollup_folds SET d_total = 0`, "append-only")

	h.Exec(t, `
		INSERT INTO token_usage
		    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		     estimated_cost_usd, execution_id, source, created_at)
		VALUES ('602', 'gpt-5', 'openai', 10, 5, 15, 0.5,
		        'aaaaaaaa-0000-4000-8000-000000000152', 'proxy', now())`)
	h.DeriveRollups(t)
	h.ExecTxExpectError(t, "a fold must CONSERVE",
		S(`SET LOCAL tokevo.usage_maintenance = 'on'`),
		S(`DELETE FROM token_usage_daily WHERE user_id = '602'`))
}

func Test000077_TwoIdenticalFoldsInOneTransactionAreStillAFold(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	h.Exec(t, `
		INSERT INTO token_usage
		    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		     estimated_cost_usd, execution_id, source, created_at)
		VALUES ('700', 'gpt-5', 'openai', 10, 5, 15, 0.5,
		        'aaaaaaaa-0000-4000-8000-000000000160', 'proxy', now()),
		       ('701', 'gpt-5', 'openai', 10, 5, 15, 0.5,
		        'aaaaaaaa-0000-4000-8000-000000000161', 'proxy', now()),
		       ('702', 'gpt-5', 'openai', 10, 5, 15, 0.5,
		        'aaaaaaaa-0000-4000-8000-000000000162', 'proxy', now())`)
	h.DeriveRollups(t)

	h.ExecTx(t,
		S(`SET LOCAL tokevo.usage_maintenance = 'on'`),
		S(`UPDATE token_usage_daily dst
		   SET total_prompt_tokens = dst.total_prompt_tokens + 20,
		       total_completion_tokens = dst.total_completion_tokens + 10,
		       total_tokens = dst.total_tokens + 30,
		       request_count = dst.request_count + 2,
		       estimated_cost_usd = COALESCE(dst.estimated_cost_usd, 0) + 1.0
		   WHERE dst.user_id = '702'`),
		S(`DELETE FROM token_usage_daily WHERE user_id IN ('700', '701')`))

	require.Equal(t, int64(45), h.QueryInt(t, `
		SELECT total_tokens FROM token_usage_daily WHERE user_id = '702'`),
		"15 of its own plus 15 from each duplicate")
	require.Equal(t, int64(1500000), h.QueryInt(t, `
		SELECT (estimated_cost_usd * 1000000)::bigint FROM token_usage_daily
		 WHERE user_id = '702'`))
	require.Equal(t, int64(3), h.QueryInt(t,
		`SELECT COUNT(*) FROM token_usage_rollup_folds`),
		"one growth and two removals, all on the record")

	h.Exec(t, `
		INSERT INTO token_usage
		    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		     estimated_cost_usd, execution_id, source, created_at)
		VALUES ('703', 'gpt-5', 'anthropic', 10, 5, 15, 0.5,
		        'aaaaaaaa-0000-4000-8000-000000000163', 'proxy', now()),
		       ('704', 'gpt-5', 'anthropic', 10, 5, 15, 0.5,
		        'aaaaaaaa-0000-4000-8000-000000000164', 'proxy', now()),
		       ('705', 'gpt-5', 'anthropic', 10, 5, 15, 0.5,
		        'aaaaaaaa-0000-4000-8000-000000000165', 'proxy', now())`)
	h.DeriveRollups(t)
	h.ExecTxExpectError(t, "a fold must CONSERVE",
		S(`SET LOCAL tokevo.usage_maintenance = 'on'`),
		S(`UPDATE token_usage_daily dst
		   SET total_prompt_tokens = dst.total_prompt_tokens + 20,
		       total_completion_tokens = dst.total_completion_tokens + 10,
		       total_tokens = dst.total_tokens + 29,
		       request_count = dst.request_count + 2,
		       estimated_cost_usd = COALESCE(dst.estimated_cost_usd, 0) + 1.0
		   WHERE dst.user_id = '705'`),
		S(`DELETE FROM token_usage_daily WHERE user_id IN ('703', '704')`))
}

func Test000077_ARollupBucketCannotBeFabricated(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	h.ExecExpectError(t, `
		INSERT INTO token_usage_5min
		    (bucket_time, user_id, model, provider, total_prompt_tokens,
		     total_completion_tokens, total_tokens, request_count)
		VALUES (date_trunc('hour', now()), '800', 'gpt-5', 'openai', 1, 1, 2, 1)`,
		"cannot be written directly")
	h.ExecExpectError(t, `
		INSERT INTO token_usage_daily
		    (usage_date, user_id, model, provider, total_prompt_tokens,
		     total_completion_tokens, total_tokens, request_count, estimated_cost_usd)
		VALUES (current_date, '800', 'gpt-5', 'openai', 1, 1, 2, 1, 99)`,
		"cannot be written directly")

	h.ExecTxExpectError(t, "cannot be written directly",
		S(`SET LOCAL tokevo.usage_maintenance = 'on'`),
		S(`INSERT INTO token_usage_daily
		       (usage_date, user_id, model, provider, total_prompt_tokens,
		        total_completion_tokens, total_tokens, request_count)
		   VALUES (current_date, '800', 'gpt-5', 'openai', 1, 1, 2, 1)`))

	h.Exec(t, `
		INSERT INTO token_usage
		    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		     estimated_cost_usd, execution_id, source, created_at)
		VALUES ('800', 'gpt-5', 'openai', 10, 5, 15, 0.5,
		        'aaaaaaaa-0000-4000-8000-000000000140', 'proxy', now())`)
	h.DeriveRollups(t)
	require.Equal(t, int64(1), h.QueryInt(t,
		`SELECT COUNT(*) FROM token_usage_5min WHERE user_id = '800'`))
	require.Equal(t, int64(1), h.QueryInt(t,
		`SELECT COUNT(*) FROM token_usage_daily WHERE user_id = '800'`))
}

func Test000077_AFalseSealIsRefused(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	h.ExecExpectError(t, `
		INSERT INTO token_usage
		    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		     execution_id, source, created_at, settled_at)
		VALUES ('42', 'gpt-5', 'openai', 1, 1, 2,
		        'aaaaaaaa-0000-4000-8000-000000000110', 'proxy', now(), now())`,
		"has no settlement resolution")

	h.ExecExpectError(t, `
		INSERT INTO token_usage
		    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		     source, created_at, settled_at)
		VALUES ('42', 'gpt-5', 'openai', 1, 1, 2, 'proxy', now(), now())`,
		"must carry the execution id")
}

func Test000077_ARollupBucketCannotBeMoved(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	h.Exec(t, `
		INSERT INTO token_usage
		    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
		     estimated_cost_usd, execution_id, source, created_at)
		VALUES ('42', 'gpt-5', 'openai', 10, 5, 15, 0.5,
		        'aaaaaaaa-0000-4000-8000-000000000120', 'proxy', now())`)
	h.DeriveRollups(t)

	for _, table := range []string{"token_usage_5min", "token_usage_daily"} {
		h.ExecExpectError(t,
			`UPDATE `+table+` SET user_id = '43' WHERE user_id = '42'`,
			"moving it leaves the original key missing")
		h.ExecExpectError(t,
			`UPDATE `+table+` SET model = 'gpt-4' WHERE user_id = '42'`,
			"moving it leaves the original key missing")
	}

	h.Exec(t, `
		UPDATE token_usage_5min SET estimated_cost_usd = estimated_cost_usd
		WHERE user_id = '42'`)
}

func Test000077_ADeliveredEnvelopeCannotBeInsertedBackdated(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	exec := "aaaaaaaa-0000-4000-8000-000000000130"
	charge := "bbbbbbbb-0000-4000-8000-000000000130"
	seedAttempt(t, h, exec, "CREATED", "CREDIT_AUTHORIZED", charge, "1.000000000000")
	h.Exec(t, `
		INSERT INTO billing_charge_outbox
		    (execution_id, charge_event_id, billing_subject_id, resolution, envelope,
		     fence_token, dispatched_at)
		VALUES ($1, $2, 'org_0123456789abcdef', 'CAPTURE', '{"v":1}'::jsonb, 1,
		        now() - interval '400 days')`, exec, charge)

	require.Equal(t, int64(1), h.QueryInt(t, `
		SELECT COUNT(*) FROM billing_charge_outbox
		 WHERE execution_id = $1 AND dispatched_at > now() - interval '1 minute'`, exec))
	h.ExecExpectError(t,
		`DELETE FROM billing_charge_outbox WHERE execution_id = $1`,
		"replay window", exec)
}
