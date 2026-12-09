-- Dashboards, the monthly cost report and exports (report §4.5).

-- Cost booked and paid by calendar month, on the project's budget basis.
-- name: CostByMonth :many
SELECT date_trunc('month', entry_date)::date AS month,
       sum(taxable_paise + CASE WHEN sqlc.arg(include_gst)::boolean THEN gst_paise ELSE 0 END)::bigint AS actual_paise,
       sum(paid_paise)::bigint AS paid_paise
FROM cost_entries
WHERE project_id = sqlc.arg(project_id)
GROUP BY 1
ORDER BY 1;

-- Quantity measured by BOQ item and calendar month.
-- name: ProgressByItemMonth :many
SELECT boq_item_id, date_trunc('month', measured_on)::date AS month, sum(qty_done)::numeric AS qty_done
FROM progress_measurements
WHERE project_id = $1
GROUP BY 1, 2
ORDER BY 2;

-- Quantity measured by BOQ item, area and ISO week (Monday).
-- name: ProgressByItemAreaWeek :many
SELECT boq_item_id, area_id, date_trunc('week', measured_on)::date AS week, sum(qty_done)::numeric AS qty_done
FROM progress_measurements
WHERE project_id = $1
GROUP BY 1, 2, 3
ORDER BY 3;

-- Open (not yet seen) and acknowledged alerts by level, for each project.
-- name: AlertCountsByProject :many
SELECT project_id, status, level, count(*)::bigint AS n
FROM alerts
WHERE project_id = ANY(sqlc.arg(project_ids)::uuid[]) AND status <> 'resolved'
GROUP BY 1, 2, 3;
