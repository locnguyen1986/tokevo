package migrationtest

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	boundaryOwnerRole   = "tokevo_test_usage_maint"
	boundaryRuntimeRole = "tokevo_test_runtime"
	boundaryRuntimePw   = "tokevo_test_runtime_pw"
)

func Test000080_TheMergeProcedureDoesTheWholeFold(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)
	seedMergeableUsage(t, h)

	touched := h.QueryInt(t, fmt.Sprintf(
		`SELECT %s.merge_legacy_user_usage('11', '22')`, SchemaName))
	require.Equal(t, int64(3), touched,
		"token_usage and both rollups all had rows to move")

	require.Equal(t, int64(0), h.QueryInt(t,
		`SELECT count(*) FROM token_usage WHERE user_id = '11'`))
	require.Equal(t, int64(0), h.QueryInt(t,
		`SELECT count(*) FROM token_usage_5min WHERE user_id = '11'`))
	require.Equal(t, int64(0), h.QueryInt(t,
		`SELECT count(*) FROM token_usage_daily WHERE user_id = '11'`))

	require.Equal(t, int64(1), h.QueryInt(t,
		`SELECT count(*) FROM token_usage_5min WHERE user_id = '22'`))
	require.Equal(t, int64(30), h.QueryInt(t,
		`SELECT total_tokens FROM token_usage_5min WHERE user_id = '22'`))
	require.Equal(t, int64(2), h.QueryInt(t,
		`SELECT request_count FROM token_usage_5min WHERE user_id = '22'`))
	require.Equal(t, "0.300000000000", queryString(t, h.DB,
		`SELECT estimated_cost_usd::text FROM token_usage_5min WHERE user_id = '22'`))
	require.Equal(t, int64(30), h.QueryInt(t,
		`SELECT total_tokens FROM token_usage_daily WHERE user_id = '22'`))

	require.Equal(t, int64(4), h.QueryInt(t,
		`SELECT count(*) FROM token_usage_rollup_folds`))
}

func Test000080_TheProcedureRefusesAMergeIntoItself(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)
	h.ExecExpectError(t,
		fmt.Sprintf(`SELECT %s.merge_legacy_user_usage('7', '7')`, SchemaName),
		"a merge moves history BETWEEN accounts")
}

func Test000080_TheDeclarationNoLongerLeaksPastTheProcedure(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)
	seedMergeableUsage(t, h)

	var after string
	err := h.DB.QueryRow(fmt.Sprintf(`
		WITH merged AS (SELECT %s.merge_legacy_user_usage('11', '22'))
		SELECT COALESCE(current_setting('tokevo.usage_maintenance', true), '(unset)')
		  FROM merged`, SchemaName)).Scan(&after)
	require.NoError(t, err)
	require.NotEqual(t, "on", after,
		"the window must close with the procedure, not with the transaction")
}

func Test000080_BoundaryIsReportedNotInstalledBeforeTheDBAStep(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	require.False(t, queryBool(t, h.DB, fmt.Sprintf(
		`SELECT %s.usage_maintenance_boundary_installed()`, SchemaName)),
		"a single-role deployment has no boundary and must not claim one")

	checks := boundaryChecks(t, h.DB, "")
	require.True(t, checks["merge_procedure_installed"],
		"the procedure itself ships in the migration")
	require.False(t, checks["runtime_is_not_the_owner"],
		"in a single-role deployment the migration role owns the procedure")
	require.True(t, checks["hot_path_intact"])
}

