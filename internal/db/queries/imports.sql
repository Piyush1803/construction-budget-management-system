-- name: CreateBOQImport :one
INSERT INTO boq_imports (project_id, file_name, file_sha256, file, created_by)
VALUES ($1, $2, $3, $4, $5)
RETURNING id;

-- name: GetBOQImport :one
SELECT * FROM boq_imports WHERE project_id = $1 AND id = $2;

-- name: SetBOQImportMapping :exec
UPDATE boq_imports SET mapping = $3
WHERE project_id = $1 AND id = $2 AND status = 'uploaded';

-- Only an uploaded import can be committed, once: a second click finds no row.
-- name: CommitBOQImport :one
UPDATE boq_imports
SET status = 'committed', committed_at = now(), mapping = $3,
    rows_imported = $4, rows_rejected = $5, total_paise = $6
WHERE project_id = $1 AND id = $2 AND status = 'uploaded'
RETURNING id;

-- name: CancelBOQImport :exec
UPDATE boq_imports SET status = 'cancelled'
WHERE project_id = $1 AND id = $2 AND status = 'uploaded';

-- name: InsertImportedBOQItems :copyfrom
INSERT INTO boq_items (project_id, cost_head_id, code, description, unit, qty,
                       rate_paise, amount_paise, dsr_ref, sort, source_import_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- name: ListBOQImports :many
SELECT i.id, i.file_name, i.status, i.rows_imported, i.rows_rejected, i.total_paise,
       i.created_at, i.committed_at, COALESCE(u.name, '') AS created_by_name
FROM boq_imports i
LEFT JOIN users u ON u.id = i.created_by
WHERE i.project_id = $1
ORDER BY i.created_at DESC
LIMIT 20;

-- Serialises budget-affecting writes per project (freeze, BOQ changes,
-- imports, approvals) so checks made inside a transaction stay true.
-- name: LockProject :exec
SELECT id FROM projects WHERE id = $1 FOR UPDATE;
