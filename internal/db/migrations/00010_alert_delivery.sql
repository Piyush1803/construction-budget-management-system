-- +goose Up
-- Alert delivery (report §4.4): users can turn alert emails off, and the
-- mailer finds pending emails quickly.

ALTER TABLE users ADD COLUMN email_alerts boolean NOT NULL DEFAULT true;

CREATE INDEX notifications_pending_email_idx ON notifications (created_at)
    WHERE channel = 'email' AND status = 'pending';
CREATE INDEX notifications_alert_idx ON notifications (alert_id);

COMMENT ON COLUMN alerts.dedupe_key IS
    'rule_type|scope_type|scope_id. One row per rule and scope: the level only escalates, and a resolved alert is reopened if it fires again.';

-- +goose Down
COMMENT ON COLUMN alerts.dedupe_key IS NULL;
DROP INDEX notifications_alert_idx;
DROP INDEX notifications_pending_email_idx;
ALTER TABLE users DROP COLUMN email_alerts;
