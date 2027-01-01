-- Tests for 20261226000000_account_limits.sql (C4, C5): how much one account
-- may have, which names and web addresses are refused, and that no board or
-- profile counts more than 16 hours a day. Run by run-sql-tests.sh in a
-- throwaway container; everything happens in one transaction that is rolled
-- back.

begin;

-- Sessions here may end "in the future" when the test runs just after 4:00.
alter table public.sessions disable trigger sessions_check_time;

-- A made-up person who finished setup. Returns their id.
create function pg_temp.person(name text, tz text default 'Europe/Amsterdam') returns uuid
language plpgsql as $$
declare uid uuid := gen_random_uuid();
begin
  insert into auth.users (id, email) values (uid, uid || '@example.com');
  update public.user_settings set display_name = name, timezone = tz, setup_done = true, listed = true where user_id = uid;
  return uid;
end $$;

create function pg_temp.as_user(uid uuid) returns void language plpgsql as $$
begin
  perform set_config('request.jwt.claim.sub', uid::text, true);
  set local role authenticated;
end $$;

-- Runs a statement and returns the error's code, or "ok".
create function pg_temp.tried(q text) returns text language plpgsql as $$
begin
  execute q;
  return 'ok';
exception when others then
  return sqlstate;
end $$;

create function pg_temp.want(what text, got text, expected text) returns void language plpgsql as $$
begin
  if got is distinct from expected then raise exception '%: got %, want %', what, got, expected; end if;
end $$;

-- 1. 100,000 sessions, 200 subjects, 5,000 to-dos: up to the limit is stored,
--    one more is 429 and stores nothing, alone or among many in one request.
do $$
declare
  me uuid := pg_temp.person('Limit');
  r record; hid bigint; n bigint; more int;
