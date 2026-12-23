package ledger

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"tokevo/billing/internal/domain/billing"
)

func (s *Store) ReadSubjectStatus(ctx context.Context, subjectID string) (billing.SubjectStatusSnapshot, error) {
	if err := billing.ValidateSubjectID(subjectID); err != nil {
		return billing.SubjectStatusSnapshot{}, err
	}
	row := s.pool.QueryRow(ctx, `
SELECT `+walletStatusColumns+`
FROM wallets w
JOIN billing_subjects s ON s.billing_subject_id = w.org_public_id
WHERE w.org_public_id = $1`, subjectID, s.now())

	var out billing.SubjectStatusSnapshot
	wallet, err := scanWalletWithLapsed(row, &out.SubjectState)
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.SubjectStatusSnapshot{}, &billing.ProtocolError{
			Code: billing.CodeWalletNotFound, Status: 404,
			Message: "no wallet exists for this billing subject",
		}
	}
	if err != nil {
		return billing.SubjectStatusSnapshot{}, billing.ErrInternal("read subject status", err)
	}
	out.Wallet = wallet
	return out, nil
}

var walletStatusColumns = qualifyWalletColumns("w") + `, ` +
	lapsedCreditSQL("w.wallet_id", "$2") + `::text, s.state`
