-- Vendors belong to the organisation and are shared by its projects.

-- name: ListVendors :many
SELECT * FROM vendors WHERE org_id = $1 ORDER BY name;

-- name: GetVendor :one
SELECT * FROM vendors WHERE org_id = $1 AND id = $2;

-- name: CreateVendor :one
INSERT INTO vendors (org_id, name, type, gstin, pan, phone)
VALUES ($1, $2, $3, sqlc.narg(gstin), sqlc.narg(pan), sqlc.narg(phone))
RETURNING *;

-- Commitments: POs, work orders and labour contracts.

-- A retried submit with the same client_uuid returns no row instead of a duplicate.
-- name: CreateCommitment :one
INSERT INTO commitments (project_id, vendor_id, cost_head_id, boq_item_id, kind, ref_no, commit_date,
                         description, amount_paise, created_by, client_uuid)
VALUES (sqlc.arg(project_id), sqlc.arg(vendor_id), sqlc.arg(cost_head_id), sqlc.narg(boq_item_id),
        sqlc.arg(kind), sqlc.arg(ref_no), sqlc.arg(commit_date), sqlc.arg(description),
        sqlc.arg(amount_paise), sqlc.narg(created_by), sqlc.arg(client_uuid))
ON CONFLICT (client_uuid) DO NOTHING
RETURNING *;

-- name: GetCommitment :one
SELECT * FROM commitments WHERE project_id = $1 AND id = $2;

-- name: SetCommitmentStatus :one
UPDATE commitments SET status = $3 WHERE project_id = $1 AND id = $2 RETURNING *;

-- billed_paise is the cost booked against each commitment, on the project's
-- budget basis (with GST when include_gst).
-- name: ListCommitments :many
SELECT c.*, v.name AS vendor_name,
       COALESCE((SELECT sum(e.taxable_paise + CASE WHEN sqlc.arg(include_gst)::boolean THEN e.gst_paise ELSE 0 END)
                 FROM cost_entries e
                 WHERE e.project_id = c.project_id AND e.commitment_id = c.id), 0)::bigint AS billed_paise
FROM commitments c
JOIN vendors v ON v.id = c.vendor_id
WHERE c.project_id = sqlc.arg(project_id)
ORDER BY c.commit_date DESC, c.ref_no;

-- Cost entries: bills, RA bills, expenses, wages and cess.

-- name: CreateCostEntry :one
INSERT INTO cost_entries (project_id, cost_head_id, boq_item_id, area_id, commitment_id, vendor_id, kind,
                          ref_no, ra_bill_no, entry_date, description, taxable_paise, gst_rate, gst_paise,
                          tds_rate, tds_paise, retention_paise, other_deductions_paise, net_payable_paise,
                          paid_paise, attachment_id, client_uuid, created_by)
VALUES (sqlc.arg(project_id), sqlc.arg(cost_head_id), sqlc.narg(boq_item_id), sqlc.narg(area_id),
        sqlc.narg(commitment_id), sqlc.narg(vendor_id), sqlc.arg(kind), sqlc.arg(ref_no), sqlc.narg(ra_bill_no),
        sqlc.arg(entry_date), sqlc.arg(description), sqlc.arg(taxable_paise), sqlc.arg(gst_rate),
        sqlc.arg(gst_paise), sqlc.arg(tds_rate), sqlc.arg(tds_paise), sqlc.arg(retention_paise),
        sqlc.arg(other_deductions_paise), sqlc.arg(net_payable_paise), sqlc.arg(paid_paise),
        sqlc.narg(attachment_id), sqlc.arg(client_uuid), sqlc.narg(created_by))
ON CONFLICT (client_uuid) DO NOTHING
RETURNING *;

-- name: ListCostEntries :many
SELECT e.*, COALESCE(v.name, '') AS vendor_name, h.code AS head_code, h.name AS head_name,
       COALESCE(b.code, '') AS item_code, COALESCE(a.name, '') AS area_name,
       COALESCE(c.ref_no, '') AS commitment_ref, COALESCE(u.name, '') AS created_by_name
FROM cost_entries e
JOIN cost_heads h ON h.project_id = e.project_id AND h.id = e.cost_head_id
LEFT JOIN vendors v ON v.id = e.vendor_id
LEFT JOIN boq_items b ON b.project_id = e.project_id AND b.id = e.boq_item_id
LEFT JOIN areas a ON a.project_id = e.project_id AND a.id = e.area_id
LEFT JOIN commitments c ON c.project_id = e.project_id AND c.id = e.commitment_id
LEFT JOIN users u ON u.id = e.created_by
WHERE e.project_id = sqlc.arg(project_id)
ORDER BY e.entry_date DESC, e.created_at DESC
LIMIT sqlc.arg(max_rows);

