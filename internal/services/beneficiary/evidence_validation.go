package beneficiary

import (
	"context"
	"crypto/subtle"
	"errors"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5"
)

// ValidatePaymentEvidence must run within the financial
// transaction while the beneficiary record is locked.
func ValidatePaymentEvidence(
	ctx context.Context,
	q *db.Queries,
	destination db.Beneficiary,
	provider string,
	environment string,
) error {

	if q == nil {
		return ErrBeneficiaryEvidence
	}

	expected, err := DetailsFingerprint(
		destination,
		provider,
		environment,
	)

	if err != nil {
		return err
	}

	evidence, err := q.GetLatestSuccessfulBeneficiaryVerification(
		ctx,
		db.GetLatestSuccessfulBeneficiaryVerificationParams{
			UserID:        destination.UserID,
			BeneficiaryID: destination.ID,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return ErrBeneficiaryEvidence
	}

	if err != nil {
		return err
	}

	if evidence.UserID != destination.UserID ||
		evidence.BeneficiaryID != destination.ID ||
		evidence.Provider != provider ||
		evidence.Environment != environment ||
		evidence.BankCode != destination.BankCode ||
		evidence.Status != "verified" ||
		!evidence.NameMatched.Valid ||
		!evidence.NameMatched.Bool ||
		!evidence.VerifiedAt.Valid ||
		evidence.FailureReason.Valid ||
		len(evidence.DetailsFingerprint) != 32 {
		return ErrBeneficiaryEvidence
	}

	if subtle.ConstantTimeCompare(
		expected,
		evidence.DetailsFingerprint,
	) != 1 {
		return ErrBeneficiaryEvidence
	}

	return nil
}
