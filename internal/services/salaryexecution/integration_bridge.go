//go:build paysplit_integration

package salaryexecution

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func IntegrationExecuteAutomatic(
	ctx context.Context,
	tx pgx.Tx,
	userID pgtype.UUID,
	incomeID pgtype.UUID,
) (Result, error) {

	if tx == nil {
		return Result{}, ErrInvalidRequest
	}

	return executeInTx(
		ctx,
		tx,
		userID,
		incomeID,
		"automatic",
	)
}
