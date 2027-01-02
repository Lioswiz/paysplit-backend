package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"paysplit/internal/config"
	"paysplit/internal/integrations/prembly"
)

func main() {
	cfg := config.Load()

	client, err := prembly.NewClient(
		cfg.PremblyBaseURL,
		cfg.PremblySecretKey,
		cfg.PremblyMode,
	)

	if err != nil {
		log.Fatal(err)
	}

	fmt.Println("Prembly KYC integration test")
	fmt.Println("Environment: Sandbox")
	fmt.Println("-----------------------------")

	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)

	bvn, err := client.VerifyBVN(
		ctx,
		"54651333604",
	)

	cancel()

	if err != nil {
		log.Fatal("BVN request failed:", err)
	}

	printResult("BVN", bvn)

	ctx, cancel = context.WithTimeout(
		context.Background(),
		30*time.Second,
	)

	nin, err := client.VerifyNIN(
		ctx,
		"12345678901",
	)

	cancel()

	if err != nil {
		log.Fatal("NIN request failed:", err)
	}

	printResult("NIN", nin)

	if !bvn.Successful() || !nin.Successful() {
		log.Fatal("One or more KYC checks failed")
	}

	fmt.Println("-----------------------------")
	fmt.Println("All identity verification tests passed")
}

func printResult(
	verificationType string,
	result *prembly.VerificationResponse,
) {
	fmt.Println("Verification type:", verificationType)
	fmt.Println("Response code:", result.ResponseCode)
	fmt.Println("Successful:", result.Successful())
	fmt.Println("Sandbox:", result.Sandbox)
	fmt.Println("Provider reference available:",
		result.Verification.Reference != "")
	fmt.Println("-----------------------------")
}
