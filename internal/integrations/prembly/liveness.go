package prembly

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
)

const MaxImageSize = 5 * 1024 * 1024

func (c *Client) VerifyLiveness(
	ctx context.Context,
	image string,
) (*VerificationResponse, error) {

	image = strings.TrimSpace(image)

	if image == "" {
		return nil, errors.New(
			"facial image is required",
		)
	}

	if len(image) >
		base64.StdEncoding.EncodedLen(MaxImageSize) {

		return nil, errors.New(
			"image exceeds maximum allowed size",
		)
	}

	decoded, err := base64.StdEncoding.DecodeString(image)

	if err != nil || len(decoded) == 0 {
		return nil, errors.New(
			"invalid Base64 image",
		)
	}

	if len(decoded) > MaxImageSize {
		return nil, errors.New(
			"image exceeds maximum allowed size",
		)
	}

	return c.request(
		ctx,
		"/api/v1/verification/api/liveliness_check/",
		map[string]string{
			"image": image,
		},
	)
}

func (r *VerificationResponse) LivenessDecision() string {

	if !r.Successful() {
		return "rejected"
	}

	if !strings.EqualFold(
		r.Verification.Status,
		"VERIFIED",
	) {
		return "in_review"
	}

	if r.Data.ConfidencePercentage == nil {
		return "in_review"
	}

	score := *r.Data.ConfidencePercentage

	if score < 0 || score > 100 {
		return "in_review"
	}

	if score >= 90 {
		return "passed"
	}

	if score >= 70 {
		return "in_review"
	}

	return "rejected"
}
