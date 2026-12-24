package billingattemptrepo

import (
	"context"

	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/infra/database/dbschema"
)

var _ billingadmission.ExposureReader = (*PostgresRepository)(nil)

func (r *PostgresRepository) Outstanding(ctx context.Context, billingSubjectID string) (billingadmission.Exposure, error) {
	if billingSubjectID == "" {
		return billingadmission.Exposure{}, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeValidation,
			"cannot read outstanding exposure for an empty billing subject",
			nil,
			"f0a4c917-6d3b-4c58-9b1a-2e7f5c0d9a44")
	}

	var row struct {
		Count      int64
		Authorized decimal.Decimal
	}
	err := r.conn(ctx).
		Model(&dbschema.BillingAttempt{}).
		Select("COUNT(*) AS count, COALESCE(SUM(authorized_amount), 0) AS authorized").
		Where("billing_subject_id = ?", billingSubjectID).
		Where("admission_kind = ?", string(billingcontract.AdmissionCreditAuthorized)).
		Where("state NOT IN (?, ?)",
			string(billingcontract.AttemptSettled), string(billingcontract.AttemptCancelled)).
		Scan(&row).Error
	if err != nil {
		return billingadmission.Exposure{}, platformerrors.NewError(ctx,
			platformerrors.LayerRepository,
			platformerrors.ErrorTypeInternal,
			"failed to read outstanding billing exposure",
			err,
			"3c1e8b6a-95d7-4f02-8a4c-6b0d17e9f235")
	}
	return billingadmission.Exposure{Count: row.Count, Authorized: row.Authorized}, nil
}
