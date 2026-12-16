package squad

import (
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"strings"
)

func VerifyWebhookSignature(
	secret string,
	signedPayload []byte,
	signature string,
) bool {

	if !strings.HasPrefix(secret, "sandbox_sk_") ||
		len(secret) <= len("sandbox_sk_") {
		return false
	}

	if len(signedPayload) == 0 ||
		len(signedPayload) > 1024*1024 {
		return false
	}

	if len(signature) != sha512.Size*2 {
		return false
	}

	received, err := hex.DecodeString(signature)
	if err != nil {
		return false
	}

	mac := hmac.New(sha512.New, []byte(secret))

	_, _ = mac.Write(signedPayload)

	expected := mac.Sum(nil)

	return hmac.Equal(expected, received)
}
