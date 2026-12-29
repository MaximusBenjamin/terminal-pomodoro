-- Tests for the board of the app, board_page(), and of the website,
-- public_board_page() (20261228000000_board_everyone.sql): every reply of both
-- is compared with one plain full count made here from the raw tables, on
-- boards of 1 to 3,000 people and on a few hundred random ones, followed by the
-- named situations. Run by run-sql-tests.sh in a throwaway
-- container; everything happens in one transaction that is rolled back.

begin;

-- Sessions here may end "in the future" when the test runs just after 4:00.
alter table public.sessions disable trigger sessions_check_time;

-- Monday 4:00 of the running week, for someone in this time zone.
create function pg_temp.monday4(tz text) returns timestamptz language sql stable as $$
  select (d - (extract(isodow from d)::int - 1) + time '04:00') at time zone tz
  from (select ((now() at time zone tz) - interval '4 hours')::date as d) x
$$;

-- A time zone in which it is now the local time target.
create function pg_temp.zone_at(target timestamp) returns text language plpgsql as $$
declare
  off interval := date_trunc('second', target - (now() at time zone 'UTC'));
  secs int := abs(extract(epoch from off))::int;
  zone text;
begin
  -- POSIX offsets count westwards, hence the flipped sign.
  zone := format('TST%s%s:%s:%s', case when off >= interval '0' then '-' else '+' end, secs / 3600,
                 lpad((secs / 60 % 60)::text, 2, '0'), lpad((secs % 60)::text, 2, '0'));
  if abs(extract(epoch from (now() at time zone zone) - target)) > 2 then
    raise exception 'zone % is not at %', zone, target;
  end if;
  return zone;
end $$;

-- One made-up person: week_secs logged on Monday of this week, old_secs before
-- it. Returns their id.
create function pg_temp.person(name text, week_secs int, old_secs int default 0,
                               tz text default 'Europe/Amsterdam', setup boolean default true)
returns uuid language plpgsql as $$
declare uid uuid := gen_random_uuid(); hid bigint;
begin
  insert into auth.users (id, email) values (uid, uid || '@example.com');
  update public.user_settings set display_name = name, timezone = tz, setup_done = setup, listed = true
  where user_id = uid;
  insert into public.habits (user_id, name) values (uid, 'maths') returning id into hid;
  insert into public.sessions (user_id, habit_id, planned_minutes, actual_seconds, start_time)
  select uid, hid, 25, x.secs, x.at
  from (values (week_secs, pg_temp.monday4(tz) + interval '1 minute'),
               (old_secs, pg_temp.monday4(tz) - interval '3 days')) x(secs, at)
  where x.secs > 0;
  return uid;
end $$;

create function pg_temp.studying(uid uuid, since interval, seen interval default '20 seconds')
returns void language sql as $$
  update public.live_status set studying_since = now() - since, last_seen = now() - seen
  where user_id = uid
$$;

create function pg_temp.empty() returns void language sql as $$
  delete from public.sessions;
  delete from auth.users;
$$;

-- The plain count -------------------------------------------------------------
-- Everyone, with their minutes in each period, worked out from the raw rows:
-- the seconds of each 4:00 day, a running timer on today, at most 16 hours a
-- day.
create temp table t_plain (
  id uuid primary key, name text, handle text, listed boolean,
  since timestamptz, today_min bigint, week_min bigint, all_min bigint, seat bigint
) on commit drop;

create function pg_temp.recount() returns void language plpgsql as $$
begin
  delete from t_plain;
  insert into t_plain
  select u.id, coalesce(nullif(btrim(s.display_name), ''), 'Someone'), s.public_handle,
         s.setup_done,
         ls.studying_since,
         floor((coalesce(d.today, 0) + 30) / 60),
         floor((coalesce(d.week, 0) + 30) / 60),
         floor((coalesce(d.ever, 0) + 30) / 60),
         case when s.setup_done then
           count(*) filter (where s.setup_done) over (order by u.created_at, u.id) - 1 end
  from auth.users u
  join public.user_settings s on s.user_id = u.id
  left join (select user_id, studying_since from public.live_status
             where now() - last_seen < interval '3 minutes') ls on ls.user_id = u.id
  cross join lateral (select ((now() at time zone s.timezone) - interval '4 hours')::date as today) t
  left join lateral (
    select sum(least(q.secs, 57600)) as ever,
           sum(least(q.secs, 57600)) filter (where q.day = t.today) as today,
           sum(least(q.secs, 57600))
             filter (where q.day between t.today - (extract(isodow from t.today)::int - 1) and t.today) as week
    from (select x.day, sum(x.secs) as secs
          from (select ((se.start_time at time zone s.timezone) - interval '4 hours')::date as day,
                       se.actual_seconds::numeric as secs
                from public.sessions se where se.user_id = u.id
                union all
                select t.today, extract(epoch from now() - ls.studying_since)
                where ls.studying_since is not null) x
          group by x.day) q
  ) d on true;