func Test000080_TheBoundaryHoldsAgainstTheRuntimeRole(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)
	runtimeDB := installBoundary(t, h)
	seedMergeableUsage(t, h)

	q := func(s string) string { return strings.ReplaceAll(s, "{{S}}", SchemaName) }

	require.True(t, queryBool(t, h.DB, fmt.Sprintf(
		`SELECT %s.usage_maintenance_boundary_installed(%s)`,
		SchemaName, quoteLiteral(boundaryRuntimeRole))))

	for _, tc := range []struct{ name, stmt string }{
		{"re-point a rollup bucket's owner",
			`UPDATE {{S}}.token_usage_5min SET user_id = '99' WHERE user_id = '11'`},
		{"delete a rollup bucket",
			`DELETE FROM {{S}}.token_usage_5min WHERE user_id = '11'`},
		{"delete a daily bucket",
			`DELETE FROM {{S}}.token_usage_daily WHERE user_id = '11'`},
		{"grow a bucket's totals",
			`UPDATE {{S}}.token_usage_5min SET total_tokens = total_tokens + 1000 WHERE user_id = '11'`},
		{"fabricate a fold record",
			`INSERT INTO {{S}}.token_usage_rollup_folds
			     (rollup_table, bucket_key, movement, user_id, d_prompt, d_completion,
			      d_total, d_requests, d_cost)
			 VALUES ('token_usage_5min', '{}'::jsonb, 'GROWTH', '11', 0, 0, 0, 0, 0)`},
		{"delete a usage row",
			`DELETE FROM {{S}}.token_usage WHERE user_id = '11'`},
	} {
		tx, err := runtimeDB.Begin()
		require.NoError(t, err)
		_, err = tx.Exec(`SET LOCAL tokevo.usage_maintenance = 'on'`)
		require.NoError(t, err, "the runtime can still SET the flag; that is not the boundary")
		_, err = tx.Exec(q(tc.stmt))
		_ = tx.Rollback()
		require.Error(t, err, "the runtime must not be able to %s", tc.name)
		require.Contains(t, err.Error(), "permission denied",
			"%s must be refused by PRIVILEGE, not by a trigger a role that owns the "+
				"table could drop", tc.name)
	}

	tx, err := runtimeDB.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`SET LOCAL tokevo.usage_maintenance = 'on'`)
	require.NoError(t, err)
	var declared bool
	require.NoError(t, tx.QueryRow(q(`SELECT {{S}}.usage_maintenance_declared()`)).Scan(&declared))
	require.False(t, declared,
		"the declaration must be an owner-context proof, not a bearer flag")
	require.NoError(t, tx.Rollback())

	_, err = runtimeDB.Exec(q(`
		CREATE OR REPLACE FUNCTION {{S}}.usage_maintenance_declared() RETURNS boolean
		    LANGUAGE sql AS $$ SELECT true $$`))
	require.Error(t, err, "a guard the runtime can redefine is not a guard")
	require.Contains(t, err.Error(), "permission denied for schema")

	_, err = runtimeDB.Exec(q(`
		CREATE FUNCTION {{S}}.correct_token_usage_rollups(probe text) RETURNS void
		    LANGUAGE sql AS $$ SELECT NULL::void $$`))
	require.Error(t, err, "an overload of a guard is a guard the runtime wrote")

	_, err = runtimeDB.Exec(q(`
		SELECT {{S}}.record_usage_batch($1::jsonb)`),
		`[{"user_id":"22","model":"m","provider":"p","prompt_tokens":5,`+
			`"completion_tokens":5,"total_tokens":10,"estimated_cost_usd":"0.25",`+
			`"source":"proxy","created_at":"2026-03-01T00:02:00Z"}]`)
	require.NoError(t, err, "the runtime still records usage on the request path")
	require.Equal(t, int64(1), h.QueryInt(t, `
		SELECT count(*) FROM token_usage_5min
		 WHERE user_id = '22' AND bucket_time = TIMESTAMPTZ '2026-03-01 00:00:00+00'`),
		"the derivation runs as the OWNER now; the rollup must still be maintained")

	_, err = runtimeDB.Exec(q(`
		UPDATE {{S}}.token_usage_5min SET total_tokens = total_tokens + 1000
		 WHERE user_id = '22'`))
	require.Error(t, err,
		"EXECUTE on the procedure must not carry DML on the tables it writes")

	_, err = runtimeDB.Exec(q(`
		UPDATE {{S}}.token_usage SET estimated_cost_usd = 0.25, settled_at = NULL
		 WHERE user_id = '22' AND settled_at IS NULL`))
	require.NoError(t, err, "the runtime still UPDATEs usage to seal a settlement")

	var touched int64
	require.NoError(t, runtimeDB.QueryRow(
		q(`SELECT {{S}}.merge_legacy_user_usage('11', '22')`)).Scan(&touched))
	require.Equal(t, int64(3), touched)
	require.Equal(t, int64(0), h.QueryInt(t,
		`SELECT count(*) FROM token_usage_5min WHERE user_id = '11'`))
}

func Test000080_InstallRefusesAnOwnerTheRuntimeCanAssume(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)
	requireRoleCreation(t, h)
	createBoundaryRoles(t, h)

	h.Exec(t, fmt.Sprintf(`GRANT %s TO %s`, boundaryOwnerRole, boundaryRuntimeRole))
	h.ExecExpectError(t, fmt.Sprintf(
		`SELECT %s.install_usage_maintenance_boundary(%s, %s)`,
		SchemaName, quoteLiteral(boundaryOwnerRole), quoteLiteral(boundaryRuntimeRole)),
		"can SET ROLE to it")

	h.Exec(t, fmt.Sprintf(`ALTER ROLE %s NOINHERIT`, boundaryRuntimeRole))
	h.ExecExpectError(t, fmt.Sprintf(
		`SELECT %s.install_usage_maintenance_boundary(%s, %s)`,
		SchemaName, quoteLiteral(boundaryOwnerRole), quoteLiteral(boundaryRuntimeRole)),
		"can SET ROLE to it")
	h.Exec(t, fmt.Sprintf(`ALTER ROLE %s INHERIT`, boundaryRuntimeRole))
	h.Exec(t, fmt.Sprintf(`REVOKE %s FROM %s`, boundaryOwnerRole, boundaryRuntimeRole))

	h.Exec(t, fmt.Sprintf(`ALTER ROLE %s SUPERUSER`, boundaryRuntimeRole))
	h.ExecExpectError(t, fmt.Sprintf(
		`SELECT %s.install_usage_maintenance_boundary(%s, %s)`,
		SchemaName, quoteLiteral(boundaryOwnerRole), quoteLiteral(boundaryRuntimeRole)),
		"SUPERUSER")
	h.Exec(t, fmt.Sprintf(`ALTER ROLE %s NOSUPERUSER`, boundaryRuntimeRole))

	h.Exec(t, fmt.Sprintf(`ALTER ROLE %s CREATEROLE`, boundaryRuntimeRole))
	h.ExecExpectError(t, fmt.Sprintf(
		`SELECT %s.install_usage_maintenance_boundary(%s, %s)`,
		SchemaName, quoteLiteral(boundaryOwnerRole), quoteLiteral(boundaryRuntimeRole)),
		"CREATEROLE")
	h.Exec(t, fmt.Sprintf(`ALTER ROLE %s NOCREATEROLE`, boundaryRuntimeRole))

	h.ExecExpectError(t, fmt.Sprintf(
		`SELECT %s.install_usage_maintenance_boundary(%s, %s)`,
		SchemaName, quoteLiteral(boundaryOwnerRole), quoteLiteral(boundaryOwnerRole)),
		"cannot be the same role")

	h.ExecExpectError(t, fmt.Sprintf(
		`SELECT %s.install_usage_maintenance_boundary('no_such_role_here', %s)`,
		SchemaName, quoteLiteral(boundaryRuntimeRole)),
		"does not exist")
}

