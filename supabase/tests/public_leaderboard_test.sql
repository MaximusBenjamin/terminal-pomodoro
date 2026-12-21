-- Tests for public_leaderboard() (20261221000000_public_leaderboard.sql):
-- who is listed (the privacy filter), what is shown of them, and who may
-- call it. Run by run-sql-tests.sh in a throwaway container; everything
-- happens in one transaction that is rolled back.

begin;

-- Sessions here may end "in the future" when the test runs just after 4:00.
alter table public.sessions disable trigger sessions_check_time;

create temp table t_people (key text primary key, id uuid not null, tz text not null) on commit drop;
insert into t_people values
  ('alice', gen_random_uuid(), 'America/Los_Angeles'), -- listed, no public page
  ('bob',   gen_random_uuid(), 'Europe/Amsterdam'),    -- public page, NOT on the board
  ('carol', gen_random_uuid(), 'Europe/Amsterdam'),    -- on the board, setup not done
  ('dave',  gen_random_uuid(), 'Asia/Tokyo'),          -- listed, public page, studying now
  ('erin',  gen_random_uuid(), 'Europe/Amsterdam'),    -- listed, crashed client (stale status)
  ('frank', gen_random_uuid(), 'Europe/Amsterdam');    -- default settings: never opted in

insert into auth.users (id, email, created_at)
select id, key || '@example.com', now() - interval '30 days' + (row_number() over (order by key)) * interval '1 hour'
from t_people;

update public.user_settings s
set display_name    = initcap(p.key),
    timezone        = p.tz,
    setup_done      = p.key <> 'carol',
    on_public_board = p.key in ('alice', 'carol', 'dave', 'erin'),
    is_public       = p.key in ('bob', 'dave'),
    public_handle   = case when p.key in ('bob', 'dave') then p.key
                           when p.key = 'alice' then 'alice-private' end
from t_people p
where s.user_id = p.id;

insert into public.habits (user_id, name)
select id, 'secret-subject-' || key from t_people;

-- Each person's 4:00 today, in their own time zone.
create temp view t_four as
select p.key, p.id,
       ((((now() at time zone p.tz) - interval '4 hours')::date + time '04:00') at time zone p.tz) as four
from t_people p;

-- Everyone gets: 1 h today (at 4:00), 2 h yesterday (03:30 today is still
-- yesterday), 3 h ten days ago. Total 6 h; the last 7 days hold 2 days.
insert into public.sessions (user_id, habit_id, planned_minutes, actual_seconds, start_time)
select f.id, h.id, 60, x.secs, f.four + x.off
from t_four f
join public.habits h on h.user_id = f.id
cross join (values (3600, interval '0'), (7200, interval '-30 minutes'), (10800, interval '-10 days')) x(secs, off);

-- (Sign-up already made everyone an idle live_status row.)
update public.live_status ls
set studying_since = now() - interval '25 minutes',
    last_seen = case when p.key = 'erin' then now() - interval '10 minutes'
                     else now() - interval '20 seconds' end
from t_people p
where ls.user_id = p.id and p.key in ('bob', 'dave', 'erin');

-- 1. Only people who opted in AND finished setup are listed.
do $$
declare names text[];
begin
  select array_agg(display_name order by display_name) into names from public.public_leaderboard();
  if names is distinct from array['Alice', 'Dave', 'Erin'] then
    raise exception 'listed %, want {Alice,Dave,Erin}', names;
  end if;
end $$;

-- 2. Turning the flag off takes you off the board at once.
update public.user_settings set on_public_board = false
where user_id = (select id from t_people where key = 'alice');
do $$
begin
  if exists (select 1 from public.public_leaderboard() where display_name = 'Alice') then
    raise exception 'Alice is still listed after opting out';
  end if;
end $$;
update public.user_settings set on_public_board = true
where user_id = (select id from t_people where key = 'alice');

-- 3. The handle only when the public page is on; hours, days, streak.
do $$
declare r record;
begin
  select * into r from public.public_leaderboard() where display_name = 'Alice';
  if r.handle is not null then raise exception 'Alice handle %, want null (is_public off)', r.handle; end if;
  if r.total_hours <> 6 then raise exception 'Alice total %, want 6', r.total_hours; end if;
  if r.today_key <> ((now() at time zone 'America/Los_Angeles') - interval '4 hours')::date then
    raise exception 'Alice today_key % is not her own 4:00 day', r.today_key;
  end if;
  if r.days <> jsonb_build_object(r.today_key::text, 1.00, (r.today_key - 1)::text, 2.00) then
    raise exception 'Alice days %, want today 1, yesterday 2 only', r.days;
  end if;
  if r.current_streak <> 2 then raise exception 'Alice streak %, want 2', r.current_streak; end if;
  if r.studying_since is not null then raise exception 'Alice is not studying'; end if;

  select * into r from public.public_leaderboard() where display_name = 'Dave';
  if r.handle is distinct from 'dave' then raise exception 'Dave handle %, want dave', r.handle; end if;
  if r.studying_since is null then raise exception 'Dave should be studying'; end if;

  select * into r from public.public_leaderboard() where display_name = 'Erin';
  if r.studying_since is not null then raise exception 'Erin''s status is stale, want no studying_since'; end if;
end $$;

-- 4. The reply carries only these columns: no user id, time zone, subject,
--    goal, streak settings or join date.
do $$
declare cols text[];
begin
  select array_agg(n order by n) into cols
  from pg_proc p, unnest(p.proargnames) with ordinality a(n, i)
  where p.proname = 'public_leaderboard' and p.proargmodes[i] = 't';
  if cols is distinct from array['current_streak', 'days', 'display_name', 'handle',
                                 'studying_since', 'today_key', 'total_hours'] then
    raise exception 'columns %', cols;
  end if;
  if exists (select 1 from public.public_leaderboard() b
             where b::text like '%secret-subject%' or b::text like '%@example.com%') then
    raise exception 'a subject name or email leaked';
  end if;
end $$;

-- 5. Only the endpoint's service role may call it; visitors and signed-in
--    users cannot, and cannot read anyone's flag.
do $$
begin
  if has_function_privilege('anon', 'public.public_leaderboard()', 'execute') then
    raise exception 'anon can call public_leaderboard';
  end if;
  if has_function_privilege('authenticated', 'public.public_leaderboard()', 'execute') then
    raise exception 'authenticated can call public_leaderboard';
  end if;
  if not has_function_privilege('service_role', 'public.public_leaderboard()', 'execute') then
    raise exception 'service_role cannot call public_leaderboard';
  end if;
  if has_column_privilege('anon', 'public.user_settings', 'on_public_board', 'select') then
    raise exception 'anon can read on_public_board';
  end if;
end $$;

-- 6. A signed-in user can turn their own flag on, and nobody else's.
do $$ begin
  perform set_config('request.jwt.claim.sub', (select id::text from t_people where key = 'frank'), true);
end $$;
set local role authenticated;
-- The filter matches every other row too: RLS must narrow it to Frank's.
update public.user_settings set on_public_board = true where not on_public_board;
reset role;
do $$
begin
  if (select count(*) from public.user_settings where on_public_board) <> 5 then
    raise exception 'want 5 flags on (4 + Frank), got %',
      (select count(*) from public.user_settings where on_public_board);
  end if;
  if not exists (select 1 from public.public_leaderboard() where display_name = 'Frank') then
    raise exception 'Frank opted in but is not listed';
  end if;
end $$;

rollback;
