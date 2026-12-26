package salaryexecution

import (
	"context"
	"errors"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/beneficiary"
	"paysplit/internal/services/kyc"
	"paysplit/internal/services/ledger"
	"paysplit/internal/services/splitengine"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrInvalidRequest         = errors.New("invalid salary execution request")
	ErrIncomeUnavailable      = errors.New("settled income unavailable")
	ErrNotEligible            = errors.New("salary execution not permitted")
	ErrCycleUnavailable       = errors.New("salary cycle unavailable")
	ErrDestinationUnavailable = errors.New("salary destination unavailable")
	ErrExecutionConflict      = errors.New("salary execution conflict")
)

type Service struct {
	pool *pgxpool.Pool
}

type authorizedTransfer struct {
	splitengine.Allocation
	Destination db.Beneficiary
	Evidence    db.BeneficiaryVerification
}

type Result struct {
	Execution db.SplitExecution
	Replayed  bool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func monthPeriod(received time.Time) (pgtype.Date, pgtype.Date) {
	wat := time.FixedZone("WAT", 3600)
	local := received.In(wat)

	start := time.Date(
		local.Year(), local.Month(), 1,
		0, 0, 0, 0, time.UTC,
	)

	end := start.AddDate(0, 1, -1)

	return pgtype.Date{Time: start, Valid: true},
		pgtype.Date{Time: end, Valid: true}
}

// Execute is an internal operation. It does not send bank transfers.
// The income must already have been independently verified and settled.
func (s *Service) Execute(
	ctx context.Context,
	userID pgtype.UUID,
	incomeID pgtype.UUID,
	trigger string,
) (Result, error) {

	if !validID(userID) ||
		!validID(incomeID) ||
		(trigger != "manual" && trigger != "automatic") {
		return Result{}, ErrInvalidRequest
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel: pgx.ReadCommitted,
	})
	if err != nil {
		return Result{}, err
	}

	defer func() {
		cleanup, cancel := context.WithTimeout(
			context.Background(), 5*time.Second,
		)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()

	result, err := executeInTx(
		ctx, tx, userID, incomeID, trigger,
	)

	if err != nil {
		return Result{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return Result{}, err
	}

	return result, nil
}

func executeInTx(
	ctx context.Context,
	tx pgx.Tx,
	userID pgtype.UUID,
	incomeID pgtype.UUID,
	trigger string,
) (Result, error) {

	if !validID(userID) ||
		!validID(incomeID) ||
		(trigger != "manual" && trigger != "automatic") {
		return Result{}, ErrInvalidRequest
	}

	q := db.New(tx)

	// Serialize salary executions and rule changes for this user.
	var owner pgtype.UUID

	err := tx.QueryRow(ctx, `
        SELECT id FROM public.users
        WHERE id = $1 AND account_status = 'active'
        FOR UPDATE
    `, userID).Scan(&owner)

	if errors.Is(err, pgx.ErrNoRows) {
		return Result{}, ErrNotEligible
	}
	if err != nil {
		return Result{}, err
	}

	key := "salary:" + uuidString(incomeID)

	existing, err := q.GetSplitExecutionByIncome(
		ctx, db.GetSplitExecutionByIncomeParams{
			UserID:        userID,
			IncomeEventID: incomeID,
		},
	)

	if err == nil {
		if existing.IdempotencyKey != key {
			return Result{}, ErrExecutionConflict
		}
		return Result{Execution: existing, Replayed: true}, nil
	}

	if !errors.Is(err, pgx.ErrNoRows) {
		return Result{}, err
	}

	income, err := q.LockExecutableIncomeEvent(
		ctx, db.LockExecutableIncomeEventParams{
			ID:     incomeID,
			UserID: userID,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return Result{}, ErrIncomeUnavailable
	}
	if err != nil {
		return Result{}, err
	}

	if !income.ReceivedAt.Valid ||
		income.ReceivedAt.Time.IsZero() ||
		!income.SettledAt.Valid ||
		income.SettledAt.Time.IsZero() ||
		income.AmountKobo <= 0 ||
		income.FeeKobo < 0 ||
		income.FeeKobo > income.AmountKobo ||
		income.NetAmountKobo != income.AmountKobo-income.FeeKobo ||
		income.NetAmountKobo <= 0 {

		return Result{}, ErrIncomeUnavailable
	}

	eligibility, err := kyc.GetEligibility(ctx, q, userID)
	if err != nil {
		return Result{}, err
	}

	// Apply the limit to the entire net salary.
	if !eligibility.CanDisburse(income.NetAmountKobo, 0) {
		return Result{}, ErrNotEligible
	}

	start, end := monthPeriod(income.ReceivedAt.Time)

	cycle, err := q.GetUserPayCycleByPeriod(
		ctx, db.GetUserPayCycleByPeriodParams{
			UserID:      userID,
			PeriodStart: start,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		cycle, err = q.CreatePendingPayCycle(
			ctx, db.CreatePendingPayCycleParams{
				UserID:      userID,
				PeriodStart: start,
				PeriodEnd:   end,
			},
		)
	}

	if err != nil {
		return Result{}, err
	}

	cycle, err = q.LockUserPayCycle(
		ctx, db.LockUserPayCycleParams{
			ID:     cycle.ID,
			UserID: userID,
		},
	)

	if err != nil {
		return Result{}, err
	}

	if cycle.Status != "pending" ||
		!cycle.PeriodEnd.Valid ||
		!cycle.PeriodEnd.Time.Equal(end.Time) {

		return Result{}, ErrCycleUnavailable
	}

	_, err = q.GetSplitExecutionByPayCycle(
		ctx, db.GetSplitExecutionByPayCycleParams{
			UserID:     userID,
			PayCycleID: cycle.ID,
		},
	)

	if err == nil {
		return Result{}, ErrCycleUnavailable
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Result{}, err
	}

	rules, err := q.ListActiveSplitRules(ctx, userID)
	if err != nil {
		return Result{}, err
	}

	plan, err := splitengine.Calculate(
		income.NetAmountKobo, rules,
	)
	if err != nil {
		return Result{}, err
	}

	available, err := walletLedger(
		ctx, tx, userID, pgtype.UUID{}, "available",
	)
	if err != nil {
		return Result{}, err
	}

	savings := make(map[pgtype.UUID]pgtype.UUID)
	var transfers []authorizedTransfer

	for _, allocation := range plan.Allocations {

		if allocation.AmountKobo == 0 {
			continue
		}

		switch allocation.DestinationType {

		case "wallet":
			if _, ok := savings[allocation.WalletID]; ok {
				continue
			}

			account, err := walletLedger(
				ctx, tx, userID, allocation.WalletID, "savings",
			)
			if err != nil {
				return Result{}, err
			}

			savings[allocation.WalletID] = account

		case "beneficiary":

			destination, err := q.LockUserBeneficiary(
				ctx,
				db.LockUserBeneficiaryParams{
					ID:     allocation.BeneficiaryID,
					UserID: userID,
				},
			)

			if errors.Is(err, pgx.ErrNoRows) {
				return Result{}, ErrDestinationUnavailable
			}

			if err != nil {
				return Result{}, err
			}

			// Validate the locked beneficiary before reserving funds.
			// These prerequisites do not independently authorize payout.
			if err := beneficiary.ValidatePaymentPrerequisites(
				destination,
				userID,
				allocation.BeneficiaryID,
				income.Provider,
			); err != nil {
				return Result{}, ErrDestinationUnavailable
			}

			evidence, err := beneficiary.GetValidatedPaymentEvidence(
				ctx,
				q,
				destination,
				income.Provider,
				income.Environment,
			)

			if err != nil {
				if errors.Is(err, beneficiary.ErrBeneficiaryEvidence) {
					return Result{}, ErrDestinationUnavailable
				}

				return Result{}, err
			}

			transfers = append(transfers, authorizedTransfer{
				Allocation:  allocation,
				Destination: destination,
				Evidence:    evidence,
			})

		default:
			return Result{}, ErrInvalidPlan
		}
	}

	asset, err := controlAccount(
		ctx, tx, userID,
		"salary-clearing", "Settled salary funds", "asset",
	)
	if err != nil {
		return Result{}, err
	}

	var reserve pgtype.UUID

	if len(transfers) > 0 {
		reserve, err = controlAccount(
			ctx, tx, userID,
			"salary-reserve", "Pending salary transfers", "liability",
		)
		if err != nil {
			return Result{}, err
		}
	}

	entries, err := BuildLedgerEntries(
		plan, asset, available, reserve, savings,
	)

	if err != nil {
		return Result{}, err
	}

	_, err = q.StartPayCycle(
		ctx, db.StartPayCycleParams{
			ID:     cycle.ID,
			UserID: userID,
		},
	)

	if err != nil {
		return Result{}, err
	}

	execution, err := q.CreateProcessingSplitExecution(
		ctx, db.CreateProcessingSplitExecutionParams{
			UserID:              userID,
			PayCycleID:          cycle.ID,
			IncomeEventID:       incomeID,
			IdempotencyKey:      key,
			TriggerType:         trigger,
			AllocatedAmountKobo: plan.AllocatedKobo,
		},
	)

	if err != nil {
		return Result{}, err
	}

	for _, allocation := range transfers {
		reference := "salary-transfer:" +
			uuidString(incomeID) + ":" +
			uuidString(allocation.RuleID)

		_, err := q.CreatePendingSalaryTransfer(
			ctx, db.CreatePendingSalaryTransferParams{
				UserID:                   userID,
				SplitExecutionID:         execution.ID,
				BeneficiaryID:            allocation.BeneficiaryID,
				AmountKobo:               allocation.AmountKobo,
				Reference:                reference,
				Provider:                 income.Provider,
				VerificationID:           allocation.Evidence.ID,
				VerificationAttemptOrder: allocation.Evidence.AttemptOrder.Int64,
				DestinationFingerprint:   allocation.Evidence.DetailsFingerprint,
				DestinationBankCode:      allocation.Destination.BankCode,
				DestinationAccountNumber: allocation.Destination.AccountNumber,
				DestinationAccountName:   allocation.Destination.AccountName,
				DestinationRecipientCode: allocation.Destination.RecipientCode.String,
			},
		)

		if errors.Is(err, pgx.ErrNoRows) {
			return Result{}, ErrDestinationUnavailable
		}

		if err != nil {
			return Result{}, err
		}
	}

	posting, err := ledger.PostInTransaction(
		ctx, tx, ledger.PostRequest{
			UserID:          uuidString(userID),
			Reference:       key,
			Description:     "Verified net salary allocation",
			TransactionType: "income",
			Entries:         entries,
		},
	)

	if err != nil {
		return Result{}, err
	}

	if posting.Replayed {
		// A ledger posting without its corresponding execution
		// indicates inconsistent state. Do not allocate again.
		return Result{}, ErrExecutionConflict
	}

	if len(transfers) == 0 {
		execution, err = q.CompleteWalletOnlySplitExecution(
			ctx, db.CompleteWalletOnlySplitExecutionParams{
				ID:     execution.ID,
				UserID: userID,
			},
		)

		if err != nil {
			return Result{}, err
		}

		_, err = q.CompleteWalletOnlyPayCycle(
			ctx, db.CompleteWalletOnlyPayCycleParams{
				ID:     cycle.ID,
				UserID: userID,
			},
		)

		if err != nil {
			return Result{}, err
		}
	}

	return Result{
		Execution: execution,
	}, nil
}

func walletLedger(
	ctx context.Context,
	tx pgx.Tx,
	userID pgtype.UUID,
	walletID pgtype.UUID,
	walletType string,
) (pgtype.UUID, error) {

	var account pgtype.UUID

	err := tx.QueryRow(ctx, `
        SELECT la.id
        FROM public.wallets w
        JOIN public.ledger_accounts la
          ON la.wallet_id = w.id
         AND la.user_id = w.user_id
        WHERE w.user_id = $1
          AND ($2::uuid IS NULL OR w.id = $2::uuid)
          AND w.wallet_type = $3
          AND w.status = 'active'
          AND w.currency = 'NGN'
          AND la.account_type = 'liability'
          AND la.currency = 'NGN'
        FOR UPDATE OF w
    `, userID, walletID, walletType).Scan(&account)

	if errors.Is(err, pgx.ErrNoRows) {
		return pgtype.UUID{}, ErrDestinationUnavailable
	}

	return account, err
}

func controlAccount(
	ctx context.Context,
	tx pgx.Tx,
	userID pgtype.UUID,
	prefix string,
	name string,
	accountType string,
) (pgtype.UUID, error) {

	code := prefix + ":" + uuidString(userID)

	_, err := tx.Exec(ctx, `
        INSERT INTO public.ledger_accounts (
            user_id, account_code, name,
            account_type, currency
        )
        VALUES ($1, $2, $3, $4, 'NGN')
        ON CONFLICT (account_code) DO NOTHING
    `, userID, code, name, accountType)

	if err != nil {
		return pgtype.UUID{}, err
	}

	var id pgtype.UUID

	err = tx.QueryRow(ctx, `
        SELECT id FROM public.ledger_accounts
        WHERE account_code = $1
        AND user_id = $2
        AND wallet_id IS NULL
        AND account_type = $3
        AND currency = 'NGN'
    `, code, userID, accountType).Scan(&id)

	return id, err
}
