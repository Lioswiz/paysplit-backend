package squad

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"unicode"
)

var (
	ErrInvalidBankDetails = errors.New(
		"invalid bank account details",
	)

	ErrBankLookupUnavailable = errors.New(
		"bank account lookup unavailable",
	)

	ErrBankLookupMismatch = errors.New(
		"bank account lookup identity mismatch",
	)

	ErrInvalidBankLookupResponse = errors.New(
		"invalid bank account lookup response",
	)
)

var bankNIPCodePattern = regexp.MustCompile(
	`^[0-9]{6}$`,
)

type BankAccountLookup struct {
	BankCode      string
	AccountNumber string
	AccountName   string
}

type bankLookupRequest struct {
	BankCode      string `json:"bank_code"`
	AccountNumber string `json:"account_number"`
}

type bankLookupResponse struct {
	AccountName   string `json:"account_name"`
	AccountNumber string `json:"account_number"`
}

func validBankAccountName(name string) bool {

	if name == "" ||
		len(name) > 200 ||
		strings.TrimSpace(name) != name {
		return false
	}

	hasLetter := false

	for _, character := range name {

		if unicode.IsControl(character) ||
			character == unicode.ReplacementChar {
			return false
		}

		if unicode.IsLetter(character) {
			hasLetter = true
		}
	}

	return hasLetter
}

// LookupBankAccount resolves the name associated with
// a bank account using the Squad sandbox.
//
// This method does not initiate a transfer or authorize
// a beneficiary for financial execution.
func (c *Client) LookupBankAccount(
	ctx context.Context,
	bankCode string,
	accountNumber string,
) (BankAccountLookup, error) {

	var empty BankAccountLookup

	if c == nil ||
		c.http == nil ||
		c.baseURL != SandboxBaseURL ||
		!strings.HasPrefix(c.secretKey, "sandbox_sk_") ||
		len(c.secretKey) <= len("sandbox_sk_") {

		return empty, ErrBankLookupUnavailable
	}

	if !bankNIPCodePattern.MatchString(bankCode) ||
		!validLookupAccountNumber(accountNumber) {

		return empty, ErrInvalidBankDetails
	}

	if err := ctx.Err(); err != nil {
		return empty, err
	}

	payload, err := json.Marshal(
		bankLookupRequest{
			BankCode:      bankCode,
			AccountNumber: accountNumber,
		},
	)

	if err != nil {
		return empty, ErrInvalidBankDetails
	}

	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.baseURL+"/payout/account/lookup",
		bytes.NewReader(payload),
	)

	if err != nil {
		return empty, ErrBankLookupUnavailable
	}

	request.Header.Set(
		"Authorization",
		"Bearer "+c.secretKey,
	)

	request.Header.Set(
		"Content-Type",
		"application/json",
	)

	request.Header.Set(
		"Accept",
		"application/json",
	)

	response, err := c.http.Do(request)

	if err != nil {
		if ctx.Err() != nil {
			return empty, ctx.Err()
		}

		return empty, ErrBankLookupUnavailable
	}

	defer response.Body.Close()

	if response.StatusCode < 200 ||
		response.StatusCode >= 300 {

		return empty, &APIError{
			StatusCode: response.StatusCode,
		}
	}

	raw, err := io.ReadAll(
		io.LimitReader(
			response.Body,
			maxResponseSize+1,
		),
	)

	if err != nil ||
		len(raw) == 0 ||
		len(raw) > maxResponseSize {

		return empty, ErrInvalidBankLookupResponse
	}

	var result envelope

	if err := json.Unmarshal(raw, &result); err != nil {
		return empty, ErrInvalidBankLookupResponse
	}

	if !result.Success ||
		result.Status < 200 ||
		result.Status >= 300 {

		return empty, ErrBankLookupUnavailable
	}

	var account bankLookupResponse

	if err := json.Unmarshal(
		result.Data,
		&account,
	); err != nil {

		return empty, ErrInvalidBankLookupResponse
	}

	if !validLookupAccountNumber(
		account.AccountNumber,
	) {
		return empty, ErrInvalidBankLookupResponse
	}

	if account.AccountNumber != accountNumber {
		return empty, ErrBankLookupMismatch
	}

	name := strings.TrimSpace(account.AccountName)

	if !validBankAccountName(name) {
		return empty, ErrInvalidBankLookupResponse
	}

	return BankAccountLookup{
		BankCode:      bankCode,
		AccountNumber: account.AccountNumber,
		AccountName:   name,
	}, nil
}
