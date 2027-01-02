package splitrule

import (
	"context"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/splitengine"
)

func (s *Service) Preview(
	ctx context.Context,
	user string,
	incomeKobo int64,
) (splitengine.AllocationPlan, error) {
	var empty splitengine.AllocationPlan

	uid, err := parseID(user)
	if err != nil {
		return empty, err
	}

	if incomeKobo <= 0 {
		return empty, splitengine.ErrInvalidIncome
	}

	rules, err := db.New(s.pool).ListActiveSplitRules(
		ctx,
		uid,
	)

	if err != nil {
		return empty, err
	}

	return splitengine.Calculate(
		incomeKobo,
		rules,
	)
}
