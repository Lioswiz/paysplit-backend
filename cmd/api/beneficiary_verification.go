package main

import (
	"log"
	"os"

	"paysplit/internal/handlers"
	"paysplit/internal/integrations/squad"
	"paysplit/internal/services/beneficiary"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

func registerBeneficiaryVerification(
	routes *gin.RouterGroup,
	pool *pgxpool.Pool,
) {

	registerDisabled := func() {

		handler := handlers.NewBeneficiaryVerificationHandler(
			nil,
			false,
		)

		handler.Register(routes)
	}

	if os.Getenv(
		"ENABLE_SANDBOX_BENEFICIARY_VERIFICATION",
	) != "1" {

		log.Println("Beneficiary verification disabled")

		registerDisabled()
		return
	}

	if os.Getenv("SQUAD_MODE") != "sandbox" {

		log.Println(
			"Beneficiary verification disabled: sandbox mode required",
		)

		registerDisabled()
		return
	}

	client, err := squad.NewClient(
		os.Getenv("SQUAD_MODE"),
		os.Getenv("SQUAD_BASE_URL"),
		os.Getenv("SQUAD_SECRET_KEY"),
	)

	if err != nil {

		log.Println(
			"Beneficiary verification disabled: invalid provider configuration",
		)

		registerDisabled()
		return
	}

	service, err := beneficiary.NewVerificationService(
		pool,
		client,
	)

	if err != nil {

		log.Println(
			"Beneficiary verification disabled: service unavailable",
		)

		registerDisabled()
		return
	}

	handler := handlers.NewBeneficiaryVerificationHandler(
		service,
		true,
	)

	handler.Register(routes)

	log.Println(
		"Squad sandbox beneficiary verification enabled",
	)
}
