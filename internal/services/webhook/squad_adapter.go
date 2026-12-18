package webhook

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"

	"paysplit/internal/integrations/squad"
)

const SquadVirtualAccountNotification = "virtual_account.notification"

var squadWebhookReferencePattern = regexp.MustCompile(
	`^REF[A-Za-z0-9_-]{1,252}$`,
)

var squadWebhookAccountPattern = regexp.MustCompile(
	`^[0-9]{10}$`,
)

var squadWebhookCustomerPattern = regexp.MustCompile(
	`^[A-Za-z0-9_-]{1,255}$`,
)

var squadWebhookAmountPattern = regexp.MustCompile(
	`^[0-9]+(\.[0-9]{1,2})?$`,
)

// Decode only the top-level object and reject ambiguous
// duplicate keys and trailing JSON values.
func decodeSquadWebhookObject(
	payload []byte,
) (map[string]json.RawMessage, error) {

	if len(payload) == 0 ||
		len(payload) > 1024*1024 {

		return nil, ErrInvalidEvent
	}

	decoder := json.NewDecoder(
		bytes.NewReader(payload),
	)

	token, err := decoder.Token()

	if err != nil || token != json.Delim('{') {
		return nil, ErrInvalidEvent
	}

	fields := make(map[string]json.RawMessage)
	seen := make(map[string]bool)

	for decoder.More() {
		token, err := decoder.Token()

		if err != nil {
			return nil, ErrInvalidEvent
		}

		name, ok := token.(string)

		if !ok {
			return nil, ErrInvalidEvent
		}

		normalized := strings.ToLower(name)

		if seen[normalized] {
			return nil, ErrInvalidEvent
		}

		seen[normalized] = true

		var value json.RawMessage

		if err := decoder.Decode(&value); err != nil {
			return nil, ErrInvalidEvent
		}

		fields[name] = value
	}

	token, err = decoder.Token()

	if err != nil || token != json.Delim('}') {
		return nil, ErrInvalidEvent
	}

	if _, err := decoder.Token(); err != io.EOF {
		return nil, ErrInvalidEvent
	}

	return fields, nil
}

// NewSquadV2Authenticator supports only the documented
// six-field virtual-account signing format.
//
// The resulting notification is not proof of payment,
// settlement, available funds, or payout authorization.
func NewSquadV2Authenticator(
	secret string,
) (Authenticator, error) {

	if !strings.HasPrefix(secret, "sandbox_sk_") ||
		len(secret) <= len("sandbox_sk_") {

		return nil, ErrAuthenticationFailed
	}

	return func(
		payload []byte,
		signature string,
	) (VerifiedEvent, error) {

		var empty VerifiedEvent

		fields, err := decodeSquadWebhookObject(
			payload,
		)

		if err != nil {
			return empty, ErrAuthenticationFailed
		}

		readString := func(name string) string {
			var value string

			raw, ok := fields[name]

			if !ok || json.Unmarshal(
				raw, &value,
			) != nil {
				return ""
			}

			return value
		}

		version := readString("version")

		if version != "v2" {
			return empty, ErrAuthenticationFailed
		}

		reference := readString(
			"transaction_reference",
		)

		accountNumber := readString(
			"virtual_account_number",
		)

		currency := readString("currency")

		principal := readString(
			"principal_amount",
		)

		settled := readString(
			"settled_amount",
		)

		customer := readString(
			"customer_identifier",
		)

		if !squadWebhookReferencePattern.MatchString(
			reference,
		) ||
			!squadWebhookAccountPattern.MatchString(
				accountNumber,
			) ||
			currency != "NGN" ||
			!squadWebhookCustomerPattern.MatchString(
				customer,
			) ||
			len(principal) > 32 ||
			len(settled) > 32 ||
			!squadWebhookAmountPattern.MatchString(
				principal,
			) ||
			!squadWebhookAmountPattern.MatchString(
				settled,
			) {

			return empty, ErrAuthenticationFailed
		}

		// Preserve original amount strings exactly.
		// Do not convert or normalize them before hashing.
		signed := strings.Join([]string{
			reference,
			accountNumber,
			currency,
			principal,
			settled,
			customer,
		}, "|")

		if !squad.VerifyWebhookSignature(
			secret,
			[]byte(signed),
			signature,
		) {

			return empty, ErrAuthenticationFailed
		}

		// Only the signed reference is retained.
		// Unsigned status, fee, date, and settlement
		// indicators cannot authorize financial changes.
		return VerifiedEvent{
			Provider:             "squad",
			EventType:            SquadVirtualAccountNotification,
			EventReference:       reference,
			TransactionReference: reference,
		}, nil
	}, nil
}
