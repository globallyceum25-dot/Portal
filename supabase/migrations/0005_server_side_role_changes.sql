-- ============================================================
-- Lyceum Connect — let server-side SQL set roles. Run AFTER 0002.
-- Idempotent: safe to re-run.
--
-- 0002's protect_profile_role() reverts every role change made by a
-- non-admin. In the SQL editor (or with the service role) there is no
-- signed-in user, so is_admin() is false and even the bootstrap
-- "make the first admin" update was silently undone. Only guard
-- changes made by signed-in users; anon can't update profiles (RLS).
-- ============================================================
create or replace function public.protect_profile_role()
returns trigger language plpgsql security definer set search_path = public as $$
begin
  if auth.uid() is not null and not public.is_admin() then
    new.role := old.role;
  end if;
  return new;
end;
$$;
