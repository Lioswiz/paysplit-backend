package kyc

import "testing"

func verifiedResults() map[string]string {
	results := make(map[string]string)

	for _, check := range RequiredChecks() {
		results[check] = StatusVerified
	}

	return results
}

func TestEvaluateSession(t *testing.T) {

	t.Run("all checks verified", func(t *testing.T) {
		got := EvaluateSession(verifiedResults())

		if got != StatusVerified {
			t.Fatalf("expected verified, got %s", got)
		}
	})

	t.Run("missing verification", func(t *testing.T) {
		results := verifiedResults()
		delete(results, "liveness")

		got := EvaluateSession(results)

		if got != StatusInReview {
			t.Fatalf("expected in_review, got %s", got)
		}
	})

	t.Run("face mismatch", func(t *testing.T) {
		results := verifiedResults()
		results["nin_face"] = StatusRejected

		got := EvaluateSession(results)

		if got != StatusRejected {
			t.Fatalf("expected rejected, got %s", got)
		}
	})

	t.Run("provider failure", func(t *testing.T) {
		results := verifiedResults()
		results["bvn"] = StatusFailed

		got := EvaluateSession(results)

		if got != StatusFailed {
			t.Fatalf("expected failed, got %s", got)
		}
	})

	t.Run("incomplete evidence", func(t *testing.T) {
		results := verifiedResults()
		results["bvn_face"] = StatusInReview

		got := EvaluateSession(results)

		if got != StatusInReview {
			t.Fatalf("expected in_review, got %s", got)
		}
	})

	t.Run("empty verification session", func(t *testing.T) {
		got := EvaluateSession(map[string]string{})

		if got != StatusInReview {
			t.Fatalf("expected in_review, got %s", got)
		}
	})
}

func TestValidateInput(t *testing.T) {
	valid := VerificationInput{
		BVN:   "54651333604",
		NIN:   "12345678901",
		Image: "/9j/4AAQSkZJRgABAQEBLAEsAAD/4QBWRXhpZgAATU0AKg==",
	}

	if err := ValidateInput(valid); err != nil {
		t.Fatal("expected valid sandbox input")
	}

	invalid := valid
	invalid.BVN = "123"

	if ValidateInput(invalid) == nil {
		t.Fatal("expected invalid BVN error")
	}

	invalid = valid
	invalid.NIN = "invalid"

	if ValidateInput(invalid) == nil {
		t.Fatal("expected invalid NIN error")
	}

	invalid = valid
	invalid.Image = ""

	if ValidateInput(invalid) == nil {
		t.Fatal("expected missing image error")
	}

	invalid = valid
	invalid.Image = "%%%"

	if ValidateInput(invalid) == nil {
		t.Fatal("expected invalid Base64 error")
	}
}
