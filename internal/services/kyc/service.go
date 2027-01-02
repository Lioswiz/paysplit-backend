package kyc

import (
	"context"
	"encoding/base64"
	"errors"
	"math"
	"regexp"
	"strings"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/integrations/prembly"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrInvalidInput = errors.New("invalid KYC input")
	ErrInvalidUser  = errors.New("invalid user identity")
)

var identityPattern = regexp.MustCompile(`^[0-9]{11}$`)

type Service struct {
	pool    *pgxpool.Pool
	queries *db.Queries
	client  *prembly.Client
}

type VerificationInput struct {
	BVN   string `json:"bvn"`
	NIN   string `json:"nin"`
	Image string `json:"image"`
}

type VerificationResult struct {
	Session db.KycSession     `json:"session"`
	Checks  map[string]string `json:"checks"`
	Sandbox bool              `json:"sandbox"`
}

func NewService(
	pool *pgxpool.Pool,
	client *prembly.Client,
) *Service {
	return &Service{
		pool:    pool,
		queries: db.New(pool),
		client:  client,
	}
}

func ValidateInput(input VerificationInput) error {
	if !identityPattern.MatchString(input.BVN) ||
		!identityPattern.MatchString(input.NIN) {
		return ErrInvalidInput
	}

	image := strings.TrimSpace(input.Image)

	if image == "" ||
		len(image) > base64.StdEncoding.EncodedLen(
			prembly.MaxImageSize,
		) {
		return ErrInvalidInput
	}

	decoded, err := base64.StdEncoding.DecodeString(image)

	if err != nil ||
		len(decoded) == 0 ||
		len(decoded) > prembly.MaxImageSize {
		return ErrInvalidInput
	}

	return nil
}

func nullableText(value string) pgtype.Text {
	return pgtype.Text{
		String: value,
		Valid:  value != "",
	}
}

func nullableFloat(value *float64) pgtype.Float8 {
	if value == nil ||
		math.IsNaN(*value) ||
		math.IsInf(*value, 0) {
		return pgtype.Float8{}
	}

	return pgtype.Float8{
		Float64: *value,
		Valid:   true,
	}
}

