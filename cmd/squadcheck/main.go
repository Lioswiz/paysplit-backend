package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"paysplit/internal/integrations/squad"
)

func main() {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		90*time.Second,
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

	fmt.Println("PASS: Squad sandbox configuration")

	customerID := "PAYSPLITTEST001"

	account, err := client.GetVirtualAccount(
		ctx,
		customerID,
	)

	if err != nil {
		log.Fatal(err)
	}

	fmt.Println("PASS: Virtual account retrieved")
	fmt.Println("Customer identifier:",
		account.CustomerIdentifier)
	fmt.Println("Bank code:", account.BankCode)
	fmt.Println("Account ending:",
		account.VirtualAccountNumber[6:])

	transactions, err := client.ListCustomerTransactions(
		ctx,
		customerID,
	)

	if err != nil {
		log.Fatal(err)
	}

	fmt.Println("PASS: Transaction history retrieved")
	fmt.Println("Transactions found:", len(transactions))

	for _, txn := range transactions {
		verified, err := client.VerifyVirtualAccountTransaction(
			ctx,
			txn.Reference,
			customerID,
			account.VirtualAccountNumber,
		)

		if err != nil {
			log.Fatal(err)
		}

		fmt.Println("PASS: Direct transaction verification")

		txn = verified

		if txn.VirtualAccountNumber !=
			account.VirtualAccountNumber ||
			txn.Customer.Identifier != customerID {
			log.Fatal("Transaction identity mismatch")
		}

		fmt.Println("---------------------------")
		fmt.Println("Reference:", txn.Reference)
		fmt.Println("Currency:", txn.Currency)
		fmt.Println("Principal (provider units):",
			txn.PrincipalAmount)
		fmt.Println("Fee (provider units):",
			txn.FeeCharged)
		fmt.Println("Net amount (provider units):",
			txn.SettledAmount)
		fmt.Println("Indicator:",
			txn.TransactionIndicator)

		if txn.MerchantSettlementDate == nil ||
			*txn.MerchantSettlementDate == "" {
			fmt.Println("Settlement: Not confirmed")
		} else {
			fmt.Println("Settlement date reported:",
				*txn.MerchantSettlementDate)
		}
	}

	fmt.Println("---------------------------")
	fmt.Println("No balances or financial records modified")
	fmt.Println("ALL SQUAD CONNECTION CHECKS PASSED")
}
