-- Tests for the live_state_sane trigger (20261223000000_live_state_dates.sql):
-- no date a signed-in user writes to their own live status may reach anybody
-- if the apps cannot read it (B1). Run by run-sql-tests.sh in a throwaway
-- container; everything happens in one transaction that is rolled back.

begin;

create temp table t_who (key text primary key, id uuid not null) on commit drop;
insert into t_who values ('ann', gen_random_uuid()), ('mallory', gen_random_uuid());

insert into auth.users (id, email, created_at)
select id, key || '@example.com', now() - interval '30 days' from t_who;

update public.user_settings s
set display_name = initcap(w.key), setup_done = true
from t_who w
where s.user_id = w.id;

-- What an app may be sent: nothing, or a date from 2020 to a day from now.
create function pg_temp.sane(t timestamptz) returns boolean
language sql as $$
  select t is null
      or (isfinite(t) and t >= timestamptz '2020-01-01 00:00:00+00' and t <= now() + interval '1 day');
$$;

-- B1: Mallory writes each impossible date to each column, in every way the
-- REST API allows. No write is refused, and no reader is sent the date.
do $$
declare
  mallory uuid := (select id from t_who where key = 'mallory');
  ann     uuid := (select id from t_who where key = 'ann');
  way text; field text; bad text; at_case text;
  s timestamptz; u timestamptz;
  r record;
  wrong text[] := '{}';
  writes integer := 0;
begin
  foreach way in array array['update', 'insert', 'upsert'] loop
    foreach field in array array['started_at', 'updated_at'] loop
      foreach bad in array array['-infinity', 'infinity', '4000-01-01 BC', '20000-01-01'] loop
        at_case := format('%s %s = %s', way, field, bad);
        s := case when field = 'started_at' then bad::timestamptz else now() - interval '10 minutes' end;
        u := case when field = 'updated_at' then bad::timestamptz else now() end;

        -- An ordinary running timer, not yet copied to live_status.
        update public.live_state
        set state = 'running', active = true, elapsed_base_seconds = 0,
            started_at = now() - interval '10 minutes', updated_at = now()
        where user_id = mallory;
        update public.live_status
        set studying_since = null, last_seen = now() - interval '1 hour'
        where user_id = mallory;

        perform set_config('request.jwt.claim.sub', mallory::text, true);
        set local role authenticated;
        begin
          if way = 'update' then
            update public.live_state set started_at = s, updated_at = u where user_id = mallory;
          elsif way = 'insert' then
            delete from public.live_state where user_id = mallory;
            insert into public.live_state (user_id, state, active, started_at, updated_at)
            values (mallory, 'running', true, s, u);
          else
            insert into public.live_state (user_id, state, active, started_at, updated_at)
            values (mallory, 'running', true, s, u)
            on conflict (user_id) do update
              set started_at = excluded.started_at, updated_at = excluded.updated_at;
          end if;
          writes := writes + 1;
        exception when others then
          wrong := wrong || format('%s: the write was refused: %s', at_case, sqlerrm);
        end;
        reset role;

        select started_at, updated_at into r from public.live_state where user_id = mallory;
        if field = 'started_at' and r.started_at is not null then
          wrong := wrong || format('%s: live_state.started_at is %s, want null', at_case, r.started_at);
        end if;
        if field = 'updated_at' and r.updated_at is distinct from now() then
          wrong := wrong || format('%s: live_state.updated_at is %s, want now()', at_case, r.updated_at);
        end if;

        select studying_since, last_seen into r from public.live_status where user_id = mallory;
        if not (pg_temp.sane(r.studying_since) and pg_temp.sane(r.last_seen)) then
          wrong := wrong || format('%s: live_status has %s / %s', at_case, r.studying_since, r.last_seen);
        end if;

        perform set_config('request.jwt.claim.sub', ann::text, true);
        set local role authenticated;
        for r in select * from public.everyone_board() loop
          if not (pg_temp.sane(r.studying_since) and pg_temp.sane(r.last_seen) and pg_temp.sane(r.joined_at)) then
            wrong := wrong || format('%s: everyone_board() sends %s / %s', at_case, r.studying_since, r.last_seen);
          end if;
        end loop;
        if not pg_temp.sane((public.user_profile(mallory) ->> 'studying_since')::timestamptz) then
          wrong := wrong || format('%s: user_profile() sends %s', at_case,
                                   public.user_profile(mallory) ->> 'studying_since');
        end if;
        reset role;

        set local role service_role;
        for r in select * from public.public_leaderboard() loop
          if not pg_temp.sane(r.studying_since) then
            wrong := wrong || format('%s: public_leaderboard() sends %s', at_case, r.studying_since);
          end if;
        end loop;
        reset role;
      end loop;
    end loop;
  end loop;

  if cardinality(wrong) > 0 then
    raise exception E'B1, % problems:\n%', cardinality(wrong), array_to_string(wrong, E'\n');
  end if;
  if writes <> 24 then raise exception 'B1: % writes, want 24', writes; end if;
  raise notice 'B1: % impossible writes, none refused, none reached a reader', writes;
