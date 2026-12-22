package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"paysplit/internal/integrations/squad"

	"github.com/joho/godotenv"
)

func main() {
	    if err := godotenv.Load(); err != nil {
        log.Fatal("Unable to load or parse .env file")
    }

    fmt.Println("PASS: Environment file loaded")
    fmt.Println("Sandbox mode configured:",
        os.Getenv("SQUAD_MODE") == "sandbox")
    fmt.Println("Sandbox URL configured:",
        os.Getenv("SQUAD_BASE_URL") == squad.SandboxBaseURL)
    fmt.Println("Secret key configured:",
        os.Getenv("SQUAD_SECRET_KEY") != "")

	ctx, cancel := context.WithTimeout(
		context.Background(),
		120*time.Second,
	)
	defer cancel()

	client, err := squad.NewClient(
		os.Getenv("SQUAD_MODE"),
		os.Getenv("SQUAD_BASE_URL"),
		os.Getenv("SQUAD_SECRET_KEY"),
	)

	if err != nil {
		log.Fatal(err)
	}

	fmt.Println("PASS: Sandbox configuration accepted")

	customerID := "PAYSPLITTEST001"

	account, err := client.GetVirtualAccount(
		ctx,
		customerID,
	)

	if err != nil {
		log.Fatal("Virtual account lookup failed")
	}

	fmt.Println("PASS: Virtual account retrieved")

	transactions, err := client.ListCustomerTransactions(
		ctx,
		customerID,
	)

	if err != nil {
		log.Fatal("Transaction history lookup failed")
	}

	fmt.Println("Transactions found:", len(transactions))

	if len(transactions) == 0 {
		fmt.Println("No sandbox transactions available")
		return
	}

	limit := len(transactions)

	if limit > 5 {
		limit = 5
	}

	for i := 0; i < limit; i++ {

		txn, err := client.VerifyVirtualAccountTransaction(
			ctx,
			transactions[i].Reference,
			customerID,
			account.VirtualAccountNumber,
		)

		if err != nil {
			log.Fatal("Direct transaction verification failed")
		}

		fmt.Println()
		fmt.Println("--------------------------------")
		fmt.Println("Transaction number:", i+1)
		fmt.Println("PASS: Transaction identity verified")
		fmt.Println("Currency:", txn.Currency)
		fmt.Println("Indicator:", txn.TransactionIndicator)
		fmt.Println("Principal:", txn.PrincipalAmount)
		fmt.Println("Fee:", txn.FeeCharged)
		fmt.Println("Settled amount:", txn.SettledAmount)

		switch string(bytes.TrimSpace(
			txn.FrozenTransaction,
		)) {
		case "true":
			fmt.Println("Frozen status: TRUE")
		case "false":
			fmt.Println("Frozen status: FALSE")
		case "null":
			fmt.Println("Frozen status: NULL")
		case "":
			fmt.Println("Frozen status: MISSING")
		default:
			fmt.Println("Frozen status: UNRECOGNIZED")
		}

		if txn.MerchantSettlementDate == nil {
			fmt.Println("Settlement date: NULL OR MISSING")
		} else if *txn.MerchantSettlementDate == "" {
			fmt.Println("Settlement date: EMPTY")
		} else {
			fmt.Println("Settlement date: PRESENT")
		}

		units := []squad.VirtualAmountUnit{
			squad.AmountUnitNaira,
			squad.AmountUnitKobo,
		}

		for _, unit := range units {

			fmt.Println()
			fmt.Println("Candidate amount unit:", unit)

			amounts, err := squad.ReconcileVirtualAmounts(
				txn.PrincipalAmount,
				txn.FeeCharged,
				txn.SettledAmount,
				unit,
			)

			if err != nil {
				fmt.Println("Amount reconciliation: FAILED")
			} else {
				fmt.Println("Amount reconciliation: PASSED")
				fmt.Println("Gross in kobo:", amounts.GrossKobo)
				fmt.Println("Fee in kobo:", amounts.FeeKobo)
				fmt.Println("Net in kobo:", amounts.NetKobo)
			}

			_, err = squad.ValidateSettlementEvidence(
				txn.PrincipalAmount,
				txn.FeeCharged,
				txn.SettledAmount,
				unit,
				txn.TransactionDate,
				txn.MerchantSettlementDate,
				txn.FrozenTransaction,
				time.Now().UTC(),
			)

			switch {
			case err == nil:
				fmt.Println("Settlement evidence: VALID")

			case errors.Is(err, squad.ErrSettlementPending):
				fmt.Println("Settlement evidence: PENDING")

			case errors.Is(err, squad.ErrFrozenPayment):
				fmt.Println("Settlement evidence: FROZEN")

			case errors.Is(err, squad.ErrSettlementUncertain):
				fmt.Println("Settlement evidence: UNCERTAIN")

			case errors.Is(err, squad.ErrInvalidSettlement):
				fmt.Println("Settlement evidence: INVALID")

			case errors.Is(err, squad.ErrAmountMismatch):
				fmt.Println("Settlement evidence: AMOUNT MISMATCH")

			default:
				fmt.Println("Settlement evidence: REJECTED")
			}
		}
	}

	fmt.Println()
	fmt.Println("--------------------------------")
	fmt.Println("READ-ONLY SETTLEMENT DIAGNOSTIC COMPLETE")
	fmt.Println("No wallet balances modified")
	fmt.Println("No database records modified")
	fmt.Println("No transfers initiated")
	fmt.Println("Provider amount unit remains unconfirmed")
}
