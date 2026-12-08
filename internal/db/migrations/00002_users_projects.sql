-- +goose Up
-- Users, sessions, projects and membership (research report §4.3).
-- Conventions: uuid ids, money in bigint paise, quantities numeric(14,3).
-- Project-scoped tables carry project_id and use composite foreign keys
-- (project_id, x_id) so a row can never point at another project's data.

-- +goose StatementBegin
CREATE FUNCTION set_updated_at() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_at := now();
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER orgs_set_updated_at BEFORE UPDATE ON orgs
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE users (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id        uuid NOT NULL REFERENCES orgs (id),
    name          text NOT NULL CHECK (name <> ''),
    email         text NOT NULL CHECK (position('@' IN email) > 1),
    phone         text,
    password_hash text NOT NULL,
    locale        text NOT NULL DEFAULT 'en' CHECK (locale IN ('en', 'hi')),
    is_admin      boolean NOT NULL DEFAULT false, -- org admin: manages users, sees every project
    is_active     boolean NOT NULL DEFAULT true,
    last_login_at timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_email_key ON users (lower(email));
CREATE INDEX users_org_idx ON users (org_id);
CREATE TRIGGER users_set_updated_at BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Server-side sessions for alexedwards/scs (pgxstore). Shape is fixed by the library.
CREATE TABLE sessions (
    token  text PRIMARY KEY,
    data   bytea NOT NULL,
    expiry timestamptz NOT NULL
);
CREATE INDEX sessions_expiry_idx ON sessions (expiry);

CREATE TABLE projects (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id       uuid NOT NULL REFERENCES orgs (id),
    code         text NOT NULL CHECK (code <> ''),
    name         text NOT NULL CHECK (name <> ''),
    location     text NOT NULL DEFAULT '',
    start_date   date,
    end_date     date,
    -- Builders selling under 5%-GST-without-ITC cannot claim input credit,
    -- so GST is a real cost: budgets default to GST-inclusive (report §2.5).
    budget_basis text NOT NULL DEFAULT 'gst_inclusive'
        CHECK (budget_basis IN ('gst_inclusive', 'gst_exclusive')),
    status       text NOT NULL DEFAULT 'active'
        CHECK (status IN ('planning', 'active', 'on_hold', 'completed', 'archived')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_id, code),
    CHECK (start_date IS NULL OR end_date IS NULL OR end_date >= start_date)
);
CREATE TRIGGER projects_set_updated_at BEFORE UPDATE ON projects
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE project_members (
    project_id uuid NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role       text NOT NULL CHECK (role IN ('owner', 'pm', 'supervisor', 'viewer')),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, user_id)
);
CREATE INDEX project_members_user_idx ON project_members (user_id);

-- Tower/Block -> Floor -> Zone. A parent must belong to the same project.
CREATE TABLE areas (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id uuid NOT NULL REFERENCES projects (id),
    parent_id  uuid,
    name       text NOT NULL CHECK (name <> ''),
    sort       integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, id),
    FOREIGN KEY (project_id, parent_id) REFERENCES areas (project_id, id),
    CHECK (parent_id IS NULL OR parent_id <> id)
);
CREATE INDEX areas_tree_idx ON areas (project_id, parent_id, sort);
CREATE TRIGGER areas_set_updated_at BEFORE UPDATE ON areas
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- +goose Down
DROP TABLE areas;
DROP TABLE project_members;
DROP TABLE projects;
DROP TABLE sessions;
DROP TABLE users;
DROP TRIGGER orgs_set_updated_at ON orgs;
DROP FUNCTION set_updated_at();
