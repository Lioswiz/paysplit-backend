package beneficiary

import (
	"context"
	"crypto/subtle"
	"errors"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ValidatePaymentEvidence checks the current payment evidence.
// The beneficiary must remain locked throughout the transaction.
func ValidatePaymentEvidence(
	ctx context.Context,
	q *db.Queries,
	destination db.Beneficiary,
	provider string,
	environment string,
) error {
	_, err := GetValidatedPaymentEvidence(
		ctx,
		q,
		destination,
		provider,
		environment,
	)
	return err
}

// GetValidatedPaymentEvidence returns the exact verification
// record after validating identity, freshness and fingerprint.
// The beneficiary must remain locked throughout the transaction.
// It does not independently authorize an external payout.
func GetValidatedPaymentEvidence(
	ctx context.Context,
	q *db.Queries,
	destination db.Beneficiary,
	provider string,
	environment string,
) (db.BeneficiaryVerification, error) {

	if q == nil {
		return db.BeneficiaryVerification{}, ErrBeneficiaryEvidence
	}

	expected, err := DetailsFingerprint(
		destination,
		provider,
		environment,
	)

	if err != nil {
		return db.BeneficiaryVerification{}, err
	}

	evidence, err := q.GetLatestBeneficiaryVerification(
		ctx,
		db.GetLatestBeneficiaryVerificationParams{
			UserID:        destination.UserID,
			BeneficiaryID: destination.ID,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return db.BeneficiaryVerification{}, ErrBeneficiaryEvidence
	}

	if err != nil {
		return db.BeneficiaryVerification{}, err
	}

	if !evidence.AttemptOrder.Valid ||
		evidence.AttemptOrder.Int64 <= 0 ||
		evidence.UserID != destination.UserID ||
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
		return db.BeneficiaryVerification{}, ErrBeneficiaryEvidence
	}

	databaseClock, err := q.GetBeneficiaryVerificationClock(ctx)

	if err != nil {
		return db.BeneficiaryVerification{}, err
	}

	if !databaseClock.Valid ||
		databaseClock.InfinityModifier != pgtype.Finite ||
		databaseClock.Time.IsZero() {
		return db.BeneficiaryVerification{}, ErrBeneficiaryEvidence
	}

	if err := ValidateVerificationFreshness(
		evidence,
		databaseClock.Time,
	); err != nil {
		return db.BeneficiaryVerification{}, err
	}

	if subtle.ConstantTimeCompare(
		expected,
		evidence.DetailsFingerprint,
	) != 1 {
		return db.BeneficiaryVerification{}, ErrBeneficiaryEvidence
	}

	return evidence, nil
}
