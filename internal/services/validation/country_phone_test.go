package validation

import "testing"

func TestValidateCountryPhone(t *testing.T) {
	code, phone, err := ValidateCountryPhone("ng", "+234 801-234-5678")
	if err != nil || code != "NG" || phone != "+2348012345678" {
		t.Fatalf("expected NG +2348012345678, got %s %s %v", code, phone, err)
	}
	if _, _, err := ValidateCountryPhone("NG", "+447700900123"); err == nil {
		t.Fatal("expected mismatch error for UK phone with NG country")
	}
	if _, _, err := ValidateCountryPhone("ZZ", "+2348012345678"); err == nil {
		t.Fatal("expected error for unsupported country")
	}
}

func TestNormalizeKYCStatus(t *testing.T) {
	if s, _ := NormalizeKYCStatus("pending", false); s != "not_started" {
		t.Fatalf("expected not_started, got %s", s)
	}
	if s, _ := NormalizeKYCStatus("verified", true); s != "approved" {
		t.Fatalf("expected approved, got %s", s)
	}
	if s, _ := NormalizeKYCStatus("in_review", true); s != "pending_review" {
		t.Fatalf("expected pending_review, got %s", s)
	}
	if s, _ := NormalizeKYCStatus("failed", true); s != "action_required" {
		t.Fatalf("expected action_required, got %s", s)
	}
	if s, _ := NormalizeKYCStatus("expired", true); s != "re_verification_required" {
		t.Fatalf("expected re_verification_required, got %s", s)
	}
}

func TestCategoriesAndPriority(t *testing.T) {
	if c, err := NormalizeWalletCategory("Investment"); err != nil || c != "investment" {
		t.Fatalf("expected investment, got %s %v", c, err)
	}
	if _, err := NormalizeWalletCategory("crypto"); err == nil {
		t.Fatal("expected error for invalid wallet category")
	}
	if c, err := NormalizeBeneficiaryCategory("Family"); err != nil || c != "family" {
		t.Fatalf("expected family, got %s %v", c, err)
	}
	if err := ValidatePriority(0); err == nil {
		t.Fatal("expected error for priority 0")
	}
	if err := ValidatePriority(11); err == nil {
		t.Fatal("expected error for priority 11")
	}
	if err := ValidatePriority(1); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
