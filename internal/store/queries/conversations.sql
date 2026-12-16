-- Conversations are keyed by Telegram user ID, through users.

-- name: GetConversation :one
SELECT c.data
FROM conversations c
JOIN users u ON u.id = c.user_id
WHERE u.telegram_user_id = $1;

-- name: UpsertConversation :execrows
INSERT INTO conversations (user_id, flow, step, data, updated_at)
SELECT u.id, sqlc.arg(flow), sqlc.arg(step), sqlc.arg(data), now()
FROM users u
WHERE u.telegram_user_id = sqlc.arg(telegram_user_id)
ON CONFLICT (user_id) DO UPDATE SET
    flow       = EXCLUDED.flow,
    step       = EXCLUDED.step,
    data       = EXCLUDED.data,
    updated_at = EXCLUDED.updated_at;

-- name: DeleteConversation :exec
DELETE FROM conversations c
USING users u
WHERE u.id = c.user_id AND u.telegram_user_id = $1;

-- name: DeleteIdleConversations :execrows
DELETE FROM conversations
WHERE updated_at < $1;
