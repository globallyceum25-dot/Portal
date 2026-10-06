-- ============================================================
-- Lyceum Connect — remove the demo seed data. Run AFTER 0001–0003.
-- Idempotent: safe to re-run.
--
-- Deletes ONLY the exact rows seeded by 0001/0002 (matched by id, or
-- by title for announcements, whose ids were random). Anything real
-- added since is left untouched.
-- ============================================================

-- The demo sign-in was a real Supabase account whose password was
-- published in this (public) repo's login page, so anyone could use
-- it. Deleting it also deletes its profile (on delete cascade); its
-- tasks/requests keep their content with owner_id set to null.
delete from auth.users where email = 'sudaraka.perera@lyceum.edu';

delete from public.employees
where id in ('emp_001','emp_002','emp_003','emp_004','emp_005',
             'emp_006','emp_007','emp_008','emp_009','emp_010');

delete from public.tasks
where id in ('TSK-SEED-001','TSK-SEED-002','TSK-SEED-003',
             'TSK-SEED-004','TSK-SEED-005','TSK-SEED-006');

delete from public.requests
where id in ('REQ-2025-045','REQ-2025-046','REQ-2025-047');

delete from public.documents
where id in ('emp-handbook','annual-leave','code-conduct','it-security','password',
             'remote-work','hs-manual','bcp','travel-expense','leave-form');

delete from public.announcements
where title in ('IT System Maintenance — Saturday Window',
                'New Medical Insurance Policy Effective Next Month',
                'Fire Drill Scheduled',
                'Welcome to Lyceum Connect Portal',
                'Staff Excellence Awards — Winners Announced');
