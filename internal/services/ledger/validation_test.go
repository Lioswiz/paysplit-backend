package ledger

import (
	"errors"
	"math"
	"testing"
)

func TestValidateEntries(t *testing.T) {
	tests := []struct {
		name    string
		entries []Entry
		wantErr error
	}{
		{
			"balanced transaction",
			[]Entry{
				{"asset", Debit, 10000},
				{"wallet", Credit, 10000},
			},
			nil,
		},
		{
			"multiple allocations",
			[]Entry{
				{"income", Debit, 100000},
				{"savings", Credit, 30000},
				{"available", Credit, 50000},
				{"beneficiary", Credit, 20000},
			},
			nil,
		},
		{
			"unbalanced transaction",
			[]Entry{
				{"asset", Debit, 10000},
				{"wallet", Credit, 9000},
			},
			ErrUnbalanced,
		},
		{
			"negative amount",
			[]Entry{
				{"asset", Debit, -10000},
				{"wallet", Credit, 10000},
			},
			ErrInvalidEntry,
		},
		{
			"zero amount",
			[]Entry{
				{"asset", Debit, 0},
				{"wallet", Credit, 0},
			},
			ErrInvalidEntry,
		},
		{
			"invalid entry type",
			[]Entry{
				{"asset", "invalid", 10000},
				{"wallet", Credit, 10000},
			},
			ErrInvalidEntry,
		},
		{
			"missing account",
			[]Entry{
				{"", Debit, 10000},
				{"wallet", Credit, 10000},
			},
			ErrInvalidEntry,
		},
		{
			"empty transaction",
			nil,
			ErrUnbalanced,
		},
		{
			"integer overflow",
			[]Entry{
				{"asset1", Debit, math.MaxInt64},
				{"asset2", Debit, 1},
				{"wallet", Credit, math.MaxInt64},
			},
			ErrOverflow,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateEntries(tt.entries)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf(
					"expected %v, got %v",
					tt.wantErr, err,
				)
			}
		})
	}
}