func Test000080_AColumnGrantIsNotATableGrantAndIsRevokedAnyway(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)
	requireRoleCreation(t, h)
	createBoundaryRoles(t, h)

	h.Exec(t, fmt.Sprintf(`REVOKE CREATE ON SCHEMA %s FROM %s`,
		SchemaName, boundaryRuntimeRole))

	h.Exec(t, fmt.Sprintf(`REVOKE ALL ON TABLE %s.token_usage_5min FROM %s`,
		SchemaName, boundaryRuntimeRole))
	h.Exec(t, fmt.Sprintf(`GRANT UPDATE (user_id) ON %s.token_usage_5min TO %s`,
		SchemaName, boundaryRuntimeRole))

	require.False(t, queryBool(t, h.DB, fmt.Sprintf(
		`SELECT has_table_privilege(%s, '%s.token_usage_5min', 'UPDATE')`,
		quoteLiteral(boundaryRuntimeRole), SchemaName)),
		"a column grant is invisible to has_table_privilege")
	require.True(t, queryBool(t, h.DB, fmt.Sprintf(
		`SELECT has_any_column_privilege(%s, '%s.token_usage_5min', 'UPDATE')`,
		quoteLiteral(boundaryRuntimeRole), SchemaName)),
		"…and visible to has_any_column_privilege, which is why the report uses it")

	h.Exec(t, fmt.Sprintf(`SELECT %s.install_usage_maintenance_boundary(%s, %s)`,
		SchemaName, quoteLiteral(boundaryOwnerRole), quoteLiteral(boundaryRuntimeRole)))

	require.False(t, queryBool(t, h.DB, fmt.Sprintf(
		`SELECT has_any_column_privilege(%s, '%s.token_usage_5min', 'UPDATE')`,
		quoteLiteral(boundaryRuntimeRole), SchemaName)),
		"the installer must revoke column grants, not only the table ACL")
	require.False(t, queryBool(t, h.DB, fmt.Sprintf(
		`SELECT has_any_column_privilege(%s, '%s.token_usage_rollup_folds', 'INSERT')`,
		quoteLiteral(boundaryRuntimeRole), SchemaName)))
	require.True(t, queryBool(t, h.DB, fmt.Sprintf(
		`SELECT %s.usage_maintenance_boundary_installed(%s)`,
		SchemaName, quoteLiteral(boundaryRuntimeRole))))

	for _, verb := range []string{"SELECT", "INSERT", "UPDATE"} {
		require.True(t, queryBool(t, h.DB, fmt.Sprintf(
			`SELECT has_table_privilege(%s, '%s.token_usage', %s)`,
			quoteLiteral(boundaryRuntimeRole), SchemaName, quoteLiteral(verb))),
			"token_usage must keep %s; a comma list here would answer ANY and hide "+
				"the loss of one of the three", verb)
	}

	h.Exec(t, fmt.Sprintf(`GRANT UPDATE (user_id) ON %s.token_usage_5min TO %s`,
		SchemaName, boundaryRuntimeRole))
	require.False(t, queryBool(t, h.DB, fmt.Sprintf(
		`SELECT %s.usage_maintenance_boundary_installed(%s)`,
		SchemaName, quoteLiteral(boundaryRuntimeRole))),
		"a column grant added after installation must take the deploy gate false")
	checks := boundaryChecks(t, h.DB, boundaryRuntimeRole)
	require.Contains(t, checks, "runtime_holds_no_maintenance",
		"the report must emit the maintenance check this assertion rests on")
	require.False(t, checks["runtime_holds_no_maintenance"],
		"and it must be THAT check that fails, not some other one")
}

