-- Lyceum Connect — role-based access control (RBAC) and account approval.
--
-- Model (NIST RBAC): users ─< user_roles >─ roles ─< role_grants
-- A grant is one permission: module + action + scope.
-- New accounts start 'pending' with no access until an administrator approves
-- them (ISO/IEC 27001:2022 A.5.16 / A.5.18).
--
-- The built-in roles' permissions are written by the backend at startup from
-- internal/rbac/system_roles.go (only if the role has no grants yet, so admin
-- edits are kept). This file only creates their rows so foreign keys resolve.

BEGIN;

-- ---- Accounts ---------------------------------------------------------------
ALTER TABLE users ALTER COLUMN tenant_id DROP NOT NULL;   -- unknown until approval
ALTER TABLE users ADD COLUMN IF NOT EXISTS department           TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS status               TEXT NOT NULL DEFAULT 'pending';
ALTER TABLE users ADD COLUMN IF NOT EXISTS requested_tenant_id  TEXT REFERENCES tenants(id);
ALTER TABLE users ADD COLUMN IF NOT EXISTS requested_department TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS request_note         TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS status_reason        TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS reviewed_by          TEXT;
ALTER TABLE users ADD COLUMN IF NOT EXISTS reviewed_at          TIMESTAMPTZ;
ALTER TABLE users ADD COLUMN IF NOT EXISTS last_login_at        TIMESTAMPTZ;
ALTER TABLE users ADD COLUMN IF NOT EXISTS updated_at           TIMESTAMPTZ NOT NULL DEFAULT now();

DO $$ BEGIN
  ALTER TABLE users ADD CONSTRAINT users_status_chk
    CHECK (status IN ('pending', 'active', 'suspended', 'rejected'));
EXCEPTION WHEN duplicate_object THEN NULL; END $$;

CREATE INDEX IF NOT EXISTS users_status_idx    ON users (status);
CREATE INDEX IF NOT EXISTS users_requested_idx ON users (requested_tenant_id) WHERE status = 'pending';

-- Sign-in identities: the account is bound to the exact identity it first
-- signed in with (e.g. its Supabase user ID), so registering the same email
-- with the identity provider later can't take the account over.
CREATE TABLE IF NOT EXISTS user_identities (
    user_id   TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider  TEXT NOT NULL,              -- supabase | entra
    subject   TEXT NOT NULL,              -- the provider's stable user ID
    linked_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, subject),
    UNIQUE (user_id, provider)
);

-- ---- Roles and permissions -------------------------------------------------
CREATE TABLE IF NOT EXISTS roles (
    id          TEXT PRIMARY KEY DEFAULT ('rol_' || encode(gen_random_bytes(8), 'hex')),
    tenant_id   TEXT REFERENCES tenants(id),        -- NULL = group-wide role
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    system      BOOLEAN NOT NULL DEFAULT false,     -- built in; cannot be deleted
    locked      BOOLEAN NOT NULL DEFAULT false,     -- built in; cannot be edited
    created_by  TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- Role names are unique within a company (and among group-wide roles).
CREATE UNIQUE INDEX IF NOT EXISTS roles_name_uniq ON roles (coalesce(tenant_id, ''), lower(name));

CREATE TABLE IF NOT EXISTS role_grants (
    role_id TEXT NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    module  TEXT NOT NULL,
    action  TEXT NOT NULL,
    scope   TEXT NOT NULL CHECK (scope IN ('own', 'department', 'company', 'group')),
    PRIMARY KEY (role_id, module, action)
);

CREATE TABLE IF NOT EXISTS user_roles (
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role_id    TEXT NOT NULL REFERENCES roles(id) ON DELETE RESTRICT,
    position   INT  NOT NULL DEFAULT 0,
    granted_by TEXT,
    granted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, role_id)
);
CREATE INDEX IF NOT EXISTS user_roles_role_idx ON user_roles (role_id);

-- Built-in role rows (permissions are filled in by the backend at startup).
INSERT INTO roles (id, name, system, locked) VALUES
    ('group_super_admin', 'Group Super Admin', true, true),
    ('company_admin',     'Company Admin',     true, false),
    ('hod_manager',       'HOD / Manager',     true, false),
    ('dept_staff',        'Department Staff',  true, false),
    ('lgh_it_reviewer',   'LGH IT Reviewer',   true, false),
    ('zte_technician',    'ZTE Technician',    true, false),
    ('employee',          'Employee',          true, false)
ON CONFLICT (id) DO NOTHING;

-- ---- Existing accounts -------------------------------------------------------
-- Before this migration a role was whatever the account chose at dev login or
-- its identity provider claimed. Keep that role on record, but put every
-- existing account back to 'pending' so an administrator confirms it. The first
-- Super Admin comes from BOOTSTRAP_SUPER_ADMINS (see backend README).
DO $$ BEGIN
  -- current_schema(): Supabase also has auth.users, which has a "role" column.
  IF EXISTS (SELECT 1 FROM information_schema.columns
              WHERE table_schema = current_schema() AND table_name = 'users' AND column_name = 'role') THEN
    INSERT INTO user_roles (user_id, role_id)
      SELECT id, role FROM users
       WHERE role IN (SELECT id FROM roles)
    ON CONFLICT DO NOTHING;
    UPDATE users SET status = 'pending',
                     requested_tenant_id = tenant_id,
                     status_reason = 'Access carried over from before account approval; please confirm.';
    ALTER TABLE users DROP COLUMN role;
  END IF;
END $$;

COMMIT;
