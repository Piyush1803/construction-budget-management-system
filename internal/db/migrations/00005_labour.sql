-- +goose Up
-- Labour planning and attendance (report §2.4, §4.3).
-- planned man-days = BOQ qty x labour constant; planned cost = man-days x trade daily wage.

CREATE TABLE trades (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id     uuid NOT NULL REFERENCES orgs (id),
    name       text NOT NULL CHECK (name <> ''),
    name_hi    text NOT NULL DEFAULT '',
    skill      text NOT NULL CHECK (skill IN ('unskilled', 'semi', 'skilled')),
    sort       integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_id, name)
);
CREATE TRIGGER trades_set_updated_at BEFORE UPDATE ON trades
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Effective-dated, per project and trade: the rate on a date is the latest
-- row with effective_from <= that date.
CREATE TABLE wage_rates (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id     uuid NOT NULL REFERENCES projects (id),
    trade_id       uuid NOT NULL REFERENCES trades (id),
    daily_paise    bigint NOT NULL CHECK (daily_paise > 0),
    effective_from date NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, trade_id, effective_from)
);

-- Editable labour constants. source holds the citation, e.g. "IS 7272 / DAR 2023 item x.y".
CREATE TABLE labour_norms (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id           uuid NOT NULL REFERENCES orgs (id),
    activity_code    text NOT NULL CHECK (activity_code <> ''),
    description      text NOT NULL,
    unit             text NOT NULL,
    trade_id         uuid NOT NULL REFERENCES trades (id),
    mandays_per_unit numeric(8,4) NOT NULL CHECK (mandays_per_unit >= 0),
    source           text NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_id, activity_code, trade_id)
);
CREATE TRIGGER labour_norms_set_updated_at BEFORE UPDATE ON labour_norms
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Generated and re-computable from BOQ x norms x wages; never edited by hand.
CREATE TABLE labour_plan_lines (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id         uuid NOT NULL REFERENCES projects (id),
    area_id            uuid,
    boq_item_id        uuid NOT NULL,
    trade_id           uuid NOT NULL REFERENCES trades (id),
    planned_qty        numeric(14,3) NOT NULL CHECK (planned_qty >= 0),
    planned_mandays    numeric(14,3) NOT NULL CHECK (planned_mandays >= 0),
    planned_cost_paise bigint NOT NULL CHECK (planned_cost_paise >= 0),
    generated_at       timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (project_id, area_id) REFERENCES areas (project_id, id),
    FOREIGN KEY (project_id, boq_item_id) REFERENCES boq_items (project_id, id),
    UNIQUE NULLS NOT DISTINCT (project_id, area_id, boq_item_id, trade_id)
);

-- MVP attendance: headcount by trade, area and activity per day (not per worker).
CREATE TABLE attendance (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id         uuid NOT NULL REFERENCES projects (id),
    area_id            uuid NOT NULL,
    boq_item_id        uuid,
    trade_id           uuid NOT NULL REFERENCES trades (id),
    work_date          date NOT NULL,
    headcount          integer NOT NULL CHECK (headcount > 0 AND headcount <= 2000),
    thekedar_vendor_id uuid REFERENCES vendors (id),
    recorded_by        uuid REFERENCES users (id),
    client_uuid        uuid NOT NULL UNIQUE,
    created_at         timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (project_id, area_id) REFERENCES areas (project_id, id),
    FOREIGN KEY (project_id, boq_item_id) REFERENCES boq_items (project_id, id)
);
CREATE INDEX attendance_project_date_idx ON attendance (project_id, work_date);

-- +goose Down
DROP TABLE attendance;
DROP TABLE labour_plan_lines;
DROP TABLE labour_norms;
DROP TABLE wage_rates;
DROP TABLE trades;
