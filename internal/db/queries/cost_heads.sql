-- name: ListCostHeads :many
SELECT * FROM cost_heads WHERE project_id = $1 ORDER BY sort, code;

-- name: GetCostHead :one
SELECT * FROM cost_heads WHERE project_id = $1 AND id = $2;

-- name: CreateCostHead :one
INSERT INTO cost_heads (project_id, parent_id, code, name, name_hi, warn_pct, high_pct,
                        forecast_tolerance_pct, is_contingency, sort)
VALUES (sqlc.arg(project_id), sqlc.narg(parent_id), sqlc.arg(code), sqlc.arg(name), sqlc.arg(name_hi),
        sqlc.arg(warn_pct), sqlc.arg(high_pct), sqlc.arg(forecast_tolerance_pct), sqlc.arg(is_contingency),
        (SELECT COALESCE(MAX(c.sort), 0) + 10 FROM cost_heads c
         WHERE c.project_id = sqlc.arg(project_id) AND c.parent_id IS NOT DISTINCT FROM sqlc.narg(parent_id)))
RETURNING *;

-- name: UpdateCostHead :one
UPDATE cost_heads
SET code = $3, name = $4, name_hi = $5, warn_pct = $6, high_pct = $7,
    forecast_tolerance_pct = $8, is_contingency = $9
WHERE project_id = $1 AND id = $2
RETURNING *;

-- name: SetCostHeadSort :exec
UPDATE cost_heads SET sort = $3 WHERE project_id = $1 AND id = $2;

-- name: DeleteCostHead :one
DELETE FROM cost_heads WHERE project_id = $1 AND id = $2 RETURNING *;
