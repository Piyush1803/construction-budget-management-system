-- name: GetUserByEmail :one
SELECT * FROM users WHERE lower(email) = lower(sqlc.arg(email));

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: CreateUser :one
INSERT INTO users (org_id, name, email, phone, password_hash, locale, is_admin)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- UpsertUser is for the seed command: it resets name, password and admin flag.
-- name: UpsertUser :one
INSERT INTO users (org_id, name, email, password_hash, is_admin)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT ((lower(email))) DO UPDATE
SET name = EXCLUDED.name,
    password_hash = EXCLUDED.password_hash,
    is_admin = EXCLUDED.is_admin,
    is_active = true
RETURNING *;

-- name: TouchLastLogin :exec
UPDATE users SET last_login_at = now() WHERE id = $1;

-- name: ListOrgUsers :many
SELECT id, name FROM users WHERE org_id = $1;
