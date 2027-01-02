package beneficiary

import (
	"context"
	"errors"
	"time"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type verificationDatabase interface {
	db.DBTX
	Begin(context.Context) (pgx.Tx, error)
}

var _ verificationDatabase = (*pgxpool.Pool)(nil)

type VerificationService struct {
	pool     verificationDatabase
	verifier BankAccountVerifier
}

type VerificationResult struct {
	Verification db.BeneficiaryVerification
	Replayed     bool
}

func NewVerificationService(
	pool *pgxpool.Pool,
	verifier BankAccountVerifier,
) (*VerificationService, error) {

	if pool == nil || verifier == nil {
		return nil, ErrVerificationUnavailable
	}

	return &VerificationService{
		pool:     pool,
		verifier: verifier,
	}, nil
}

type verificationClaim struct {
	beneficiary  db.Beneficiary
	verification db.BeneficiaryVerification
	replayed     bool
}

func parseVerificationID(
	value string,
) (pgtype.UUID, error) {

	id, err := parseID(value)

	if err != nil || id.Bytes == ([16]byte{}) {
		return pgtype.UUID{}, ErrInvalidBeneficiary
	}

	return id, nil
}

func (s *VerificationService) Verify(
	ctx context.Context,
	user string,
	beneficiaryID string,
	requestID string,
) (VerificationResult, error) {

	var empty VerificationResult

	if s == nil || s.pool == nil || s.verifier == nil {
		return empty, ErrVerificationUnavailable
	}

	if err := ctx.Err(); err != nil {
		return empty, err
	}

	uid, err := parseVerificationID(user)

	if err != nil {
		return empty, err
	}

	bid, err := parseVerificationID(beneficiaryID)

	if err != nil {
		return empty, err
	}

	rid, err := parseVerificationID(requestID)

	if err != nil {
		return empty, err
	}

	claim, err := s.claimVerification(
		ctx,
		uid,
		bid,
		rid,
	)

	if err != nil {
		return empty, err
	}

	if claim.replayed {
		return VerificationResult{
			Verification: claim.verification,
			Replayed:     true,
		}, nil
	}

	lookupCtx, cancel := context.WithTimeout(
		ctx,
		30*time.Second,
	)

	account, lookupErr := s.verifier.LookupBankAccount(
		lookupCtx,
		claim.beneficiary.BankCode,
		claim.beneficiary.AccountNumber,
	)

	if lookupErr == nil && lookupCtx.Err() != nil {
		lookupErr = lookupCtx.Err()
	}

	cancel()

	var decision verificationDecision

	if lookupErr != nil {
		decision = verificationDecision{
			Status:        "failed",
			FailureReason: verificationFailureReason(lookupErr),
		}
	} else {
		decision = compareVerificationAccount(
			claim.beneficiary,
			account,
		)
	}

	// A disconnected caller must not leave a completed
	// provider enquiry without a recorded outcome.
	finishCtx, stop := context.WithTimeout(
		context.WithoutCancel(ctx),
		15*time.Second,
	)
	defer stop()

	result, err := s.finishVerification(
		finishCtx,
		claim,
		decision,
	)

	if err != nil {
		return empty, err
	}

	return VerificationResult{
		Verification: result,
		Replayed:     false,
	}, nil
}

func (s *VerificationService) claimVerification(
	ctx context.Context,
	uid pgtype.UUID,
	bid pgtype.UUID,
	rid pgtype.UUID,
) (verificationClaim, error) {

	var claim verificationClaim

	err := pgx.BeginFunc(
		ctx,
		s.pool,
		func(tx pgx.Tx) error {

			q := db.New(tx)

			beneficiary, err := q.LockUserBeneficiary(
				ctx,
				db.LockUserBeneficiaryParams{
					ID:     bid,
					UserID: uid,
				},
			)

			if errors.Is(err, pgx.ErrNoRows) {
				return ErrBeneficiaryNotFound
			}

			if err != nil {
				return err
			}

			if beneficiary.Status != "active" {
				return ErrVerificationNotAllowed
			}

			// Recover abandoned requests before accepting
			// another verification attempt.
			_, err = q.ExpirePendingBeneficiaryVerification(
				ctx,
				db.ExpirePendingBeneficiaryVerificationParams{
					UserID:        uid,
					BeneficiaryID: bid,
				},
			)

			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}

			existing, err := q.GetBeneficiaryVerificationByRequest(
				ctx,
				db.GetBeneficiaryVerificationByRequestParams{
					RequestID:     rid,
					UserID:        uid,
					BeneficiaryID: bid,
				},
			)

			if err == nil {

				if existing.Status == "pending" {
					return ErrVerificationInProgress
				}

				claim = verificationClaim{
					beneficiary:  beneficiary,
					verification: existing,
					replayed:     true,
				}

				return nil
			}

			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}

			if !validVerificationBeneficiary(beneficiary) {
				return ErrVerificationNotAllowed
			}

			_, err = q.GetPendingBeneficiaryVerification(
				ctx,
				db.GetPendingBeneficiaryVerificationParams{
					UserID:        uid,
					BeneficiaryID: bid,
				},
			)

			if err == nil {
				return ErrVerificationInProgress
			}

			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}

			verification, err := q.CreateBeneficiaryVerification(
				ctx,
				db.CreateBeneficiaryVerificationParams{
					RequestID:     rid,
					BeneficiaryID: bid,
					UserID:        uid,
				},
			)

			if errors.Is(err, pgx.ErrNoRows) {
				return ErrVerificationConflict
			}

			if err != nil {
				return err
			}

			claim = verificationClaim{
				beneficiary:  beneficiary,
				verification: verification,
			}

			return nil
		},
	)

	if err != nil {
		return verificationClaim{}, err
	}

	return claim, nil
}

