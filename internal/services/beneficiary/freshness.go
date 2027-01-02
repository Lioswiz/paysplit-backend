package beneficiary

import (
	"time"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5/pgtype"
)

const VerificationValidityPeriod = 30 * 24 * time.Hour

// ValidateVerificationFreshness checks whether successful
// verification evidence remains within its validity period.
// It does not independently authorize financial transfers.
func ValidateVerificationFreshness(
	evidence db.BeneficiaryVerification,
	now time.Time,
) error {

	if now.IsZero() ||
		evidence.Status != "verified" ||
		!evidence.VerifiedAt.Valid ||
		!evidence.CreatedAt.Valid ||
		!evidence.UpdatedAt.Valid ||
		evidence.VerifiedAt.InfinityModifier != pgtype.Finite ||
		evidence.CreatedAt.InfinityModifier != pgtype.Finite ||
		evidence.UpdatedAt.InfinityModifier != pgtype.Finite {
		return ErrBeneficiaryEvidence
	}

	verifiedAt := evidence.VerifiedAt.Time
	createdAt := evidence.CreatedAt.Time
	updatedAt := evidence.UpdatedAt.Time

	if verifiedAt.IsZero() ||
		createdAt.IsZero() ||
		updatedAt.IsZero() {
		return ErrBeneficiaryEvidence
	}

	if verifiedAt.Before(createdAt) ||
		updatedAt.Before(verifiedAt) ||
		updatedAt.After(now) ||
		verifiedAt.After(now) {
		return ErrBeneficiaryEvidence
	}

	if !now.Before(
		verifiedAt.Add(VerificationValidityPeriod),
	) {
		return ErrBeneficiaryEvidence
	}

	return nil
}
