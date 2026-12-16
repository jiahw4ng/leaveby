-- name: GetAPIToken :one
SELECT name, token, expires_at
FROM api_tokens
WHERE name = $1;

-- name: UpsertAPIToken :exec
INSERT INTO api_tokens (name, token, expires_at, updated_at)
VALUES ($1, $2, $3, now())
ON CONFLICT (name) DO UPDATE SET
    token      = EXCLUDED.token,
    expires_at = EXCLUDED.expires_at,
    updated_at = EXCLUDED.updated_at;
