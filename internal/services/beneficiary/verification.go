package beneficiary

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/integrations/squad"
)

var (
	ErrVerificationUnavailable = errors.New(
		"beneficiary verification unavailable",
	)

	ErrVerificationInProgress = errors.New(
		"beneficiary verification in progress",
	)

	ErrVerificationConflict = errors.New(
		"beneficiary verification conflict",
	)

	ErrVerificationNotAllowed = errors.New(
		"beneficiary verification not permitted",
	)
)

type BankAccountVerifier interface {
	LookupBankAccount(
		ctx context.Context,
		bankCode string,
		accountNumber string,
	) (squad.BankAccountLookup, error)
}

var _ BankAccountVerifier = (*squad.Client)(nil)

type verificationDecision struct {
	Status        string
	FailureReason string
}

func normalizeVerificationName(
	name string,
) (string, bool) {

	if !utf8.ValidString(name) {
		return "", false
	}

	if utf8.RuneCountInString(name) > 150 {
		return "", false
	}

	hasLetter := false

	for _, character := range name {

		if unicode.IsControl(character) ||
			unicode.Is(unicode.Cf, character) ||
			character == unicode.ReplacementChar {
			return "", false
		}

		if unicode.IsLetter(character) {
			hasLetter = true
		}
	}

	if !hasLetter {
		return "", false
	}

	normalized := strings.Join(
		strings.Fields(name),
		" ",
	)

	if utf8.RuneCountInString(normalized) < 2 {
		return "", false
	}

	return normalized, true
}

func validVerificationBeneficiary(
	b db.Beneficiary,
) bool {

	if !b.ID.Valid || !b.UserID.Valid {
		return false
	}

	if b.Status != "active" || b.IsVerified {
		return false
	}

	if b.Provider.Valid &&
		b.Provider.String != "squad" {
		return false
	}

	if len(b.BankCode) != 6 ||
		!digitsOnly(b.BankCode) {
		return false
	}

	if len(b.AccountNumber) != 10 ||
		!digitsOnly(b.AccountNumber) {
		return false
	}

	_, valid := normalizeVerificationName(
		b.AccountName,
	)

	return valid
}

func compareVerificationAccount(
	b db.Beneficiary,
	account squad.BankAccountLookup,
) verificationDecision {

	if !validVerificationBeneficiary(b) {
		return verificationDecision{
			Status:        "failed",
			FailureReason: "invalid_bank_details",
		}
	}

	if len(account.BankCode) != 6 ||
		!digitsOnly(account.BankCode) ||
		len(account.AccountNumber) != 10 ||
		!digitsOnly(account.AccountNumber) {

		return verificationDecision{
			Status:        "failed",
			FailureReason: "invalid_response",
		}
	}

	if account.BankCode != b.BankCode ||
		account.AccountNumber != b.AccountNumber {

		return verificationDecision{
			Status:        "failed",
			FailureReason: "account_mismatch",
		}
	}

	expectedName, valid := normalizeVerificationName(
		b.AccountName,
	)

	if !valid {
		return verificationDecision{
			Status:        "failed",
			FailureReason: "invalid_bank_details",
		}
	}

	returnedName, valid := normalizeVerificationName(
		account.AccountName,
	)

	if !valid {
		return verificationDecision{
			Status:        "failed",
			FailureReason: "invalid_response",
		}
	}

	if !strings.EqualFold(expectedName, returnedName) {
		return verificationDecision{
			Status:        "mismatch",
			FailureReason: "name_mismatch",
		}
	}

	return verificationDecision{
		Status: "verified",
	}
}

func verificationFailureReason(err error) string {

	var apiErr *squad.APIError

	switch {

	case err == nil:
		return ""

	case errors.Is(err, context.Canceled):
		return "request_cancelled"

	case errors.Is(err, context.DeadlineExceeded):
		return "request_timeout"

	case errors.Is(err, squad.ErrInvalidBankDetails):
		return "invalid_bank_details"

	case errors.Is(err, squad.ErrBankLookupMismatch):
		return "account_mismatch"

	case errors.Is(
		err,
		squad.ErrInvalidBankLookupResponse,
	):
		return "invalid_response"

	case errors.Is(err, squad.ErrBankLookupUnavailable):
		return "provider_unavailable"

	case errors.As(err, &apiErr):

		if apiErr.StatusCode == 408 ||
			apiErr.StatusCode == 504 {
			return "request_timeout"
		}

		if apiErr.StatusCode == 429 ||
			apiErr.StatusCode >= 500 {
			return "provider_unavailable"
		}

		return "provider_rejected"

	default:
		return "provider_unavailable"
	}
}
