package ledger

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// PostInTransaction posts ledger entries within an existing
// database transaction using a savepoint.
//
// The caller must roll back the outer transaction if any
// part of the financial operation fails.
//
// Ledger entries are not permanently committed until the
// outer transaction commits successfully.
func PostInTransaction(
	ctx context.Context,
	tx pgx.Tx,
	req PostRequest,
) (PostResult, error) {

	if tx == nil {
		return PostResult{}, ErrInvalidTransaction
	}

	savepoint, err := tx.Begin(ctx)
	if err != nil {
		return PostResult{}, err
	}

	defer func() {
		cleanup, cancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer cancel()

		_ = savepoint.Rollback(cleanup)
	}()

	result, err := postInTx(
		ctx,
		savepoint,
		req,
	)

	if err != nil {
		return PostResult{}, err
	}

	if err := savepoint.Commit(ctx); err != nil {
		return PostResult{}, err
	}

	return result, nil
}
