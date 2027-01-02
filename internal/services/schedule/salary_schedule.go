package schedule

import (
	"errors"
	"time"
)

var ErrInvalidSalaryDay = errors.New("expected salary day must be between 1 and 31")

// WAT is Nigeria's local timezone (UTC+1, no DST).
var WAT = time.FixedZone("WAT", 3600)

type Estimate struct {
	ExpectedSalaryDay  *int16     `json:"expected_salary_day"`
	NextExpectedSalary *time.Time `json:"next_expected_salary_date"`
	NextExpectedSplit  *time.Time `json:"next_expected_split_date"`
	Label              string     `json:"label"`
	IsEstimate         bool       `json:"is_estimate"`
	SalaryAwaited      bool       `json:"salary_awaited"`
	Note               string     `json:"note"`
}

func ValidateSalaryDay(day int) error {
	if day < 1 || day > 31 {
		return ErrInvalidSalaryDay
	}
	return nil
}

// ClampedDate returns the valid calendar date for year/month using desiredDay,
// clamping to the last calendar day in shorter months (e.g. Feb 28/29, Apr 30).
func ClampedDate(year int, month time.Month, desiredDay int, loc *time.Location) time.Time {
	if loc == nil {
		loc = WAT
	}
	lastDay := daysInMonth(year, month)
	day := desiredDay
	if day > lastDay {
		day = lastDay
	}
	if day < 1 {
		day = 1
	}
	return time.Date(year, month, day, 9, 0, 0, 0, loc)
}

func daysInMonth(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// ComputeEstimate calculates the next expected salary and split date estimates.
// Per FR-08, the expected date alone NEVER initiates a financial split;
// confirmed available salary is always required.
func ComputeEstimate(expectedDay *int16, now time.Time, hasConfirmedSalaryThisMonth bool) Estimate {
	if expectedDay == nil {
		return Estimate{
			Label:         "not_configured",
			IsEstimate:    true,
			SalaryAwaited: !hasConfirmedSalaryThisMonth,
			Note:          "Set your expected monthly salary day (1-31). Dates are estimates only; confirmed available salary is required to run splits.",
		}
	}

	day := int(*expectedDay)
	if day < 1 || day > 31 {
		return Estimate{
			Label:         "invalid_configuration",
			IsEstimate:    true,
			SalaryAwaited: !hasConfirmedSalaryThisMonth,
			Note:          "Expected salary day must be between 1 and 31.",
		}
	}

	localNow := now.In(WAT)
	candidate := ClampedDate(localNow.Year(), localNow.Month(), day, WAT)

	// If this month's date has already passed (or salary already confirmed this month),
	// point the next estimate to the following month.
	if hasConfirmedSalaryThisMonth || candidate.Before(time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, WAT)) {
		nextMonth := time.Date(localNow.Year(), localNow.Month(), 1, 0, 0, 0, 0, WAT).AddDate(0, 1, 0)
		candidate = ClampedDate(nextMonth.Year(), nextMonth.Month(), day, WAT)
	}

	splitEstimate := candidate
	label := "estimate"
	note := "Estimated next salary date. Expected date alone never triggers a split; confirmed available salary is required."
	if !hasConfirmedSalaryThisMonth {
		note = "Salary awaited. Estimated date only — splits execute automatically only after confirmed available salary settles."
	}

	return Estimate{
		ExpectedSalaryDay:  expectedDay,
		NextExpectedSalary: &candidate,
		NextExpectedSplit:  &splitEstimate,
		Label:              label,
		IsEstimate:         true,
		SalaryAwaited:      !hasConfirmedSalaryThisMonth,
		Note:               note,
	}
}