func Test000080_InstallRefusesARouteThroughAnAssumableRole(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)
	requireRoleCreation(t, h)
	createBoundaryRoles(t, h)
	h.Exec(t, fmt.Sprintf(`REVOKE CREATE ON SCHEMA %s FROM %s`,
		SchemaName, boundaryRuntimeRole))

	const escalator = "tokevo_test_escalator"
	drop := func() {
		_, _ = h.DB.Exec(`REASSIGN OWNED BY ` + escalator + ` TO CURRENT_USER`)
		_, _ = h.DB.Exec(`DROP OWNED BY ` + escalator + ` CASCADE`)
		_, _ = h.DB.Exec(`DROP ROLE IF EXISTS ` + escalator)
	}
	drop()
	t.Cleanup(drop)

	for _, tc := range []struct{ name, create, want string }{
		{"a superuser it can become", "SUPERUSER NOLOGIN", "SUPERUSER"},
		{"a role that can create roles", "CREATEROLE NOLOGIN", "CREATEROLE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			drop()
			h.Exec(t, fmt.Sprintf(`CREATE ROLE %s %s`, escalator, tc.create))
			if _, err := h.DB.Exec(fmt.Sprintf(
				`GRANT %s TO %s WITH INHERIT FALSE, SET TRUE`,
				escalator, boundaryRuntimeRole)); err != nil {
				t.Skipf("per-membership INHERIT/SET options need PostgreSQL 16+: %v", err)
			}

			require.False(t, queryBool(t, h.DB, fmt.Sprintf(
				`SELECT pg_has_role(%s, %s, 'USAGE')`,
				quoteLiteral(boundaryRuntimeRole), quoteLiteral(escalator))),
				"precondition: nothing is INHERITED, which is what hid this")
			require.True(t, queryBool(t, h.DB, fmt.Sprintf(
				`SELECT pg_has_role(%s, %s, 'MEMBER')`,
				quoteLiteral(boundaryRuntimeRole), quoteLiteral(escalator))),
				"…and MEMBER is what sees it")

			h.ExecExpectError(t, fmt.Sprintf(
				`SELECT %s.install_usage_maintenance_boundary(%s, %s)`,
				SchemaName, quoteLiteral(boundaryOwnerRole), quoteLiteral(boundaryRuntimeRole)),
				"can SET ROLE into a role that still holds the maintenance")
			require.Contains(t,
				queryString(t, h.DB, fmt.Sprintf(
					`SELECT detail FROM %s.usage_maintenance_boundary(%s)
					  WHERE check_name = 'no_assumable_role_holds_maintenance'`,
					SchemaName, quoteLiteral(boundaryRuntimeRole))),
				tc.want, "and the report has to name what the assumable role holds")
		})
	}

	drop()
	h.Exec(t, fmt.Sprintf(`CREATE ROLE %s NOLOGIN`, escalator))
	h.Exec(t, fmt.Sprintf(`GRANT %s TO %s`, escalator, boundaryRuntimeRole))
	h.Exec(t, fmt.Sprintf(`SELECT %s.install_usage_maintenance_boundary(%s, %s)`,
		SchemaName, quoteLiteral(boundaryOwnerRole), quoteLiteral(boundaryRuntimeRole)))
	require.True(t, queryBool(t, h.DB, fmt.Sprintf(
		`SELECT %s.usage_maintenance_boundary_installed(%s)`,
		SchemaName, quoteLiteral(boundaryRuntimeRole))))
}

func Test000080_InstallRefusesASchemaTheRuntimeCanWrite(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)
	requireRoleCreation(t, h)
	createBoundaryRoles(t, h)

	h.ExecExpectError(t, fmt.Sprintf(
		`SELECT %s.install_usage_maintenance_boundary(%s, %s)`,
		SchemaName, quoteLiteral(boundaryOwnerRole), quoteLiteral(boundaryRuntimeRole)),
		"holds CREATE on schema")

	h.Exec(t, fmt.Sprintf(`REVOKE CREATE ON SCHEMA %s FROM %s`,
		SchemaName, boundaryRuntimeRole))

	h.Exec(t, fmt.Sprintf(`ALTER SCHEMA %s OWNER TO %s`, SchemaName, boundaryRuntimeRole))
	h.ExecExpectError(t, fmt.Sprintf(
		`SELECT %s.install_usage_maintenance_boundary(%s, %s)`,
		SchemaName, quoteLiteral(boundaryOwnerRole), quoteLiteral(boundaryRuntimeRole)),
		"OWNS schema")
	h.Exec(t, fmt.Sprintf(`ALTER SCHEMA %s OWNER TO CURRENT_USER`, SchemaName))
	h.Exec(t, fmt.Sprintf(`REVOKE CREATE ON SCHEMA %s FROM %s`,
		SchemaName, boundaryRuntimeRole))

	h.Exec(t, fmt.Sprintf(`SELECT %s.install_usage_maintenance_boundary(%s, %s)`,
		SchemaName, quoteLiteral(boundaryOwnerRole), quoteLiteral(boundaryRuntimeRole)))
}