end $$;

-- The website's page of `show` rows against the plain count.
create function pg_temp.check_site(period text, show int, find text default '') returns jsonb language plpgsql as $$
declare got jsonb; want jsonb;
begin
  -- The board function calls as nobody.
  perform set_config('request.jwt.claim.sub', '', true);
  got := public.public_board_page(period, show, find);
  with q as (
    select p.*, case period when 'today' then today_min when 'week' then week_min else all_min end as m
    from t_plain p where p.listed
  ), placed as (
    select q.*, row_number() over (order by m desc, (m > 0 and since is not null) desc, lower(name), id) as i,
           case when m > 0 then 1 + (select count(*) from q o where o.m > q.m) end as rk
    from q
  ), matching as (
    select *, row_number() over (order by i) as nr from placed where lower(name) like '%' || lower(find) || '%'
  )
  select jsonb_build_object(
    'period', period,
    'listed', count(*),
    'ranked', count(rk),
    'top', coalesce(max(m), 0),
    'matches', (select count(*) from matching),
    'rows', coalesce((select jsonb_agg(jsonb_build_object('rank', rk, 'id', seat, 'name', name, 'handle', handle,
                        'minutes', m, 'studying', since is not null) order by nr) from matching where nr <= show), '[]'),
    'studying', count(since))
  into want from placed;
  if (got - 'rows' - 'studyingNow' - 'generatedAt')
       || jsonb_build_object('rows', (select coalesce(jsonb_agg(x - 'streak' order by nr), '[]')
                                      from jsonb_array_elements(got -> 'rows') with ordinality y(x, nr)))
     is distinct from want then
    raise exception E'website, %, % rows: differs from the plain count\n got  %\n want %',
      period, show, left(got::text, 1500), left(want::text, 1500);
  end if;
  return got;
end $$;

-- Calls board_page as me and compares the whole reply with the plain count.
create function pg_temp.check_board(me uuid, period text) returns jsonb language plpgsql as $$
declare
  got jsonb; want jsonb;
  ids uuid[]; mins bigint[]; listed_ int; n int; at_ int; mine bigint; pct int; rows_ jsonb;
begin
  perform set_config('request.jwt.claim.sub', me::text, true);
  got := public.board_page(period);

  select array_agg(id order by m desc, (m > 0 and since is not null) desc, lower(name), id),
         array_agg(m order by m desc, (m > 0 and since is not null) desc, lower(name), id)
    into ids, mins
  from (select p.*, case period when 'week' then week_min else all_min end as m
        from t_plain p where p.listed or p.id = me) q;
  listed_ := cardinality(ids);
  n := (select count(*) from unnest(mins) x where x > 0);
  at_ := array_position(ids, me);
  mine := mins[at_];

  if mine > 0 and n >= 50 then
    pct := (100 * (select count(*) from unnest(mins) x where x > 0 and x < mine)) / (n - 1);
    if pct < 50 then pct := null; end if;
  end if;

  select coalesce(jsonb_agg(jsonb_build_object(
           'user_id', p.id, 'display_name', p.name, 'handle', p.handle,
           'minutes', mins[i], 'studying_since', p.since, 'is_me', p.id = me,
           'rank', case when mins[i] > 0 then 1 + (select count(*) from unnest(mins) x where x > mins[i]) end,
           'position', i) order by i), '[]'::jsonb)
    into rows_
  from generate_series(1, listed_) i
  join t_plain p on p.id = ids[i]
  where listed_ <= 30 or i <= 10 or i between at_ - 3 and at_ + 3;

  want := jsonb_build_object(
    'listed', listed_,
    'people', n,
    'rank', case when mine > 0 then 1 + (select count(*) from unnest(mins) x where x > mine) end,
    'to_next_minutes', case when mine > 0 then (select min(x) from unnest(mins) x where x > mine) - mine end,
    'ahead_percent', pct,
    'rows', rows_);

  if got is distinct from want then
    raise exception E'% board of % ranked differs from the plain count\n got  %\n want %',
      period, n, left(got::text, 1500), left(want::text, 1500);
  end if;
  return got;
