package squad

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestVerifiedSettlement(t *testing.T) {

	settledAt := "2026-12-16T09:30:00Z"

	now := time.Date(
		2026, 12, 16, 10, 0, 0, 0, time.UTC,
	)

	valid := Transaction{
		Reference:              "TEST-SALARY-001",
		VirtualAccountNumber:   "1234567890",
		PrincipalAmount:        "600000.00",
		FeeCharged:             "250.00",
		SettledAmount:          "599750.00",
		Currency:               "NGN",
		TransactionIndicator:   "C",
		TransactionDate:        "2026-12-16T09:00:00Z",
		MerchantSettlementDate: &settledAt,
		FrozenTransaction:      json.RawMessage("false"),
	}

	valid.Customer.Identifier = "TESTCUSTOMER001"

	providerError := errors.New("provider unavailable")

	tests := []struct {
		name        string
		modify      func(*Transaction)
		unit        VirtualAmountUnit
		providerErr error
		wantErr     bool
	}{
		{
			name: "valid settled payment",
			unit: VirtualAmountUnit("naira"),
		},
		{
			name:        "provider verification failure",
			unit:        VirtualAmountUnit("naira"),
			providerErr: providerError,
			wantErr:     true,
		},
		{
			name: "unsettled payment",
			modify: func(tx *Transaction) {
				tx.MerchantSettlementDate = nil
			},
			unit:    VirtualAmountUnit("naira"),
			wantErr: true,
		},
		{
			name: "frozen payment",
			modify: func(tx *Transaction) {
				tx.FrozenTransaction = json.RawMessage("true")
			},
			unit:    VirtualAmountUnit("naira"),
			wantErr: true,
		},
		{
			name: "unknown freeze status",
			modify: func(tx *Transaction) {
				tx.FrozenTransaction = json.RawMessage("null")
			},
			unit:    VirtualAmountUnit("naira"),
			wantErr: true,
		},
		{
			name: "missing freeze status",
			modify: func(tx *Transaction) {
				tx.FrozenTransaction = nil
			},
			unit:    VirtualAmountUnit("naira"),
			wantErr: true,
		},
		{
			name: "incorrect net amount",
			modify: func(tx *Transaction) {
				tx.SettledAmount = "600000.00"
			},
			unit:    VirtualAmountUnit("naira"),
			wantErr: true,
		},
		{
			name:    "incorrect currency unit",
			unit:    VirtualAmountUnit("unknown"),
			wantErr: true,
		},
		{
			name: "future settlement",
			modify: func(tx *Transaction) {
				future := "2026-12-17T09:30:00Z"
				tx.MerchantSettlementDate = &future
			},
			unit:    VirtualAmountUnit("naira"),
			wantErr: true,
		},
		{
			name: "settlement before payment",
			modify: func(tx *Transaction) {
				earlier := "2026-12-16T08:00:00Z"
				tx.MerchantSettlementDate = &earlier
			},
			unit:    VirtualAmountUnit("naira"),
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			txn := valid

			if tt.modify != nil {
				tt.modify(&txn)
			}

			calls := 0

			verifier := func(
				ctx context.Context,
				reference string,
				customerIdentifier string,
				accountNumber string,
			) (Transaction, error) {

				calls++

				if reference != valid.Reference ||
					customerIdentifier != valid.Customer.Identifier ||
					accountNumber != valid.VirtualAccountNumber {
					t.Fatal("incorrect verification parameters")
				}

				return txn, tt.providerErr
			}

			result, evidence, err := verifySettledTransaction(
				context.Background(),
				verifier,
				valid.Reference,
				valid.Customer.Identifier,
				valid.VirtualAccountNumber,
				tt.unit,
				now,
			)

			if calls != 1 {
				t.Fatalf("expected one verification, got %d", calls)
			}

			if tt.wantErr {

				if err == nil {
					t.Fatal("expected payment rejection")
				}

				if !reflect.DeepEqual(result, Transaction{}) ||
					!reflect.DeepEqual(evidence, SettlementEvidence{}) {
					t.Fatal("rejected payment returned financial evidence")
				}

				if tt.providerErr != nil &&
					!errors.Is(err, tt.providerErr) {
					t.Fatal("provider error not preserved")
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if result.Reference != valid.Reference {
				t.Fatal("incorrect verified transaction")
			}

			expected, err := ValidateSettlementEvidence(
				valid.PrincipalAmount,
				valid.FeeCharged,
				valid.SettledAmount,
				tt.unit,
				valid.TransactionDate,
				valid.MerchantSettlementDate,
				valid.FrozenTransaction,
				now,
			)

			if err != nil {
				t.Fatal(err)
			}

			if !reflect.DeepEqual(evidence, expected) {
				t.Fatal("incorrect settlement evidence")
			}
		})
	}
}
