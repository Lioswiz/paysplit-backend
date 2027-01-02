package splitrule

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	db "paysplit/internal/database/sqlc"
)

var (
	ErrInvalidRule        = errors.New("invalid split rule")
	ErrRuleNotFound       = errors.New("split rule not found")
	ErrInvalidDestination = errors.New("invalid split destination")
	ErrPercentageLimit    = errors.New("total active percentages exceed 100 percent")
	ErrInactiveUser       = errors.New("user account is not active")
)

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

type RuleRequest struct {
	Name            string `json:"name"`
	DestinationType string `json:"destination_type"`
	WalletID        string `json:"wallet_id"`
	BeneficiaryID   string `json:"beneficiary_id"`
	AllocationType  string `json:"allocation_type"`
	FixedAmountKobo *int64 `json:"fixed_amount_kobo"`
	PercentageBps   *int32 `json:"percentage_bps"`
	Priority        int32  `json:"priority"`
	IsActive        *bool  `json:"is_active"`
}

func parseID(value string) (pgtype.UUID, error) {
	var id pgtype.UUID

	if err := id.Scan(value); err != nil || !id.Valid {
		return id, ErrInvalidRule
	}

	if id.Bytes == ([16]byte{}) {
		return id, ErrInvalidRule
	}

	return id, nil
}

func ValidateRequest(req RuleRequest) error {
	name := strings.TrimSpace(req.Name)

	if !utf8.ValidString(name) ||
		utf8.RuneCountInString(name) < 2 ||
		utf8.RuneCountInString(name) > 150 {
		return ErrInvalidRule
	}

	for _, r := range name {
		if unicode.IsControl(r) {
			return ErrInvalidRule
		}
	}

	if req.Priority < 1 {
		return ErrInvalidRule
	}

	switch req.DestinationType {
	case "wallet":
		if req.WalletID == "" || req.BeneficiaryID != "" {
			return ErrInvalidDestination
		}

		if _, err := parseID(req.WalletID); err != nil {
			return ErrInvalidDestination
		}

	case "beneficiary":
		if req.BeneficiaryID == "" || req.WalletID != "" {
			return ErrInvalidDestination
		}

		if _, err := parseID(req.BeneficiaryID); err != nil {
			return ErrInvalidDestination
		}

	default:
		return ErrInvalidDestination
	}

	switch req.AllocationType {
	case "fixed":
		if req.FixedAmountKobo == nil ||
			*req.FixedAmountKobo <= 0 ||
			req.PercentageBps != nil {
			return ErrInvalidRule
		}

	case "percentage":
		if req.PercentageBps == nil ||
			*req.PercentageBps < 1 ||
			*req.PercentageBps > 10000 ||
			req.FixedAmountKobo != nil {
			return ErrInvalidRule
		}

	default:
		return ErrInvalidRule
	}

	return nil
}

func ValidatePercentageTotal(
	existing int64,
	additional int32,
) error {
	if existing < 0 ||
		existing > 10000 ||
		additional < 0 ||
		additional > 10000 ||
		existing > 10000-int64(additional) {
		return ErrPercentageLimit
	}

	return nil
}

func lockOwner(
	ctx context.Context,
	q *db.Queries,
	uid pgtype.UUID,
) error {
	_, err := q.LockSplitRuleOwner(ctx, uid)

	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInactiveUser
	}

	return err
}

func lockDestination(
	ctx context.Context,
	q *db.Queries,
	uid pgtype.UUID,
	req RuleRequest,
) (pgtype.UUID, pgtype.UUID, error) {
	var walletID pgtype.UUID
	var beneficiaryID pgtype.UUID

	switch req.DestinationType {
	case "wallet":
		walletID, _ = parseID(req.WalletID)

		w, err := q.LockUserWallet(
			ctx,
			db.LockUserWalletParams{
				ID:     walletID,
				UserID: uid,
			},
		)

		if errors.Is(err, pgx.ErrNoRows) {
			return walletID, beneficiaryID, ErrInvalidDestination
		}

		if err != nil {
			return walletID, beneficiaryID, err
		}

		if w.Status != "active" ||
			w.WalletType != "savings" ||
			w.Currency != "NGN" {
			return walletID, beneficiaryID, ErrInvalidDestination
		}

	case "beneficiary":
		beneficiaryID, _ = parseID(req.BeneficiaryID)

		b, err := q.LockUserBeneficiary(
			ctx,
			db.LockUserBeneficiaryParams{
				ID:     beneficiaryID,
				UserID: uid,
			},
		)

		if errors.Is(err, pgx.ErrNoRows) {
			return walletID, beneficiaryID, ErrInvalidDestination
		}

		if err != nil {
			return walletID, beneficiaryID, err
		}

		if b.Status != "active" {
			return walletID, beneficiaryID, ErrInvalidDestination
		}

	default:
		return walletID, beneficiaryID, ErrInvalidDestination
	}

	return walletID, beneficiaryID, nil
}

func allocationValues(
	req RuleRequest,
) (pgtype.Int8, pgtype.Int4) {
	var fixed pgtype.Int8
	var percentage pgtype.Int4

	if req.FixedAmountKobo != nil {
		fixed = pgtype.Int8{
			Int64: *req.FixedAmountKobo,
			Valid: true,
		}
	}

	if req.PercentageBps != nil {
		percentage = pgtype.Int4{
			Int32: *req.PercentageBps,
			Valid: true,
		}
	}

	return fixed, percentage
}