func Test000080_InstallRefusesAGuardOverloadItDidNotWrite(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)
	requireRoleCreation(t, h)
	createBoundaryRoles(t, h)

	h.Exec(t, fmt.Sprintf(`
		CREATE FUNCTION %s.correct_token_usage_rollups(probe text) RETURNS void
		    LANGUAGE sql AS 'SELECT NULL::void'`, SchemaName))
	h.Exec(t, fmt.Sprintf(`REVOKE CREATE ON SCHEMA %s FROM %s`,
		SchemaName, boundaryRuntimeRole))

	h.ExecExpectError(t, fmt.Sprintf(
		`SELECT %s.install_usage_maintenance_boundary(%s, %s)`,
		SchemaName, quoteLiteral(boundaryOwnerRole), quoteLiteral(boundaryRuntimeRole)),
		"unexpected overloads of guard functions")

	require.False(t, boundaryChecks(t, h.DB, boundaryRuntimeRole)["no_unexpected_guard_overloads"])

	h.Exec(t, fmt.Sprintf(`DROP FUNCTION %s.correct_token_usage_rollups(text)`, SchemaName))
	h.Exec(t, fmt.Sprintf(`SELECT %s.install_usage_maintenance_boundary(%s, %s)`,
		SchemaName, quoteLiteral(boundaryOwnerRole), quoteLiteral(boundaryRuntimeRole)))
	require.True(t, queryBool(t, h.DB, fmt.Sprintf(
		`SELECT %s.usage_maintenance_boundary_installed(%s)`,
		SchemaName, quoteLiteral(boundaryRuntimeRole))))
}

func Test000080_ADisabledOrDroppedGuardTriggerFailsTheGate(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)
	installBoundary(t, h)

	h.Exec(t, fmt.Sprintf(
		`ALTER TABLE %s.token_usage_5min DISABLE TRIGGER trg_token_usage_5min_no_delete`,
		SchemaName))
	require.False(t, queryBool(t, h.DB, fmt.Sprintf(
		`SELECT %s.usage_maintenance_boundary_installed(%s)`,
		SchemaName, quoteLiteral(boundaryRuntimeRole))))
	require.False(t, boundaryChecks(t, h.DB, boundaryRuntimeRole)["usage_guard_triggers_intact"])

	h.Exec(t, fmt.Sprintf(
		`ALTER TABLE %s.token_usage_5min ENABLE TRIGGER trg_token_usage_5min_no_delete`,
		SchemaName))
	require.False(t, queryBool(t, h.DB, fmt.Sprintf(
		`SELECT %s.usage_maintenance_boundary_installed(%s)`,
		SchemaName, quoteLiteral(boundaryRuntimeRole))),
		"a guard re-enabled as ORDINARY is still session_replication_role's to switch off")

	h.Exec(t, fmt.Sprintf(
		`ALTER TABLE %s.token_usage_5min ENABLE ALWAYS TRIGGER trg_token_usage_5min_no_delete`,
		SchemaName))
	require.True(t, queryBool(t, h.DB, fmt.Sprintf(
		`SELECT %s.usage_maintenance_boundary_installed(%s)`,
		SchemaName, quoteLiteral(boundaryRuntimeRole))))

	h.Exec(t, fmt.Sprintf(
		`DROP TRIGGER trg_token_usage_5min_no_delete ON %s.token_usage_5min`, SchemaName))
	h.Exec(t, fmt.Sprintf(`
		CREATE TRIGGER trg_token_usage_5min_no_delete
		    AFTER INSERT ON %s.token_usage_5min
		    FOR EACH ROW WHEN (false)
		    EXECUTE FUNCTION %s.token_usage_rollup_no_delete()`, SchemaName, SchemaName))
	require.False(t, boundaryChecks(t, h.DB, boundaryRuntimeRole)["usage_guard_triggers_intact"],
		"an AFTER INSERT WHEN (false) trigger of the right name and function is "+
			"not the guard it is impersonating")

	h.Exec(t, fmt.Sprintf(
		`DROP TRIGGER trg_token_usage_5min_no_delete ON %s.token_usage_5min`, SchemaName))
	require.True(t, h.QueryInt(t, `
		SELECT count(*) FROM pg_trigger
		 WHERE tgname = 'trg_token_usage_daily_no_delete'`) > 0,
		"precondition: the same guard function still guards the daily aggregate")
	require.False(t, boundaryChecks(t, h.DB, boundaryRuntimeRole)["usage_guard_triggers_intact"])
}

func Test000080_AnExtraTriggerOnTheUsageTablesFailsTheGate(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)
	installBoundary(t, h)

	h.Exec(t, fmt.Sprintf(`
		CREATE FUNCTION %s.d2_probe_trigger() RETURNS trigger
		    LANGUAGE plpgsql AS 'BEGIN RETURN NEW; END'`, SchemaName))
	h.Exec(t, fmt.Sprintf(`
		CREATE TRIGGER d2_probe AFTER INSERT ON %s.token_usage_5min
		    FOR EACH ROW EXECUTE FUNCTION %s.d2_probe_trigger()`, SchemaName, SchemaName))

	require.False(t, queryBool(t, h.DB, fmt.Sprintf(
		`SELECT %s.usage_maintenance_boundary_installed(%s)`,
		SchemaName, quoteLiteral(boundaryRuntimeRole))))
	require.False(t, boundaryChecks(t, h.DB, boundaryRuntimeRole)["no_unexpected_usage_triggers"],
		"a trigger nobody expected on a protected table runs as the owner")

	h.Exec(t, fmt.Sprintf(`DROP TRIGGER d2_probe ON %s.token_usage_5min`, SchemaName))
	require.True(t, queryBool(t, h.DB, fmt.Sprintf(
		`SELECT %s.usage_maintenance_boundary_installed(%s)`,
		SchemaName, quoteLiteral(boundaryRuntimeRole))))
}