begin
  insert into public.habits (user_id, name) values (me, 'maths') returning id into hid;
  for r in
    select * from (values
      ('sessions', 100000, format('insert into public.sessions (user_id, habit_id, planned_minutes, actual_seconds, start_time)
          select %L, %s, 25, 60, now() - interval ''1 year'' from generate_series(1, $n$)', me, hid)),
      ('habits', 200, format('insert into public.habits (user_id, name) select %L, ''s'' || g from generate_series(1, $n$) g', me)),
      ('todos', 5000, format('insert into public.todos (user_id, text, effective_date) select %L, ''t'', current_date from generate_series(1, $n$)', me))
    ) x(tbl, lim, ins)
  loop
    perform pg_temp.as_user(me);
    execute format('select count(*) from public.%I', r.tbl) into n;
    perform pg_temp.want(r.tbl || ': many past the limit in one request',
                         pg_temp.tried(replace(r.ins, '$n$', (r.lim - n + 1)::text)), 'PT429');
    execute format('select count(*) from public.%I', r.tbl) into more;
    perform pg_temp.want(r.tbl || ': stored by the refused request', (more - n)::text, '0');
    perform pg_temp.want(r.tbl || ': up to the limit', pg_temp.tried(replace(r.ins, '$n$', (r.lim - n)::text)), 'ok');
    perform pg_temp.want(r.tbl || ': one past the limit', pg_temp.tried(replace(r.ins, '$n$', '1')), 'PT429');
    execute format('select count(*) from public.%I', r.tbl) into more;
    perform pg_temp.want(r.tbl || ': stored', more::text, r.lim::text);
    -- A full account can still change what it has.
    perform pg_temp.want(r.tbl || ': update at the limit',
      pg_temp.tried(format('update public.%I set user_id = user_id where user_id = %L', r.tbl, me)), 'ok');
    reset role;
    raise notice 'C4: % stops at %', r.tbl, r.lim;
  end loop;
end $$;

-- 2. 5 groups: made, joined, and made after leaving.
do $$
declare
  ann uuid := pg_temp.person('Ann'); bob uuid := pg_temp.person('Bob'); cem uuid := pg_temp.person('Cem');
  codes text[] := '{}'; c text; i int;
begin
  perform pg_temp.as_user(ann);
  for i in 1..5 loop
    select join_code into c from public.create_group('g' || i);
    codes := codes || c;
  end loop;
  perform pg_temp.want('sixth group', pg_temp.tried('select public.create_group(''six'')'), 'PT429');
  delete from public.group_members where user_id = ann;
  perform pg_temp.want('make again after leaving', pg_temp.tried('select public.create_group(''six'')'), 'PT429');
  perform pg_temp.want('join an own group again', pg_temp.tried(format('select public.join_group(%L)', codes[1])), 'ok');
  reset role;
  perform pg_temp.as_user(bob);
  foreach c in array codes loop
    perform pg_temp.want('join', pg_temp.tried(format('select public.join_group(%L)', c)), 'ok');
  end loop;
  perform pg_temp.want('join again', pg_temp.tried(format('select public.join_group(%L)', codes[1])), 'ok');
  reset role;
  perform pg_temp.as_user(cem);
  select join_code into c from public.create_group('cem');
  reset role;
  perform pg_temp.as_user(bob);
  perform pg_temp.want('sixth membership', pg_temp.tried(format('select public.join_group(%L)', c)), 'PT429');
  reset role;
  if (select count(*) from public.groups) <> 6 then raise exception 'a refused group was stored'; end if;
end $$;

-- 3. Colours: 32 characters, not 33; every colour the apps offer.
do $$
declare
  me uuid := pg_temp.person('Colour'); c text; hid bigint;
begin
  perform pg_temp.as_user(me);
  foreach c in array array['#ff9e64', '#bb9af7', '#9ece6a', '#e0af68', '#7dcfff', '#f7768e', '#5b6ee1',
                           '#8c9440', '#d7ff5f', '#41a6b5', '#c2447e', '#ad5fff', '#7aa2f7', repeat('a', 32)] loop
    perform pg_temp.want('colour ' || c, pg_temp.tried(format(
      'insert into public.habits (name, color) values (''s'', %L)', c)), 'ok');
  end loop;
  perform pg_temp.want('33 characters', pg_temp.tried(format(
    'insert into public.habits (name, color) values (''s'', %L)', repeat('a', 33))), 'PT429');
  perform pg_temp.want('33 characters, changed', pg_temp.tried(format(
    'update public.habits set color = %L where user_id = %L', repeat('a', 33), me)), 'PT429');
  reset role;
  -- One stored before the rule stays, and its subject can still be saved.
  alter table public.habits disable trigger habits_check_color;
  insert into public.habits (user_id, name, color) values (me, 'old', repeat('a', 99)) returning id into hid;
  alter table public.habits enable trigger habits_check_color;
  perform pg_temp.as_user(me);
  perform pg_temp.want('archive an old long colour', pg_temp.tried(format(
    'update public.habits set archived = true, color = color where id = %s', hid)), 'ok');
  reset role;
  raise notice 'C4: colours';
end $$;

-- Names: 100 characters with the spaces around them, not 101; a name stored
-- before the rule stays.
do $$
declare
  me uuid := pg_temp.person('Long'); hid bigint; n int; q record;
begin
  perform pg_temp.as_user(me);
  for q in
    select * from (values
      ('subject', 'insert into public.habits (name) values (%L)'),
      ('subject, renamed', 'update public.habits set name = %L'),
      ('display name', 'update public.user_settings set display_name = %L'),
      ('group', 'select public.create_group(%L)')
    ) x(what, sql)
  loop
    perform pg_temp.want(q.what || ' of 100', pg_temp.tried(format(q.sql, 'n' || repeat(' ', 99))), 'ok');
    foreach n in array array[101, 1000001] loop
      perform pg_temp.want(q.what || ' of ' || n, pg_temp.tried(format(q.sql, ' n' || repeat(' ', n - 2))), 'PT429');
    end loop;
  end loop;
  reset role;
  perform pg_temp.want('longest name stored',
    greatest((select max(length(name)) from public.habits), (select max(length(name)) from public.groups),
             (select max(length(display_name)) from public.user_settings))::text, '100');

  alter table public.habits disable trigger habits_check_color;
  alter table public.user_settings disable trigger user_settings_limits;
  insert into public.habits (user_id, name) values (me, 'old' || repeat(' ', 200)) returning id into hid;
  update public.user_settings set display_name = 'Old' || repeat(' ', 200) where user_id = me;
  alter table public.habits enable trigger habits_check_color;
  alter table public.user_settings enable trigger user_settings_limits;
  perform pg_temp.as_user(me);
  perform pg_temp.want('archive an old long name', pg_temp.tried(format(
    'update public.habits set archived = true, name = name where id = %s', hid)), 'ok');
  perform pg_temp.want('save around an old long name', pg_temp.tried(format(
    'update public.user_settings set display_name = display_name, daily_goal_minutes = 60 where user_id = %L', me)), 'ok');
  reset role;
  raise notice 'names: at most 100 characters';
end $$;

-- 4. Names (C5).
do $$
declare
  me uuid := pg_temp.person('Names'); n text; q text; wrong text[] := '{}';
begin
  q := 'update public.user_settings set display_name = %L where user_id = %L';
  perform pg_temp.as_user(me);
  foreach n in array array[
    'Zoë', '李', 'أحمد', 'O''Neil', '🙂', 'Ann 🚀', 'Ángel', 'Nguyễn', 'Đặng', 'שרה', 'नेहा', 'Ω',
    '❤️', '👍🏽', '👩‍💻', '👨‍👩‍👧', '🏳️‍🌈', '🐈‍⬛', '葛󠄀', 'a　b', 'a b',
    -- the zero-width non-joiner between Arabic-script letters
    E'\u0639\u0644\u06cc\u200c\u0631\u0636\u0627',                 -- Ali-Reza
    E'\u0645\u06cc\u200c\u0634\u0648\u062f\u200c\u0647\u0627',         -- twice
    E'\u062e\u0627\u0646\u0647\u0654\u200c\u0645\u0627'                -- after a hamza mark
  ] loop
    if pg_temp.tried(format(q, n, me)) <> 'ok' then wrong := wrong || ('refused: ' || n); end if;
  end loop;
  foreach n in array array[
    -- zero width
    E'a\u200bb', E'a\u200cb', E'a\u200db', E'\u200d', E'ann\u2060', E'\ufeffann', E'🙂\u200d', E'\u200d🙂',
    -- the non-joiner anywhere else: doubled, at an end, next to something that
    -- is not an Arabic-script letter
    E'\u0639\u200c\u200c\u0631', E'\u0639\u0644\u06cc\u200c', E'\u200c\u0639\u0644\u06cc', E'\u0639\u200c b',
    E'\u0639\u200cb', E'a\u200c\u0639', E'\u0639\u200c\u06f1', E'\u0639\u200c\u060c', E'a\u064e\u200c\u0639',
    -- direction
    E'\u202eann', E'a\u202db', E'a\u200eb', E'a\u200fb', E'a\u061cb', E'a\u2066b', E'a\u2069', E'a\u202c',
    -- invisible
    E'a\u00adb', E'\u3164', E'\u115f\u1160', E'\uffa0', E'\u2800', E'a\u034f', E'a\u2028b', E'a\U000e0041',
    -- only blanks
    E'\u00a0', E'\u3000\u3000', E'\u2003', E'\ufe0f', '   '] loop
    if pg_temp.tried(format(q, n, me)) <> 'PT429' then
      wrong := wrong || format('not 429: %s', encode(convert_to(n, 'UTF8'), 'hex'));
    end if;
  end loop;
  -- 25 characters were and are refused by the column's own check.
  perform pg_temp.want('25 characters', pg_temp.tried(format(q, repeat('x', 25), me)), '23514');
  if cardinality(wrong) > 0 then raise exception E'C5:\n%', array_to_string(wrong, E'\n'); end if;
  reset role;

  -- A name stored before the rule stays, and the settings around it save,
  -- also when the app sends the name along unchanged.
  alter table public.user_settings disable trigger user_settings_limits;
  update public.user_settings set display_name = E'Old\u200bName', public_handle = 'admin' where user_id = me;
  alter table public.user_settings enable trigger user_settings_limits;
  perform pg_temp.as_user(me);
  perform pg_temp.want('save around an old name', pg_temp.tried(format(
    'update public.user_settings set display_name = display_name, public_handle = public_handle,
     daily_goal_minutes = 60 where user_id = %L', me)), 'ok');
  reset role;
  raise notice 'C5: names';
end $$;

-- 5. Web addresses.
do $$
declare
  me uuid := pg_temp.person('Handle'); w text; h text; other uuid;
begin
  foreach w in array array['admin', 'login', 'signup', 'privacy', 'terms', 'rules', 'help', 'about', 'api',
      'app', 'tpom', 'install', 'support', 'contact', 'report', 'settings', 'account', 'www', 'static', 'assets'] loop
    perform pg_temp.as_user(me);
    perform pg_temp.want('write ' || w, pg_temp.tried(format(
      'update public.user_settings set public_handle = %L where user_id = %L', w, me)), 'PT429');
    reset role;
    other := pg_temp.person(initcap(w));
    select public_handle into h from public.user_settings where user_id = other;
    perform pg_temp.want('name ' || w, h, w || '-1');
  end loop;
  perform pg_temp.person('Admin');
  if not exists (select 1 from public.user_settings where public_handle = 'admin-1-2') then
    raise exception 'the second Admin got no free address';
  end if;
  raise notice 'C5: web addresses';
end $$;

-- 6. What still got through before this migration: sessions of one account
--    lying on top of each other. 1,000 of 16 hours on one day are accepted,
--    and everybody sees 16 hours of them.
do $$
declare
  me uuid := pg_temp.person('Stack'); ann uuid := pg_temp.person('Looker');
  hid bigint; p jsonb; b record; l record; t timestamptz := clock_timestamp(); day date;
begin
  delete from public.sessions;
  insert into public.habits (user_id, name) values (me, 'maths') returning id into hid;
  day := ((now() at time zone 'Europe/Amsterdam') - interval '4 hours')::date - 1;
  perform pg_temp.as_user(me);
  insert into public.sessions (user_id, habit_id, planned_minutes, actual_seconds, start_time)
  select me, hid, 25, 57600, (day + time '05:00') at time zone 'Europe/Amsterdam'
  from generate_series(1, 1000);
  reset role;
  raise notice 'C4: 1000 sessions of 16 hours stored in %', clock_timestamp() - t;

  perform pg_temp.as_user(ann);
  perform pg_temp.want('board_page all', (select x ->> 'minutes' from jsonb_array_elements(public.board_page('all') -> 'rows') x
                                          where x ->> 'user_id' = me::text), '960');
  select * into b from public.everyone_board() where user_id = me;
  perform pg_temp.want('everyone_board total', b.total_hours::text, '16.00');
  perform pg_temp.want('everyone_board day', b.days ->> day::text, '16.00');
  p := public.user_profile(me);
  perform pg_temp.want('profile total', p ->> 'total_hours', '16.00');
  perform pg_temp.want('profile day', p -> 'days' ->> day::text, '16.00');
  perform pg_temp.want('profile best day', p -> 'best_day' ->> 'hours', '16.00');
  perform pg_temp.want('profile subject', p -> 'subjects' -> 0 ->> 'hours', '16.00');
  perform pg_temp.want('profile by hour', p -> 'by_hour' ->> 5, '16.00');
  perform pg_temp.want('profile streak', p ->> 'current_streak', '1');
  -- The sessions themselves are all there, with their own lengths.
  perform pg_temp.want('profile sessions', p ->> 'session_count', '1000');
  perform pg_temp.want('profile recent', p -> 'recent' -> 0 ->> 'seconds', '57600');
  reset role;
  set local role service_role;
  select * into l from public.public_leaderboard() where display_name = 'Stack';
  perform pg_temp.want('public total', l.total_hours::text, '16.000000');
  perform pg_temp.want('public day', l.days ->> day::text, '16.000000');
  reset role;
  -- Their own rows, which their Stats add up, are complete.
  perform pg_temp.as_user(me);
  perform pg_temp.want('own seconds', (select sum(actual_seconds)::text from public.sessions), '57600000');
  reset role;
end $$;

-- 7. Random boards: overlapping sessions on a few days in several time zones,
--    some on a subject outside the streak, some with a timer running. Every
--    day of every person is the plain sum or 16 hours, in every function.
do $$
declare
  zones text[] := array['Europe/Amsterdam', 'America/Los_Angeles', 'Asia/Tokyo', 'Pacific/Auckland'];
  round_ int; i int; uid uuid; viewer uuid; hid bigint; side bigint; checked int := 0;
  w record; b record; l record; p jsonb; page jsonb; got bigint; live numeric; today_secs numeric;
begin
  perform setseed(0.7);
  for round_ in 1..40 loop
    delete from public.sessions;
    delete from auth.users;
    viewer := pg_temp.person('Viewer');
    for i in 1..1 + floor(random() * 6)::int loop
      uid := pg_temp.person('P' || i, zones[1 + floor(random() * 4)::int]);
      insert into public.habits (user_id, name) values (uid, 'maths') returning id into hid;
      insert into public.habits (user_id, name, counts_for_streak) values (uid, 'chess', false) returning id into side;
      insert into public.sessions (user_id, habit_id, planned_minutes, actual_seconds, start_time)
      select uid, case when random() < 0.3 then side else hid end, 25, 1 + floor(random() * 57600)::int,
             now() - floor(random() * 6)::int * interval '1 day' - random() * interval '20 hours'
      from generate_series(1, floor(random() * 25)::int);
      if random() < 0.4 then
        update public.live_status set studying_since = now() - random() * interval '16 hours', last_seen = now()
        where user_id = uid;
      end if;
    end loop;

    perform pg_temp.as_user(viewer);
    page := public.board_page('all');
    reset role;
    for w in
      select s.user_id, s.display_name, t.today,
             coalesce(sum(least(d.secs, 57600)) filter (where d.day is not null), 0) as total,
             coalesce(jsonb_object_agg(d.day::text, round(least(d.secs, 57600) / 3600.0, 2))
                        filter (where d.day is not null), '{}') as days
      from public.user_settings s
      cross join lateral (select ((now() at time zone s.timezone) - interval '4 hours')::date as today) t
      left join lateral (
        select ((se.start_time at time zone s.timezone) - interval '4 hours')::date as day, sum(se.actual_seconds) as secs
        from public.sessions se where se.user_id = s.user_id group by 1
      ) d on true
      where s.setup_done
      group by s.user_id, s.display_name, t.today
    loop
      perform pg_temp.as_user(viewer);
      select * into b from public.everyone_board() where user_id = w.user_id;
      p := public.user_profile(w.user_id);
      reset role;
      set local role service_role;
      select * into l from public.public_leaderboard() x where x.display_name = w.display_name;
      reset role;

      perform pg_temp.want('everyone_board total', b.total_hours::text, round(w.total / 3600.0, 2)::text);
      perform pg_temp.want('everyone_board days', b.days::text, w.days::text);
      perform pg_temp.want('public total', l.total_hours::text, round(w.total / 3600.0, 6)::text);
      perform pg_temp.want('public days',
        (select coalesce(jsonb_object_agg(k, round(v::numeric, 2)), '{}') from jsonb_each_text(l.days) e(k, v))::text,
        (select coalesce(jsonb_object_agg(k, v), '{}') from jsonb_each(w.days) e(k, v)
         where k::date > w.today - 7 and k::date <= w.today)::text);
      perform pg_temp.want('profile days', (p -> 'days')::text, w.days::text);
      -- Sessions count in proportion, so their sum may be a hair off.
      if abs((p ->> 'total_hours')::numeric - w.total / 3600.0) > 0.01
         or abs((select coalesce(sum((x ->> 'hours')::numeric), 0) from jsonb_array_elements(p -> 'subjects') x)
                - w.total / 3600.0) > 0.02
         or abs((select sum(x::numeric) from jsonb_array_elements_text(p -> 'by_hour') x) - w.total / 3600.0) > 0.13 then
        raise exception 'profile: % against %', p, w.total / 3600.0;
      end if;

      -- board_page counts a running timer on today, under the same 16 hours.
      select coalesce(sum(se.actual_seconds), 0) into today_secs from public.sessions se
      join public.user_settings s on s.user_id = se.user_id
      where se.user_id = w.user_id
        and ((se.start_time at time zone s.timezone) - interval '4 hours')::date = w.today;
      select greatest(extract(epoch from now() - studying_since), 0) into live
      from public.live_status where user_id = w.user_id;
      got := (select (x ->> 'minutes')::bigint from jsonb_array_elements(page -> 'rows') x
              where x ->> 'user_id' = w.user_id::text);
      perform pg_temp.want('board_page minutes', coalesce(got, 0)::text, round((w.total
        - least(today_secs, 57600) + least(today_secs + coalesce(live, 0), 57600)) / 60.0)::text);
      checked := checked + 1;
    end loop;
  end loop;
  raise notice 'C4: % random people, every day at most 16 hours everywhere', checked;
end $$;

-- 8. What the new functions are not: an API.
do $$
declare f record;
begin
  for f in select oid, proname, proconfig from pg_proc where pronamespace = 'public'::regnamespace
      and proname in ('account_limit', 'habits_check_color', 'groups_check_name', 'display_name_ok', 'handle_reserved',
        'user_settings_limits') loop
    if has_function_privilege('anon', f.oid, 'execute') or has_function_privilege('authenticated', f.oid, 'execute') then
      raise exception 'an app can call %', f.proname;
    end if;
    if f.proconfig is distinct from array['search_path=""'] then
      raise exception '%: settings %', f.proname, f.proconfig;
    end if;
  end loop;
end $$;

rollback;