func (s *Service) Create(
	ctx context.Context,
	user string,
	req RuleRequest,
) (db.SplitRule, error) {
	var empty db.SplitRule

	uid, err := parseID(user)
	if err != nil {
		return empty, err
	}

	if err := ValidateRequest(req); err != nil {
		return empty, err
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel: pgx.ReadCommitted,
	})
	if err != nil {
		return empty, err
	}

	defer tx.Rollback(context.Background())

	q := db.New(tx)

	if err := lockOwner(ctx, q, uid); err != nil {
		return empty, err
	}

	wid, bid, err := lockDestination(ctx, q, uid, req)
	if err != nil {
		return empty, err
	}

	active := true
	if req.IsActive != nil {
		active = *req.IsActive
	}

	if active && req.AllocationType == "percentage" {
		total, err := q.GetActivePercentageTotal(ctx, uid)

		if err != nil {
			return empty, err
		}

		if err := ValidatePercentageTotal(
			total, *req.PercentageBps,
		); err != nil {
			return empty, err
		}
	}

	fixed, percentage := allocationValues(req)

	result, err := q.CreateSplitRule(
		ctx,
		db.CreateSplitRuleParams{
			UserID:          uid,
			Name:            strings.TrimSpace(req.Name),
			DestinationType: req.DestinationType,
			WalletID:        wid,
			BeneficiaryID:   bid,
			AllocationType:  req.AllocationType,
			FixedAmountKobo: fixed,
			PercentageBps:   percentage,
			Priority:        req.Priority,
			IsActive:        active,
		},
	)

	if err != nil {
		return empty, err
	}

	if err := tx.Commit(ctx); err != nil {
		return empty, err
	}

	return result, nil
}

func (s *Service) List(
	ctx context.Context,
	user string,
) ([]db.SplitRule, error) {
	uid, err := parseID(user)
	if err != nil {
		return nil, err
	}

	return db.New(s.pool).ListUserSplitRules(ctx, uid)
}

func (s *Service) Get(
	ctx context.Context,
	user string,
	ruleID string,
) (db.SplitRule, error) {
	var empty db.SplitRule

	uid, err := parseID(user)
	if err != nil {
		return empty, err
	}

	rid, err := parseID(ruleID)
	if err != nil {
		return empty, err
	}

	result, err := db.New(s.pool).GetUserSplitRule(
		ctx,
		db.GetUserSplitRuleParams{
			ID:     rid,
			UserID: uid,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return empty, ErrRuleNotFound
	}

	return result, err
}

func (s *Service) Update(
	ctx context.Context,
	user string,
	ruleID string,
	req RuleRequest,
) (db.SplitRule, error) {
	var empty db.SplitRule

	uid, err := parseID(user)
	if err != nil {
		return empty, err
	}

	rid, err := parseID(ruleID)
	if err != nil {
		return empty, err
	}

	if err := ValidateRequest(req); err != nil {
		return empty, err
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel: pgx.ReadCommitted,
	})
	if err != nil {
		return empty, err
	}

	defer tx.Rollback(context.Background())

	q := db.New(tx)

	if err := lockOwner(ctx, q, uid); err != nil {
		return empty, err
	}

	current, err := q.LockUserSplitRule(
		ctx,
		db.LockUserSplitRuleParams{
			ID:     rid,
			UserID: uid,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return empty, ErrRuleNotFound
	}

	if err != nil {
		return empty, err
	}

	wid, bid, err := lockDestination(ctx, q, uid, req)
	if err != nil {
		return empty, err
	}

	active := current.IsActive
	if req.IsActive != nil {
		active = *req.IsActive
	}

	if active && req.AllocationType == "percentage" {
		total, err := q.GetOtherActivePercentageTotal(
			ctx,
			db.GetOtherActivePercentageTotalParams{
				UserID: uid,
				ID:     rid,
			},
		)

		if err != nil {
			return empty, err
		}

		if err := ValidatePercentageTotal(
			total, *req.PercentageBps,
		); err != nil {
			return empty, err
		}
	}

	fixed, percentage := allocationValues(req)

	result, err := q.UpdateSplitRule(
		ctx,
		db.UpdateSplitRuleParams{
			ID:              rid,
			UserID:          uid,
			Name:            strings.TrimSpace(req.Name),
			DestinationType: req.DestinationType,
			WalletID:        wid,
			BeneficiaryID:   bid,
			AllocationType:  req.AllocationType,
			FixedAmountKobo: fixed,
			PercentageBps:   percentage,
			Priority:        req.Priority,
			IsActive:        active,
		},
	)

	if err != nil {
		return empty, err
	}

	if err := tx.Commit(ctx); err != nil {
		return empty, err
	}

	return result, nil
}

func (s *Service) Deactivate(
	ctx context.Context,
	user string,
	ruleID string,
) (db.SplitRule, error) {
	var empty db.SplitRule

	uid, err := parseID(user)
	if err != nil {
		return empty, err
	}

	rid, err := parseID(ruleID)
	if err != nil {
		return empty, err
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel: pgx.ReadCommitted,
	})
	if err != nil {
		return empty, err
	}

	defer tx.Rollback(context.Background())

	q := db.New(tx)

	if err := lockOwner(ctx, q, uid); err != nil {
		return empty, err
	}

	result, err := q.DeactivateSplitRule(
		ctx,
		db.DeactivateSplitRuleParams{
			ID:     rid,
			UserID: uid,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return empty, ErrRuleNotFound
	}

	if err != nil {
		return empty, err
	}

	if err := tx.Commit(ctx); err != nil {
		return empty, err
	}

	return result, nil
}
