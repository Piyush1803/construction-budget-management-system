-- +goose Up
-- Week 3: BOQ imports from Excel, and idempotent budget-change requests.

-- One uploaded workbook. The file is kept so the preview and the commit
-- read exactly the same bytes, and so an import can be traced afterwards.
CREATE TABLE boq_imports (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id    uuid NOT NULL REFERENCES projects (id),
    file_name     text NOT NULL CHECK (file_name <> ''),
    file_sha256   text NOT NULL CHECK (file_sha256 ~ '^[0-9a-f]{64}$'),
    file          bytea NOT NULL CHECK (octet_length(file) <= 5242880),
    mapping       jsonb,
    status        text NOT NULL DEFAULT 'uploaded'
        CHECK (status IN ('uploaded', 'committed', 'cancelled')),
    rows_imported integer NOT NULL DEFAULT 0,
    rows_rejected integer NOT NULL DEFAULT 0,
    total_paise   bigint NOT NULL DEFAULT 0,
    created_by    uuid REFERENCES users (id),
    created_at    timestamptz NOT NULL DEFAULT now(),
    committed_at  timestamptz,
    UNIQUE (project_id, id),
    CHECK ((status = 'committed') = (committed_at IS NOT NULL))
);
CREATE INDEX boq_imports_project_idx ON boq_imports (project_id, created_at DESC);

ALTER TABLE boq_items ADD COLUMN source_import_id uuid;
ALTER TABLE boq_items ADD CONSTRAINT boq_items_source_import_fkey
    FOREIGN KEY (project_id, source_import_id) REFERENCES boq_imports (project_id, id);

-- A double-tapped "Request change" must not create two requests.
ALTER TABLE budget_changes ADD COLUMN client_uuid uuid NOT NULL DEFAULT gen_random_uuid();
ALTER TABLE budget_changes ADD CONSTRAINT budget_changes_client_uuid_key UNIQUE (client_uuid);

-- +goose Down
ALTER TABLE budget_changes DROP CONSTRAINT budget_changes_client_uuid_key;
ALTER TABLE budget_changes DROP COLUMN client_uuid;
ALTER TABLE boq_items DROP CONSTRAINT boq_items_source_import_fkey;
ALTER TABLE boq_items DROP COLUMN source_import_id;
DROP TABLE boq_imports;
