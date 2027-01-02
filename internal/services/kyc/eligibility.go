package kyc

import (
	"context"
	"errors"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	TierUnverified int16 = 0
	TierPartial    int16 = 1
	TierVerified   int16 = 2

	TierOneLimit int64 = 50000 * 100
	TierTwoLimit int64 = 1000000 * 100
)

type Eligibility struct {
	Environment              string `json:"environment"`
	Tier                     int16  `json:"tier"`
	Status                   string `json:"status"`
	PayCycleLimitKobo        int64  `json:"pay_cycle_limit_kobo"`
	CollectionAccountAllowed bool   `json:"collection_account_allowed"`
	DisbursementAllowed      bool   `json:"disbursement_allowed"`
	LiveDisbursementAllowed  bool   `json:"live_disbursement_allowed"`
}

func EvaluateEligibility(
	accountStatus string,
	environment string,
	sessionStatus string,
	checks map[string]string,
) Eligibility {

	result := Eligibility{
		Environment: Environment,
		Tier:        TierUnverified,
		Status:      sessionStatus,
	}

	if accountStatus != "active" ||
		environment != Environment {
		return result
	}

	if sessionStatus == StatusVerified &&
		EvaluateSession(checks) == StatusVerified {

		result.Tier = TierVerified
		result.PayCycleLimitKobo = TierTwoLimit
		result.CollectionAccountAllowed = true
		result.DisbursementAllowed = true

		return result
	}

	if sessionStatus == StatusInReview &&
		checks["bvn"] == StatusVerified &&
		checks["nin"] == StatusVerified {

		for _, status := range checks {
			if status == StatusRejected ||
				status == StatusFailed {
				return result
			}
		}

		result.Tier = TierPartial
		result.PayCycleLimitKobo = TierOneLimit
	}

	return result
}

func GetEligibility(
	ctx context.Context,
	queries *db.Queries,
	userID pgtype.UUID,
) (Eligibility, error) {

	profile, err := queries.GetUserKYCStatus(
		ctx,
		userID,
	)

	if err != nil {
		return Eligibility{}, err
	}

	session, err := queries.GetLatestKYCSession(
		ctx,
		db.GetLatestKYCSessionParams{
			UserID:      userID,
			Environment: Environment,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return EvaluateEligibility(
			profile.AccountStatus,
			Environment,
			StatusPending,
			nil,
		), nil
	}

	if err != nil {
		return Eligibility{}, err
	}

	records, err := queries.ListKYCSessionVerifications(
		ctx,
		db.ListKYCSessionVerificationsParams{
			SessionID: session.ID,
			UserID:    userID,
		},
	)

	if err != nil {
		return Eligibility{}, err
	}

	checks := make(map[string]string)

	for _, record := range records {
		if record.Provider != Provider ||
			record.Environment != Environment {
			continue
		}

		if record.Status == StatusVerified &&
			(!record.ProviderReference.Valid ||
				record.ProviderReference.String == "") {
			continue
		}

		checks[record.VerificationType] = record.Status
	}

	return EvaluateEligibility(
		profile.AccountStatus,
		session.Environment,
		session.Status,
		checks,
	), nil
}

func (e Eligibility) CanDisburse(
	amountKobo int64,
	alreadyAllocatedKobo int64,
) bool {

	if e.Environment != Environment ||
		!e.DisbursementAllowed ||
		e.Tier != TierVerified ||
		amountKobo <= 0 ||
		alreadyAllocatedKobo < 0 ||
		alreadyAllocatedKobo > e.PayCycleLimitKobo {

		return false
	}

	return amountKobo <=
		e.PayCycleLimitKobo-alreadyAllocatedKobo
}