func Test000080_AnAllowedTriggerNameCallingAnotherFunctionFailsTheGate(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)
	installBoundary(t, h)
	require.True(t, boundaryChecks(t, h.DB, boundaryRuntimeRole)["no_unexpected_usage_triggers"],
		"the schema's own triggers are expected on token_usage")

	h.Exec(t, fmt.Sprintf(`
		CREATE FUNCTION %s.lookalike_trigger() RETURNS trigger
		    LANGUAGE plpgsql AS 'BEGIN RETURN NEW; END'`, SchemaName))
	h.Exec(t, fmt.Sprintf(`DROP TRIGGER token_usage_link_run ON %s.token_usage`, SchemaName))
	h.Exec(t, fmt.Sprintf(`
		CREATE TRIGGER token_usage_link_run AFTER INSERT ON %s.token_usage
		    FOR EACH ROW EXECUTE FUNCTION %s.lookalike_trigger()`, SchemaName, SchemaName))

	require.False(t, boundaryChecks(t, h.DB, boundaryRuntimeRole)["no_unexpected_usage_triggers"],
		"an allowed trigger name does not excuse a different function")
}

func Test000080_TheTriggerInventoryMatchesTheCatalog(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	mismatched := h.QueryInt(t, fmt.Sprintf(`
		SELECT count(*)
		  FROM unnest(%s.usage_maintenance_guard_triggers()) AS e(binding)
		  JOIN pg_class c ON c.relname = split_part(e.binding, ':', 1)
		  JOIN pg_namespace n ON n.oid = c.relnamespace AND n.nspname = $1
		  JOIN pg_trigger t ON t.tgrelid = c.oid AND t.tgname = split_part(e.binding, ':', 2)
		 WHERE t.tgtype <> split_part(e.binding, ':', 4)::int2`, SchemaName), SchemaName)
	require.Equal(t, int64(0), mismatched,
		"every expected tgtype must match what 000025/000045/000066 actually created")

	resolved := h.QueryInt(t, fmt.Sprintf(`
		SELECT count(*)
		  FROM unnest(%s.usage_maintenance_guard_triggers()) AS e(binding)
		  JOIN pg_class c ON c.relname = split_part(e.binding, ':', 1)
		  JOIN pg_namespace n ON n.oid = c.relnamespace AND n.nspname = $1
		  JOIN pg_trigger t ON t.tgrelid = c.oid AND t.tgname = split_part(e.binding, ':', 2)`,
		SchemaName), SchemaName)
	expected := h.QueryInt(t, fmt.Sprintf(
		`SELECT cardinality(%s.usage_maintenance_guard_triggers())`, SchemaName))
	require.Equal(t, expected, resolved,
		"every binding in the inventory must resolve to a trigger that exists")
}

func Test000080_AShadowedCatalogFunctionCannotReopenTheWindow(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	conn, err := h.DB.Conn(context.Background())
	require.NoError(t, err)
	defer conn.Close()
	ctx := context.Background()

	_, err = conn.ExecContext(ctx, `SET search_path = pg_temp, `+SchemaName+`, pg_catalog`)
	require.NoError(t, err)
	_, err = conn.ExecContext(ctx, `
		CREATE FUNCTION pg_temp.pg_get_userbyid(oid) RETURNS name
		    LANGUAGE sql AS 'SELECT current_user'`)
	require.NoError(t, err, "the attacker's half must succeed; pg_temp is writable by anyone")

	_, err = conn.ExecContext(ctx, `SET LOCAL tokevo.usage_maintenance = 'on'`)
	require.NoError(t, err)

	var owner string
	require.NoError(t, conn.QueryRowContext(ctx,
		`SELECT `+SchemaName+`.usage_maintenance_owner()`).Scan(&owner))
	require.NotEqual(t, "unknown (OID=0)", owner)
	require.Equal(t, currentUser(t, h), owner,
		"the owner must come from the catalog, not from anything this session installed")

	unpinned := h.QueryInt(t, fmt.Sprintf(`
		SELECT count(*)
		  FROM unnest(%s.usage_maintenance_guard_functions()) AS g(sig)
		  JOIN pg_proc p ON p.oid = %s.usage_maintenance_guard_oid(g.sig)
		 WHERE p.proconfig IS NULL
		    OR NOT 'search_path=pg_catalog, pg_temp' = ANY (p.proconfig)`,
		SchemaName, SchemaName))
	require.Equal(t, int64(0), unpinned,
		"a guard without a pinned search_path resolves its unqualified pg_catalog "+
			"calls through whatever the caller set")
}

