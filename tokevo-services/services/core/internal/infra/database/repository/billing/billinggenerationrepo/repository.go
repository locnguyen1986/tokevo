package billinggenerationrepo

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/billing/billinggeneration"
	"tokevo/core/internal/infra/database/transaction"
)

type PostgresRepository struct {
	db *transaction.Database
}

var _ billinggeneration.Repository = (*PostgresRepository)(nil)

func NewPostgresRepository(db *transaction.Database) *PostgresRepository {
	return &PostgresRepository{db: db}
}

func (r *PostgresRepository) conn(ctx context.Context) *gorm.DB {
	return r.db.GetTx(ctx).WithContext(ctx)
}

type row struct {
	ExecutionID      uuid.UUID `gorm:"column:execution_id"`
	ClientRequestID  *string   `gorm:"column:client_request_id"`
	BillingSubjectID string    `gorm:"column:billing_subject_id"`

	AttemptState  string `gorm:"column:attempt_state"`
	AdmissionKind string `gorm:"column:admission_kind"`
	BillingMode   string `gorm:"column:billing_mode"`
	HasAttempt    bool   `gorm:"column:has_attempt"`

	Resolution              *string          `gorm:"column:resolution"`
	CustomerCharge          *decimal.Decimal `gorm:"column:customer_charge"`
	RatedActual             *decimal.Decimal `gorm:"column:rated_actual"`
	RatedActualKnown        *bool            `gorm:"column:rated_actual_known"`
	AuthorizedAmount        *decimal.Decimal `gorm:"column:authorized_amount"`
	Currency                *string          `gorm:"column:currency"`
	PricingVersion          *string          `gorm:"column:pricing_version"`
	SettlementPolicyVersion *string          `gorm:"column:settlement_policy_version"`

	Model            *string `gorm:"column:model"`
	Provider         *string `gorm:"column:provider"`
	RoutingTarget    *string `gorm:"column:routing_target"`
	Stream           *bool   `gorm:"column:stream"`
	PromptTokens     *int    `gorm:"column:prompt_tokens"`
	CompletionTokens *int    `gorm:"column:completion_tokens"`
	CacheReadTokens  *int    `gorm:"column:cache_read_tokens"`
	CacheWriteTokens *int    `gorm:"column:cache_write_tokens"`
	TotalTokens      *int    `gorm:"column:total_tokens"`
	HasUsage         bool    `gorm:"column:has_usage"`

	ServingProvider   *string `gorm:"column:serving_provider"`
	ProviderRequestID *string `gorm:"column:provider_request_id"`

	CreatedAt              time.Time  `gorm:"column:created_at"`
	ProviderFirstContactAt *time.Time `gorm:"column:provider_first_contact_at"`
	SettledAt              *time.Time `gorm:"column:settled_at"`
}

const selectClause = `
	a.execution_id                          AS execution_id,
	a.client_request_id                     AS client_request_id,
	a.billing_subject_id                    AS billing_subject_id,
	a.state                                 AS attempt_state,
	a.admission_kind                        AS admission_kind,
	a.billing_mode                          AS billing_mode,
	TRUE                                    AS has_attempt,
	a.authorized_amount                     AS authorized_amount,
	a.settlement_policy_version             AS settlement_policy_version,
	a.created_at                            AS created_at,
	a.provider_first_contact_at             AS provider_first_contact_at,
	res.resolution                          AS resolution,
	res.customer_charge                     AS customer_charge,
	res.rated_actual                        AS rated_actual,
	res.rated_actual_known                  AS rated_actual_known,
	COALESCE(res.currency, a.currency)      AS currency,
	COALESCE(res.pricing_version, a.pricing_version) AS pricing_version,
	tu.model                                AS model,
	tu.provider                             AS provider,
	tu.routing_target                       AS routing_target,
	tu.stream                               AS stream,
	tu.prompt_tokens                        AS prompt_tokens,
	tu.completion_tokens                    AS completion_tokens,
	tu.cache_read_tokens                    AS cache_read_tokens,
	tu.cache_creation_tokens                AS cache_write_tokens,
	tu.total_tokens                         AS total_tokens,
	(tu.id IS NOT NULL)                     AS has_usage,
	tu.settled_at                           AS settled_at,
	child.provider_key                      AS serving_provider,
	child.provider_request_id               AS provider_request_id`

