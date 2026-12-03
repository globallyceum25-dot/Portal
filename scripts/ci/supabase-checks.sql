-- Behaviour checks for the live portal's tables after all migrations ran.
\set ON_ERROR_STOP 1
grant select, insert, update on public.requests to authenticated;

-- Signed-in users can't choose a request's reference number.
set role authenticated;
set request.jwt.claims = '{"role":"authenticated"}';
insert into public.requests (id, service, cat) values ('MINE-1', 'CI probe', 'HR');
insert into public.requests (service, cat) values ('CI probe', 'Admin'), ('CI probe', null);
reset role;
do $$
declare ids text[];
begin
  select array_agg(id order by id) into ids from public.requests where service = 'CI probe';
  if ids is distinct from array[
       'ADM-' || extract(year from now() at time zone 'Asia/Colombo')::int || '-000001',
       'HR-'  || extract(year from now() at time zone 'Asia/Colombo')::int || '-000001',
       'REQ-' || extract(year from now() at time zone 'Asia/Colombo')::int || '-000001'] then
    raise exception 'reference numbers not issued as expected: %', ids;
  end if;
end $$;

-- A reference number can't be changed.
do $$ begin
  begin
    update public.requests set id = 'CHANGED' where service = 'CI probe' and cat = 'HR';
    raise exception 'reference number was changed';
  exception when insufficient_privilege then null; -- expected
  end;
end $$;

-- The counters are private.
set role authenticated;
do $$ begin
  begin
    perform 1 from public.request_ref_counters;
    raise exception 'counters readable by signed-in users';
  exception when insufficient_privilege then null; -- expected
  end;
end $$;
reset role;
select 'supabase checks passed' as result;
