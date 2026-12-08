-- Every project read is scoped by membership (or org, for admins) in the
-- query itself, not only in middleware.

-- name: ListProjectsForMember :many
SELECT p.*, m.role
FROM projects p
JOIN project_members m ON m.project_id = p.id
WHERE m.user_id = $1 AND p.status <> 'archived'
ORDER BY p.name;

-- name: ListProjectsInOrg :many
SELECT * FROM projects
WHERE org_id = $1 AND status <> 'archived'
ORDER BY name;

-- name: GetProjectForMember :one
SELECT p.*, m.role
FROM projects p
JOIN project_members m ON m.project_id = p.id
WHERE p.id = $1 AND m.user_id = $2;

-- name: GetProjectInOrg :one
SELECT * FROM projects WHERE id = $1 AND org_id = $2;

-- name: UpsertProjectByCode :one
INSERT INTO projects (org_id, code, name, location, start_date, end_date)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (org_id, code) DO UPDATE
SET name = EXCLUDED.name, location = EXCLUDED.location
RETURNING *;

-- name: UpsertProjectMember :exec
INSERT INTO project_members (project_id, user_id, role)
VALUES ($1, $2, $3)
ON CONFLICT (project_id, user_id) DO UPDATE SET role = EXCLUDED.role;

-- name: ListProjectMembers :many
SELECT u.id, u.name, u.email, m.role
FROM project_members m
JOIN users u ON u.id = m.user_id
WHERE m.project_id = $1
ORDER BY CASE m.role WHEN 'owner' THEN 1 WHEN 'pm' THEN 2 WHEN 'supervisor' THEN 3 ELSE 4 END, u.name;

-- name: CreateProject :one
INSERT INTO projects (org_id, code, name, location, start_date, end_date, budget_basis, status)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: UpdateProject :one
UPDATE projects
SET code = $3, name = $4, location = $5, start_date = $6, end_date = $7,
    budget_basis = $8, status = $9
WHERE id = $1 AND org_id = $2
RETURNING *;
