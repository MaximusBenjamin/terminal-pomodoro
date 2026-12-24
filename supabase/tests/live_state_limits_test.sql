-- Tests for 20261225000000_live_state_limits.sql (C3): whatever a signed-in
-- user writes to their own live status, the running time lies between 0 and
-- 2 hours, "last seen" is the server's clock, nothing is refused, and a real
-- timer is stored as written. Run by run-sql-tests.sh in a throwaway
-- container; everything happens in one transaction that is rolled back.

begin;

create temp table t_who (key text primary key, id uuid not null) on commit drop;
insert into t_who values ('ann', gen_random_uuid()), ('mallory', gen_random_uuid());
insert into auth.users (id, email) select id, key || '@example.com' from t_who;
update public.user_settings s set display_name = initcap(w.key), setup_done = true
from t_who w where s.user_id = w.id;

-- Writes Mallory's row as an app would, in one of the three ways the REST API
-- allows, and returns what is wrong with what everybody then reads.
create function pg_temp.write(way text, st text, started timestamptz, base int, seen timestamptz)
returns text language plpgsql as $$
declare
  mallory uuid := (select id from t_who where key = 'mallory');
  ann uuid := (select id from t_who where key = 'ann');
  r record; l record; b jsonb; wrong text := '';
  longest constant interval := interval '2 hours';
begin
  perform set_config('request.jwt.claim.sub', mallory::text, true);
  set local role authenticated;
  if way = 'update' then
    update public.live_state
    set state = st, active = st <> 'idle', started_at = started, elapsed_base_seconds = base, updated_at = seen
    where user_id = mallory;
  elsif way = 'insert' then
    delete from public.live_state where user_id = mallory;
    insert into public.live_state (user_id, state, active, started_at, elapsed_base_seconds, updated_at)
    values (mallory, st, st <> 'idle', started, base, seen);
  else
    insert into public.live_state (user_id, state, active, started_at, elapsed_base_seconds, updated_at)
    values (mallory, st, st <> 'idle', started, base, seen)
    on conflict (user_id) do update set state = excluded.state, active = excluded.active,
      started_at = excluded.started_at, elapsed_base_seconds = excluded.elapsed_base_seconds,
      updated_at = excluded.updated_at;
  end if;
  reset role;

  select * into r from public.live_state where user_id = mallory;
  select * into l from public.live_status where user_id = mallory;
  if r.updated_at is distinct from now() then wrong := wrong || format(' updated_at=%s', r.updated_at); end if;
  if r.elapsed_base_seconds not between 0 and 7200 then wrong := wrong || format(' base=%s', r.elapsed_base_seconds); end if;
  if now() - r.started_at + make_interval(secs => r.elapsed_base_seconds) not between interval '0' and longest then
    wrong := wrong || format(' running=%s', now() - r.started_at + make_interval(secs => r.elapsed_base_seconds));
  end if;
  if now() - l.studying_since not between interval '0' and longest then
    wrong := wrong || format(' studying_since=%s', l.studying_since);
  end if;
  if l.last_seen > now() then wrong := wrong || format(' last_seen=%s', l.last_seen); end if;

  perform set_config('request.jwt.claim.sub', ann::text, true);
  set local role authenticated;
  b := public.board_page('week');
  if exists (select 1 from jsonb_array_elements(b -> 'rows') x
             where (x ->> 'minutes')::int not between 0 and 120) then
    wrong := wrong || format(' board_page=%s', b -> 'rows');
  end if;
  reset role;

  -- A value within the limits is not touched.
  if base between 0 and 7200
     and started between now() - make_interval(secs => 7200 - base) and now()
     and (r.started_at is distinct from started or r.elapsed_base_seconds <> base) then
    wrong := wrong || format(' changed a real timer to %s / %s', r.started_at, r.elapsed_base_seconds);
  end if;
  return nullif(format('%s %s start=%s base=%s seen=%s:%s', way, st, started, base, seen, wrong),
                format('%s %s start=%s base=%s seen=%s:', way, st, started, base, seen));
end $$;

-- 1. The named cases of C3.
do $$
declare c record; way text; wrong text[] := '{}';
begin
  for c in
    select * from (values
      (timestamptz '2000-01-01',       0,           now()),
      (timestamptz '2020-01-02',       0,           now()),
      (now() - interval '3 days',      0,           now()),
      (now(),                          0,           timestamptz '2099-01-01'),
      (now() + interval '1 hour',      0,           now()),
      (now() + interval '10 years',    0,           now()),
      (now() - interval '1 minute',    10000000,    now()),
      (now(),                          -10000000,   now()),
      (now(),                          -2147483648, timestamptz '-infinity'),
      (now() - interval '15 hours',    3600,        now()),
      (now() - interval '2 hours',     0,           now()),
      (now() - interval '1 hour',      3600,        now()),
      (now() - interval '1 hour',      3601,        now()),
      (timestamptz 'infinity',         2147483647,  timestamptz 'infinity'),
      (timestamptz '-infinity',        7200,        now() - interval '1 year')
    ) x(started, base, seen)
  loop
    foreach way in array array['update', 'insert', 'upsert'] loop
      wrong := wrong || pg_temp.write(way, 'running', c.started, c.base, c.seen);
      wrong := wrong || pg_temp.write(way, 'paused', c.started, c.base, c.seen);
    end loop;
  end loop;
  wrong := array_remove(wrong, null);
  if cardinality(wrong) > 0 then raise exception E'C3, % problems:\n%', cardinality(wrong), array_to_string(wrong, E'\n'); end if;
  raise notice 'C3: named cases hold';
end $$;

-- 2. 3,000 random writes, from deep inside the limits to far outside them,
--    with extra weight on the edges.
do $$
declare i int; base int; off int; wrong text[] := '{}';
begin
  perform setseed(0.3);
  for i in 1..3000 loop
    base := case floor(random() * 4)::int
              when 0 then floor(random() * 7201)::int
              when 1 then (array[-1, 0, 1, 7199, 7200, 7201])[1 + floor(random() * 6)::int]
              when 2 then floor(random() * 4e6)::int - 2000000
              else 0 end;
    off := case floor(random() * 4)::int
             when 0 then floor(random() * 7200)::int
             when 1 then 7200 - base % 7200 + floor(random() * 3)::int - 1
             when 2 then floor(random() * 4e8)::int - 2e8
             else floor(random() * 3)::int - 1 end;
    wrong := wrong || pg_temp.write(
      (array['update', 'insert', 'upsert'])[1 + floor(random() * 3)::int],
      (array['running', 'overtime', 'paused', 'idle'])[1 + floor(random() * 4)::int],
      case when random() < 0.05 then null else now() - make_interval(secs => off) end,
      base,
      now() - make_interval(secs => floor(random() * 2e8) - 1e8));
  end loop;
  wrong := array_remove(wrong, null);
  if cardinality(wrong) > 0 then
    raise exception E'C3, % problems, first:\n%', cardinality(wrong), array_to_string(wrong[1:10], E'\n');
  end if;
  raise notice 'C3: 3000 random writes hold';
end $$;

-- 3. F1's trigger does the work: there is no second one, and it runs before
--    the copy to live_status.
do $$
declare names text;
begin
  select string_agg(tgname || case when tgtype & 2 = 2 then ' before' else ' after' end, ', ' order by tgname)
    into names from pg_trigger where tgrelid = 'public.live_state'::regclass and not tgisinternal;
  if names <> 'live_state_sane before, live_state_to_status after' then
    raise exception 'triggers on live_state: %', names;
  end if;
end $$;

rollback;
