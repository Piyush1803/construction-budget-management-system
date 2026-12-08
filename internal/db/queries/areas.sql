-- Areas are always read and written through (project_id, id), so an id from
-- another project never matches.

-- name: ListAreas :many
SELECT * FROM areas WHERE project_id = $1 ORDER BY sort, name;

-- name: GetArea :one
SELECT * FROM areas WHERE project_id = $1 AND id = $2;

-- name: CreateArea :one
INSERT INTO areas (project_id, parent_id, name, sort)
VALUES (sqlc.arg(project_id), sqlc.narg(parent_id), sqlc.arg(name),
        (SELECT COALESCE(MAX(a.sort), 0) + 10 FROM areas a
         WHERE a.project_id = sqlc.arg(project_id) AND a.parent_id IS NOT DISTINCT FROM sqlc.narg(parent_id)))
RETURNING *;

-- name: RenameArea :one
UPDATE areas SET name = $3 WHERE project_id = $1 AND id = $2 RETURNING *;

-- name: SetAreaSort :exec
UPDATE areas SET sort = $3 WHERE project_id = $1 AND id = $2;

-- name: DeleteArea :one
DELETE FROM areas WHERE project_id = $1 AND id = $2 RETURNING *;
