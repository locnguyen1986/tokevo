# tokevo-services/services/core/internal/infra/database/repository/insights/insightsummaryrepo: tests

## claims_pg_test.go

### `TestDurableSummaryClaimsPostgres`

This suite resets the standard migration-test schema. It must run serially, on an explicitly disposable TOKEVO_TEST_DATABASE_URL, never a restored DB.

- `tx, err := h.DB.BeginTx(ctx, nil)`: A model could block now, but neither the session nor claim stays locked.
- `` h.Exec(t, `UPDATE insights_summary_claims SET claimed_at=clock_timestamp()-interval '4 minutes 30 seconds', ``: Shift a live acquisition close to its absolute deadline, without sleeps.
- `` h.Exec(t, `UPDATE insights_summary_claims SET next_attempt_at=clock_timestamp()+interval '1 hour' WHERE own... ``: Isolate eligibility from the previous subtests without removing their data.

### `TestDurableSummaryClaimValidation`

- `repo := insightsummaryrepo.NewRepository(nil)`: Invalid input is rejected before needing a database connection.

## request_prompts_pg_test.go

### `TestRequestPromptAdoptionPostgres`

Staged request prompts wait for their session row, are adopted once into the captures the summariser reads, stay as the replay ledger so a resent turn is never adopted twice, raise a summarised session's pending count, and are swept with the captures. Resets the standard migration-test schema: serial, on a disposable TOKEVO_TEST_DATABASE_URL only.

- `` h.Exec(t, `DELETE FROM client_prompt_captures WHERE session_row_id=$1`, built) ``: Summarised and consumed, then the agent resends the same turn: the ledger keeps it from being summarised a second time.
- `` h.Exec(t, `INSERT INTO client_session_summaries(session_row_id,organization_id,user_id,summary,prompts_cove... ``: A new turn on a summarised session raises its pending count.
- `otel := row("otel")`: A session with telemetry may still receive prompts: never no_prompts.
- `` h.Exec(t, `UPDATE request_prompt_captures SET created_at=now()-interval '4 days'`) ``: Retention drops unadopted text; the text-free ledger outlives it while its session row exists, so a turn resent days later is still refused.

### `TestRequestPromptsCoveredByTelemetryAreRetiredPostgres`

A prompt sent while a telemetry session of the same owner and key was open belongs to that session (its request window-joins it): it is retired, not summarised on the conversation session too. Another key's telemetry, or none, leaves it to the conversation.