end $$;

-- The positions of the returned rows, "-" for people without a rank.
create function pg_temp.positions(reply jsonb) returns text language sql as $$
  select string_agg(case when r ->> 'rank' is null then '-' else r ->> 'position' end, ',' order by ord)
  from jsonb_array_elements(reply -> 'rows') with ordinality x(r, ord)
$$;
create function pg_temp.series(a int, b int) returns text language sql as $$
  select string_agg(i::text, ',' order by i) from generate_series(a, b) i
$$;

-- 1. 1, 5, 30, 31, 300 and 3,000 people, seen by the first, the 12th, one in
--    the middle, the last, someone without hours this week and someone who has
--    not finished setup.
do $$
declare
  size int; i int; ids uuid[]; me uuid; idle uuid; halfway uuid; period text;
  zones text[] := array['Europe/Amsterdam', 'America/Los_Angeles', 'Asia/Tokyo', 'Pacific/Auckland'];
  checked int := 0;
begin
  perform setseed(0.42);
  foreach size in array array[1, 5, 30, 31, 300, 3000] loop
    perform pg_temp.empty();
    ids := '{}';
    for i in 1..size loop
      -- Coarse minutes, so that ties are common.
      ids := ids || pg_temp.person('P ' || i, 60 * (1 + floor(random() * 900))::int,
                                   60 * floor(random() * 900)::int, zones[1 + i % 4]);
      if i % 7 = 0 then perform pg_temp.studying(ids[i], (i % 90) * interval '1 minute'); end if;
      if i % 11 = 0 then perform pg_temp.studying(ids[i], '2 hours', '10 minutes'); end if;
    end loop;
    idle := pg_temp.person('No hours this week', 0, 3600);
    halfway := pg_temp.person('Halfway', 3600 * 5, 0, 'Europe/Amsterdam', false);
    analyze;
    perform pg_temp.recount();
    perform pg_temp.check_site('today', 50);
    foreach period in array array['week', 'all'] loop
      perform pg_temp.check_site(period, case when size > 300 then 50 else 1000 end);
      for me in
        select id from (
          select id, row_number() over (order by case period when 'week' then week_min else all_min end desc,
                                                 (since is not null) desc, lower(name), id) as pos,
                 count(*) over () as n
          from t_plain
          where listed and case period when 'week' then week_min else all_min end > 0
        ) q
        where pos in (1, 12, (n + 1) / 2, n)
        union all select idle
        union all select halfway
      loop
        perform pg_temp.check_board(me, period);
        checked := checked + 1;
      end loop;
    end loop;
    raise notice '% people: same as the plain count', size;
  end loop;
  raise notice 'fixed sizes: % replies compared', checked;
end $$;

-- 2. Random boards: 1 to 80 people, few distinct values (ties everywhere),
--    zeros, running and stale timers, unfinished accounts, equal names.
do $$
declare
  round_ int; i int; size int; me uuid; uid uuid; period text; checked int := 0;
  zones text[] := array['Europe/Amsterdam', 'America/Los_Angeles', 'Asia/Tokyo',
                        'Pacific/Auckland', 'Pacific/Pago_Pago', 'Pacific/Kiritimati'];
  steps int;
