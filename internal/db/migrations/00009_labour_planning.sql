-- +goose Up
-- Week 5: what the labour plan needs beyond 00005.

-- Which labour activity (labour_norms.activity_code) a BOQ item is. This is
-- planning data, not budget, so it may be set after the BOQ is locked.
ALTER TABLE boq_items ADD COLUMN activity_code text CHECK (activity_code IS NULL OR activity_code <> '');

-- A BOQ item's quantity split by area, e.g. brickwork 650 cum = Floor 1 130 +
-- Floor 2 130 + ... Quantity not split stays on the item's own area.
CREATE TABLE boq_item_areas (
    project_id  uuid NOT NULL REFERENCES projects (id),
    boq_item_id uuid NOT NULL,
    area_id     uuid NOT NULL,
    qty         numeric(14,3) NOT NULL CHECK (qty > 0),
    PRIMARY KEY (project_id, boq_item_id, area_id),
    FOREIGN KEY (project_id, boq_item_id) REFERENCES boq_items (project_id, id) ON DELETE CASCADE,
    FOREIGN KEY (project_id, area_id) REFERENCES areas (project_id, id)
);

-- Who generated the plan; lines are replaced as a whole.
ALTER TABLE labour_plan_lines ADD COLUMN generated_by uuid REFERENCES users (id);

CREATE INDEX attendance_lookup_idx ON attendance (project_id, area_id, boq_item_id, trade_id);

-- +goose Down
DROP INDEX attendance_lookup_idx;
ALTER TABLE labour_plan_lines DROP COLUMN generated_by;
DROP TABLE boq_item_areas;
ALTER TABLE boq_items DROP COLUMN activity_code;
