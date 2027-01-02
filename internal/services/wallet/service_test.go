package wallet

import (
	"strings"
	"testing"
)

func TestValidateName(t *testing.T) {
	tests := []struct {
		name  string
		valid bool
	}{
		{"Emergency Savings", true},
		{"School Fees", true},
		{"Rent", true},
		{"", false},
		{"   ", false},
		{"A", false},
		{"Available Balance", false},
		{"available balance", false},
		{strings.Repeat("A", 101), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateName(tt.name)

			if (err == nil) != tt.valid {
				t.Fatalf(
					"Unexpected validation result: %v",
					err,
				)
			}
		})
	}
}
