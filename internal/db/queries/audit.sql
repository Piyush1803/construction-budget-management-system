-- name: InsertAudit :exec
INSERT INTO audit_log (org_id, project_id, user_id, entity, entity_id, action, reason, before, after)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: ListAuditForProject :many
SELECT a.id, a.entity, a.entity_id, a.action, a.reason, a.before, a.after, a.at,
       COALESCE(u.name, '') AS user_name
FROM audit_log a
LEFT JOIN users u ON u.id = a.user_id
WHERE a.project_id = $1
ORDER BY a.at DESC, a.id DESC
LIMIT $2;