func (s *Service) Verify(
	ctx context.Context,
	userID pgtype.UUID,
	input VerificationInput,
) (*VerificationResult, error) {

	if !userID.Valid {
		return nil, ErrInvalidUser
	}

	if err := ValidateInput(input); err != nil {
		return nil, err
	}

	input.Image = strings.TrimSpace(input.Image)

	if err := s.queries.ExpireAbandonedKYCSessions(
		ctx,
		db.ExpireAbandonedKYCSessionsParams{
			UserID:      userID,
			Environment: Environment,
		},
	); err != nil {
		return nil, err
	}

	session, err := s.queries.CreateKYCSession(
		ctx,
		db.CreateKYCSessionParams{
			UserID:      userID,
			Provider:    Provider,
			Environment: Environment,
		},
	)

	if err != nil {
		return nil, err
	}

	finalized := false

	defer func() {
		if finalized {
			return
		}

		cleanupCtx, cancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer cancel()

		_, _ = s.queries.UpdateKYCSessionStatus(
			cleanupCtx,
			db.UpdateKYCSessionStatusParams{
				ID:     session.ID,
				UserID: userID,
				Status: StatusFailed,
			},
		)
	}()

	results := make(map[string]string)

	for _, check := range RequiredChecks() {

		record, err := s.queries.CreateKYCVerification(
			ctx,
			db.CreateKYCVerificationParams{
				UserID:           userID,
				SessionID:        session.ID,
				Provider:         Provider,
				VerificationType: check,
				Environment:      Environment,
			},
		)

		if err != nil {
			return nil, err
		}

		result, providerErr := s.executeCheck(
			ctx,
			check,
			input,
		)

		status, reason := evaluateCheck(
			check,
			result,
			providerErr,
		)

		params := db.UpdateKYCVerificationResultParams{
			ID:            record.ID,
			UserID:        userID,
			Status:        status,
			FailureReason: nullableText(reason),
		}

		if result != nil {
			params.ProviderReference = nullableText(
				result.Verification.Reference,
			)

			params.ResponseCode = nullableText(
				result.ResponseCode,
			)

			if check == "liveness" {
				params.ConfidenceScore = nullableFloat(
					result.Data.ConfidencePercentage,
				)
			}

			if check == "bvn_face" ||
				check == "nin_face" {
				if face := result.FaceMatchResult(); face != nil {
					params.ConfidenceScore = nullableFloat(
						face.Confidence,
					)
				}
			}
		}

		_, err = s.queries.UpdateKYCVerificationResult(
			ctx,
			params,
		)

		if err != nil {
			return nil, err
		}

		results[check] = status

		if status != StatusVerified {
			break
		}
	}

	decision := EvaluateSession(results)

	tx, err := s.pool.Begin(ctx)

	if err != nil {
		return nil, err
	}

	defer tx.Rollback(context.Background())

	qtx := s.queries.WithTx(tx)

	if decision == StatusVerified {
		count, err := qtx.CountVerifiedKYCChecks(
			ctx,
			db.CountVerifiedKYCChecksParams{
				SessionID:   session.ID,
				UserID:      userID,
				Environment: Environment,
			},
		)

		if err != nil {
			return nil, err
		}

		if count != int64(len(RequiredChecks())) {
			decision = StatusInReview
		}
	}

	updatedSession, err := qtx.UpdateKYCSessionStatus(
		ctx,
		db.UpdateKYCSessionStatusParams{
			ID:     session.ID,
			UserID: userID,
			Status: decision,
		},
	)

	if err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	finalized = true

	return &VerificationResult{
		Session: updatedSession,
		Checks:  results,
		Sandbox: true,
	}, nil
}

func (s *Service) executeCheck(
	ctx context.Context,
	check string,
	input VerificationInput,
) (*prembly.VerificationResponse, error) {

	checkCtx, cancel := context.WithTimeout(
		ctx,
		15*time.Second,
	)
	defer cancel()

	switch check {
	case "bvn":
		return s.client.VerifyBVN(
			checkCtx,
			input.BVN,
		)

	case "nin":
		return s.client.VerifyNIN(
			checkCtx,
			input.NIN,
		)

	case "liveness":
		return s.client.VerifyLiveness(
			checkCtx,
			input.Image,
		)

	case "bvn_face":
		return s.client.VerifyBVNWithFace(
			checkCtx,
			input.BVN,
			input.Image,
		)

	case "nin_face":
		return s.client.VerifyNINWithFace(
			checkCtx,
			input.NIN,
			input.Image,
		)

	default:
		return nil, errors.New("unsupported KYC check")
	}
}

func evaluateCheck(
	check string,
	result *prembly.VerificationResponse,
	err error,
) (string, string) {

	if err != nil || result == nil {
		return StatusFailed, "Verification provider unavailable"
	}

	if !result.Sandbox {
		return StatusFailed, "Unexpected provider environment"
	}

	if !result.Successful() {
		return StatusInReview, "Provider did not confirm verification"
	}

	if strings.TrimSpace(result.Verification.Reference) == "" {
		return StatusInReview, "Missing provider reference"
	}

	if !strings.EqualFold(
		result.Verification.Status,
		"VERIFIED",
	) {
		return StatusInReview, "Provider verification incomplete"
	}

	var decision string

	switch check {
	case "bvn", "nin":
		return StatusVerified, ""

	case "liveness":
		decision = result.LivenessDecision()

	case "bvn_face", "nin_face":
		decision = result.FaceMatchDecision()

	default:
		return StatusFailed, "Unsupported verification type"
	}

	switch decision {
	case "passed":
		return StatusVerified, ""

	case "rejected":
		return StatusRejected, "Biometric verification rejected"

	default:
		return StatusInReview, "Additional verification required"
	}
}
