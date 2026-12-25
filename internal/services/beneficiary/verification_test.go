package beneficiary

import (
	"context"
	"errors"
	"strings"
	"testing"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/integrations/squad"

	"github.com/jackc/pgx/v5/pgtype"
)

func verificationTestBeneficiary() db.Beneficiary {

	return db.Beneficiary{
		ID: pgtype.UUID{
			Bytes: [16]byte{1},
			Valid: true,
		},
		UserID: pgtype.UUID{
			Bytes: [16]byte{2},
			Valid: true,
		},
		Name:          "Family Support",
		AccountName:   "TEST BENEFICIARY",
		AccountNumber: "0123456789",
		BankName:      "Synthetic Bank",
		BankCode:      "100004",
		Status:        "active",
		IsVerified:    false,
	}
}

func TestVerificationAccountMatching(t *testing.T) {

	cases := []struct {
		name           string
		accountName    string
		accountNumber  string
		bankCode       string
		expectedStatus string
		expectedReason string
	}{
		{
			"exact_match",
			"TEST BENEFICIARY",
			"0123456789",
			"100004",
			"verified",
			"",
		},
		{
			"case_insensitive",
			"test beneficiary",
			"0123456789",
			"100004",
			"verified",
			"",
		},
		{
			"repeated_spaces",
			"  TEST   BENEFICIARY  ",
			"0123456789",
			"100004",
			"verified",
			"",
		},
		{
			"different_name",
			"OTHER BENEFICIARY",
			"0123456789",
			"100004",
			"mismatch",
			"name_mismatch",
		},
		{
			"reversed_name",
			"BENEFICIARY TEST",
			"0123456789",
			"100004",
			"mismatch",
			"name_mismatch",
		},
		{
			"partial_name",
			"TEST",
			"0123456789",
			"100004",
			"mismatch",
			"name_mismatch",
		},
		{
			"wrong_account",
			"TEST BENEFICIARY",
			"9876543210",
			"100004",
			"failed",
			"account_mismatch",
		},
		{
			"wrong_bank",
			"TEST BENEFICIARY",
			"0123456789",
			"000013",
			"failed",
			"account_mismatch",
		},
		{
			"empty_name",
			"",
			"0123456789",
			"100004",
			"failed",
			"invalid_response",
		},
		{
			"numeric_name",
			"123456789",
			"0123456789",
			"100004",
			"failed",
			"invalid_response",
		},
		{
			"control_character",
			"TEST\nBENEFICIARY",
			"0123456789",
			"100004",
			"failed",
			"invalid_response",
		},
		{
			"invisible_character",
			"TEST\u200b BENEFICIARY",
			"0123456789",
			"100004",
			"failed",
			"invalid_response",
		},
		{
			"oversized_name",
			strings.Repeat("A", 151),
			"0123456789",
			"100004",
			"failed",
			"invalid_response",
		},
		{
			"invalid_account_format",
			"TEST BENEFICIARY",
			"01234",
			"100004",
			"failed",
			"invalid_response",
		},
		{
			"invalid_bank_format",
			"TEST BENEFICIARY",
			"0123456789",
			"ABC",
			"failed",
			"invalid_response",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			b := verificationTestBeneficiary()

			result := compareVerificationAccount(
				b,
				squad.BankAccountLookup{
					BankCode:      tc.bankCode,
					AccountNumber: tc.accountNumber,
					AccountName:   tc.accountName,
				},
			)

			if result.Status != tc.expectedStatus ||
				result.FailureReason != tc.expectedReason {

				t.Fatalf(
					"Expected %s/%s, got %s/%s",
					tc.expectedStatus,
					tc.expectedReason,
					result.Status,
					result.FailureReason,
				)
			}
		})
	}
}

