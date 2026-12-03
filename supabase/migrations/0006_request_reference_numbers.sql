-- 0006: reference numbers for every request, issued by the database.
--
-- Format: CATEGORY-YEAR-NUMBER, e.g. HR-2026-000045.
--   * the category code comes from requests.cat: IT, HR, FM, Admin → ADM, anything else → REQ
--   * each code counts from 000001 again every calendar year (Sri Lanka time)
--   * numbers are never reused and never change once issued
--
-- Signed-in users can no longer choose the number: whatever the browser sends
-- as `id` is replaced. Only the SQL editor / service role may keep a supplied
-- number (for importing old records), and even then it must not already exist.
--
-- Re-runnable: everything is create-or-replace / if-not-exists. It changes no
-- existing rows.

create table if not exists public.request_ref_counters (
  prefix     text        not null,
  year       int         not null,
  last       bigint      not null default 0,
  updated_at timestamptz not null default now(),
  primary key (prefix, year)
);
comment on table public.request_ref_counters is
  'Last reference number issued per category code and year. Written only by the requests_assign_ref trigger.';

-- Nobody reads or writes the counters directly; the trigger runs as its owner.
alter table public.request_ref_counters enable row level security;
revoke all on public.request_ref_counters from anon, authenticated;

create or replace function public.requests_assign_ref()
returns trigger
language plpgsql
security definer
set search_path = public, pg_temp
as $$
declare
  v_prefix text;
  v_year   int;
  v_n      bigint;
  v_ref    text;
begin
  -- Imports from the SQL editor / service role may keep their own number.
  if coalesce(auth.role(), '') not in ('anon', 'authenticated')
     and coalesce(trim(new.id), '') <> '' then
    new.id := upper(trim(new.id));
    return new;
  end if;

  v_prefix := case upper(coalesce(trim(new.cat), ''))
                when 'IT'    then 'IT'
                when 'HR'    then 'HR'
                when 'FM'    then 'FM'
                when 'ADMIN' then 'ADM'
                when 'ADM'   then 'ADM'
                else 'REQ'
              end;
  v_year := extract(year from (now() at time zone 'Asia/Colombo'))::int;

  loop
    insert into public.request_ref_counters as c (prefix, year, last)
    values (v_prefix, v_year, 1)
    on conflict (prefix, year) do update set last = c.last + 1, updated_at = now()
    returning c.last into v_n;

    v_ref := v_prefix || '-' || v_year || '-' || lpad(v_n::text, greatest(6, length(v_n::text)), '0');
    -- Skip a number an import already used.
    exit when not exists (select 1 from public.requests where id = v_ref);
  end loop;

  new.id := v_ref;
  return new;
end;
$$;

revoke all on function public.requests_assign_ref() from public, anon, authenticated;

drop trigger if exists requests_assign_ref on public.requests;
create trigger requests_assign_ref
  before insert on public.requests
  for each row execute function public.requests_assign_ref();

-- A reference number never changes once issued.
create or replace function public.requests_keep_ref()
returns trigger
language plpgsql
set search_path = public, pg_temp
as $$
begin
  if new.id is distinct from old.id then
    raise exception 'A request''s reference number cannot be changed (%).', old.id
      using errcode = '42501';
  end if;
  return new;
end;
$$;

drop trigger if exists requests_keep_ref on public.requests;
create trigger requests_keep_ref
  before update of id on public.requests
  for each row execute function public.requests_keep_ref();
