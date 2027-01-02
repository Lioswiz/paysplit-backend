package squad

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/joho/godotenv"
)

func TestSquadSandboxWalletBalance(t *testing.T) {

	if os.Getenv("RUN_SQUAD_BALANCE_INTEGRATION") != "1" {
		t.Skip("Squad wallet balance integration disabled")
	}

	env, err := godotenv.Read("../../../.env")

	if err != nil {
		t.Fatal("Unable to read local environment configuration")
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

	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	defer cancel()

	var result struct {
		Balance  json.RawMessage `json:"balance"`
		Currency string          `json:"currency_id"`
	}

	err = client.get(
		ctx,
		"/merchant/balance?currency_id=NGN",
		&result,
	)

	if err != nil {
		var apiErr *APIError

		if errors.As(err, &apiErr) {
			t.Fatalf(
				"Squad balance request failed: HTTP %d",
				apiErr.StatusCode,
			)
		}

		t.Fatal("Squad balance request failed")
	}

	t.Log("PASS: Merchant wallet response received")

	if result.Currency != "NGN" {
		t.Fatal("Missing or unexpected wallet currency")
	}

	if len(result.Balance) == 0 ||
		string(result.Balance) == "null" {
		t.Fatal("Wallet balance is missing")
	}

	var amount string

	if result.Balance[0] == '"' {

		if err := json.Unmarshal(
			result.Balance,
			&amount,
		); err != nil {
			t.Fatal("Invalid wallet balance string")
		}

	} else {
		amount = string(result.Balance)
	}

	balanceKobo, err := ParseAmountKobo(
		amount,
		AmountUnitKobo,
	)

	if err != nil {
		t.Fatal("Wallet balance format requires investigation")
	}

	t.Log("PASS: Wallet currency NGN")

	t.Logf(
		"Raw provider balance: %s",
		amount,
	)

	t.Logf(
		"Candidate balance in kobo: %d",
		balanceKobo,
	)

	t.Logf(
		"Candidate balance in naira: NGN %d.%02d",
		balanceKobo/100,
		balanceKobo%100,
	)

	if balanceKobo == 0 {
		t.Log("INFO: Merchant wallet balance is zero")
	}

	if balanceKobo == 9975000 {
		t.Log("INFO: Balance matches previous settlement amount")
	}

	t.Log("PASS: Read-only wallet balance request completed")
	t.Log("PASS: No transfers initiated")
	t.Log("PASS: No application database changes")
}
