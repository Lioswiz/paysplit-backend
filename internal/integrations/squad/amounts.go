package squad

import (
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var (
	ErrInvalidPaymentAmount = errors.New("invalid payment amount")
	ErrAmountMismatch       = errors.New("payment amounts do not reconcile")
)

type VirtualAmountUnit string

const (
	AmountUnitNaira VirtualAmountUnit = "naira"
	AmountUnitKobo  VirtualAmountUnit = "kobo"
)

type ReconciledAmounts struct {
	GrossKobo int64
	FeeKobo   int64
	NetKobo   int64
}

var decimalAmountPattern = regexp.MustCompile(
	`^[0-9]+(\.[0-9]{1,2})?$`,
)

func ParseAmountKobo(
	value string,
	unit VirtualAmountUnit,
) (int64, error) {

	if len(value) == 0 ||
		len(value) > 32 ||
		!decimalAmountPattern.MatchString(value) {
		return 0, ErrInvalidPaymentAmount
	}

	parts := strings.SplitN(value, ".", 2)

	whole, err := strconv.ParseInt(parts[0], 10, 64)

	if err != nil {
		return 0, ErrInvalidPaymentAmount
	}

	var fraction int64

	if len(parts) == 2 {
		digits := parts[1]

		if len(digits) == 1 {
			digits += "0"
		}

		fraction, err = strconv.ParseInt(
			digits, 10, 64,
		)

		if err != nil {
			return 0, ErrInvalidPaymentAmount
		}
	}

	switch unit {

	case AmountUnitNaira:

		if whole > (math.MaxInt64-fraction)/100 {
			return 0, ErrInvalidPaymentAmount
		}

		return whole*100 + fraction, nil

	case AmountUnitKobo:

		// Fractional kobo cannot be represented.
		if fraction != 0 {
			return 0, ErrInvalidPaymentAmount
		}

		return whole, nil

	default:
		return 0, ErrInvalidPaymentAmount
	}
}

func ReconcileVirtualAmounts(
	principal string,
	fee string,
	settled string,
	unit VirtualAmountUnit,
) (ReconciledAmounts, error) {

	gross, err := ParseAmountKobo(principal, unit)

	if err != nil {
		return ReconciledAmounts{}, err
	}

	charges, err := ParseAmountKobo(fee, unit)

	if err != nil {
		return ReconciledAmounts{}, err
	}

	net, err := ParseAmountKobo(settled, unit)

	if err != nil {
		return ReconciledAmounts{}, err
	}

	if gross <= 0 ||
		charges > gross ||
		net != gross-charges {

		return ReconciledAmounts{}, ErrAmountMismatch
	}

	return ReconciledAmounts{
		GrossKobo: gross,
		FeeKobo:   charges,
		NetKobo:   net,
	}, nil
}
