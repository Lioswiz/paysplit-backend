package beneficiary

import (
	"errors"
	"testing"
	"time"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestVerificationFreshness(t *testing.T) {
	now := time.Date(
		2026, time.December, 25,
		12, 0, 0, 0, time.UTC,
	)

	cases := []struct {
		name  string
		age   time.Duration
		valid bool
	}{
		{"just_verified", 0, true},
		{"one_day_old", 24 * time.Hour, true},
		{"fifteen_days_old", 15 * 24 * time.Hour, true},
		{"twenty_nine_days_old", 29 * 24 * time.Hour, true},
		{
			"just_before_expiry",
			VerificationValidityPeriod - time.Microsecond,
			true,
		},
		{
			"exact_expiry",
			VerificationValidityPeriod,
			false,
		},
		{
			"just_after_expiry",
			VerificationValidityPeriod + time.Microsecond,
			false,
		},
		{"sixty_days_old", 60 * 24 * time.Hour, false},
		{"future_verification", -time.Second, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			verified := now.Add(-tc.age)

			evidence := db.BeneficiaryVerification{
				Status: "verified",
				CreatedAt: pgtype.Timestamptz{
					Time:  verified.Add(-time.Minute),
					Valid: true,
				},
				VerifiedAt: pgtype.Timestamptz{
					Time:  verified,
					Valid: true,
				},
				UpdatedAt: pgtype.Timestamptz{
					Time:  verified,
					Valid: true,
				},
			}

			err := ValidateVerificationFreshness(
				evidence,
				now,
			)

			if tc.valid {
				if err != nil {
					t.Fatalf("Fresh evidence rejected: %v", err)
				}
			} else if !errors.Is(
				err,
				ErrBeneficiaryEvidence,
			) {
				t.Fatal("Invalid freshness accepted")
			}
		})
	}
}

func TestVerificationFreshnessInvalidEvidence(t *testing.T) {
	now := time.Date(
		2026, time.December, 25,
		12, 0, 0, 0, time.UTC,
	)

	original := db.BeneficiaryVerification{
		Status: "verified",
		CreatedAt: pgtype.Timestamptz{
			Time:  now.Add(-2 * time.Hour),
			Valid: true,
		},
		VerifiedAt: pgtype.Timestamptz{
			Time:  now.Add(-time.Hour),
			Valid: true,
		},
		UpdatedAt: pgtype.Timestamptz{
			Time:  now.Add(-time.Hour),
			Valid: true,
		},
	}

	cases := []struct {
		name   string
		change func(*db.BeneficiaryVerification)
	}{
		{
			"missing_verified_at",
			func(e *db.BeneficiaryVerification) {
				e.VerifiedAt.Valid = false
			},
		},
		{
			"missing_created_at",
			func(e *db.BeneficiaryVerification) {
				e.CreatedAt.Valid = false
			},
		},
		{
			"missing_updated_at",
			func(e *db.BeneficiaryVerification) {
				e.UpdatedAt.Valid = false
			},
		},
		{
			"zero_verified_at",
			func(e *db.BeneficiaryVerification) {
				e.VerifiedAt.Time = time.Time{}
			},
		},
		{
			"verified_before_creation",
			func(e *db.BeneficiaryVerification) {
				e.CreatedAt.Time = now
			},
		},
		{
			"updated_before_verification",
			func(e *db.BeneficiaryVerification) {
				e.UpdatedAt.Time = now.Add(-3 * time.Hour)
			},
		},
		{
			"future_update",
			func(e *db.BeneficiaryVerification) {
				e.UpdatedAt.Time = now.Add(time.Second)
			},
		},
		{
			"pending",
			func(e *db.BeneficiaryVerification) {
				e.Status = "pending"
			},
		},
		{
			"failed",
			func(e *db.BeneficiaryVerification) {
				e.Status = "failed"
			},
		},
		{
			"mismatch",
			func(e *db.BeneficiaryVerification) {
				e.Status = "mismatch"
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			evidence := original
			tc.change(&evidence)

			err := ValidateVerificationFreshness(
				evidence,
				now,
			)

			if !errors.Is(err, ErrBeneficiaryEvidence) {
				t.Fatal("Invalid evidence accepted")
			}
		})
	}

	t.Run("zero_validation_clock", func(t *testing.T) {
		err := ValidateVerificationFreshness(
			original,
			time.Time{},
		)

		if !errors.Is(err, ErrBeneficiaryEvidence) {
			t.Fatal("Invalid clock accepted")
		}
	})
}

func TestVerificationFreshnessInfinity(t *testing.T) {
	now := time.Date(
		2026, time.December, 25,
		12, 0, 0, 0, time.UTC,
	)

	timestamp := pgtype.Timestamptz{
		Time:  now.Add(-time.Hour),
		Valid: true,
	}

	original := db.BeneficiaryVerification{
		Status:     "verified",
		CreatedAt:  timestamp,
		VerifiedAt: timestamp,
		UpdatedAt:  timestamp,
	}

	fields := []struct {
		name        string
		selectField func(*db.BeneficiaryVerification) *pgtype.Timestamptz
	}{
		{
			"created_at",
			func(e *db.BeneficiaryVerification) *pgtype.Timestamptz {
				return &e.CreatedAt
			},
		},
		{
			"verified_at",
			func(e *db.BeneficiaryVerification) *pgtype.Timestamptz {
				return &e.VerifiedAt
			},
		},
		{
			"updated_at",
			func(e *db.BeneficiaryVerification) *pgtype.Timestamptz {
				return &e.UpdatedAt
			},
		},
	}

	modifiers := []struct {
		name  string
		value pgtype.InfinityModifier
	}{
		{"positive_infinity", pgtype.Infinity},
		{"negative_infinity", pgtype.NegativeInfinity},
	}

	for _, field := range fields {
		for _, modifier := range modifiers {
			t.Run(field.name+"/"+modifier.name, func(t *testing.T) {
				evidence := original

				field.selectField(&evidence).InfinityModifier = modifier.value

				err := ValidateVerificationFreshness(evidence, now)

				if !errors.Is(err, ErrBeneficiaryEvidence) {
					t.Fatal("Infinite verification timestamp accepted")
				}
			})
		}
	}
}
