-- name: FindActiveSquadCollectionAccounts :many
SELECT *
FROM public.collection_accounts
WHERE provider = 'squad'
AND environment = 'sandbox'
AND currency = 'NGN'
AND status = 'active'
AND provider_reference = sqlc.arg(customer_identifier)
AND account_number = sqlc.arg(account_number)
LIMIT 2;
