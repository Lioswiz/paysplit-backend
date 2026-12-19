package squad

import (
	"context"
	"errors"
	"net/url"
)

var (
	ErrVirtualLookupMissing = errors.New(
		"virtual account transaction not found",
	)

	ErrVirtualLookupAmbiguous = errors.New(
		"ambiguous virtual account transaction",
	)

	ErrVirtualLookupInvalid = errors.New(
		"invalid virtual account transaction",
	)
)

type transactionSearchResult struct {
	Count int           `json:"count"`
	Rows  []Transaction `json:"rows"`
}

func validReference(value string) bool {
	if len(value) < 1 || len(value) > 255 {
		return false
	}

	for _, c := range value {
		if !(c >= 'a' && c <= 'z') &&
			!(c >= 'A' && c <= 'Z') &&
			!(c >= '0' && c <= '9') &&
			c != '-' && c != '_' {

			return false
		}
	}

	return true
}

func validLookupAccountNumber(
	accountNumber string,
) bool {

	if len(accountNumber) != 10 {
		return false
	}

	for _, digit := range accountNumber {
		if digit < '0' || digit > '9' {
			return false
		}
	}

	return true
}

// LookupIncomingVirtualAccountTransaction retrieves a
// transaction using the authenticated merchant API.
//
// A successful lookup does not authorize wallet credits.
// Account ownership and settlement must be verified separately.
func (c *Client) LookupIncomingVirtualAccountTransaction(
	ctx context.Context,
	reference string,
) (Transaction, error) {

	var empty Transaction

	if c == nil || !validReference(reference) {
		return empty, ErrVirtualLookupInvalid
	}

	params := url.Values{}
	params.Set("transactionReference", reference)

	var result transactionSearchResult

	err := c.get(
		ctx,
		"/virtual-account/merchant/transactions/all?"+
			params.Encode(),
		&result,
	)

	if err != nil {
		return empty, err
	}

	if result.Count == 0 && len(result.Rows) == 0 {
		return empty, ErrVirtualLookupMissing
	}

	if result.Count != 1 || len(result.Rows) != 1 {
		return empty, ErrVirtualLookupAmbiguous
	}

	txn := result.Rows[0]

	if txn.Reference != reference ||
		!validIdentifier(txn.Customer.Identifier) ||
		!validLookupAccountNumber(
			txn.VirtualAccountNumber,
		) ||
		txn.Currency != "NGN" ||
		txn.TransactionIndicator != "C" {

		return empty, ErrVirtualLookupInvalid
	}

	return txn, nil
}

func (c *Client) VerifyVirtualAccountTransaction(
	ctx context.Context,
	reference string,
	customerIdentifier string,
	accountNumber string,
) (Transaction, error) {

	var empty Transaction

	if !validReference(reference) {
		return empty, errors.New(
			"invalid transaction reference",
		)
	}

	if !validIdentifier(customerIdentifier) {
		return empty, errors.New(
			"invalid customer identifier",
		)
	}

	if !validLookupAccountNumber(accountNumber) {
		return empty, errors.New(
			"invalid virtual account number",
		)
	}

	txn, err := c.LookupIncomingVirtualAccountTransaction(
		ctx,
		reference,
	)

	if err != nil {
		return empty, err
	}

	if txn.Customer.Identifier != customerIdentifier {
		return empty, errors.New(
			"transaction customer mismatch",
		)
	}

	if txn.VirtualAccountNumber != accountNumber {
		return empty, errors.New(
			"transaction account mismatch",
		)
	}

	return txn, nil
}