begin
  perform setseed(0.1234);
  for round_ in 1..200 loop
    perform pg_temp.empty();
    size := 1 + floor(random() * 80)::int;
    steps := 1 + floor(random() * 40)::int;
    for i in 1..size loop
      uid := pg_temp.person(
        case when random() < 0.2 then 'Sam' else 'N' || floor(random() * 100000) end,
        case when random() < 0.15 then 0
             else 29 + 60 * floor(random() * steps)::int + floor(random() * 2)::int end,
        case when random() < 0.5 then 0 else 600 * floor(random() * 5)::int end,
        zones[1 + floor(random() * 6)::int],
        random() > 0.08);
      if random() < 0.15 then
        perform pg_temp.studying(uid, floor(random() * 4) * interval '10 minutes',
                                 case when random() < 0.3 then interval '4 minutes' else interval '1 second' end);
      end if;
    end loop;
    perform pg_temp.recount();
    perform pg_temp.check_site('today', 1 + floor(random() * 90)::int);
    foreach period in array array['week', 'all'] loop
      perform pg_temp.check_site(period, 1000);
      perform pg_temp.check_site(period, 1 + floor(random() * 10)::int, 'sAm');
      for me in select id from t_plain order by random() limit 6 loop
        perform pg_temp.check_board(me, period);
        checked := checked + 1;
      end loop;
    end loop;
  end loop;
  raise notice 'random boards: % replies compared', checked;
end $$;

-- 3. First, 12th and last of 300: no row twice, no gap between rows that
--    follow each other.
do $$
declare ids uuid[] := '{}'; i int; r jsonb;
begin
  perform pg_temp.empty();
  for i in 1..300 loop ids := ids || pg_temp.person('P ' || i, 60 * (900 - i)); end loop;
  perform pg_temp.recount();
  r := pg_temp.check_board(ids[1], 'week');
  if pg_temp.positions(r) <> pg_temp.series(1, 10) then raise exception 'first: %', pg_temp.positions(r); end if;
  if r ->> 'to_next_minutes' is not null then raise exception 'first has someone to catch'; end if;
  r := pg_temp.check_board(ids[12], 'week');
  if pg_temp.positions(r) <> pg_temp.series(1, 15) then raise exception '12th: %', pg_temp.positions(r); end if;
  if (r ->> 'rank')::int <> 12 or (r ->> 'to_next_minutes')::int <> 1 then raise exception '12th: %', r - 'rows'; end if;
  r := pg_temp.check_board(ids[41], 'week');
  if pg_temp.positions(r) <> pg_temp.series(1, 10) || ',' || pg_temp.series(38, 44) then
    raise exception '41st: %', pg_temp.positions(r);
  end if;
  r := pg_temp.check_board(ids[300], 'week');
  if pg_temp.positions(r) <> pg_temp.series(1, 10) || ',' || pg_temp.series(297, 300) then
    raise exception 'last: %', pg_temp.positions(r);
  end if;
end $$;

-- 4. No hours this week: listed for everyone, last, without a rank, by name.
--    Above 30 listed the gap and the neighbours count them too.
do $$
declare idle uuid; other uuid; i int; r jsonb;
begin
  perform pg_temp.empty();
  other := pg_temp.person('Ann', 3600);
  idle := pg_temp.person('Idle', 0, 7200);
  perform pg_temp.recount();
  r := pg_temp.check_board(idle, 'week');
  if r ->> 'rank' is not null or r ->> 'ahead_percent' is not null or (r ->> 'people')::int <> 1
     or pg_temp.positions(r) <> '1,-' then
    raise exception 'idle: %', r;
  end if;
  r := pg_temp.check_board(other, 'week');
  if pg_temp.positions(r) <> '1,-' or r #>> '{rows,1,display_name}' <> 'Idle' then
    raise exception 'idle for another: %', r;
  end if;
  r := pg_temp.check_board(idle, 'all');
  if (r ->> 'rank')::int <> 1 then raise exception 'idle all time: %', r; end if;
  -- A timer that has just started is still 0 minutes: by name like the rest.
  perform pg_temp.person('Zoe', 0);
  perform pg_temp.person('ben', 0);
  perform pg_temp.studying((select user_id from public.user_settings where display_name = 'Zoe'), '5 seconds');
  perform pg_temp.recount();
  r := pg_temp.check_site('week', 50);
  if (select string_agg(x ->> 'name', ',' order by nr) from jsonb_array_elements(r -> 'rows') with ordinality y(x, nr))
     is distinct from 'Ann,ben,Idle,Zoe' then
    raise exception 'by name: %', r;
  end if;
  for i in 1..26 loop perform pg_temp.person('M ' || lpad(i::text, 2, '0'), 0); end loop;
  perform pg_temp.recount();
  if jsonb_array_length(pg_temp.check_board(idle, 'week') -> 'rows') <> 30 then raise exception '30 listed: not all shown'; end if;
  perform pg_temp.person('Yann', 0);
  perform pg_temp.recount();
  r := pg_temp.check_board((select user_id from public.user_settings where display_name = 'M 20'), 'week');
  if (r ->> 'listed')::int <> 31 or jsonb_array_length(r -> 'rows') <> 17 or r #>> '{rows,10,display_name}' <> 'M 17' then
    raise exception '31 listed: %', r;
  end if;
