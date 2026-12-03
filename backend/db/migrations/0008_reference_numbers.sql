-- Lyceum Connect — reference numbers per category and year:
--   HR-2026-000045, IT-2026-000046, FM-2026-000047 …
-- One counter per prefix per year, incremented atomically by the backend
-- (INSERT … ON CONFLICT … RETURNING), so numbers are unique, sequential and
-- restart each January (Asia/Colombo time). Older REQ-YYYY-NNNN references
-- stay valid; the new six-digit format can't collide with them.

CREATE TABLE IF NOT EXISTS ref_counters (
    prefix     TEXT NOT NULL,
    year       INT  NOT NULL,
    last       BIGINT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (prefix, year)
);