func Test000080_EnableAlwaysDoesNotDisarmTheDeferredConstraintTrigger(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)
	installBoundary(t, h)

	var enabled string
	var isConstraint, deferrable, initDeferred bool
	require.NoError(t, h.DB.QueryRow(`
		SELECT t.tgenabled, t.tgconstraint <> 0, t.tgdeferrable, t.tginitdeferred
		  FROM pg_trigger t
		  JOIN pg_class c ON c.oid = t.tgrelid
		  JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = $1 AND t.tgname = 'trg_token_usage_rollup_fold_conserves'`,
		SchemaName).Scan(&enabled, &isConstraint, &deferrable, &initDeferred))
	require.Equal(t, "A", enabled, "the installer must have made it ALWAYS")
	require.True(t, isConstraint, "and it must still be a CONSTRAINT trigger")
	require.True(t, deferrable && initDeferred, "with its deferral intact")

	h.ExecTxExpectError(t, "a fold must CONSERVE",
		S(fmt.Sprintf(`SET LOCAL search_path TO %s`, SchemaName)),
		S(fmt.Sprintf(`
			INSERT INTO %s.token_usage_rollup_folds
			    (rollup_table, bucket_key, movement, user_id,
			     d_prompt, d_completion, d_total, d_requests, d_cost)
			VALUES ('token_usage_5min', '{"period":"x"}'::jsonb, 'REMOVAL', '11',
			        1, 1, 2, 1, 0.5)`, SchemaName)))
}

func Test000080_UninstallGivesTheUsageRecordBack(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)
	runtimeDB := installBoundary(t, h)

	_, err := runtimeDB.Exec(fmt.Sprintf(
		`ALTER TABLE %s.token_usage ADD COLUMN d2_probe integer`, SchemaName))
	require.Error(t, err, "the boundary is what makes this fail")

	h.Exec(t, fmt.Sprintf(`SELECT %s.uninstall_usage_maintenance_boundary(%s, %s)`,
		SchemaName, quoteLiteral(boundaryOwnerRole), quoteLiteral(boundaryRuntimeRole)))
	require.False(t, queryBool(t, h.DB, fmt.Sprintf(
		`SELECT %s.usage_maintenance_boundary_installed(%s)`,
		SchemaName, quoteLiteral(boundaryRuntimeRole))))

	_, err = runtimeDB.Exec(fmt.Sprintf(
		`ALTER TABLE %s.token_usage ADD COLUMN d2_probe integer`, SchemaName))
	require.NoError(t, err, "the migration window needs the runtime to own the table again")

	h.Exec(t, fmt.Sprintf(`ALTER TABLE %s.token_usage DROP COLUMN d2_probe`, SchemaName))
	h.Exec(t, fmt.Sprintf(`REVOKE CREATE ON SCHEMA %s FROM %s`,
		SchemaName, boundaryRuntimeRole))
	h.Exec(t, fmt.Sprintf(`SELECT %s.install_usage_maintenance_boundary(%s, %s)`,
		SchemaName, quoteLiteral(boundaryOwnerRole), quoteLiteral(boundaryRuntimeRole)))
	require.True(t, queryBool(t, h.DB, fmt.Sprintf(
		`SELECT %s.usage_maintenance_boundary_installed(%s)`,
		SchemaName, quoteLiteral(boundaryRuntimeRole))),
		"and re-installing it has to be the same one call")
}

func seedMergeableUsage(t *testing.T, h *Harness) {
	t.Helper()
	for _, user := range []string{"11", "22"} {
		h.Exec(t, `
			INSERT INTO token_usage
			    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
			     estimated_cost_usd, execution_id, source, created_at)
			VALUES ($1, 'm', 'p', 10, 5, 15, 0.15, gen_random_uuid(), 'proxy',
			        TIMESTAMPTZ '2026-02-01 09:01:00+00')`, user)
	}
	h.DeriveRollups(t)
	require.Equal(t, int64(2), h.QueryInt(t, `SELECT count(*) FROM token_usage_5min`),
		"one bucket per owner, derived the way the batch writer derives them; "+
			"the merge folds them")
}

func requireRoleCreation(t *testing.T, h *Harness) {
	t.Helper()
	var can bool
	err := h.DB.QueryRow(`
		SELECT rolsuper OR rolcreaterole FROM pg_roles WHERE rolname = current_user`).Scan(&can)
	if err != nil || !can {
		t.Skipf("%s connects as a role that cannot CREATE ROLE; "+
			"the permission boundary needs two real roles", DSNEnv)
	}
}

func createBoundaryRoles(t *testing.T, h *Harness) {
	t.Helper()
	drop := func() {
		for _, r := range []string{boundaryRuntimeRole, boundaryOwnerRole} {
			_, _ = h.DB.Exec(fmt.Sprintf(`REASSIGN OWNED BY %s TO CURRENT_USER`, r))
			_, _ = h.DB.Exec(fmt.Sprintf(`DROP OWNED BY %s CASCADE`, r))
			_, _ = h.DB.Exec(fmt.Sprintf(`DROP ROLE IF EXISTS %s`, r))
		}
	}
	drop()
	t.Cleanup(drop)

	h.Exec(t, fmt.Sprintf(`CREATE ROLE %s NOLOGIN`, boundaryOwnerRole))
	h.Exec(t, fmt.Sprintf(`CREATE ROLE %s LOGIN PASSWORD %s`,
		boundaryRuntimeRole, quoteLiteral(boundaryRuntimePw)))
	h.Exec(t, fmt.Sprintf(`GRANT USAGE, CREATE ON SCHEMA %s TO %s`,
		SchemaName, boundaryRuntimeRole))
	h.Exec(t, fmt.Sprintf(`GRANT USAGE ON SCHEMA %s TO %s`, SchemaName, boundaryOwnerRole))
	h.Exec(t, fmt.Sprintf(`GRANT ALL ON ALL TABLES IN SCHEMA %s TO %s`, SchemaName, boundaryOwnerRole))
	h.Exec(t, fmt.Sprintf(`GRANT ALL ON ALL TABLES IN SCHEMA %s TO %s`,
		SchemaName, boundaryRuntimeRole))
	h.Exec(t, fmt.Sprintf(`GRANT ALL ON ALL SEQUENCES IN SCHEMA %s TO %s`,
		SchemaName, boundaryRuntimeRole))
}

