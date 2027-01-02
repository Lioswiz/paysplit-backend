package statement

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestGenerateCSVAndReconciliation(t *testing.T) {
	data := StatementData{
		Title:       "PaySplit Account Statement",
		AccountName: "Terna Test",
		PeriodLabel: "2026-12-01 to 2026-12-31",
		GeneratedAt: time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC),
		Currency:    "NGN",
		Lines: []Line{
			{Date: "2026-12-01", Reference: "SAL-1", Type: "salary_receipt", Description: "Salary", Source: "squad", Destination: "Collection", AmountKobo: 60000000, Currency: "NGN", Status: "successful"},
			{Date: "2026-12-01", Reference: "WAL-1", Type: "wallet_allocation", Description: "=Savings", Source: "Salary", Destination: "Savings", AmountKobo: 12000000, Currency: "NGN", Status: "successful"},
			{Date: "2026-12-01", Reference: "TRF-1", Type: "beneficiary_transfer", Description: "Rent", Source: "Salary", Destination: "Landlord", AmountKobo: 10000000, Currency: "NGN", Status: "successful"},
			{Date: "2026-12-02", Reference: "TRF-2", Type: "beneficiary_transfer", Description: "Pending", Source: "Salary", Destination: "Other", AmountKobo: 5000000, Currency: "NGN", Status: "pending"},
		},
	}

	csvBytes, err := GenerateCSV(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	content := string(csvBytes)
	if !strings.Contains(content, "'=Savings") {
		t.Fatal("expected CSV formula injection protection on =Savings")
	}
	if !strings.Contains(content, "NGN 380000.00") {
		t.Fatalf("expected reconciled remainder NGN 380000.00 (excluding pending), got:\n%s", content)
	}
}

func TestGeneratePDFValidHeaderAndEOF(t *testing.T) {
	data := StatementData{
		Title:       "PaySplit Account Statement",
		AccountName: "Terna Test",
		PeriodLabel: "December 2026",
		GeneratedAt: time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC),
		Currency:    "NGN",
		Lines: []Line{
			{Date: "2026-12-01", Reference: "SAL-1", Type: "salary_receipt", Description: "Salary", AmountKobo: 60000000, Currency: "NGN", Status: "successful"},
		},
	}
	pdf := GeneratePDF(data)
	if !bytes.HasPrefix(pdf, []byte("%PDF-1.4\n")) {
		t.Fatal("PDF missing %PDF-1.4 header")
	}
	if !bytes.Contains(pdf, []byte("startxref")) || !bytes.HasSuffix(bytes.TrimSpace(pdf), []byte("%%EOF")) {
		t.Fatal("PDF missing xref/EOF trailer")
	}
	if !bytes.Contains(pdf, []byte("NGN 600000.00")) {
		t.Fatal("PDF missing formatted salary total")
	}
}
