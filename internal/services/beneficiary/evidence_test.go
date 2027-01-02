package beneficiary

import (
	"bytes"
	"testing"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestDetailsFingerprint(t *testing.T) {

	original := db.Beneficiary{
		ID: pgtype.UUID{
			Bytes: [16]byte{1},
			Valid: true,
		},
		UserID: pgtype.UUID{
			Bytes: [16]byte{2},
			Valid: true,
		},
		Name:          "Family Support",
		BankCode:      "100004",
		AccountNumber: "0123456789",
		AccountName:   "TEST BENEFICIARY",
		Provider: pgtype.Text{
			String: "squad",
			Valid:  true,
		},
		Status: "active",
	}

	expected, err := DetailsFingerprint(
		original, "squad", "sandbox",
	)

	if err != nil || len(expected) != 32 {
		t.Fatal("Invalid fingerprint")
	}

	t.Run("Deterministic fingerprint", func(t *testing.T) {
		actual, err := DetailsFingerprint(
			original, "squad", "sandbox",
		)

		if err != nil || !bytes.Equal(expected, actual) {
			t.Fatal("Fingerprint is not deterministic")
		}
	})

	changes := []struct {
		name   string
		change func(*db.Beneficiary)
	}{
		{
			"Changed beneficiary identity",
			func(b *db.Beneficiary) {
				b.ID.Bytes[0] = 3
			},
		},
		{
			"Changed owner identity",
			func(b *db.Beneficiary) {
				b.UserID.Bytes[0] = 4
			},
		},
		{
			"Changed bank code",
			func(b *db.Beneficiary) {
				b.BankCode = "100005"
			},
		},
		{
			"Changed account number",
			func(b *db.Beneficiary) {
				b.AccountNumber = "9876543210"
			},
		},
		{
			"Changed account name",
			func(b *db.Beneficiary) {
				b.AccountName = "ANOTHER BENEFICIARY"
			},
		},
		{
			"Changed account name capitalization",
			func(b *db.Beneficiary) {
				b.AccountName = "Test Beneficiary"
			},
		},
	}

	for _, tc := range changes {
		t.Run(tc.name, func(t *testing.T) {
			modified := original
			tc.change(&modified)

			actual, err := DetailsFingerprint(
				modified, "squad", "sandbox",
			)

			if err != nil {
				t.Fatal(err)
			}

			if bytes.Equal(expected, actual) {
				t.Fatal("Modified details retained fingerprint")
			}
		})
	}

	t.Run("Nickname does not invalidate evidence", func(t *testing.T) {
		modified := original
		modified.Name = "Monthly Family Support"

		actual, err := DetailsFingerprint(
			modified, "squad", "sandbox",
		)

		if err != nil || !bytes.Equal(expected, actual) {
			t.Fatal("Nickname changed verification evidence")
		}
	})

	t.Run("Unsupported provider rejected", func(t *testing.T) {
		_, err := DetailsFingerprint(
			original, "unknown", "sandbox",
		)

		if err == nil {
			t.Fatal("Unsupported provider accepted")
		}
	})

	t.Run("Live environment rejected", func(t *testing.T) {
		_, err := DetailsFingerprint(
			original, "squad", "live",
		)

		if err == nil {
			t.Fatal("Live environment accepted")
		}
	})

	t.Run("Invalid owner rejected", func(t *testing.T) {
		modified := original
		modified.UserID = pgtype.UUID{}

		_, err := DetailsFingerprint(
			modified, "squad", "sandbox",
		)

		if err == nil {
			t.Fatal("Invalid owner accepted")
		}
	})
}
