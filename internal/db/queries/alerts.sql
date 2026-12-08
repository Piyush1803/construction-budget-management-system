-- name: LockProjectAlerts :exec
-- Serialises evaluations of one project (report §4.4).
SELECT pg_advisory_xact_lock(hashtextextended('alerts:' || sqlc.arg(project_id)::uuid::text, 0));

-- name: GetProjectByID :one
SELECT * FROM projects WHERE id = $1;

-- name: ListProjectsToSweep :many
SELECT id FROM projects WHERE status IN ('planning', 'active', 'on_hold') ORDER BY created_at;

-- name: ListProjectAlerts :many
SELECT * FROM alerts WHERE project_id = $1;

-- name: OpenAlert :one
-- A new alert, or a resolved one firing again.
INSERT INTO alerts (project_id, rule_type, scope_type, scope_id, level, dedupe_key, metric)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (dedupe_key) DO UPDATE
SET level = EXCLUDED.level, metric = EXCLUDED.metric, status = 'open',
    first_fired_at = now(), last_evaluated_at = now(),
    acknowledged_by = NULL, acknowledged_at = NULL, resolved_at = NULL
RETURNING *;

-- name: RefreshAlert :exec
-- Escalation reopens an acknowledged alert; otherwise the status stays.
UPDATE alerts
SET level = sqlc.arg(level), metric = sqlc.arg(metric), last_evaluated_at = now(),
    status = CASE WHEN sqlc.arg(escalated)::boolean THEN 'open' ELSE status END
WHERE id = sqlc.arg(id);

-- name: ResolveAlert :exec
UPDATE alerts SET status = 'resolved', resolved_at = now(), last_evaluated_at = now()
WHERE id = $1 AND status <> 'resolved';

-- name: AcknowledgeAlert :one
UPDATE alerts SET status = 'acknowledged', acknowledged_by = $3, acknowledged_at = now()
WHERE id = $1 AND project_id = $2 AND status = 'open'
RETURNING *;

-- name: ListAlertRecipients :many
SELECT u.id, u.name, u.email, u.email_alerts, m.role
FROM project_members m
JOIN users u ON u.id = m.user_id
WHERE m.project_id = $1 AND u.is_active;

-- name: CreateNotification :exec
INSERT INTO notifications (alert_id, user_id, channel, status)
VALUES ($1, $2, $3, $4);

-- name: ClaimPendingEmails :many
-- Pending alert emails, locked so two senders never send the same one.
-- immediate_only picks the ones that may not wait for the digest.
SELECT n.id, u.email, u.name AS user_name, a.level, a.rule_type, a.status AS alert_status,
       a.metric, p.id AS project_id, p.name AS project_name
FROM notifications n
JOIN alerts a ON a.id = n.alert_id
JOIN users u ON u.id = n.user_id
JOIN projects p ON p.id = a.project_id
WHERE n.channel = 'email' AND n.status = 'pending'
  AND (NOT sqlc.arg(immediate_only)::boolean OR a.level = 'critical' OR a.rule_type = 'forecast_overrun')
ORDER BY u.email, n.created_at
FOR UPDATE OF n SKIP LOCKED;

-- name: MarkNotificationSent :exec
UPDATE notifications SET status = 'sent', sent_at = now(), error = NULL WHERE id = $1;

-- name: MarkNotificationFailed :exec
UPDATE notifications SET status = 'failed', error = $2 WHERE id = $1;

-- name: MarkInAppRead :exec
UPDATE notifications n SET status = 'read'
FROM alerts a
WHERE a.id = n.alert_id AND a.project_id = $1 AND n.user_id = $2
  AND n.channel = 'inapp' AND n.status <> 'read';

-- name: CountUnreadAlerts :one
SELECT count(*) FROM notifications n
JOIN alerts a ON a.id = n.alert_id
WHERE a.project_id = $1 AND n.user_id = $2 AND n.channel = 'inapp' AND n.status <> 'read';

-- name: ListAlertsForPage :many
-- Open and acknowledged alerts, then those resolved in the last 30 days.
SELECT a.*, coalesce(u.name, '') AS acknowledged_by_name
FROM alerts a
LEFT JOIN users u ON u.id = a.acknowledged_by
WHERE a.project_id = $1
  AND (a.status <> 'resolved' OR a.resolved_at > now() - interval '30 days')
ORDER BY CASE a.status WHEN 'open' THEN 1 WHEN 'acknowledged' THEN 2 ELSE 3 END,
         CASE a.level WHEN 'critical' THEN 1 WHEN 'high' THEN 2 ELSE 3 END,
         a.first_fired_at DESC;

-- name: ListOwnerOpenAlerts :many
-- For the Monday owner digest: every open alert on projects each user owns.
SELECT u.email, u.name AS user_name, p.name AS project_name, a.level, a.rule_type, a.status, a.metric
FROM project_members m
JOIN users u ON u.id = m.user_id
JOIN projects p ON p.id = m.project_id
JOIN alerts a ON a.project_id = p.id
WHERE m.role = 'owner' AND u.is_active AND u.email_alerts AND a.status <> 'resolved'
ORDER BY u.email, p.name, CASE a.level WHEN 'critical' THEN 1 WHEN 'high' THEN 2 ELSE 3 END;

-- name: SetEmailAlerts :exec
UPDATE users SET email_alerts = $2 WHERE id = $1;
