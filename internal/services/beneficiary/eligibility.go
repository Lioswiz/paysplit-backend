package beneficiary

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrBeneficiaryOwnership = errors.New(
		"beneficiary ownership validation failed",
	)

	ErrBeneficiaryInactive = errors.New(
		"beneficiary is inactive",
	)

	ErrBeneficiaryUnverified = errors.New(
		"beneficiary is not financially verified",
	)

	ErrBeneficiaryProvider = errors.New(
		"beneficiary provider is invalid",
	)

	ErrBeneficiaryRecipient = errors.New(
		"beneficiary recipient is unavailable",
	)

	ErrBeneficiaryBankDetails = errors.New(
		"beneficiary bank details are invalid",
	)
)

// ValidatePaymentPrerequisites checks stored beneficiary fields.
//
// A successful result does not authorize a transfer.
// Verification evidence, environment, provider confirmation,
// and transactional checks must be evaluated separately.
func ValidatePaymentPrerequisites(
	b db.Beneficiary,
	ownerID pgtype.UUID,
	beneficiaryID pgtype.UUID,
	provider string,
) error {

	if !ownerID.Valid ||
		!beneficiaryID.Valid ||
		!b.ID.Valid ||
		!b.UserID.Valid ||
		ownerID.Bytes == ([16]byte{}) ||
		beneficiaryID.Bytes == ([16]byte{}) ||
		b.UserID != ownerID ||
		b.ID != beneficiaryID {
		return ErrBeneficiaryOwnership
	}

	if b.Status != "active" {
		return ErrBeneficiaryInactive
	}

	if provider != "squad" ||
		!b.Provider.Valid ||
		b.Provider.String != provider {
		return ErrBeneficiaryProvider
	}

	if len(b.BankCode) != 6 ||
		!digitsOnly(b.BankCode) ||
		len(b.AccountNumber) != 10 ||
		!digitsOnly(b.AccountNumber) {
		return ErrBeneficiaryBankDetails
	}

	if _, valid := normalizeVerificationName(
		b.AccountName,
	); !valid {
		return ErrBeneficiaryBankDetails
	}

	if !b.IsVerified {
		return ErrBeneficiaryUnverified
	}

	if !b.RecipientCode.Valid {
		return ErrBeneficiaryRecipient
	}

	recipient := b.RecipientCode.String

	if !utf8.ValidString(recipient) ||
		recipient == "" ||
		strings.TrimSpace(recipient) != recipient ||
		utf8.RuneCountInString(recipient) > 255 {
		return ErrBeneficiaryRecipient
	}

	for _, character := range recipient {
		if unicode.IsControl(character) ||
			unicode.IsSpace(character) ||
			unicode.Is(unicode.Cf, character) ||
			character == unicode.ReplacementChar {
			return ErrBeneficiaryRecipient
		}
	}

	return nil
}