const fromClause = `
	FROM billing_attempts a
	LEFT JOIN billing_settlement_resolutions res
	       ON res.execution_id = a.execution_id
	LEFT JOIN token_usage tu
	       ON tu.execution_id = a.execution_id
	LEFT JOIN LATERAL (
	    SELECT p.provider_key, p.provider_request_id
	      FROM billing_attempt_providers p
	     WHERE p.execution_id = a.execution_id
	     ORDER BY p.billable DESC, p.child_seq DESC
	     LIMIT 1
	) child ON TRUE`

func (r *PostgresRepository) Get(ctx context.Context, scope billinggeneration.Scope,
	executionID uuid.UUID) (*billinggeneration.Generation, error) {
	if !scope.Valid() {
		return nil, nil
	}

	if scope.BillingSubjectID != "" {
		var out row
		err := r.conn(ctx).Raw(
			"SELECT"+selectClause+fromClause+
				" WHERE a.execution_id = ? AND a.billing_subject_id = ?",
			executionID, scope.BillingSubjectID,
		).Scan(&out).Error
		if err != nil {
			return nil, r.fail(ctx, "read the generation", err,
				"3f0a6d21-9c47-4b58-8e13-7a5d2c9f4b60")
		}
		if out.ExecutionID != uuid.Nil {
			gen := out.toDomain()
			return &gen, nil
		}
	}

	return r.getFromUsage(ctx, scope, executionID)
}

func (r *PostgresRepository) getFromUsage(ctx context.Context, scope billinggeneration.Scope,
	executionID uuid.UUID) (*billinggeneration.Generation, error) {
	if scope.OrganizationID == 0 {
		return nil, nil
	}
	var out row
	err := r.conn(ctx).Raw(`
		SELECT tu.execution_id      AS execution_id,
		       FALSE                AS has_attempt,
		       tu.model             AS model,
		       tu.provider          AS provider,
		       tu.routing_target    AS routing_target,
		       tu.stream            AS stream,
		       tu.prompt_tokens     AS prompt_tokens,
		       tu.completion_tokens AS completion_tokens,
		       tu.cache_read_tokens AS cache_read_tokens,
		       tu.cache_creation_tokens AS cache_write_tokens,
		       tu.total_tokens      AS total_tokens,
		       TRUE                 AS has_usage,
		       tu.settled_at        AS settled_at,
		       tu.created_at        AS created_at
		  FROM token_usage tu
		 WHERE tu.execution_id = ? AND tu.organization_id = ?
		   -- THE ABSENCE OF AN ATTEMPT IS ENFORCED, not assumed.
		   --
		   -- This path exists for a generation billing never admitted, and the
		   -- caller reaches it whenever the subject-scoped query above found
		   -- nothing -- which includes the case where the attempt exists and
		   -- belongs to SOMEBODY ELSE. Without this clause, a usage row that
		   -- carries this organization id beside a foreign attempt would hand the
		   -- caller another subject's generation. token_usage.organization_id is
		   -- filled by a sole-membership lookup and by producers that resolve it
		   -- separately from the billing subject, so the two are not guaranteed to
		   -- agree, and a tenancy boundary may not rest on their agreeing.
		   AND NOT EXISTS (
		       SELECT 1 FROM billing_attempts a
		        WHERE a.execution_id = tu.execution_id
		   )`,
		executionID, int64(scope.OrganizationID), //nolint:gosec // G115: database IDs are positive identity values far below 2^63
	).Scan(&out).Error
	if err != nil {
		return nil, r.fail(ctx, "read the unbilled generation", err,
			"5c8b1e70-2d34-4a96-b0f5-6e39a7c81d42")
	}
	if out.ExecutionID == uuid.Nil {
		return nil, nil
	}
	gen := out.toDomain()
	return &gen, nil
}

