package schedule

import (
	"testing"
	"time"
)

func TestClampedDateShortMonths(t *testing.T) {
	// Non-leap year February
	feb2026 := ClampedDate(2026, time.February, 31, WAT)
	if feb2026.Day() != 28 || feb2026.Month() != time.February {
		t.Fatalf("expected 2026-02-28, got %s", feb2026.Format("2006-01-02"))
	}

	// Leap year February
	feb2024 := ClampedDate(2024, time.February, 31, WAT)
	if feb2024.Day() != 29 || feb2024.Month() != time.February {
		t.Fatalf("expected 2024-02-29, got %s", feb2024.Format("2006-01-02"))
	}

	// 30-day month
	apr := ClampedDate(2026, time.April, 31, WAT)
	if apr.Day() != 30 || apr.Month() != time.April {
		t.Fatalf("expected 2026-04-30, got %s", apr.Format("2006-01-02"))
	}
}

func TestComputeEstimate(t *testing.T) {
	day := int16(31)

	// Mid-February 2026 without confirmed salary -> awaited, Feb 28 estimate
	now := time.Date(2026, time.February, 10, 10, 0, 0, 0, WAT)
	est := ComputeEstimate(&day, now, false)
	if !est.IsEstimate || !est.SalaryAwaited {
		t.Fatalf("expected estimate=true and salary_awaited=true, got %+v", est)
	}
	if est.NextExpectedSalary == nil || est.NextExpectedSalary.Format("2006-01-02") != "2026-02-28" {
		t.Fatalf("expected 2026-02-28, got %v", est.NextExpectedSalary)
	}

	// Already confirmed this month -> advances to March 31
	est2 := ComputeEstimate(&day, now, true)
	if est2.SalaryAwaited {
		t.Fatalf("expected salary_awaited=false when confirmed")
	}
	if est2.NextExpectedSalary == nil || est2.NextExpectedSalary.Format("2006-01-02") != "2026-03-31" {
		t.Fatalf("expected 2026-03-31, got %v", est2.NextExpectedSalary)
	}

	// Unconfigured
	estNil := ComputeEstimate(nil, now, false)
	if estNil.Label != "not_configured" || estNil.NextExpectedSalary != nil {
		t.Fatalf("expected not_configured, got %+v", estNil)
	}
}

func TestValidateSalaryDay(t *testing.T) {
	for _, invalid := range []int{-1, 0, 32, 100} {
		if err := ValidateSalaryDay(invalid); err == nil {
			t.Fatalf("expected error for day %d", invalid)
		}
	}
	for _, valid := range []int{1, 15, 28, 30, 31} {
		if err := ValidateSalaryDay(valid); err != nil {
			t.Fatalf("unexpected error for day %d: %v", valid, err)
		}
	}
}
