-- +goose Up
-- Week 0: the first table, enough to prove the app reads from Postgres.
-- The full schema (research report section 4.3) arrives in Week 1 migrations.
CREATE TABLE orgs (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO orgs (name) VALUES ('Celertus Demo Builders');

-- +goose Down
DROP TABLE orgs;
