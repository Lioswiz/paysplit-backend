package beneficiary

import (
	"errors"
	"strings"
	"testing"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5/pgtype"
)

func paymentTestUUID(value byte) pgtype.UUID {
	return pgtype.UUID{
		Bytes: [16]byte{
			0, 0, 0, 0,
			0, 0, 64, 0,
			128, 0, 0, 0,
			0, 0, 0, value,
		},
		Valid: true,
	}
}

func paymentTestBeneficiary() db.Beneficiary {
	return db.Beneficiary{
		ID:            paymentTestUUID(1),
		UserID:        paymentTestUUID(2),
		Name:          "Synthetic Beneficiary",
		BankName:      "Test Bank",
		BankCode:      "100004",
		AccountName:   "TEST BENEFICIARY",
		AccountNumber: "0123456789",
		Provider: pgtype.Text{
			String: "squad",
			Valid:  true,
		},
		RecipientCode: pgtype.Text{
			String: "synthetic-test-recipient",
			Valid:  true,
		},
		IsVerified: true,
		Status:     "active",
	}
}

func TestPaymentPrerequisites(t *testing.T) {

	cases := []struct {
		name     string
		change   func(*db.Beneficiary)
		expected error
	}{
		{
			"valid stored prerequisites",
			func(b *db.Beneficiary) {},
			nil,
		},
		{
			"different owner",
			func(b *db.Beneficiary) {
				b.UserID = paymentTestUUID(3)
			},
			ErrBeneficiaryOwnership,
		},
		{
			"different beneficiary",
			func(b *db.Beneficiary) {
				b.ID = paymentTestUUID(4)
			},
			ErrBeneficiaryOwnership,
		},
		{
			"missing owner",
			func(b *db.Beneficiary) {
				b.UserID = pgtype.UUID{}
			},
			ErrBeneficiaryOwnership,
		},
		{
			"missing beneficiary identifier",
			func(b *db.Beneficiary) {
				b.ID = pgtype.UUID{}
			},
			ErrBeneficiaryOwnership,
		},
		{
			"archived",
			func(b *db.Beneficiary) {
				b.Status = "archived"
			},
			ErrBeneficiaryInactive,
		},
		{
			"inactive",
			func(b *db.Beneficiary) {
				b.Status = "inactive"
			},
			ErrBeneficiaryInactive,
		},
		{
			"unverified",
			func(b *db.Beneficiary) {
				b.IsVerified = false
			},
			ErrBeneficiaryUnverified,
		},
		{
			"unsupported provider",
			func(b *db.Beneficiary) {
				b.Provider.String = "unknown"
			},
			ErrBeneficiaryProvider,
		},
		{
			"missing provider",
			func(b *db.Beneficiary) {
				b.Provider = pgtype.Text{}
			},
			ErrBeneficiaryProvider,
		},
		{
			"missing recipient",
			func(b *db.Beneficiary) {
				b.RecipientCode = pgtype.Text{}
			},
			ErrBeneficiaryRecipient,
		},
		{
			"empty recipient",
			func(b *db.Beneficiary) {
				b.RecipientCode.String = ""
			},
			ErrBeneficiaryRecipient,
		},
		{
			"whitespace recipient",
			func(b *db.Beneficiary) {
				b.RecipientCode.String = "    "
			},
			ErrBeneficiaryRecipient,
		},
		{
			"recipient with internal spaces",
			func(b *db.Beneficiary) {
				b.RecipientCode.String = "test recipient"
			},
			ErrBeneficiaryRecipient,
		},
		{
			"recipient control character",
			func(b *db.Beneficiary) {
				b.RecipientCode.String = "test\nrecipient"
			},
			ErrBeneficiaryRecipient,
		},
		{
			"recipient invisible character",
			func(b *db.Beneficiary) {
				b.RecipientCode.String = "test\u200brecipient"
			},
			ErrBeneficiaryRecipient,
		},
		{
			"oversized recipient",
			func(b *db.Beneficiary) {
				b.RecipientCode.String = strings.Repeat("A", 256)
			},
			ErrBeneficiaryRecipient,
		},
		{
			"invalid recipient encoding",
			func(b *db.Beneficiary) {
				b.RecipientCode.String = string([]byte{0xff})
			},
			ErrBeneficiaryRecipient,
		},
		{
			"invalid bank code",
			func(b *db.Beneficiary) {
				b.BankCode = "ABC123"
			},
			ErrBeneficiaryBankDetails,
		},
		{
			"short bank code",
			func(b *db.Beneficiary) {
				b.BankCode = "057"
			},
			ErrBeneficiaryBankDetails,
		},
		{
			"invalid account number",
			func(b *db.Beneficiary) {
				b.AccountNumber = "012345678A"
			},
			ErrBeneficiaryBankDetails,
		},
		{
			"short account number",
			func(b *db.Beneficiary) {
				b.AccountNumber = "12345"
			},
			ErrBeneficiaryBankDetails,
		},
		{
			"missing account name",
			func(b *db.Beneficiary) {
				b.AccountName = ""
			},
			ErrBeneficiaryBankDetails,
		},
		{
			"numeric account name",
			func(b *db.Beneficiary) {
				b.AccountName = "123456"
			},
			ErrBeneficiaryBankDetails,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			b := paymentTestBeneficiary()

			ownerID := b.UserID
			beneficiaryID := b.ID

			tc.change(&b)

			err := ValidatePaymentPrerequisites(
				b,
				ownerID,
				beneficiaryID,
				"squad",
			)

			if !errors.Is(err, tc.expected) {
				t.Fatalf(
					"Expected %v, got %v",
					tc.expected,
					err,
				)
			}
		})
	}
}

func TestPaymentPrerequisitesRejectZeroIdentifiers(t *testing.T) {

	b := paymentTestBeneficiary()

	zero := pgtype.UUID{Valid: true}

	b.UserID = zero

	err := ValidatePaymentPrerequisites(
		b,
		zero,
		b.ID,
		"squad",
	)

	if !errors.Is(err, ErrBeneficiaryOwnership) {
		t.Fatal("Zero owner identifier accepted")
	}

	b = paymentTestBeneficiary()
	b.ID = zero

	err = ValidatePaymentPrerequisites(
		b,
		b.UserID,
		zero,
		"squad",
	)

	if !errors.Is(err, ErrBeneficiaryOwnership) {
		t.Fatal("Zero beneficiary identifier accepted")
	}
}

func TestPaymentPrerequisitesRejectProviderMismatch(t *testing.T) {

	b := paymentTestBeneficiary()

	for _, provider := range []string{
		"",
		"unknown",
		"SQUAD",
		" squad",
		"squad ",
	} {
		err := ValidatePaymentPrerequisites(
			b,
			b.UserID,
			b.ID,
			provider,
		)

		if !errors.Is(err, ErrBeneficiaryProvider) {
			t.Fatal("Unexpected provider accepted")
		}
	}
}
