package validation

import (
	"errors"
	"regexp"
	"strings"
)

var (
	ErrInvalidCountry     = errors.New("unsupported or invalid country code")
	ErrInvalidPhone       = errors.New("phone number does not match the selected country format")
	ErrInvalidCategory    = errors.New("invalid category")
	ErrInvalidPriority    = errors.New("priority must be between 1 and 10")
	ErrPasswordMismatch   = errors.New("password and confirm_password do not match")
	ErrWeakPassword       = errors.New("password must be 8-72 characters with at least one letter and one digit")
)

type CountryRule struct {
	Code        string
	Name        string
	DialCode    string
	Currency    string
	KYCProvider string
	Pattern     *regexp.Regexp
	Example     string
}

var supportedCountries = map[string]CountryRule{
	"NG": {
		Code:        "NG",
		Name:        "Nigeria",
		DialCode:    "+234",
		Currency:    "NGN",
		KYCProvider: "prembly",
		Pattern:     regexp.MustCompile(`^\+234[789][01]\d{8}$`),
		Example:     "+2348012345678",
	},
	"GH": {
		Code:        "GH",
		Name:        "Ghana",
		DialCode:    "+233",
		Currency:    "GHS",
		KYCProvider: "unconfigured",
		Pattern:     regexp.MustCompile(`^\+233[235]\d{8}$`),
		Example:     "+233201234567",
	},
	"KE": {
		Code:        "KE",
		Name:        "Kenya",
		DialCode:    "+254",
		Currency:    "KES",
		KYCProvider: "unconfigured",
		Pattern:     regexp.MustCompile(`^\+254[17]\d{8}$`),
		Example:     "+254712345678",
	},
	"ZA": {
		Code:        "ZA",
		Name:        "South Africa",
		DialCode:    "+27",
		Currency:    "ZAR",
		KYCProvider: "unconfigured",
		Pattern:     regexp.MustCompile(`^\+27[1-8]\d{8}$`),
		Example:     "+27821234567",
	},
	"GB": {
		Code:        "GB",
		Name:        "United Kingdom",
		DialCode:    "+44",
		Currency:    "GBP",
		KYCProvider: "unconfigured",
		Pattern:     regexp.MustCompile(`^\+447\d{9}$`),
		Example:     "+447700900123",
	},
	"US": {
		Code:        "US",
		Name:        "United States",
		DialCode:    "+1",
		Currency:    "USD",
		KYCProvider: "unconfigured",
		Pattern:     regexp.MustCompile(`^\+1[2-9]\d{9}$`),
		Example:     "+12025550123",
	},
}

func SupportedCountries() []CountryRule {
	order := []string{"NG", "GH", "KE", "ZA", "GB", "US"}
	out := make([]CountryRule, 0, len(order))
	for _, code := range order {
		out = append(out, supportedCountries[code])
	}
	return out
}

func ValidateCountryPhone(countryCode, phone string) (string, string, error) {
	code := strings.ToUpper(strings.TrimSpace(countryCode))
	rule, ok := supportedCountries[code]
	if !ok {
		return "", "", ErrInvalidCountry
	}

	cleaned := strings.TrimSpace(phone)
	cleaned = strings.ReplaceAll(cleaned, " ", "")
	cleaned = strings.ReplaceAll(cleaned, "-", "")

	if !rule.Pattern.MatchString(cleaned) {
		return "", "", ErrInvalidPhone
	}
	return code, cleaned, nil
}

func ValidatePasswordStrength(password string) error {
	if len(password) < 8 || len(password) > 72 {
		return ErrWeakPassword
	}
	hasLetter := false
	hasDigit := false
	for _, r := range password {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			hasLetter = true
		case r >= '0' && r <= '9':
			hasDigit = true
		}
	}
	if !hasLetter || !hasDigit {
		return ErrWeakPassword
	}
	return nil
}

var WalletCategories = map[string]bool{
	"savings":    true,
	"emergency":  true,
	"rent":       true,
	"bills":      true,
	"education":  true,
	"travel":     true,
	"investment": true,
	"other":      true,
}

var BeneficiaryCategories = map[string]bool{
	"family":    true,
	"personal":  true,
	"rent":      true,
	"utilities": true,
	"education": true,
	"bills":     true,
	"other":     true,
}

func NormalizeWalletCategory(cat string) (string, error) {
	c := strings.ToLower(strings.TrimSpace(cat))
	if c == "" {
		return "savings", nil
	}
	if !WalletCategories[c] {
		return "", ErrInvalidCategory
	}
	return c, nil
}

func NormalizeBeneficiaryCategory(cat string) (string, error) {
	c := strings.ToLower(strings.TrimSpace(cat))
	if c == "" {
		return "other", nil
	}
	if !BeneficiaryCategories[c] {
		return "", ErrInvalidCategory
	}
	return c, nil
}

func ValidatePriority(priority int32) error {
	if priority < 1 || priority > 10 {
		return ErrInvalidPriority
	}
	return nil
}

// NormalizeKYCStatus maps internal KYC session/profile status to the normalized PRD FR-05 statuses.
func NormalizeKYCStatus(internalStatus string, hasSession bool) (status string, nextAction string) {
	if !hasSession && (internalStatus == "" || internalStatus == "pending") {
		return "not_started", "Submit Nigerian BVN or NIN and complete liveness verification."
	}
	switch strings.ToLower(strings.TrimSpace(internalStatus)) {
	case "verified":
		return "approved", "KYC approved. You may request a dedicated salary account and activate split rules."
	case "in_review":
		return "pending_review", "Verification is under review. Check back shortly for the final outcome."
	case "pending":
		return "in_progress", "Complete any remaining identity or liveness checks."
	case "rejected":
		return "rejected", "Verification was rejected. Review the details and resubmit valid identity documents."
	case "failed":
		return "action_required", "Verification could not be completed. Retry with valid identity details."
	case "expired":
		return "re_verification_required", "Verification expired. Please re-verify your identity."
	default:
		return "not_started", "Start identity verification to unlock financial execution."
	}
}

func MaskAccountNumber(acct string) string {
	acct = strings.TrimSpace(acct)
	if len(acct) <= 4 {
		return "****"
	}
	return strings.Repeat("*", len(acct)-4) + acct[len(acct)-4:]
}

func MaskIdentifier(value string) string {
	value = strings.TrimSpace(value)
	if len(value) <= 4 {
		return "****"
	}
	return strings.Repeat("*", len(value)-4) + value[len(value)-4:]
}