func (r *PostgresRepository) ListByClientRequestID(ctx context.Context, scope billinggeneration.Scope,
	clientRequestID string, limit int) ([]billinggeneration.Generation, error) {
	if scope.BillingSubjectID == "" || clientRequestID == "" {
		return nil, nil
	}
	if limit <= 0 || limit > billinggeneration.MaxListLimit {
		limit = billinggeneration.DefaultListLimit
	}

	var rows []row
	err := r.conn(ctx).Raw(
		"SELECT"+selectClause+fromClause+
			" WHERE a.client_request_id = ? AND a.billing_subject_id = ?"+
			" ORDER BY a.created_at DESC, a.execution_id DESC LIMIT ?",
		clientRequestID, scope.BillingSubjectID, limit,
	).Scan(&rows).Error
	if err != nil {
		return nil, r.fail(ctx, "list generations by client request id", err,
			"9a41c25e-7f83-4d60-91b2-0c4e8d63af57")
	}
	out := make([]billinggeneration.Generation, 0, len(rows))
	for i := range rows {
		out = append(out, rows[i].toDomain())
	}
	return out, nil
}

func (r *PostgresRepository) fail(ctx context.Context, what string, err error, id string) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	return platformerrors.NewError(ctx,
		platformerrors.LayerRepository,
		platformerrors.ErrorTypeInternal,
		"failed to "+what,
		err,
		id)
}

func (e row) toDomain() billinggeneration.Generation {
	gen := billinggeneration.Generation{
		ExecutionID:            e.ExecutionID,
		ClientRequestID:        e.ClientRequestID,
		BillingSubjectID:       e.BillingSubjectID,
		AttemptState:           e.AttemptState,
		AdmissionKind:          e.AdmissionKind,
		BillingMode:            e.BillingMode,
		Resolution:             deref(e.Resolution),
		Model:                  deref(e.Model),
		Provider:               deref(e.Provider),
		RoutingTarget:          deref(e.RoutingTarget),
		ServingProvider:        deref(e.ServingProvider),
		ProviderRequestID:      deref(e.ProviderRequestID),
		Streamed:               e.Stream != nil && *e.Stream,
		CreatedAt:              e.CreatedAt,
		ProviderFirstContactAt: e.ProviderFirstContactAt,
		SettledAt:              e.SettledAt,
		Money: billinggeneration.Money{
			Currency:                deref(e.Currency),
			AuthorizedAmount:        e.AuthorizedAmount,
			PricingVersion:          deref(e.PricingVersion),
			SettlementPolicyVersion: deref(e.SettlementPolicyVersion),
		},
	}

	gen.Status = billinggeneration.DeriveStatus(
		e.HasAttempt, e.AttemptState, e.AdmissionKind, e.Resolution != nil)

	if e.Resolution != nil && gen.Status != billinggeneration.StatusNotBilled {
		gen.Money.CustomerCharge = e.CustomerCharge
		if e.RatedActualKnown != nil && *e.RatedActualKnown {
			gen.Money.RatedActual = e.RatedActual
		}
	}

	if e.HasUsage {
		gen.Usage = &billinggeneration.TokenCounts{
			PromptTokens:     derefInt(e.PromptTokens),
			CompletionTokens: derefInt(e.CompletionTokens),
			CacheReadTokens:  derefInt(e.CacheReadTokens),
			CacheWriteTokens: derefInt(e.CacheWriteTokens),
			TotalTokens:      derefInt(e.TotalTokens),
		}
	}

	if e.ProviderFirstContactAt != nil && e.SettledAt != nil {
		ms := e.SettledAt.Sub(*e.ProviderFirstContactAt).Milliseconds()
		if ms >= 0 {
			gen.LatencyMs = &ms
		}
	}
	return gen
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func derefInt(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}
