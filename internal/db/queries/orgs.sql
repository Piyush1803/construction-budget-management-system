-- name: FirstOrg :one
SELECT id, name, created_at, updated_at
FROM orgs
ORDER BY created_at
LIMIT 1;
