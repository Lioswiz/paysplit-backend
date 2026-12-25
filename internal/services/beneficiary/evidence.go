package beneficiary

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	db "paysplit/internal/database/sqlc"
)

var ErrBeneficiaryEvidence = errors.New(
	"beneficiary verification evidence is invalid",
)

// DetailsFingerprint binds verification evidence to the exact
// beneficiary identity and bank details.
//
// It does not independently authorize financial transfers.
func DetailsFingerprint(
	b db.Beneficiary,
	provider string,
	environment string,
) ([]byte, error) {

	if !b.ID.Valid ||
		!b.UserID.Valid ||
		b.ID.Bytes == ([16]byte{}) ||
		b.UserID.Bytes == ([16]byte{}) {
		return nil, ErrBeneficiaryEvidence
	}

	if provider != "squad" ||
		environment != "sandbox" {
		return nil, ErrBeneficiaryEvidence
	}

	if b.Provider.Valid &&
		b.Provider.String != provider {
		return nil, ErrBeneficiaryEvidence
	}

	if len(b.BankCode) != 6 ||
		!digitsOnly(b.BankCode) ||
		len(b.AccountNumber) != 10 ||
		!digitsOnly(b.AccountNumber) {
		return nil, ErrBeneficiaryEvidence
	}

	if _, valid := normalizeVerificationName(
		b.AccountName,
	); !valid {
		return nil, ErrBeneficiaryEvidence
	}

	payload, err := json.Marshal([]string{
		"paysplit-beneficiary-evidence-v1",
		hex.EncodeToString(b.UserID.Bytes[:]),
		hex.EncodeToString(b.ID.Bytes[:]),
		provider,
		environment,
		b.BankCode,
		b.AccountNumber,
		b.AccountName,
	})

	if err != nil {
		return nil, ErrBeneficiaryEvidence
	}

	fingerprint := sha256.Sum256(payload)

	return fingerprint[:], nil
}
