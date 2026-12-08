-- name: GetOriginalBudget :one
SELECT * FROM budget_versions WHERE project_id = $1 AND version_no = 1;

-- name: CreateOriginalBudget :one
INSERT INTO budget_versions (project_id, version_no, label, approved_by, approved_at)
VALUES ($1, 1, 'Original budget', $2, now())
RETURNING *;

-- The original budget is a copy of the BOQ at the moment it is approved.
-- name: SnapshotBOQIntoBudget :execrows
INSERT INTO budget_lines (project_id, version_id, cost_head_id, boq_item_id, amount_paise)
SELECT b.project_id, sqlc.arg(version_id), b.cost_head_id, b.id, b.amount_paise
FROM boq_items b
WHERE b.project_id = sqlc.arg(project_id);

-- name: OriginalBudgetByHead :many
SELECT l.cost_head_id, sum(l.amount_paise)::bigint AS amount_paise
FROM budget_lines l
JOIN budget_versions v ON v.id = l.version_id
WHERE v.project_id = $1 AND v.version_no = 1
GROUP BY l.cost_head_id;

-- A retried submit with the same client_uuid returns no row instead of a duplicate.
-- name: CreateBudgetChange :one
INSERT INTO budget_changes (project_id, type, ref_no, from_cost_head_id, to_cost_head_id,
                            amount_paise, reason, requested_by, client_uuid)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (client_uuid) DO NOTHING
RETURNING *;

-- name: ListBudgetChanges :many
SELECT c.*, COALESCE(r.name, '') AS requested_by_name, COALESCE(d.name, '') AS decided_by_name
FROM budget_changes c
LEFT JOIN users r ON r.id = c.requested_by
LEFT JOIN users d ON d.id = c.decided_by
WHERE c.project_id = $1
ORDER BY c.created_at DESC;

-- name: DecideBudgetChange :one
UPDATE budget_changes
SET status = $3, decided_by = $4, decided_at = now()
WHERE project_id = $1 AND id = $2 AND status = 'pending'
RETURNING *;

-- name: GetBudgetChange :one
SELECT * FROM budget_changes WHERE project_id = $1 AND id = $2;
