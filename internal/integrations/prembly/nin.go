package prembly

import (
	"context"
	"errors"
)

func (c *Client) VerifyNIN(
	ctx context.Context,
	nin string,
) (*VerificationResponse, error) {

	if !identityNumberPattern.MatchString(nin) {
		return nil, errors.New(
			"NIN must contain exactly 11 digits",
		)
	}

	return c.request(
		ctx,
		"/api/v1/verification/api/nin_level_2/",
		map[string]string{
			"number": nin,
		},
	)
}
