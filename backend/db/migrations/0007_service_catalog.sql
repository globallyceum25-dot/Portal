-- Lyceum Connect — full service catalog (ITIL 4 Service Catalogue Management,
-- ISO/IEC 20000-1:2018 §8.2.4 / §8.6.2).
--
-- Services keep their queryable columns; the full definition (summary,
-- audience, approval chain, form version, …) rides in a JSONB `doc`, like
-- job_cards. Request forms are versioned: a published version never changes,
-- and each request records the version it was submitted with.
-- The default catalog content is written by the backend on first start
-- (internal/catalog/defaults.go), never over an administrator's edits.

BEGIN;

ALTER TABLE services ADD COLUMN IF NOT EXISTS status     TEXT NOT NULL DEFAULT 'published';
ALTER TABLE services ADD COLUMN IF NOT EXISTS doc        JSONB;
ALTER TABLE services ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT now();
CREATE INDEX IF NOT EXISTS services_tenant_status_idx ON services (tenant_id, status);

CREATE TABLE IF NOT EXISTS catalog_categories (
    id        TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT 'lgh',
    sort      INT  NOT NULL DEFAULT 0,
    doc       JSONB NOT NULL
);

CREATE TABLE IF NOT EXISTS service_forms (
    service_id TEXT NOT NULL,
    version    INT  NOT NULL,
    status     TEXT NOT NULL,                -- draft | published | superseded
    doc        JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (service_id, version)
);

-- Files uploaded with requests. Bytes live in object storage (Supabase
-- Storage) or, without it, in attachment_blobs below.
CREATE TABLE IF NOT EXISTS uploads (
    id         TEXT PRIMARY KEY,
    owner_id   TEXT NOT NULL,
    tenant_id  TEXT NOT NULL DEFAULT '',
    job_ref    TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    doc        JSONB NOT NULL
);
CREATE INDEX IF NOT EXISTS uploads_job_idx ON uploads (job_ref);

CREATE TABLE IF NOT EXISTS attachment_blobs (
    key          TEXT PRIMARY KEY,
    content_type TEXT NOT NULL,
    data         BYTEA NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

COMMIT;
