package migrationtest

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"tokevo/contract/billingcontract"
)

func seedAttempt(t *testing.T, h *Harness, execID, state, kind string, chargeEvent, authorized any) {
	t.Helper()
	_, err := h.DB.Exec(`
		INSERT INTO billing_attempts
		    (execution_id, charge_event_id, billing_subject_id, credential_id,
		     admission_kind, billing_mode, activation_epoch, authorized_amount,
		     route_producer, pricing_version, settlement_policy_version, state)
		VALUES ($1, $2, 'org_0123456789abcdef', 'key_1', $3, 'ENFORCED', 1, $4,
		        'chat.completions', 'pv1', 'spv1', $5)`,
		execID, chargeEvent, kind, authorized, state)
	require.NoError(t, err)
}

func Test000060_TransitionTableMatchesTheContract(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	rows, err := h.DB.Query("SELECT from_state, to_state FROM billing_attempt_transitions")
	require.NoError(t, err)
	defer rows.Close()

	var fromDB []string
	for rows.Next() {
		var f, to string
		require.NoError(t, rows.Scan(&f, &to))
		fromDB = append(fromDB, f+"->"+to)
	}
	require.NoError(t, rows.Err())

	var fromContract []string
	for _, tr := range billingcontract.AttemptTransitions() {
		fromContract = append(fromContract, string(tr.From)+"->"+string(tr.To))
	}

	sort.Strings(fromDB)
	sort.Strings(fromContract)
	require.Equal(t, fromContract, fromDB,
		"billing_attempt_transitions has drifted from billingcontract.AttemptTransitions()")
}

func Test000060_EnforcesTheEdgeSet(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	const exec = "aaaaaaaa-0000-4000-8000-000000000001"
	seedAttempt(t, h, exec, "LIMIT_RESERVED", "CREDIT_AUTHORIZED",
		"bbbbbbbb-0000-4000-8000-000000000001", "5.0")

	step := func(to string) error {
		_, err := h.DB.Exec("UPDATE billing_attempts SET state = $1, stale_after = now() + interval '1 hour' WHERE execution_id = $2", to, exec)
		return err
	}

	require.NoError(t, step("ADMITTED"))
	require.NoError(t, step("DISPATCHING"))

	err := step("CANCELLED")
	require.Error(t, err)
	require.Contains(t, err.Error(), "illegal transition DISPATCHING -> CANCELLED")

	require.NoError(t, step("UNCERTAIN"))
	err = step("CANCELLED")
	require.Error(t, err)
	require.Contains(t, err.Error(), "illegal transition UNCERTAIN -> CANCELLED")

	require.NoError(t, step("SETTLED"))
	err = step("UNCERTAIN")
	require.Error(t, err)
	require.Contains(t, err.Error(), "terminal and immutable")
}

func Test000060_EnforcesAdmissionInvariants(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	_, err := h.DB.Exec(`
		INSERT INTO billing_attempts
		    (execution_id, billing_subject_id, credential_id, admission_kind,
		     billing_mode, activation_epoch, authorized_amount, route_producer,
		     pricing_version, settlement_policy_version, state)
		VALUES ('cccccccc-0000-4000-8000-000000000001', 'org_0123456789abcdef', 'k',
		        'CREDIT_AUTHORIZED', 'ENFORCED', 1, 1.0, 'chat.completions', 'pv', 'spv', 'CREATED')`)
	require.ErrorContains(t, err, "billing_attempts_charge_event_iff_credit_chk")

	_, err = h.DB.Exec(`
		INSERT INTO billing_attempts
		    (execution_id, charge_event_id, billing_subject_id, credential_id, admission_kind,
		     billing_mode, activation_epoch, route_producer,
		     pricing_version, settlement_policy_version, state)
		VALUES ('cccccccc-0000-4000-8000-000000000002', 'dddddddd-0000-4000-8000-000000000002',
		        'org_0123456789abcdef', 'k', 'SHADOW', 'SHADOW', 1, 'chat.completions',
		        'pv', 'spv', 'CREATED')`)
	require.ErrorContains(t, err, "billing_attempts_charge_event_iff_credit_chk")

	_, err = h.DB.Exec(`
		INSERT INTO billing_attempts
		    (execution_id, billing_subject_id, credential_id, admission_kind,
		     billing_mode, activation_epoch, route_producer,
		     pricing_version, settlement_policy_version, state)
		VALUES ('cccccccc-0000-4000-8000-000000000003', 'org_0123456789abcdef', 'k',
		        'SHADOW', 'SHADOW', 1, 'chat.completions', 'pv', 'spv', 'DISPATCHING')`)
	require.ErrorContains(t, err, "born CREATED or LIMIT_RESERVED")

	_, err = h.DB.Exec(`
		INSERT INTO billing_attempts
		    (execution_id, billing_subject_id, credential_id, admission_kind,
		     billing_mode, activation_epoch, route_producer,
		     pricing_version, settlement_policy_version, state)
		VALUES ('cccccccc-0000-4000-8000-000000000004', '42', 'k',
		        'SHADOW', 'SHADOW', 1, 'chat.completions', 'pv', 'spv', 'CREATED')`)
	require.ErrorContains(t, err, "billing_attempts_subject_shape_chk")
}

func Test000060_FenceIsMonotoneAndAdmissionFieldsAreImmutable(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	const exec = "eeeeeeee-0000-4000-8000-000000000001"
	seedAttempt(t, h, exec, "LIMIT_RESERVED", "CREDIT_AUTHORIZED",
		"ffffffff-0000-4000-8000-000000000001", nil)

	h.Exec(t, "UPDATE billing_attempts SET authorized_amount = 7.5 WHERE execution_id = $1", exec)
	_, err := h.DB.Exec("UPDATE billing_attempts SET authorized_amount = 9 WHERE execution_id = $1", exec)
	require.ErrorContains(t, err, "frozen at admission")

	h.Exec(t, "UPDATE billing_attempts SET settlement_fence_token = 4 WHERE execution_id = $1", exec)
	_, err = h.DB.Exec("UPDATE billing_attempts SET settlement_fence_token = 3 WHERE execution_id = $1", exec)
	require.ErrorContains(t, err, "must be monotone")

	_, err = h.DB.Exec("UPDATE billing_attempts SET admission_kind = 'SHADOW' WHERE execution_id = $1", exec)
	require.ErrorContains(t, err, "immutable field")
	_, err = h.DB.Exec("UPDATE billing_attempts SET billing_mode = 'SHADOW' WHERE execution_id = $1", exec)
	require.ErrorContains(t, err, "immutable field")
	_, err = h.DB.Exec("UPDATE billing_attempts SET activation_epoch = 99 WHERE execution_id = $1", exec)
	require.ErrorContains(t, err, "immutable field")
}
