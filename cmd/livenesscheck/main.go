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

	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)

	defer cancel()

	const sampleImage = "/9j/4AAQSkZJRgABAQEBLAEsAAD/4QBWRXhpZgAATU0AKg=="

	result, err := client.VerifyLiveness(
		ctx,
		sampleImage,
	)

	if err != nil {
		log.Fatal("Liveness request failed:", err)
	}

	fmt.Println("PaySplit Facial Liveness Test")
	fmt.Println("-----------------------------")
	fmt.Println("Provider: Prembly")
	fmt.Println("Environment: Sandbox")
	fmt.Println("Response code:", result.ResponseCode)
	fmt.Println("Successful:", result.Successful())
	fmt.Println("Provider status:", result.Verification.Status)

	if result.Data.ConfidencePercentage != nil {
		fmt.Printf(
			"Confidence: %.4f%%\n",
			*result.Data.ConfidencePercentage,
		)
	} else {
		fmt.Println("Confidence: unavailable")
	}

	fmt.Println(
		"Provider reference available:",
		result.Verification.Reference != "",
	)

	fmt.Println(
		"Liveness decision:",
		result.LivenessDecision(),
	)

	fmt.Println("Sandbox test data:", result.Sandbox)

	if result.LivenessDecision() != "passed" {
		log.Fatal("Liveness sandbox test did not pass")
	}

	fmt.Println("-----------------------------")
	fmt.Println("Liveness integration test passed")
}
