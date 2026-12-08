-- +goose Up
-- Alert engine and audit log (report §2.3, §4.4, §4.3).

CREATE TABLE alert_rules (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id   uuid REFERENCES projects (id), -- NULL = org-wide default
    cost_head_id uuid,
    rule_type    text NOT NULL CHECK (rule_type IN (
        'consumption', 'forecast_overrun', 'burn_vs_progress',
        'rate_drift', 'labour_overrun', 'commitment_over_budget')),
    params       jsonb NOT NULL DEFAULT '{}',
    enabled      boolean NOT NULL DEFAULT true,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (project_id, cost_head_id) REFERENCES cost_heads (project_id, id),
    CHECK (cost_head_id IS NULL OR project_id IS NOT NULL)
);
CREATE TRIGGER alert_rules_set_updated_at BEFORE UPDATE ON alert_rules
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- One row per (rule, scope, level): dedupe_key = rule_type|scope_type|scope_id|level.
-- Upserted by the evaluator; notify only on insert or escalation.
CREATE TABLE alerts (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id        uuid NOT NULL REFERENCES projects (id),
    rule_type         text NOT NULL,
    scope_type        text NOT NULL CHECK (scope_type IN ('project', 'cost_head', 'boq_item', 'area_activity')),
    scope_id          uuid NOT NULL,
    level             text NOT NULL CHECK (level IN ('warn', 'high', 'critical')),
    dedupe_key        text NOT NULL UNIQUE,
    metric            jsonb NOT NULL DEFAULT '{}',
    status            text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'acknowledged', 'resolved')),
    first_fired_at    timestamptz NOT NULL DEFAULT now(),
    last_evaluated_at timestamptz NOT NULL DEFAULT now(),
    acknowledged_by   uuid REFERENCES users (id),
    acknowledged_at   timestamptz,
    resolved_at       timestamptz,
    CHECK ((status = 'resolved') = (resolved_at IS NOT NULL))
);
CREATE INDEX alerts_open_idx ON alerts (project_id, status) WHERE status <> 'resolved';

CREATE TABLE notifications (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    alert_id   uuid NOT NULL REFERENCES alerts (id),
    user_id    uuid NOT NULL REFERENCES users (id),
    channel    text NOT NULL CHECK (channel IN ('email', 'inapp', 'whatsapp')),
    status     text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'sent', 'failed', 'read')),
    sent_at    timestamptz,
    error      text,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX notifications_user_idx ON notifications (user_id, status);

-- Who changed what and why. before/after are JSON snapshots of the row.
CREATE TABLE audit_log (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_id     uuid NOT NULL REFERENCES orgs (id),
    project_id uuid REFERENCES projects (id),
    user_id    uuid REFERENCES users (id),
    entity     text NOT NULL,
    entity_id  uuid NOT NULL,
    action     text NOT NULL CHECK (action IN ('create', 'update', 'delete', 'approve', 'reject', 'import')),
    reason     text NOT NULL DEFAULT '',
    before     jsonb,
    after      jsonb,
    at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_log_entity_idx ON audit_log (entity, entity_id, at);
CREATE INDEX audit_log_project_idx ON audit_log (project_id, at DESC);

-- +goose Down
DROP TABLE audit_log;
DROP TABLE notifications;
DROP TABLE alerts;
DROP TABLE alert_rules;
