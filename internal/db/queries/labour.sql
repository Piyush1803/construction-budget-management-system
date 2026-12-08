-- Trades and labour norms belong to the organisation.

-- name: ListTrades :many
SELECT * FROM trades WHERE org_id = $1 ORDER BY sort, name;

-- name: GetTrade :one
SELECT * FROM trades WHERE org_id = $1 AND id = $2;

-- Loading the defaults twice adds nothing.
-- name: AddTrade :one
INSERT INTO trades (org_id, name, name_hi, skill, sort)
VALUES ($1, $2, $3, $4, (SELECT COALESCE(MAX(t.sort), 0) + 10 FROM trades t WHERE t.org_id = $1))
ON CONFLICT (org_id, name) DO NOTHING
RETURNING *;

-- name: ListNorms :many
SELECT n.*, t.name AS trade_name
FROM labour_norms n
JOIN trades t ON t.id = n.trade_id
WHERE n.org_id = $1
ORDER BY n.activity_code, t.sort, t.name;

-- name: GetNorm :one
SELECT * FROM labour_norms WHERE org_id = $1 AND id = $2;

-- name: UpsertNorm :one
INSERT INTO labour_norms (org_id, activity_code, description, unit, trade_id, mandays_per_unit, source)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (org_id, activity_code, trade_id)
DO UPDATE SET description = EXCLUDED.description, unit = EXCLUDED.unit,
              mandays_per_unit = EXCLUDED.mandays_per_unit, source = EXCLUDED.source
RETURNING *;

-- name: AddNormIfMissing :exec
INSERT INTO labour_norms (org_id, activity_code, description, unit, trade_id, mandays_per_unit, source)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (org_id, activity_code, trade_id) DO NOTHING;

-- name: DeleteNorm :one
DELETE FROM labour_norms WHERE org_id = $1 AND id = $2 RETURNING *;

-- Wage rates: per project and trade, effective-dated.

-- name: ListWageRates :many
SELECT w.*, t.name AS trade_name
FROM wage_rates w
JOIN trades t ON t.id = w.trade_id
WHERE w.project_id = $1
ORDER BY t.sort, t.name, w.effective_from DESC;

-- name: CreateWageRate :one
INSERT INTO wage_rates (project_id, trade_id, daily_paise, effective_from)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: DeleteWageRate :one
DELETE FROM wage_rates WHERE project_id = $1 AND id = $2 RETURNING *;

-- BOQ items as the labour plan sees them.

-- name: SetBOQItemActivity :one
UPDATE boq_items SET activity_code = sqlc.narg(activity_code)
WHERE project_id = sqlc.arg(project_id) AND id = sqlc.arg(id)
RETURNING *;

-- name: ListBOQItemAreas :many
SELECT * FROM boq_item_areas WHERE project_id = $1;

-- name: ClearBOQItemAreas :exec
DELETE FROM boq_item_areas WHERE project_id = $1 AND boq_item_id = $2;

-- name: AddBOQItemArea :exec
INSERT INTO boq_item_areas (project_id, boq_item_id, area_id, qty) VALUES ($1, $2, $3, $4);

-- The labour plan: generated, replaced as a whole.

-- name: ListPlanLines :many
SELECT * FROM labour_plan_lines WHERE project_id = $1;

-- name: ClearPlanLines :exec
DELETE FROM labour_plan_lines WHERE project_id = $1;

-- name: InsertPlanLines :copyfrom
INSERT INTO labour_plan_lines (project_id, area_id, boq_item_id, trade_id, planned_qty, planned_mandays,
                               planned_cost_paise, generated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- Attendance: headcount by trade, area and activity per day.

-- A retried submit with the same client_uuid returns no row instead of a duplicate.
-- name: CreateAttendance :one
INSERT INTO attendance (project_id, area_id, boq_item_id, trade_id, work_date, headcount,
                        thekedar_vendor_id, recorded_by, client_uuid)
VALUES (sqlc.arg(project_id), sqlc.arg(area_id), sqlc.narg(boq_item_id), sqlc.arg(trade_id),
        sqlc.arg(work_date), sqlc.arg(headcount), sqlc.narg(thekedar_vendor_id), sqlc.narg(recorded_by),
        sqlc.arg(client_uuid))
ON CONFLICT (client_uuid) DO NOTHING
RETURNING *;

-- name: ListAttendance :many
SELECT a.*, t.name AS trade_name, t.name_hi AS trade_name_hi, ar.name AS area_name,
       COALESCE(b.code, '') AS item_code, COALESCE(v.name, '') AS thekedar_name,
       COALESCE(u.name, '') AS recorded_by_name
FROM attendance a
JOIN trades t ON t.id = a.trade_id
JOIN areas ar ON ar.project_id = a.project_id AND ar.id = a.area_id
LEFT JOIN boq_items b ON b.project_id = a.project_id AND b.id = a.boq_item_id
LEFT JOIN vendors v ON v.id = a.thekedar_vendor_id
LEFT JOIN users u ON u.id = a.recorded_by
WHERE a.project_id = sqlc.arg(project_id)
ORDER BY a.work_date DESC, a.created_at DESC
LIMIT sqlc.arg(max_rows);

-- name: DeleteAttendance :one
DELETE FROM attendance WHERE project_id = $1 AND id = $2 RETURNING *;

-- Man-days by area, BOQ item, trade and day, to price at the day's wage.
-- name: AttendanceByDay :many
SELECT area_id, boq_item_id, trade_id, work_date, sum(headcount)::bigint AS headcount
FROM attendance
WHERE project_id = $1
GROUP BY area_id, boq_item_id, trade_id, work_date;

-- Quantity done by BOQ item and area.
-- name: ProgressByItemArea :many
SELECT boq_item_id, area_id, sum(qty_done)::numeric AS qty_done
FROM progress_measurements
WHERE project_id = $1
GROUP BY boq_item_id, area_id;
