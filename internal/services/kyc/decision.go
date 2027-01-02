package kyc

const (
	StatusPending  = "pending"
	StatusVerified = "verified"
	StatusRejected = "rejected"
	StatusInReview = "in_review"
	StatusFailed   = "failed"

	Provider    = "prembly"
	Environment = "sandbox"
)

func RequiredChecks() []string {
	return []string{
		"bvn",
		"nin",
		"liveness",
		"bvn_face",
		"nin_face",
	}
}

func EvaluateSession(results map[string]string) string {
	rejected := false
	failed := false
	incomplete := false

	for _, check := range RequiredChecks() {
		switch results[check] {
		case StatusVerified:
			continue

		case StatusRejected:
			rejected = true

		case StatusFailed:
			failed = true

		default:
			incomplete = true
		}
	}

	if rejected {
		return StatusRejected
	}

	if failed {
		return StatusFailed
	}

	if incomplete {
		return StatusInReview
	}

	return StatusVerified
}
