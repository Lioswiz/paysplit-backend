package beneficiary

import (
	"encoding/hex"
	"testing"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestPostgreSQLFingerprintCompatibility(t *testing.T) {

	destination := db.Beneficiary{
		ID: pgtype.UUID{
			Bytes: [16]byte{1},
			Valid: true,
		},
		UserID: pgtype.UUID{
			Bytes: [16]byte{2},
			Valid: true,
		},
		BankCode:      "100004",
		AccountNumber: "0123456789",
		AccountName:   "TEST BENEFICIARY",
		Provider: pgtype.Text{
			String: "squad",
			Valid:  true,
		},
		Status: "active",
	}

	const expected = "46c50c1151e9dbaf886cf622fc6c350a68a861671d2bca6c3371d85ef7dcff37"

	fingerprint, err := DetailsFingerprint(
		destination,
		"squad",
		"sandbox",
	)

	if err != nil {
		t.Fatal(err)
	}

	actual := hex.EncodeToString(fingerprint)

	if actual != expected {
		t.Fatalf(
			"Fingerprint mismatch: expected %s, got %s",
			expected,
			actual,
		)
	}

	t.Log("PASS: Go fingerprint matches PostgreSQL reference")
}
