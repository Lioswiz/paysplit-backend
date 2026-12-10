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

	const sampleImage = "/9j/4AAQSkZJRgABAQEBLAEsAAD/4QBWRXhpZgAATU0AKg=="

	fmt.Println("PaySplit Facial Matching Test")
	fmt.Println("Environment: Sandbox")
	fmt.Println("-----------------------------")

	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)

	bvn, err := client.VerifyBVNWithFace(
		ctx,
		"54651333604",
		sampleImage,
	)

	cancel()

	if err != nil {
		log.Fatal("BVN facial matching failed:", err)
	}

	printResult("BVN facial matching", bvn)

	ctx, cancel = context.WithTimeout(
		context.Background(),
		30*time.Second,
	)

	nin, err := client.VerifyNINWithFace(
		ctx,
		"12345678901",
		sampleImage,
	)

	cancel()

	if err != nil {
		log.Fatal("NIN facial matching failed:", err)
	}

	printResult("NIN facial matching", nin)

	if bvn.FaceMatchDecision() != "passed" ||
		nin.FaceMatchDecision() != "passed" {

		log.Fatal("Facial matching tests failed")
	}

	fmt.Println("All facial matching tests passed")
}

func printResult(
	name string,
	result *prembly.VerificationResponse,
) {
	fmt.Println("Verification:", name)
	fmt.Println("Response code:", result.ResponseCode)
	fmt.Println("Provider status:", result.Verification.Status)

	face := result.FaceMatchResult()

	if face != nil {
		if face.Status != nil {
			fmt.Println("Face matched:", *face.Status)
		}

		fmt.Println("Face response code:", face.ResponseCode)

		if face.Confidence != nil {
			fmt.Println("Raw confidence:", *face.Confidence)
		}
	}

	fmt.Println(
		"Provider reference available:",
		result.Verification.Reference != "",
	)

	fmt.Println("Decision:", result.FaceMatchDecision())
	fmt.Println("Sandbox:", result.Sandbox)
	fmt.Println("-----------------------------")
}
