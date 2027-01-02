//go:build paysplit_integration

package incomeevent

import (
	"context"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/integrations/squad"

	"github.com/jackc/pgx/v5"
)

func IntegrationIngestSquadIncome(
	ctx context.Context,
	tx pgx.Tx,
	txn squad.Transaction,
	unit squad.VirtualAmountUnit,
	now time.Time,
) (RecordResult, error) {

	if tx == nil {
		return RecordResult{}, ErrInvalidPayment
	}

	return ingestVerifiedSquadTransaction(
		ctx,
		db.New(tx),
		txn,
		unit,
		now,
	)
}
