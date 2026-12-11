package beneficiary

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
	ErrInvalidBeneficiary       = errors.New("invalid beneficiary details")
	ErrBeneficiaryNotFound      = errors.New("beneficiary not found")
	ErrBeneficiaryNotArchivable = errors.New("beneficiary cannot be archived")
	ErrActiveSplitRules         = errors.New("beneficiary has active split rules")
	ErrOutstandingTransfers     = errors.New("beneficiary has outstanding transfers")
)

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

type CreateRequest struct {
	Name          string `json:"name"`
	BankName      string `json:"bank_name"`
	BankCode      string `json:"bank_code"`
	AccountName   string `json:"account_name"`
	AccountNumber string `json:"account_number"`
}

func parseID(value string) (pgtype.UUID, error) {
	var id pgtype.UUID

	if err := id.Scan(value); err != nil || !id.Valid {
		return id, ErrInvalidBeneficiary
	}

	return id, nil
}

func validText(value string, min, max int) bool {
	value = strings.TrimSpace(value)

	if !utf8.ValidString(value) {
		return false
	}

	length := utf8.RuneCountInString(value)

	if length < min || length > max {
		return false
	}

	for _, character := range value {
		if unicode.IsControl(character) {
			return false
		}
	}

	return true
}

func digitsOnly(value string) bool {
	if value == "" {
		return false
	}

	for _, character := range value {
		if character < '0' || character > '9' {
			return false
		}
	}

	return true
}

func ValidateName(name string) error {
	if !validText(name, 2, 150) {
		return ErrInvalidBeneficiary
	}

	return nil
}

func ValidateRequest(req CreateRequest) error {
	if ValidateName(req.Name) != nil ||
		!validText(req.BankName, 2, 150) ||
		!validText(req.AccountName, 2, 150) {
		return ErrInvalidBeneficiary
	}

	if len(req.AccountNumber) != 10 ||
		!digitsOnly(req.AccountNumber) {
		return ErrInvalidBeneficiary
	}

	if len(req.BankCode) < 3 ||
		len(req.BankCode) > 20 ||
		!digitsOnly(req.BankCode) {
		return ErrInvalidBeneficiary
	}

	return nil
}

func (s *Service) Create(
	ctx context.Context,
	user string,
	req CreateRequest,
) (db.Beneficiary, error) {
	uid, err := parseID(user)
	if err != nil {
		return db.Beneficiary{}, err
	}

	req.Name = strings.TrimSpace(req.Name)
	req.BankName = strings.TrimSpace(req.BankName)
	req.BankCode = strings.TrimSpace(req.BankCode)
	req.AccountName = strings.TrimSpace(req.AccountName)
	req.AccountNumber = strings.TrimSpace(req.AccountNumber)

	if err := ValidateRequest(req); err != nil {
		return db.Beneficiary{}, err
	}

	return db.New(s.pool).CreateBeneficiary(
		ctx,
		db.CreateBeneficiaryParams{
			UserID:        uid,
			Name:          req.Name,
			BankName:      req.BankName,
			BankCode:      req.BankCode,
			AccountName:   req.AccountName,
			AccountNumber: req.AccountNumber,
		},
	)
}

func (s *Service) List(
	ctx context.Context,
	user string,
) ([]db.Beneficiary, error) {
	uid, err := parseID(user)
	if err != nil {
		return nil, err
	}

	return db.New(s.pool).ListUserBeneficiaries(ctx, uid)
}

func (s *Service) Get(
	ctx context.Context,
	user string,
	beneficiaryID string,
) (db.Beneficiary, error) {
	uid, err := parseID(user)
	if err != nil {
		return db.Beneficiary{}, err
	}

	bid, err := parseID(beneficiaryID)
	if err != nil {
		return db.Beneficiary{}, err
	}

	result, err := db.New(s.pool).GetUserBeneficiary(
		ctx,
		db.GetUserBeneficiaryParams{
			ID:     bid,
			UserID: uid,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return db.Beneficiary{}, ErrBeneficiaryNotFound
	}

	return result, err
}

func (s *Service) Rename(
	ctx context.Context,
	user string,
	beneficiaryID string,
	name string,
) (db.Beneficiary, error) {
	uid, err := parseID(user)
	if err != nil {
		return db.Beneficiary{}, err
	}

	bid, err := parseID(beneficiaryID)
	if err != nil {
		return db.Beneficiary{}, err
	}

	name = strings.TrimSpace(name)

	if err := ValidateName(name); err != nil {
		return db.Beneficiary{}, err
	}

	result, err := db.New(s.pool).RenameBeneficiary(
		ctx,
		db.RenameBeneficiaryParams{
			ID:     bid,
			UserID: uid,
			Name:   name,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return db.Beneficiary{}, ErrBeneficiaryNotFound
	}

	return result, err
}

func (s *Service) Archive(
	ctx context.Context,
	user string,
	beneficiaryID string,
) (db.Beneficiary, error) {
	uid, err := parseID(user)
	if err != nil {
		return db.Beneficiary{}, err
	}

	bid, err := parseID(beneficiaryID)
	if err != nil {
		return db.Beneficiary{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return db.Beneficiary{}, err
	}

	defer tx.Rollback(context.Background())

	q := db.New(tx)

	result, err := q.LockUserBeneficiary(
		ctx,
		db.LockUserBeneficiaryParams{
			ID:     bid,
			UserID: uid,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return db.Beneficiary{}, ErrBeneficiaryNotFound
	}

	if err != nil {
		return db.Beneficiary{}, err
	}

	if result.Status == "archived" {
		return result, nil
	}

	if result.Status != "active" {
		return db.Beneficiary{}, ErrBeneficiaryNotArchivable
	}

	hasRules, err := q.HasActiveBeneficiarySplitRules(
		ctx,
		db.HasActiveBeneficiarySplitRulesParams{
			BeneficiaryID: bid,
			UserID:        uid,
		},
	)

	if err != nil {
		return db.Beneficiary{}, err
	}

	if hasRules {
		return db.Beneficiary{}, ErrActiveSplitRules
	}

	hasTransfers, err := q.HasOutstandingBeneficiaryTransfers(
		ctx,
		db.HasOutstandingBeneficiaryTransfersParams{
			BeneficiaryID: bid,
			UserID:        uid,
		},
	)

	if err != nil {
		return db.Beneficiary{}, err
	}

	if hasTransfers {
		return db.Beneficiary{}, ErrOutstandingTransfers
	}

	archived, err := q.ArchiveBeneficiary(
		ctx,
		db.ArchiveBeneficiaryParams{
			ID:     bid,
			UserID: uid,
		},
	)

	if err != nil {
		return db.Beneficiary{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return db.Beneficiary{}, err
	}

	return archived, nil
}
