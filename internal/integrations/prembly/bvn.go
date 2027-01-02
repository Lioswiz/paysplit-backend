package prembly

import (
	"context"
	"errors"
	"regexp"
)

var identityNumberPattern = regexp.MustCompile(
	`^[0-9]{11}$`,
)

func (c *Client) VerifyBVN(
	ctx context.Context,
	bvn string,
) (*VerificationResponse, error) {

	if !identityNumberPattern.MatchString(bvn) {
		return nil, errors.New(
			"BVN must contain exactly 11 digits",
		)
	}

	return c.request(
		ctx,
		"/api/v1/verification/api/bvn/",
		map[string]string{
			"number": bvn,
		},
	)
}