func installBoundary(t *testing.T, h *Harness) *sql.DB {
	t.Helper()
	requireRoleCreation(t, h)
	createBoundaryRoles(t, h)
	h.Exec(t, fmt.Sprintf(`REVOKE CREATE ON SCHEMA %s FROM %s`,
		SchemaName, boundaryRuntimeRole))

	h.Exec(t, fmt.Sprintf(`SELECT %s.install_usage_maintenance_boundary(%s, %s)`,
		SchemaName, quoteLiteral(boundaryOwnerRole), quoteLiteral(boundaryRuntimeRole)))

	dsn, err := runtimeDSN(SkipIfNoDSN(t))
	if err != nil {
		t.Skipf("cannot derive a runtime-role DSN from %s: %v", DSNEnv, err)
	}
	bound, err := runtimeSearchPath(dsn)
	require.NoError(t, err)
	db, err := sql.Open("postgres", bound)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Ping(); err != nil {
		t.Skipf("cannot connect as %s (%v); the boundary test needs password auth",
			boundaryRuntimeRole, err)
	}
	return db
}

func runtimeDSN(dsn string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(dsn))
	if err != nil {
		return "", err
	}
	if u.Scheme != "postgres" && u.Scheme != "postgresql" {
		return "", fmt.Errorf("%q is not a postgres:// URL", u.Scheme)
	}
	u.User = url.UserPassword(boundaryRuntimeRole, boundaryRuntimePw)
	return u.String(), nil
}

func runtimeSearchPath(dsn string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("options", `-c search_path="`+SchemaName+`",public`)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func boundaryChecks(t *testing.T, db *sql.DB, runtimeRole string) map[string]bool {
	t.Helper()
	arg := "NULL"
	if runtimeRole != "" {
		arg = quoteLiteral(runtimeRole)
	}
	rows, err := db.Query(fmt.Sprintf(
		`SELECT check_name, holds FROM %s.usage_maintenance_boundary(%s)`, SchemaName, arg))
	require.NoError(t, err)
	defer rows.Close()

	out := map[string]bool{}
	for rows.Next() {
		var name string
		var holds bool
		require.NoError(t, rows.Scan(&name, &holds))
		out[name] = holds
	}
	require.NoError(t, rows.Err())
	return out
}

func queryBool(t *testing.T, db *sql.DB, q string) bool {
	t.Helper()
	var b bool
	require.NoError(t, db.QueryRow(q).Scan(&b))
	return b
}

func queryString(t *testing.T, db *sql.DB, q string) string {
	t.Helper()
	var s string
	require.NoError(t, db.QueryRow(q).Scan(&s))
	return s
}

func quoteLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func currentUser(t *testing.T, h *Harness) string {
	t.Helper()
	return queryString(t, h.DB, `SELECT current_user`)
}

func Test000080_TheMergeFoldMatchesTheFullRollupKey(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	const bucket = `TIMESTAMPTZ '2026-04-01 00:00:00+00'`
	const keyA = "11111111-1111-4111-8111-111111111111"
	const keyB = "22222222-2222-4222-8222-222222222222"
	seed := func(user, key string, tokens int) {
		h.Exec(t, `
			INSERT INTO token_usage
			    (user_id, model, provider, prompt_tokens, completion_tokens, total_tokens,
			     estimated_cost_usd, execution_id, api_key_id, source, created_at)
			VALUES ($1, 'm', 'p', $3, 0, $3, 0.10, gen_random_uuid(), $2::uuid, 'proxy',
			        `+bucket+`)`, user, key, tokens)
	}
	seed("legacy1", keyA, 10)
	seed("legacy1", keyB, 7)
	seed("surv1", keyA, 3)
	h.DeriveRollups(t)

	before := h.QueryInt(t, `
		SELECT COALESCE(SUM(total_tokens), 0) FROM token_usage_5min
		 WHERE user_id IN ('legacy1', 'surv1')`)
	require.Equal(t, int64(20), before, "the seed is 10 + 7 + 3")

	h.Exec(t, `SELECT merge_legacy_user_usage('legacy1', 'surv1')`)

	after := h.QueryInt(t, `
		SELECT COALESCE(SUM(total_tokens), 0) FROM token_usage_5min
		 WHERE user_id = 'surv1'`)
	require.Equal(t, before, after,
		"a merge MOVES usage and must not lose any: a fold matching on fewer "+
			"columns than the rollup's unique key sums one colliding row into the "+
			"destination and deletes the rest")
	require.Equal(t, int64(0), h.QueryInt(t, `
		SELECT count(*) FROM token_usage_5min WHERE user_id = 'legacy1'`),
		"and the legacy owner must be gone from the rollup entirely")
}