end $$;

-- 5. A percentage only from 50 ranked people.
do $$
declare first_ uuid; i int; r jsonb;
begin
  perform pg_temp.empty();
  first_ := pg_temp.person('First', 36000);
  for i in 2..49 loop perform pg_temp.person('P ' || i, 60 * i); end loop;
  perform pg_temp.person('Idle', 0);  -- not ranked, so not the 50th
  perform pg_temp.recount();
  r := pg_temp.check_board(first_, 'week');
  if (r ->> 'people')::int <> 49 or r ->> 'ahead_percent' is not null then raise exception '49: %', r - 'rows'; end if;
  perform pg_temp.person('Fiftieth', 60);
  perform pg_temp.recount();
  r := pg_temp.check_board(first_, 'week');
  if (r ->> 'people')::int <> 50 or (r ->> 'ahead_percent')::int <> 100 then raise exception '50: %', r - 'rows'; end if;
end $$;

-- 6. Ahead of 49%: hidden. Ahead of 50%: shown. (101 people, so one is 1%.)
do $$
declare ids uuid[] := '{}'; i int; r jsonb;
begin
  perform pg_temp.empty();
  for i in 1..101 loop ids := ids || pg_temp.person('P ' || i, 60 * (200 - i)); end loop;
  perform pg_temp.recount();
  r := pg_temp.check_board(ids[52], 'week');
  if r ->> 'ahead_percent' is not null then raise exception 'ahead of 49: %', r - 'rows'; end if;
  r := pg_temp.check_board(ids[51], 'week');
  if (r ->> 'ahead_percent')::int is distinct from 50 then raise exception 'ahead of 50: %', r - 'rows'; end if;
end $$;

-- 7. Five people with equal minutes share a rank and the next rank skips.
--    Seconds apart is still the same minute.
do $$
declare first_ uuid; last_ uuid; i int; r jsonb; ranks text;
begin
  perform pg_temp.empty();
  first_ := pg_temp.person('Top', 7200);
  for i in 1..5 loop perform pg_temp.person('Tie ' || i, 3600 + i * 5); end loop;
  last_ := pg_temp.person('Below', 600);
  perform pg_temp.recount();
  r := pg_temp.check_board(last_, 'week');
  select string_agg(x ->> 'rank', ',' order by ord) into ranks
  from jsonb_array_elements(r -> 'rows') with ordinality y(x, ord);
  if ranks <> '1,2,2,2,2,2,7' or (r ->> 'to_next_minutes')::int <> 50 then
    raise exception 'ties: % %', ranks, r - 'rows';
  end if;
end $$;

-- 8. Each person's own week. Two zones made so that it is now just after
--    Monday 4:00 for one and just before it for the other; both log the same
--    two sessions, 31 minutes and 3 days ago.
do $$
declare
  utc timestamp := now() at time zone 'UTC';
  zone text[] := '{}'; who uuid[] := '{}'; target timestamp; hid bigint; t text; r jsonb;
