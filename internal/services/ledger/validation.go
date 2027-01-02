package ledger

import (
	"errors"
	"math"
	"strings"
)

const (
	Debit  = "debit"
	Credit = "credit"
)

var (
	ErrInvalidEntry = errors.New("invalid ledger entry")
	ErrUnbalanced   = errors.New("unbalanced ledger transaction")
	ErrOverflow     = errors.New("ledger amount overflow")
)

type Entry struct {
	AccountID  string
	EntryType  string
	AmountKobo int64
}

func ValidateEntries(entries []Entry) error {
	if len(entries) < 2 {
		return ErrUnbalanced
	}

	var debits int64
	var credits int64

	for _, entry := range entries {
		if strings.TrimSpace(entry.AccountID) == "" ||
			entry.AmountKobo <= 0 {
			return ErrInvalidEntry
		}

		switch entry.EntryType {
		case Debit:
			if debits > math.MaxInt64-entry.AmountKobo {
				return ErrOverflow
			}
			debits += entry.AmountKobo

		case Credit:
			if credits > math.MaxInt64-entry.AmountKobo {
				return ErrOverflow
			}
			credits += entry.AmountKobo

		default:
			return ErrInvalidEntry
		}
	}

	if debits == 0 || credits == 0 || debits != credits {
		return ErrUnbalanced
	}

	return nil
}
