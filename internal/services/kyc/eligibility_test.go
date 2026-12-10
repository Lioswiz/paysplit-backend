package kyc

import "testing"

func TestEvaluateEligibility(t *testing.T) {

	tests := []struct {
		name        string
		account     string
		environment string
		status      string
		checks      map[string]string
		wantTier    int16
		wantAllowed bool
	}{
		{
			"unverified user",
			"active", "sandbox", "pending",
			nil, 0, false,
		},
		{
			"partially verified user",
			"active", "sandbox", "in_review",
			map[string]string{
				"bvn": "verified",
				"nin": "verified",
			},
			1, false,
		},
		{
			"fully verified user",
			"active", "sandbox", "verified",
			verifiedResults(), 2, true,
		},
		{
			"suspended user",
			"suspended", "sandbox", "verified",
			verifiedResults(), 0, false,
		},
		{
			"rejected verification",
			"active", "sandbox", "rejected",
			verifiedResults(), 0, false,
		},
		{
			"missing verification evidence",
			"active", "sandbox", "verified",
			nil, 0, false,
		},
		{
			"unsupported live environment",
			"active", "live", "verified",
			verifiedResults(), 0, false,
		},
		{
			"rejected biometric evidence",
			"active", "sandbox", "in_review",
			map[string]string{
				"bvn":      "verified",
				"nin":      "verified",
				"liveness": "rejected",
			},
			0, false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			result := EvaluateEligibility(
				tt.account,
				tt.environment,
				tt.status,
				tt.checks,
			)

			if result.Tier != tt.wantTier {
				t.Fatalf(
					"expected tier %d, got %d",
					tt.wantTier,
					result.Tier,
				)
			}

			if result.DisbursementAllowed != tt.wantAllowed {
				t.Fatal("unexpected disbursement eligibility")
			}

			if result.LiveDisbursementAllowed {
				t.Fatal("live disbursement must never be enabled")
			}
		})
	}
}

func TestCanDisburse(t *testing.T) {

	result := EvaluateEligibility(
		"active",
		"sandbox",
		"verified",
		verifiedResults(),
	)

	tests := []struct {
		name    string
		amount  int64
		used    int64
		allowed bool
	}{
		{"valid amount", 10000, 0, true},
		{"exact limit", TierTwoLimit, 0, true},
		{"above limit", TierTwoLimit + 1, 0, false},
		{"zero amount", 0, 0, false},
		{"negative amount", -100, 0, false},
		{"negative used amount", 100, -1, false},
		{"cumulative limit exceeded", 200, TierTwoLimit - 100, false},
		{"remaining limit", 100, TierTwoLimit - 100, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			got := result.CanDisburse(
				tt.amount,
				tt.used,
			)

			if got != tt.allowed {
				t.Fatalf(
					"expected %t, got %t",
					tt.allowed,
					got,
				)
			}
		})
	}
}