end $$;

-- B1: an ordinary start, pause, resume, heartbeat and stop is stored exactly
-- as written, and so are the two ends of the allowed range. Just outside them
-- the date is dropped.
do $$
declare
  mallory uuid := (select id from t_who where key = 'mallory');
  step record;
  r record;
  wrong text[] := '{}';
begin
  perform set_config('request.jwt.claim.sub', mallory::text, true);
  for step in
    select * from (values
      ('start',     'running', now() - interval '25 minutes', now() - interval '25 minutes'),
      ('pause',     'paused',  null::timestamptz,             now() - interval '15 minutes'),
      ('resume',    'running', now() - interval '5 minutes',  now() - interval '5 minutes'),
      ('heartbeat', 'running', now() - interval '5 minutes',  now()),
      ('stop',      'idle',    null,                          now()),
      ('clock a minute fast', 'running', now() + interval '1 minute', now() + interval '1 minute'),
      ('first allowed', 'running', timestamptz '2020-01-01 00:00:00+00', timestamptz '2020-01-01 00:00:00+00'),
      ('last allowed',  'running', now() + interval '1 day',             now() + interval '1 day')
    ) x(what, state, started_at, updated_at)
  loop
    set local role authenticated;
    update public.live_state
    set state = step.state, active = step.state <> 'idle',
        started_at = step.started_at, updated_at = step.updated_at
    where user_id = mallory;
    reset role;
    select started_at, updated_at into r from public.live_state where user_id = mallory;
    if r.started_at is distinct from step.started_at or r.updated_at is distinct from step.updated_at then
      wrong := wrong || format('%s: stored %s / %s', step.what, r.started_at, r.updated_at);
    end if;
  end loop;

  for step in
    select * from (values
      ('just before 2020', timestamptz '2019-12-31 23:59:59.999999+00'),
      ('just over a day ahead', now() + interval '1 day' + interval '1 microsecond')
    ) x(what, at)
  loop
    set local role authenticated;
    update public.live_state
    set state = 'running', active = true, started_at = step.at, updated_at = step.at
    where user_id = mallory;
    reset role;
    select started_at, updated_at into r from public.live_state where user_id = mallory;
    if r.started_at is not null or r.updated_at is distinct from now() then
      wrong := wrong || format('%s: stored %s / %s', step.what, r.started_at, r.updated_at);
    end if;
  end loop;

  if cardinality(wrong) > 0 then
    raise exception E'B1, ordinary writes:\n%', array_to_string(wrong, E'\n');
  end if;
  raise notice 'B1: ordinary writes are stored as written';
end $$;

-- B1: the trigger's function is not an API, and takes nothing from the path.
do $$
declare
  f record;
begin
  select p.oid, p.proconfig into f from pg_proc p
  where p.pronamespace = 'public'::regnamespace and p.proname = 'live_state_sane';
  if has_function_privilege('anon', f.oid, 'execute')
     or has_function_privilege('authenticated', f.oid, 'execute') then
    raise exception 'B1: an app can call live_state_sane()';
  end if;
  if f.proconfig is distinct from array['search_path=""'] then
    raise exception 'B1: live_state_sane() has settings %', f.proconfig;
  end if;
end $$;

rollback;
