package splitrule

import (
	"errors"
	"testing"
)

func fixedValue(v int64) *int64 {
	return &v
}

func percentageValue(v int32) *int32 {
	return &v
}

func TestValidateRequest(t *testing.T) {
	valid := RuleRequest{
		Name:            "Monthly Savings",
		DestinationType: "wallet",
		WalletID:        "11111111-1111-4111-8111-111111111111",
		AllocationType:  "percentage",
		PercentageBps:   percentageValue(2000),
		Priority:        1,
	}

	tests := []struct {
		name   string
		change func(*RuleRequest)
		valid  bool
	}{
		{"valid percentage", func(r *RuleRequest) {}, true},
		{"empty name", func(r *RuleRequest) {
			r.Name = ""
		}, false},
		{"invalid priority", func(r *RuleRequest) {
			r.Priority = 0
		}, false},
		{"missing destination", func(r *RuleRequest) {
			r.WalletID = ""
		}, false},
		{"invalid UUID", func(r *RuleRequest) {
			r.WalletID = "invalid"
		}, false},
		{"multiple destinations", func(r *RuleRequest) {
			r.BeneficiaryID = "22222222-2222-4222-8222-222222222222"
		}, false},
		{"invalid destination type", func(r *RuleRequest) {
			r.DestinationType = "unknown"
		}, false},
		{"zero percentage", func(r *RuleRequest) {
			r.PercentageBps = percentageValue(0)
		}, false},
		{"percentage above 100", func(r *RuleRequest) {
			r.PercentageBps = percentageValue(10001)
		}, false},
		{"exactly 100 percent", func(r *RuleRequest) {
			r.PercentageBps = percentageValue(10000)
		}, true},
		{"missing percentage", func(r *RuleRequest) {
			r.PercentageBps = nil
		}, false},
		{"both allocation values", func(r *RuleRequest) {
			r.FixedAmountKobo = fixedValue(100000)
		}, false},
		{"valid fixed allocation", func(r *RuleRequest) {
			r.AllocationType = "fixed"
			r.PercentageBps = nil
			r.FixedAmountKobo = fixedValue(10000000)
		}, true},
		{"negative fixed allocation", func(r *RuleRequest) {
			r.AllocationType = "fixed"
			r.PercentageBps = nil
			r.FixedAmountKobo = fixedValue(-10000)
		}, false},
		{"zero fixed allocation", func(r *RuleRequest) {
			r.AllocationType = "fixed"
			r.PercentageBps = nil
			r.FixedAmountKobo = fixedValue(0)
		}, false},
		{"invalid allocation type", func(r *RuleRequest) {
			r.AllocationType = "unknown"
		}, false},
		{"valid beneficiary destination", func(r *RuleRequest) {
			r.DestinationType = "beneficiary"
			r.WalletID = ""
			r.BeneficiaryID = "22222222-2222-4222-8222-222222222222"
		}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := valid
			tt.change(&req)

			err := ValidateRequest(req)

			if (err == nil) != tt.valid {
				t.Fatalf("Unexpected validation result: %v", err)
			}
		})
	}
}

func TestValidatePercentageTotal(t *testing.T) {
	tests := []struct {
		name       string
		existing   int64
		additional int32
		wantErr    error
	}{
		{"first allocation", 0, 2000, nil},
		{"multiple allocations", 4000, 3000, nil},
		{"exactly 100 percent", 8000, 2000, nil},
		{"exceeds 100 percent", 8000, 3000, ErrPercentageLimit},
		{"already full", 10000, 1, ErrPercentageLimit},
		{"invalid existing total", -1, 1000, ErrPercentageLimit},
		{"negative additional", 1000, -100, ErrPercentageLimit},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidatePercentageTotal(
				tt.existing,
				tt.additional,
			)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf(
					"Expected %v, got %v",
					tt.wantErr,
					err,
				)
			}
		})
	}
}
