package beneficiary

import (
	"strings"
	"testing"
)

func TestValidateRequest(t *testing.T) {
	valid := CreateRequest{
		Name:          "Family Support",
		BankName:      "Zenith Bank",
		BankCode:      "057",
		AccountName:   "Sandbox Test Account",
		AccountNumber: "1000000001",
	}

	tests := []struct {
		name   string
		change func(*CreateRequest)
		valid  bool
	}{
		{
			"valid beneficiary",
			func(r *CreateRequest) {},
			true,
		},
		{
			"empty beneficiary name",
			func(r *CreateRequest) { r.Name = "" },
			false,
		},
		{
			"empty bank name",
			func(r *CreateRequest) { r.BankName = "" },
			false,
		},
		{
			"empty account name",
			func(r *CreateRequest) { r.AccountName = "" },
			false,
		},
		{
			"short account number",
			func(r *CreateRequest) { r.AccountNumber = "12345" },
			false,
		},
		{
			"long account number",
			func(r *CreateRequest) { r.AccountNumber = "12345678901" },
			false,
		},
		{
			"alphabetic account number",
			func(r *CreateRequest) { r.AccountNumber = "12345ABCDE" },
			false,
		},
		{
			"invalid bank code",
			func(r *CreateRequest) { r.BankCode = "ABC" },
			false,
		},
		{
			"empty bank code",
			func(r *CreateRequest) { r.BankCode = "" },
			false,
		},
		{
			"oversized beneficiary name",
			func(r *CreateRequest) { r.Name = strings.Repeat("A", 151) },
			false,
		},
		{
			"leading zero account number",
			func(r *CreateRequest) { r.AccountNumber = "0123456789" },
			true,
		},
		{
			"six digit bank code",
			func(r *CreateRequest) { r.BankCode = "100004" },
			true,
		},
		{
			"control character in name",
			func(r *CreateRequest) { r.Name = "Family\nSupport" },
			false,
		},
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