func TestVerificationBeneficiaryEligibility(t *testing.T) {

	if !validVerificationBeneficiary(
		verificationTestBeneficiary(),
	) {
		t.Fatal("Valid beneficiary rejected")
	}

	cases := []struct {
		name   string
		change func(*db.Beneficiary)
	}{
		{
			"missing_beneficiary_id",
			func(b *db.Beneficiary) {
				b.ID.Valid = false
			},
		},
		{
			"missing_owner",
			func(b *db.Beneficiary) {
				b.UserID.Valid = false
			},
		},
		{
			"archived",
			func(b *db.Beneficiary) {
				b.Status = "archived"
			},
		},
		{
			"inactive",
			func(b *db.Beneficiary) {
				b.Status = "inactive"
			},
		},

		{
			"unsupported_provider",
			func(b *db.Beneficiary) {
				b.Provider = pgtype.Text{
					String: "other",
					Valid:  true,
				}
			},
		},
		{
			"invalid_bank_code",
			func(b *db.Beneficiary) {
				b.BankCode = "057"
			},
		},
		{
			"invalid_account_number",
			func(b *db.Beneficiary) {
				b.AccountNumber = "12345"
			},
		},
		{
			"missing_account_name",
			func(b *db.Beneficiary) {
				b.AccountName = ""
			},
		},
		{
			"invalid_utf8",
			func(b *db.Beneficiary) {
				b.AccountName = string([]byte{0xff, 0xfe})
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			b := verificationTestBeneficiary()

			tc.change(&b)

			if validVerificationBeneficiary(b) {
				t.Fatal("Invalid beneficiary accepted")
			}
		})
	}
}

func TestVerificationFailureSanitization(t *testing.T) {

	cases := []struct {
		name     string
		err      error
		expected string
	}{
		{
			"no_error",
			nil,
			"",
		},
		{
			"cancelled",
			context.Canceled,
			"request_cancelled",
		},
		{
			"timeout",
			context.DeadlineExceeded,
			"request_timeout",
		},
		{
			"invalid_details",
			squad.ErrInvalidBankDetails,
			"invalid_bank_details",
		},
		{
			"account_mismatch",
			squad.ErrBankLookupMismatch,
			"account_mismatch",
		},
		{
			"invalid_response",
			squad.ErrInvalidBankLookupResponse,
			"invalid_response",
		},
		{
			"unavailable",
			squad.ErrBankLookupUnavailable,
			"provider_unavailable",
		},
		{
			"merchant_rejection",
			&squad.APIError{StatusCode: 400},
			"provider_rejected",
		},
		{
			"unauthorized",
			&squad.APIError{StatusCode: 401},
			"provider_rejected",
		},
		{
			"rate_limited",
			&squad.APIError{StatusCode: 429},
			"provider_unavailable",
		},
		{
			"server_failure",
			&squad.APIError{StatusCode: 500},
			"provider_unavailable",
		},
		{
			"gateway_timeout",
			&squad.APIError{StatusCode: 504},
			"request_timeout",
		},
		{
			"sensitive_error",
			errors.New("PRIVATE_ACCOUNT_INFORMATION"),
			"provider_unavailable",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			result := verificationFailureReason(tc.err)

			if result != tc.expected {
				t.Fatalf(
					"Expected %s, got %s",
					tc.expected,
					result,
				)
			}

			if strings.Contains(result, "PRIVATE") {
				t.Fatal("Sensitive error information leaked")
			}
		})
	}
}

func TestVerifiedBeneficiaryCanRenewVerification(t *testing.T) {
	b := verificationTestBeneficiary()
	b.IsVerified = true

	if !validVerificationBeneficiary(b) {
		t.Fatal("Verified beneficiary cannot renew verification")
	}

	result := compareVerificationAccount(
		b,
		squad.BankAccountLookup{
			BankCode:      b.BankCode,
			AccountNumber: b.AccountNumber,
			AccountName:   b.AccountName,
		},
	)

	if result.Status != "verified" {
		t.Fatal("Valid renewal verification rejected")
	}

	b.Status = "archived"

	if validVerificationBeneficiary(b) {
		t.Fatal("Archived beneficiary allowed to renew verification")
	}
}
