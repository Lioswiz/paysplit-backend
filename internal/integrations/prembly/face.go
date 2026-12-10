package prembly

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
)

func validateFaceImage(image string) error {
	if image == "" {
		return errors.New("facial image is required")
	}

	if len(image) >
		base64.StdEncoding.EncodedLen(MaxImageSize) {
		return errors.New("image exceeds size limit")
	}

	decoded, err := base64.StdEncoding.DecodeString(image)

	if err != nil || len(decoded) == 0 {
		return errors.New("invalid Base64 image")
	}

	if len(decoded) > MaxImageSize {
		return errors.New("image exceeds size limit")
	}

	return nil
}

func (c *Client) VerifyBVNWithFace(
	ctx context.Context,
	bvn, image string,
) (*VerificationResponse, error) {

	if !identityNumberPattern.MatchString(bvn) {
		return nil, errors.New(
			"BVN must contain exactly 11 digits",
		)
	}

	image = strings.TrimSpace(image)

	if err := validateFaceImage(image); err != nil {
		return nil, err
	}

	return c.request(
		ctx,
		"/api/v1/verification/api/bvn_w_face/",
		map[string]string{
			"number": bvn,
			"image":  image,
		},
	)
}

func (c *Client) VerifyNINWithFace(
	ctx context.Context,
	nin, image string,
) (*VerificationResponse, error) {

	if !identityNumberPattern.MatchString(nin) {
		return nil, errors.New(
			"NIN must contain exactly 11 digits",
		)
	}

	image = strings.TrimSpace(image)

	if err := validateFaceImage(image); err != nil {
		return nil, err
	}

	return c.request(
		ctx,
		"/api/v1/verification/api/nin_w_face/",
		map[string]string{
			"number": nin,
			"image":  image,
		},
	)
}

func (r *VerificationResponse) FaceMatchResult() *FaceMatchData {
	if r.Data.FaceData != nil {
		return r.Data.FaceData
	}

	return r.FaceData
}

func (r *VerificationResponse) FaceMatchDecision() string {
	if !r.Successful() {
		return "in_review"
	}

	if !strings.EqualFold(
		r.Verification.Status,
		"VERIFIED",
	) {
		return "in_review"
	}

	if r.Verification.Reference == "" {
		return "in_review"
	}

	if r.Data.FaceData != nil && r.FaceData != nil {
		return "in_review"
	}

	face := r.FaceMatchResult()

	if face == nil || face.Status == nil {
		return "in_review"
	}

	if !*face.Status {
		return "rejected"
	}

	if face.ResponseCode != "00" {
		return "in_review"
	}

	return "passed"
}