begin
  perform pg_temp.empty();
  foreach t in array array['04:01', '03:59'] loop
    target := date_trunc('week', utc)::date + t::time;
    if target - utc < interval '-84 hours' then target := target + interval '7 days'; end if;
    zone := zone || pg_temp.zone_at(target);
  end loop;
  who := array[pg_temp.person('Just started', 0, 0, zone[1]), pg_temp.person('Not yet', 0, 0, zone[2])];
  foreach hid in array (select array_agg(id) from public.habits) loop
    insert into public.sessions (user_id, habit_id, planned_minutes, actual_seconds, start_time)
    select h.user_id, h.id, 25, x.secs, x.at
    from public.habits h,
         (values (600, now() - interval '31 minutes'), (1200, now() - interval '3 days')) x(secs, at)
    where h.id = hid;
  end loop;
  perform pg_temp.recount();
  r := pg_temp.check_board(who[1], 'week');
  if r ->> 'rank' is not null then raise exception 'new week should be empty: %', r; end if;
  if (r ->> 'people')::int <> 1 or (r #>> '{rows,0,minutes}')::int <> 30 then
    raise exception 'the other week should still run: %', r;
  end if;
end $$;

-- 9. Not finished setup: nobody else sees or counts them; they see their own.
do $$
declare ann uuid; half uuid; r jsonb;
begin
  perform pg_temp.empty();
  ann := pg_temp.person('Ann', 3600);
  half := pg_temp.person('Half', 36000, 0, 'Europe/Amsterdam', false);
  perform pg_temp.recount();
  r := pg_temp.check_board(ann, 'week');
  if (r ->> 'people')::int <> 1 or (r ->> 'rank')::int <> 1 or r::text like '%Half%' then raise exception 'ann: %', r; end if;
  r := pg_temp.check_board(half, 'week');
  if (r ->> 'people')::int <> 2 or (r ->> 'rank')::int <> 1 then raise exception 'half: %', r; end if;
  perform pg_temp.empty();
  half := pg_temp.person('Half', 0, 0, 'Europe/Amsterdam', false);
  perform pg_temp.recount();
  r := pg_temp.check_board(half, 'week');
  if (r ->> 'people')::int <> 0 or pg_temp.positions(r) <> '-' then raise exception 'alone: %', r; end if;
end $$;

-- 10. A running timer counts in both periods; a stale one does not.
do $$
declare ann uuid; bob uuid; r jsonb;
begin
  perform pg_temp.empty();
  ann := pg_temp.person('Ann', 3600);
  bob := pg_temp.person('Bob', 3000);
  perform pg_temp.studying(bob, '25 minutes');
  perform pg_temp.recount();
  r := pg_temp.check_board(bob, 'week');
  if (r ->> 'rank')::int <> 1 or (r #>> '{rows,0,minutes}')::int <> 75
     or r #>> '{rows,0,studying_since}' is null then raise exception 'running: %', r; end if;
  r := pg_temp.check_board(bob, 'all');
  if (r #>> '{rows,0,minutes}')::int <> 75 then raise exception 'running, all: %', r; end if;
  perform pg_temp.studying(bob, '25 minutes', '4 minutes');
  perform pg_temp.recount();
  r := pg_temp.check_board(bob, 'week');
  if (r ->> 'rank')::int <> 2 or r #>> '{rows,1,studying_since}' is not null then raise exception 'stale: %', r; end if;
end $$;

-- 11. People write their own live status, infinite times included. One such
--     row must not break the board for everyone else: it counts as not running.
do $$
declare ann uuid; mallory uuid; r jsonb; t text;
begin
  perform pg_temp.empty();
  ann := pg_temp.person('Ann', 3600);
  mallory := pg_temp.person('Mallory', 600);
  foreach t in array array['-infinity', 'infinity'] loop
    update public.live_state
    set active = true, state = 'running', started_at = t::timestamptz, updated_at = now()
    where user_id = mallory;
    update public.live_status set studying_since = t::timestamptz, last_seen = 'infinity'
    where user_id = mallory;
    perform set_config('request.jwt.claim.sub', ann::text, true);
    foreach t in array array['week', 'all'] loop
      r := public.board_page(t);
      if (r ->> 'people')::int <> 2 or (r #>> '{rows,1,minutes}')::int <> 10
         or r #>> '{rows,1,studying_since}' is not null then
        raise exception 'infinite status: %', r;
      end if;
    end loop;
  end loop;
  -- The furthest finite starts still give a board (how long they may count
  -- is not decided here).
  foreach t in array array['4700-01-01 00:00:00+00 BC', '294000-01-01 00:00:00+00'] loop
    update public.live_status set studying_since = t::timestamptz, last_seen = 'infinity'
    where user_id = mallory;
    if (public.board_page('week') ->> 'people')::int <> 2 then raise exception 'far start %', t; end if;
  end loop;
end $$;

-- 12. Seconds over several days: 4 x 3617 s is more than 14419 s. Rounded per
--     day it was less, and the website turned the two around.
do $$
declare
  zone text; friday timestamp := date_trunc('week', now() at time zone 'UTC') + interval '4 days 12 hours';
  who uuid; x record; r jsonb; days_ numeric;
begin
  perform pg_temp.empty();
  if friday - (now() at time zone 'UTC') > interval '84 hours' then friday := friday - interval '7 days'; end if;
  zone := pg_temp.zone_at(friday);
  for x in select * from (values ('Ann', 3617, 4), ('Bob', 14419, 1), ('Cas', 3629, 1), ('Dee', 3600, 1), ('Eve', 18, 1)) v(name, secs, n) loop
    who := pg_temp.person(x.name, 0, 0, zone);
    insert into public.sessions (user_id, habit_id, planned_minutes, actual_seconds, start_time)
    select h.user_id, h.id, 25, x.secs, (date_trunc('week', friday) + d * interval '1 day' + interval '10 hours') at time zone zone
    from public.habits h, generate_series(0, x.n - 1) d
    where h.user_id = who;
  end loop;
  perform pg_temp.recount();
  foreach zone in array array['week', 'all'] loop
    r := pg_temp.check_site(zone, 50);
    if (select string_agg(concat_ws(' ', y ->> 'rank', y ->> 'name', y ->> 'minutes'), ', ' order by nr)
        from jsonb_array_elements(r -> 'rows') with ordinality z(y, nr))
       is distinct from '1 Ann 241, 2 Bob 240, 3 Cas 60, 3 Dee 60, Eve 0' then
      raise exception 'website, %: %', zone, r;
    end if;
    for x in select id from t_plain loop perform pg_temp.check_board(x.id, zone); end loop;
  end loop;
  -- What widgets rank by: the days add up to the seconds.
  select sum(value::numeric) into days_
  from public.public_leaderboard() l, jsonb_each_text(l.days) where l.display_name = 'Ann';
  if round(days_ * 3600) is distinct from 4 * 3617 then raise exception 'days of Ann add up to % h', days_; end if;
end $$;

-- 13. Who may call what.
do $$
declare f record;
begin
  if has_function_privilege('anon', 'public.board_page(text)', 'execute') then
    raise exception 'anon can call board_page';
  end if;
  if not has_function_privilege('authenticated', 'public.board_page(text)', 'execute') then
    raise exception 'a signed-in user cannot call board_page';
  end if;
  if has_function_privilege('anon', 'public.board_people()', 'execute')
     or has_function_privilege('authenticated', 'public.board_people()', 'execute') then
    raise exception 'an app can call board_people';
  end if;
  if has_function_privilege('anon', 'public.public_board_page(text, integer, text)', 'execute')
     or has_function_privilege('authenticated', 'public.public_board_page(text, integer, text)', 'execute')
     or not has_function_privilege('service_role', 'public.public_board_page(text, integer, text)', 'execute')
     or has_function_privilege('authenticated', 'public.board_ranked(text)', 'execute')
     or has_function_privilege('anon', 'public.board_ranked(text)', 'execute') then
    raise exception 'public_board_page is for the board function only, board_ranked for nobody';
  end if;
  for f in select proname, prosecdef, proconfig from pg_proc
           where proname in ('board_page', 'board_people', 'board_ranked', 'public_board_page') loop
    -- board_ranked also has room in memory for a large board's days.
    if not f.prosecdef or f.proconfig is distinct from
       (case f.proname when 'board_ranked' then array['search_path=""', 'work_mem=32MB']
                       else array['search_path=""'] end) then
      raise exception '%: definer % config %', f.proname, f.prosecdef, f.proconfig;
    end if;
  end loop;
end $$;

-- As the app calls it: with the signed-in role, not the owner's.
select set_config('request.jwt.claim.sub', (select id::text from auth.users limit 1), true) \g /dev/null
set local role authenticated;
do $$
begin
  if public.board_page('week') -> 'rows' is null then raise exception 'no reply'; end if;
  begin
    perform public.board_page('month');
    raise exception 'month was accepted';
  exception when raise_exception then
    if sqlerrm <> 'period must be week or all' then raise; end if;
  end;
  perform set_config('request.jwt.claim.sub', '', true);
  if public.board_page('week') is not null then raise exception 'signed out, but got a board'; end if;
end $$;
reset role;

rollback;
