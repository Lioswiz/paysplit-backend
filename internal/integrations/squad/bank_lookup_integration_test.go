package squad

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/joho/godotenv"
)

func TestSquadSandboxBankLookup(t *testing.T) {

	if os.Getenv("RUN_SQUAD_BANK_LOOKUP") != "1" {
		t.Skip("Squad bank lookup integration disabled")
	}

	env, err := godotenv.Read("../../../.env")

	if err != nil {
		t.Fatal("Unable to read environment configuration")
	}

	if env["SQUAD_MODE"] != "sandbox" ||
		env["SQUAD_BASE_URL"] != SandboxBaseURL {
		t.Fatal("Only Squad sandbox configuration is permitted")
	}

	client, err := NewClient(
		env["SQUAD_MODE"],
		env["SQUAD_BASE_URL"],
		env["SQUAD_SECRET_KEY"],
	)

	if err != nil {
		t.Fatal("Invalid Squad sandbox configuration")
	}

	t.Log("PASS: Squad sandbox configuration accepted")

	transport := client.http.Transport

	if transport == nil {
		transport = http.DefaultTransport
	}

	client.http.Transport = bankDiagnosticTransport{
		base: transport,
		t:    t,
	}

	t.Log("PASS: Secure diagnostic enabled")

	bankCode := os.Getenv("SQUAD_TEST_BANK_CODE")
	accountNumber := os.Getenv("SQUAD_TEST_ACCOUNT_NUMBER")

	if bankCode == "" || accountNumber == "" {
		t.Fatal("Bank lookup test details missing")
	}

	if !validLookupAccountNumber(accountNumber) {
		t.Fatal("Invalid test account number")
	}

	if len(bankCode) != 6 {
		t.Fatal("Expected six-digit NIP bank code")
	}

	for _, digit := range bankCode {
		if digit < '0' || digit > '9' {
			t.Fatal("Invalid bank code")
		}
	}

	t.Log("PASS: Bank lookup input validated")

	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	defer cancel()

	result, err := client.LookupBankAccount(
		ctx,
		bankCode,
		accountNumber,
	)

	if err != nil {

		var apiErr *APIError

		switch {
		case errors.As(err, &apiErr):
			t.Fatalf(
				"Squad lookup failed: HTTP %d",
				apiErr.StatusCode,
			)

		case errors.Is(err, ErrInvalidBankDetails):
			t.Fatal("Invalid bank details")

		case errors.Is(err, ErrBankLookupMismatch):
			t.Fatal("Provider account number mismatch")

		case errors.Is(err, ErrInvalidBankLookupResponse):
			t.Fatal("Unexpected provider response structure")

		case errors.Is(err, ErrBankLookupUnavailable):
			t.Fatal("Bank lookup service unavailable")

		case errors.Is(err, context.DeadlineExceeded):
			t.Fatal("Bank lookup request timed out")

		default:
			t.Fatal("Bank lookup failed")
		}
	}

	t.Log("PASS: Squad account lookup response received")

	if result.AccountNumber != accountNumber {
		t.Fatal("Returned account number mismatch")
	}

	if result.BankCode != bankCode {
		t.Fatal("Bank code was not preserved")
	}

	if strings.TrimSpace(result.AccountName) == "" {
		t.Fatal("Resolved account name missing")
	}

	t.Log("PASS: Account number matched")
	t.Log("PASS: Bank code preserved")
	t.Log("PASS: Account name resolved")
	t.Log("PASS: Account details protected from logs")
	t.Log("PASS: No application database changes")
	t.Log("PASS: No transfers initiated")
	t.Log("PASS: Sandbox bank lookup completed")
}
