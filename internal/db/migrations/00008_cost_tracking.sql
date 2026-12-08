-- +goose Up
-- Week 4: cost tracking. The tables for commitments, cost entries,
-- attachments and progress exist since 00004; this adds what the forms and
-- the forecast need.

-- A double-tapped "Save commitment" must not create two orders.
ALTER TABLE commitments ADD COLUMN client_uuid uuid NOT NULL DEFAULT gen_random_uuid();
ALTER TABLE commitments ADD CONSTRAINT commitments_client_uuid_key UNIQUE (client_uuid);

-- The PM's own estimate to complete for a cost head, replacing the
-- calculated one (report §2.2). One current value per head; earlier values
-- are kept in the audit log.
CREATE TABLE forecast_overrides (
    project_id   uuid NOT NULL REFERENCES projects (id),
    cost_head_id uuid NOT NULL,
    etc_paise    bigint NOT NULL CHECK (etc_paise >= 0),
    note         text NOT NULL CHECK (note <> ''),
    set_by       uuid REFERENCES users (id),
    set_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, cost_head_id),
    FOREIGN KEY (project_id, cost_head_id) REFERENCES cost_heads (project_id, id) ON DELETE CASCADE
);

-- Bills against one BOQ item, for the item forecast.
CREATE INDEX cost_entries_item_idx ON cost_entries (project_id, boq_item_id) WHERE boq_item_id IS NOT NULL;

-- +goose Down
DROP INDEX cost_entries_item_idx;
DROP TABLE forecast_overrides;
ALTER TABLE commitments DROP CONSTRAINT commitments_client_uuid_key;
ALTER TABLE commitments DROP COLUMN client_uuid;
