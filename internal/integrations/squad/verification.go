package squad

import (
	"context"
	"errors"
	"net/url"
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

	if len(accountNumber) != 10 {
		return empty, errors.New(
			"invalid virtual account number",
		)
	}

	for _, digit := range accountNumber {
		if digit < '0' || digit > '9' {
			return empty, errors.New(
				"invalid virtual account number",
			)
		}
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

	if result.Count != 1 || len(result.Rows) != 1 {
		return empty, errors.New(
			"transaction reference is missing or ambiguous",
		)
	}

	txn := result.Rows[0]

	if txn.Reference != reference {
		return empty, errors.New(
			"transaction reference mismatch",
		)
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

	if txn.Currency != "NGN" {
		return empty, errors.New(
			"unsupported transaction currency",
		)
	}

	if txn.TransactionIndicator != "C" {
		return empty, errors.New(
			"transaction is not an incoming credit",
		)
	}

	return txn, nil
}
