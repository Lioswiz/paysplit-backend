package salaryexecution

import (
	"encoding/hex"
	"errors"
	"sort"

	"paysplit/internal/services/ledger"
	"paysplit/internal/services/splitengine"

	"github.com/jackc/pgx/v5/pgtype"
)

var ErrInvalidPlan = errors.New("invalid salary posting plan")

func validID(id pgtype.UUID) bool {
	return id.Valid && id.Bytes != ([16]byte{})
}

func uuidString(id pgtype.UUID) string {
	h := hex.EncodeToString(id.Bytes[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func BuildLedgerEntries(
	plan splitengine.AllocationPlan,
	asset pgtype.UUID,
	available pgtype.UUID,
	reserve pgtype.UUID,
	savings map[pgtype.UUID]pgtype.UUID,
) ([]ledger.Entry, error) {

	if plan.IncomeKobo <= 0 ||
		plan.AllocatedKobo < 0 ||
		plan.AllocatedKobo > plan.IncomeKobo ||
		plan.RemainingKobo != plan.IncomeKobo-plan.AllocatedKobo ||
		!validID(asset) ||
		!validID(available) ||
		asset == available {

		return nil, ErrInvalidPlan
	}

	credits := make(map[pgtype.UUID]int64)

	addCredit := func(id pgtype.UUID, amount int64) error {
		if !validID(id) || id == asset ||
			amount <= 0 ||
			credits[id] > plan.IncomeKobo-amount {
			return ErrInvalidPlan
		}

		credits[id] += amount
		return nil
	}

	var allocated int64

	for _, allocation := range plan.Allocations {

		amount := allocation.AmountKobo

		if amount < 0 ||
			amount > plan.AllocatedKobo-allocated {
			return nil, ErrInvalidPlan
		}

		if amount == 0 {
			continue
		}

		var destination pgtype.UUID

		switch allocation.DestinationType {
		case "wallet":
			destination = savings[allocation.WalletID]

			if destination == available ||
				destination == reserve {
				return nil, ErrInvalidPlan
			}

		case "beneficiary":
			destination = reserve

			if destination == available {
				return nil, ErrInvalidPlan
			}

		default:
			return nil, ErrInvalidPlan
		}

		if err := addCredit(destination, amount); err != nil {
			return nil, err
		}

		allocated += amount
	}

	if allocated != plan.AllocatedKobo {
		return nil, ErrInvalidPlan
	}

	if plan.RemainingKobo > 0 {
		if err := addCredit(
			available,
			plan.RemainingKobo,
		); err != nil {
			return nil, err
		}
	}

	if len(credits)+1 > 100 {
		return nil, ErrInvalidPlan
	}

	entries := []ledger.Entry{
		{
			AccountID:  uuidString(asset),
			EntryType:  "debit",
			AmountKobo: plan.IncomeKobo,
		},
	}

	ids := make([]pgtype.UUID, 0, len(credits))

	for id := range credits {
		ids = append(ids, id)
	}

	sort.Slice(ids, func(i, j int) bool {
		return uuidString(ids[i]) < uuidString(ids[j])
	})

	for _, id := range ids {
		entries = append(entries, ledger.Entry{
			AccountID:  uuidString(id),
			EntryType:  "credit",
			AmountKobo: credits[id],
		})
	}

	return entries, nil
}
