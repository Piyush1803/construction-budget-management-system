-- name: ListBOQItems :many
SELECT * FROM boq_items WHERE project_id = $1 ORDER BY sort, code;

-- name: GetBOQItem :one
SELECT * FROM boq_items WHERE project_id = $1 AND id = $2;

-- name: CreateBOQItem :one
INSERT INTO boq_items (project_id, cost_head_id, area_id, code, description, unit, qty,
                       rate_paise, amount_paise, dsr_ref, sort)
VALUES (sqlc.arg(project_id), sqlc.arg(cost_head_id), sqlc.narg(area_id), sqlc.arg(code),
        sqlc.arg(description), sqlc.arg(unit), sqlc.arg(qty), sqlc.arg(rate_paise),
        sqlc.arg(amount_paise), sqlc.narg(dsr_ref),
        (SELECT COALESCE(MAX(b.sort), 0) + 10 FROM boq_items b
         WHERE b.project_id = sqlc.arg(project_id) AND b.cost_head_id = sqlc.arg(cost_head_id)))
RETURNING *;

-- name: UpdateBOQItem :one
UPDATE boq_items
SET cost_head_id = sqlc.arg(cost_head_id), area_id = sqlc.narg(area_id), code = sqlc.arg(code),
    description = sqlc.arg(description), unit = sqlc.arg(unit), qty = sqlc.arg(qty),
    rate_paise = sqlc.arg(rate_paise), amount_paise = sqlc.arg(amount_paise), dsr_ref = sqlc.narg(dsr_ref)
WHERE project_id = sqlc.arg(project_id) AND id = sqlc.arg(id)
RETURNING *;

-- name: DeleteBOQItem :one
DELETE FROM boq_items WHERE project_id = $1 AND id = $2 RETURNING *;

-- name: ProjectBOQSummary :one
SELECT (SELECT count(*) FROM cost_heads c WHERE c.project_id = $1)::int AS cost_heads,
       (SELECT count(*) FROM boq_items b WHERE b.project_id = $1)::int AS boq_items,
       (SELECT COALESCE(sum(b.amount_paise), 0) FROM boq_items b WHERE b.project_id = $1)::bigint AS boq_total_paise;
