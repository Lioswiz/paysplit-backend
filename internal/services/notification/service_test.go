package notification

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestMandatoryVsOptionalPreferences(t *testing.T) {
	p := DefaultPreferences(pgtype.UUID{})
	p.EmailSalaryReceived = false
	p.EmailSecurityAlert = false
	p.InAppInsufficientFunds = false

	if shouldSendEmail("salary_received", p) {
		t.Fatal("expected optional salary_received email to respect opt-out")
	}
	if !shouldSendEmail("security_alert", p) {
		t.Fatal("expected mandatory security_alert email to ignore opt-out")
	}
	if !shouldSendEmail("transfer_failed", p) {
		t.Fatal("expected mandatory transfer_failed email to ignore opt-out")
	}
	if shouldCreateInApp("insufficient_funds", p) {
		t.Fatal("expected optional insufficient_funds in-app notification to respect opt-out")
	}
}
