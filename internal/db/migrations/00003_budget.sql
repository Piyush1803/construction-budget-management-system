-- +goose Up
-- Cost heads, BOQ and budget (report §2.1, §2.2, §4.3).
-- The original budget is never overwritten: variations and transfers are
-- separate budget_changes rows that produce the revised budget.

CREATE TABLE cost_heads (
    id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id             uuid NOT NULL REFERENCES projects (id),
    parent_id              uuid, -- 2 levels max, enforced in the app
    code                   text NOT NULL CHECK (code <> ''),
    name                   text NOT NULL CHECK (name <> ''),
    name_hi                text NOT NULL DEFAULT '',
    sort                   integer NOT NULL DEFAULT 0,
    warn_pct               numeric(5,2) NOT NULL DEFAULT 80,
    high_pct               numeric(5,2) NOT NULL DEFAULT 95,
    forecast_tolerance_pct numeric(5,2) NOT NULL DEFAULT 2,
    is_contingency         boolean NOT NULL DEFAULT false,
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, id),
    UNIQUE (project_id, code),
    FOREIGN KEY (project_id, parent_id) REFERENCES cost_heads (project_id, id),
    CHECK (parent_id IS NULL OR parent_id <> id),
    CHECK (warn_pct > 0 AND warn_pct <= high_pct AND high_pct <= 100),
    CHECK (forecast_tolerance_pct >= 0 AND forecast_tolerance_pct <= 100)
);
CREATE INDEX cost_heads_tree_idx ON cost_heads (project_id, parent_id, sort);
CREATE TRIGGER cost_heads_set_updated_at BEFORE UPDATE ON cost_heads
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE boq_items (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id   uuid NOT NULL REFERENCES projects (id),
    cost_head_id uuid NOT NULL,
    area_id      uuid,
    code         text NOT NULL CHECK (code <> ''),
    description  text NOT NULL,
    unit         text NOT NULL CHECK (unit <> ''), -- cum, sqm, rmt, kg, MT, nos, LS ...
    qty          numeric(14,3) NOT NULL CHECK (qty >= 0),
    rate_paise   bigint NOT NULL CHECK (rate_paise >= 0),
    amount_paise bigint NOT NULL CHECK (amount_paise >= 0), -- qty x rate, rounded by the app
    dsr_ref      text,  -- e.g. CPWD DSR item number
    sort         integer NOT NULL DEFAULT 0,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, id),
    UNIQUE (project_id, code),
    FOREIGN KEY (project_id, cost_head_id) REFERENCES cost_heads (project_id, id),
    FOREIGN KEY (project_id, area_id) REFERENCES areas (project_id, id)
);
CREATE INDEX boq_items_head_idx ON boq_items (project_id, cost_head_id, sort);
CREATE TRIGGER boq_items_set_updated_at BEFORE UPDATE ON boq_items
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Version 1 is the original budget (OB).
CREATE TABLE budget_versions (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id  uuid NOT NULL REFERENCES projects (id),
    version_no  integer NOT NULL CHECK (version_no >= 1),
    label       text NOT NULL,
    approved_by uuid REFERENCES users (id),
    approved_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, id),
    UNIQUE (project_id, version_no),
    CHECK ((approved_by IS NULL) = (approved_at IS NULL))
);

CREATE TABLE budget_lines (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id   uuid NOT NULL,
    version_id   uuid NOT NULL,
    cost_head_id uuid NOT NULL,
    boq_item_id  uuid,
    amount_paise bigint NOT NULL CHECK (amount_paise >= 0),
    FOREIGN KEY (project_id, version_id) REFERENCES budget_versions (project_id, id),
    FOREIGN KEY (project_id, cost_head_id) REFERENCES cost_heads (project_id, id),
    FOREIGN KEY (project_id, boq_item_id) REFERENCES boq_items (project_id, id),
    UNIQUE NULLS NOT DISTINCT (version_id, cost_head_id, boq_item_id)
);

CREATE TABLE budget_changes (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id        uuid NOT NULL REFERENCES projects (id),
    type              text NOT NULL CHECK (type IN ('variation', 'transfer')),
    ref_no            text NOT NULL DEFAULT '',
    from_cost_head_id uuid, -- transfers only
    to_cost_head_id   uuid NOT NULL,
    boq_item_id       uuid, -- optional: a variation on one BOQ item
    amount_paise      bigint NOT NULL, -- a variation may be negative (omission)
    reason            text NOT NULL CHECK (reason <> ''),
    status            text NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'approved', 'rejected')),
    requested_by      uuid REFERENCES users (id),
    decided_by        uuid REFERENCES users (id), -- who approved or rejected
    decided_at        timestamptz,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (project_id, from_cost_head_id) REFERENCES cost_heads (project_id, id),
    FOREIGN KEY (project_id, to_cost_head_id) REFERENCES cost_heads (project_id, id),
    FOREIGN KEY (project_id, boq_item_id) REFERENCES boq_items (project_id, id),
    CHECK (
        (type = 'variation' AND from_cost_head_id IS NULL AND amount_paise <> 0)
        OR (type = 'transfer' AND from_cost_head_id IS NOT NULL
            AND from_cost_head_id <> to_cost_head_id AND amount_paise > 0)
    ),
    CHECK ((status = 'pending') = (decided_at IS NULL)),
    CHECK ((decided_by IS NULL) = (decided_at IS NULL))
);
CREATE INDEX budget_changes_project_idx ON budget_changes (project_id, status);
CREATE TRIGGER budget_changes_set_updated_at BEFORE UPDATE ON budget_changes
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- +goose Down
DROP TABLE budget_changes;
DROP TABLE budget_lines;
DROP TABLE budget_versions;
DROP TABLE boq_items;
DROP TABLE cost_heads;
