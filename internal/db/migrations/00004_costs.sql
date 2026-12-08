-- +goose Up
-- Vendors, commitments, actual cost entries, attachments and progress (report §2.2, §2.5, §4.3).
-- Actuals are booked on a certified/booked basis; paid_paise tracks cash separately.

CREATE TABLE vendors (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id     uuid NOT NULL REFERENCES orgs (id),
    name       text NOT NULL CHECK (name <> ''),
    type       text NOT NULL CHECK (type IN ('supplier', 'contractor', 'thekedar')),
    gstin      text CHECK (gstin ~ '^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$'),
    pan        text CHECK (pan ~ '^[A-Z]{5}[0-9]{4}[A-Z]$'),
    phone      text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_id, name)
);
CREATE TRIGGER vendors_set_updated_at BEFORE UPDATE ON vendors
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- POs, work orders and labour (thekedar) contracts.
CREATE TABLE commitments (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id   uuid NOT NULL REFERENCES projects (id),
    vendor_id    uuid NOT NULL REFERENCES vendors (id),
    cost_head_id uuid NOT NULL,
    boq_item_id  uuid,
    kind         text NOT NULL CHECK (kind IN ('po', 'work_order', 'labour_contract')),
    ref_no       text NOT NULL CHECK (ref_no <> ''),
    commit_date  date NOT NULL,
    description  text NOT NULL DEFAULT '',
    amount_paise bigint NOT NULL CHECK (amount_paise >= 0),
    status       text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed', 'cancelled')),
    created_by   uuid REFERENCES users (id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, id),
    UNIQUE (project_id, ref_no),
    FOREIGN KEY (project_id, cost_head_id) REFERENCES cost_heads (project_id, id),
    FOREIGN KEY (project_id, boq_item_id) REFERENCES boq_items (project_id, id)
);
CREATE INDEX commitments_head_idx ON commitments (project_id, cost_head_id, status);
CREATE TRIGGER commitments_set_updated_at BEFORE UPDATE ON commitments
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Uploaded files (bill photos). path is relative to the attachment store root.
CREATE TABLE attachments (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id        uuid NOT NULL REFERENCES orgs (id),
    path          text NOT NULL UNIQUE,
    original_name text NOT NULL,
    mime          text NOT NULL,
    size_bytes    bigint NOT NULL CHECK (size_bytes >= 0),
    sha256        text NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    uploaded_by   uuid REFERENCES users (id),
    created_at    timestamptz NOT NULL DEFAULT now()
);

-- Bills, RA bills, direct expenses, wages and BOCW cess.
-- net payable = taxable + GST - TDS - retention - other deductions.
-- Tax rates are stored per entry, never hard-coded (rates and section numbers change).
CREATE TABLE cost_entries (
    id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id             uuid NOT NULL REFERENCES projects (id),
    cost_head_id           uuid NOT NULL,
    boq_item_id            uuid,
    area_id                uuid,
    commitment_id          uuid,
    vendor_id              uuid REFERENCES vendors (id),
    kind                   text NOT NULL CHECK (kind IN ('bill', 'ra_bill', 'expense', 'wages', 'cess')),
    ref_no                 text NOT NULL DEFAULT '',
    ra_bill_no             integer CHECK (ra_bill_no > 0),
    entry_date             date NOT NULL,
    description            text NOT NULL DEFAULT '',
    taxable_paise          bigint NOT NULL, -- negative for a credit note
    gst_rate               numeric(5,2) NOT NULL DEFAULT 0 CHECK (gst_rate >= 0 AND gst_rate <= 100),
    gst_paise              bigint NOT NULL DEFAULT 0,
    tds_rate               numeric(5,2) NOT NULL DEFAULT 0 CHECK (tds_rate >= 0 AND tds_rate <= 100),
    tds_paise              bigint NOT NULL DEFAULT 0 CHECK (tds_paise >= 0),
    retention_paise        bigint NOT NULL DEFAULT 0 CHECK (retention_paise >= 0),
    other_deductions_paise bigint NOT NULL DEFAULT 0 CHECK (other_deductions_paise >= 0),
    net_payable_paise      bigint NOT NULL,
    paid_paise             bigint NOT NULL DEFAULT 0 CHECK (paid_paise >= 0),
    attachment_id          uuid REFERENCES attachments (id),
    client_uuid            uuid NOT NULL UNIQUE, -- idempotent form submits
    created_by             uuid REFERENCES users (id),
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (project_id, cost_head_id) REFERENCES cost_heads (project_id, id),
    FOREIGN KEY (project_id, boq_item_id) REFERENCES boq_items (project_id, id),
    FOREIGN KEY (project_id, area_id) REFERENCES areas (project_id, id),
    FOREIGN KEY (project_id, commitment_id) REFERENCES commitments (project_id, id),
    CHECK (net_payable_paise = taxable_paise + gst_paise - tds_paise - retention_paise - other_deductions_paise),
    CHECK ((kind = 'ra_bill') = (ra_bill_no IS NOT NULL))
);
CREATE INDEX cost_entries_head_idx ON cost_entries (project_id, cost_head_id, entry_date);
CREATE INDEX cost_entries_commitment_idx ON cost_entries (commitment_id) WHERE commitment_id IS NOT NULL;
CREATE TRIGGER cost_entries_set_updated_at BEFORE UPDATE ON cost_entries
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Stand-in for the Measurement Book. qty_done is the quantity done in this
-- measurement (incremental); progress to date is the sum.
CREATE TABLE progress_measurements (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id  uuid NOT NULL REFERENCES projects (id),
    boq_item_id uuid NOT NULL,
    area_id     uuid,
    measured_on date NOT NULL,
    qty_done    numeric(14,3) NOT NULL CHECK (qty_done >= 0),
    note        text NOT NULL DEFAULT '',
    recorded_by uuid REFERENCES users (id),
    client_uuid uuid NOT NULL UNIQUE,
    created_at  timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (project_id, boq_item_id) REFERENCES boq_items (project_id, id),
    FOREIGN KEY (project_id, area_id) REFERENCES areas (project_id, id)
);
CREATE INDEX progress_item_idx ON progress_measurements (project_id, boq_item_id, measured_on);

-- +goose Down
DROP TABLE progress_measurements;
DROP TABLE cost_entries;
DROP TABLE attachments;
DROP TABLE commitments;
DROP TABLE vendors;