func (s *VerificationService) finishVerification(
	ctx context.Context,
	claim verificationClaim,
	decision verificationDecision,
) (db.BeneficiaryVerification, error) {

	var result db.BeneficiaryVerification

	original := claim.beneficiary
	verification := claim.verification

	err := pgx.BeginFunc(
		ctx,
		s.pool,
		func(tx pgx.Tx) error {

			q := db.New(tx)

			current, err := q.LockUserBeneficiary(
				ctx,
				db.LockUserBeneficiaryParams{
					ID:     original.ID,
					UserID: original.UserID,
				},
			)

			if errors.Is(err, pgx.ErrNoRows) {
				return ErrBeneficiaryNotFound
			}

			if err != nil {
				return err
			}

			locked, err := q.LockBeneficiaryVerification(
				ctx,
				db.LockBeneficiaryVerificationParams{
					ID:            verification.ID,
					UserID:        original.UserID,
					BeneficiaryID: original.ID,
				},
			)

			if errors.Is(err, pgx.ErrNoRows) {
				return ErrVerificationConflict
			}

			if err != nil {
				return err
			}

			if locked.Status != "pending" ||
				locked.RequestID != verification.RequestID ||
				locked.BankCode != original.BankCode {
				return ErrVerificationConflict
			}

			// Reject a stale result if beneficiary details
			// changed while the provider was being contacted.
			if !validVerificationBeneficiary(current) ||
				current.BankCode != original.BankCode ||
				current.AccountNumber != original.AccountNumber ||
				current.AccountName != original.AccountName ||
				current.Provider != original.Provider ||
				current.IsVerified != original.IsVerified ||
				current.RecipientCode != original.RecipientCode {

				decision = verificationDecision{
					Status:        "failed",
					FailureReason: "account_mismatch",
				}
			}

			switch decision.Status {

			case "verified":

				fingerprint, fingerprintErr := DetailsFingerprint(
					original,
					locked.Provider,
					locked.Environment,
				)

				if fingerprintErr != nil {
					return fingerprintErr
				}

				result, err = q.CompleteBeneficiaryVerification(
					ctx,
					db.CompleteBeneficiaryVerificationParams{
						ID:                    verification.ID,
						UserID:                original.UserID,
						BeneficiaryID:         original.ID,
						RequestID:             verification.RequestID,
						ExpectedBankCode:      original.BankCode,
						ExpectedAccountNumber: original.AccountNumber,
						DetailsFingerprint:    fingerprint,
						ExpectedAccountName:   original.AccountName,
					},
				)

			case "mismatch":

				result, err = q.RecordBeneficiaryVerificationMismatch(
					ctx,
					db.RecordBeneficiaryVerificationMismatchParams{
						ID:            verification.ID,
						UserID:        original.UserID,
						BeneficiaryID: original.ID,
						RequestID:     verification.RequestID,
					},
				)

			case "failed":

				result, err = q.FailBeneficiaryVerification(
					ctx,
					db.FailBeneficiaryVerificationParams{
						ID:            verification.ID,
						UserID:        original.UserID,
						BeneficiaryID: original.ID,
						RequestID:     verification.RequestID,
						FailureReason: decision.FailureReason,
					},
				)

			default:
				return ErrVerificationConflict
			}

			if errors.Is(err, pgx.ErrNoRows) {

				expired, expireErr :=
					q.ExpirePendingBeneficiaryVerification(
						ctx,
						db.ExpirePendingBeneficiaryVerificationParams{
							UserID:        original.UserID,
							BeneficiaryID: original.ID,
						},
					)

				if expireErr == nil &&
					expired.ID == verification.ID &&
					expired.RequestID == verification.RequestID {

					result = expired
					return nil
				}

				if expireErr != nil &&
					!errors.Is(expireErr, pgx.ErrNoRows) {
					return expireErr
				}

				return ErrVerificationConflict
			}

			return err
		},
	)

	if err != nil {
		return db.BeneficiaryVerification{}, err
	}

	return result, nil
}

func (s *VerificationService) History(
	ctx context.Context,
	user string,
	beneficiaryID string,
) ([]db.BeneficiaryVerification, error) {

	if s == nil || s.pool == nil {
		return nil, ErrVerificationUnavailable
	}

	uid, err := parseVerificationID(user)

	if err != nil {
		return nil, err
	}

	bid, err := parseVerificationID(beneficiaryID)

	if err != nil {
		return nil, err
	}

	q := db.New(s.pool)

	_, err = q.GetUserBeneficiary(
		ctx,
		db.GetUserBeneficiaryParams{
			ID:     bid,
			UserID: uid,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrBeneficiaryNotFound
	}

	if err != nil {
		return nil, err
	}

	return q.ListBeneficiaryVerificationHistory(
		ctx,
		db.ListBeneficiaryVerificationHistoryParams{
			UserID:        uid,
			BeneficiaryID: bid,
		},
	)
}