-- name: DeleteCostEntry :one
DELETE FROM cost_entries WHERE project_id = $1 AND id = $2 RETURNING *;

-- name: CreateAttachment :one
INSERT INTO attachments (org_id, path, original_name, mime, size_bytes, sha256, uploaded_by)
VALUES ($1, $2, $3, $4, $5, $6, sqlc.narg(uploaded_by))
RETURNING *;

-- name: DeleteAttachment :exec
DELETE FROM attachments WHERE org_id = $1 AND id = $2;

-- An attachment is visible in a project only through a cost entry of that project.
-- name: GetProjectAttachment :one
SELECT a.*
FROM attachments a
WHERE a.id = sqlc.arg(id)
  AND EXISTS (SELECT 1 FROM cost_entries e WHERE e.project_id = sqlc.arg(project_id) AND e.attachment_id = a.id);

-- Progress measurements (the measurement book).

-- name: CreateMeasurement :one
INSERT INTO progress_measurements (project_id, boq_item_id, area_id, measured_on, qty_done, note,
                                   recorded_by, client_uuid)
VALUES (sqlc.arg(project_id), sqlc.arg(boq_item_id), sqlc.narg(area_id), sqlc.arg(measured_on),
        sqlc.arg(qty_done), sqlc.arg(note), sqlc.narg(recorded_by), sqlc.arg(client_uuid))
ON CONFLICT (client_uuid) DO NOTHING
RETURNING *;

-- name: ListMeasurements :many
SELECT m.*, b.code AS item_code, b.unit AS item_unit, COALESCE(a.name, '') AS area_name,
       COALESCE(u.name, '') AS recorded_by_name
FROM progress_measurements m
JOIN boq_items b ON b.project_id = m.project_id AND b.id = m.boq_item_id
LEFT JOIN areas a ON a.project_id = m.project_id AND a.id = m.area_id
LEFT JOIN users u ON u.id = m.recorded_by
WHERE m.project_id = sqlc.arg(project_id)
ORDER BY m.measured_on DESC, m.created_at DESC
LIMIT sqlc.arg(max_rows);

-- name: DeleteMeasurement :one
DELETE FROM progress_measurements WHERE project_id = $1 AND id = $2 RETURNING *;

-- Inputs of the cost report.

-- Actual cost per head and BOQ item, on the project's budget basis.
-- name: ActualByHeadItem :many
SELECT e.cost_head_id, e.boq_item_id,
       sum(e.taxable_paise + CASE WHEN sqlc.arg(include_gst)::boolean THEN e.gst_paise ELSE 0 END)::bigint AS actual_paise
FROM cost_entries e
WHERE e.project_id = sqlc.arg(project_id)
GROUP BY e.cost_head_id, e.boq_item_id;

-- Each BOQ item's budget (original-budget line + approved item variations)
-- and the quantity measured as done.
-- name: ItemProgress :many
SELECT b.id, b.cost_head_id, b.code, b.description, b.unit, b.qty, b.rate_paise,
       COALESCE((SELECT sum(l.amount_paise)
                 FROM budget_lines l JOIN budget_versions v ON v.id = l.version_id
                 WHERE v.project_id = b.project_id AND v.version_no = 1 AND l.boq_item_id = b.id), 0)::bigint AS ob_paise,
       COALESCE((SELECT sum(c.amount_paise) FROM budget_changes c
                 WHERE c.project_id = b.project_id AND c.boq_item_id = b.id
                   AND c.type = 'variation' AND c.status = 'approved'), 0)::bigint AS variation_paise,
       COALESCE((SELECT sum(m.qty_done) FROM progress_measurements m
                 WHERE m.project_id = b.project_id AND m.boq_item_id = b.id), 0)::numeric AS qty_done
FROM boq_items b
WHERE b.project_id = $1
ORDER BY b.sort, b.code;

-- name: ListForecastOverrides :many
SELECT f.*, COALESCE(u.name, '') AS set_by_name
FROM forecast_overrides f
LEFT JOIN users u ON u.id = f.set_by
WHERE f.project_id = $1;

-- name: GetForecastOverride :one
SELECT * FROM forecast_overrides WHERE project_id = $1 AND cost_head_id = $2;

-- name: UpsertForecastOverride :one
INSERT INTO forecast_overrides (project_id, cost_head_id, etc_paise, note, set_by)
VALUES ($1, $2, $3, $4, sqlc.narg(set_by))
ON CONFLICT (project_id, cost_head_id)
DO UPDATE SET etc_paise = EXCLUDED.etc_paise, note = EXCLUDED.note, set_by = EXCLUDED.set_by, set_at = now()
RETURNING *;

-- name: DeleteForecastOverride :one
DELETE FROM forecast_overrides WHERE project_id = $1 AND cost_head_id = $2 RETURNING *;
