-- Tests for 20261227000000_session_rules.sql (B47): with the header
-- X-Tpom-Rules a session is at most 2 hours and overlaps no other session of
-- the same person; without it everything is stored as before. Run by
-- run-sql-tests.sh in a throwaway container. Everything happens in one
-- transaction that is rolled back, except the two-connection check (B47.7).
-- Every failure is reported before the file fails.

-- Failures are counted in a sequence: a rollback leaves it as it is.
create temp sequence failed;
grant usage on sequence failed to public;

create function pg_temp.want(what text, got text, expected text) returns void language plpgsql as $$
begin
  if got is distinct from expected then
    raise warning '%: got %, want %', what, got, expected;
    perform nextval('failed');
  end if;
end $$;

-- B47.4 comes first: only a new database session has never had the setting.
begin;

-- A made-up person with one subject. Returns their id.
create function pg_temp.person() returns uuid language plpgsql as $$
declare uid uuid := gen_random_uuid();
begin
  insert into auth.users (id, email) values (uid, uid || '@example.com');
  insert into public.habits (user_id, name) values (uid, 'maths');
  return uid;
end $$;

create function pg_temp.as_user(uid uuid) returns void language plpgsql as $$
begin
  perform set_config('request.jwt.claim.sub', uid::text, true);
  set local role authenticated;
end $$;

-- Whether the requests that follow carry the header of the new apps.
create function pg_temp.marked(yes boolean) returns void language sql as $$
  select set_config('request.headers', case when yes then '{"x-tpom-rules":"1"}' else '{}' end, true);
$$;

-- A time on a made-up day in the past; "9:30" is on 10 March, a full
-- timestamp is left as it is.
create function pg_temp.at(t text) returns timestamptz language sql as $$
  select (case when t like '____-%' then t else '2025-03-10 ' || t end || '+00')::timestamptz;
$$;

-- Runs a statement: "ok", or the error's code with its hint.
create function pg_temp.tried(q text) returns text language plpgsql as $$
declare h text;
begin
  execute q;
  return 'ok';
exception when others then
  get stacked diagnostics h = pg_exception_hint;
  return btrim(sqlstate || ' ' || coalesce(h, ''));
end $$;

-- Adds a session for the signed-in person.
create function pg_temp.add(start text, secs int) returns text language sql as $$
  select pg_temp.tried(format(
    'insert into public.sessions (habit_id, planned_minutes, actual_seconds, start_time)
     select min(id), 25, %s, %L from public.habits where user_id = auth.uid()', secs, pg_temp.at(start)));
$$;

create function pg_temp.id_at(start text) returns bigint language sql as $$
  select id from public.sessions where user_id = auth.uid() and start_time = pg_temp.at(start);
$$;

create function pg_temp.change(id bigint, sets text) returns text language sql as $$
  select pg_temp.tried(format('update public.sessions set %s where id = %s', sets, id));
$$;

-- B47.4. Without the header everything is stored as before: overlapping, up to
-- 16 hours, whether the setting is missing, empty or has other headers only.
do $$
declare me uuid := pg_temp.person(); v text; h int := 0;
begin
  perform pg_temp.as_user(me);
  if current_setting('request.headers', true) is not null then
    raise exception 'B47.4: the setting is not missing at the start';
  end if;
  foreach v in array array[null, '', '{}', '{"x-other":"1"}'] loop
    if v is not null then perform set_config('request.headers', v, true); end if;
    h := h + 1;
    perform pg_temp.want('B47.4 16 h, headers ' || coalesce(v, 'missing'),
                         pg_temp.add(format('2025-01-%s 01:00', h), 57600), 'ok');
    perform pg_temp.want('B47.4 overlapping, headers ' || coalesce(v, 'missing'),
                         pg_temp.add(format('2025-01-%s 01:00', h), 3600), 'ok');
    perform pg_temp.want('B47.4 moved onto another, headers ' || coalesce(v, 'missing'), pg_temp.change(
      (select max(id) from public.sessions where user_id = me), 'start_time = start_time + interval ''1 hour'''), 'ok');
  end loop;
  -- The 16 hour limit is still sessions_sane's.
  perform pg_temp.want('B47.4 over 16 h', pg_temp.add('2025-02-01 01:00', 57601), '23514');
  reset role;
  raise notice 'B47.4 done';
end $$;

-- B47.1. The table of B46: what may be stored next to a session 10:00-11:00,
-- as a new row and as one moved there. A refusal names the other session.
do $$
declare
  c record; way text; me uuid; got text; det text; other record; i int; got_id bigint;
begin
  for c in
    select * from (values
      -- what, sessions stored before (start, seconds, ...), which one is named (0: stored)
      ('after, back to back',      array['11:00', '3600'], 0),
      ('before, back to back',     array['9:00', '3600'], 0),
      ('60 s shared',              array['9:30', '1860'], 0),
      ('61 s shared',              array['9:30', '1861'], 1),
      ('inside',                   array['10:20', '1200'], 1),
      ('around',                   array['9:00', '10800'], 1),
      ('the same time',            array['10:00', '3600'], 1),
      ('40 s inside',              array['10:30', '40'], 1),
      ('59 s inside',              array['10:30', '59'], 1),
      ('40 s and 10 min',          array['9:30', '1840', '10:50', '2400'], 2),
      ('all but 5 s',              array['9:00', '7195'], 1),
      ('two, the earlier named',   array['10:40', '600', '10:10', '600'], 2),
      ('16 h, begun the day before', array['2025-03-09 18:02', '57600'], 1),
      ('16 h, 60 s shared',        array['2025-03-09 18:01', '57600'], 0)
    ) x(what, stored, named)
  loop
    foreach way in array array['new', 'moved'] loop
      me := pg_temp.person();
      perform pg_temp.as_user(me);
      perform pg_temp.marked(false);
      for i in 1 .. array_length(c.stored, 1) / 2 loop
        perform pg_temp.add(c.stored[2 * i - 1], c.stored[2 * i]::int);
      end loop;
      if way = 'moved' then
        perform pg_temp.add('2025-03-12 10:00', 3600);
      end if;
      perform pg_temp.marked(true);
      det := null;
      begin
        if way = 'new' then
          insert into public.sessions (habit_id, planned_minutes, actual_seconds, start_time)
          select min(id), 25, 3600, pg_temp.at('10:00') from public.habits where user_id = me;
        else
          update public.sessions set start_time = pg_temp.at('10:00') where id = pg_temp.id_at('2025-03-12 10:00');
        end if;
        got := 'ok';
      exception when sqlstate 'PT429' then
        get stacked diagnostics got = pg_exception_hint, det = pg_exception_detail;
      end;
      perform pg_temp.want(format('B47.1 %s, %s', c.what, way), got,
                           case when c.named = 0 then 'ok' else 'tpom_overlap' end);
      if c.named > 0 and det is not null then
        got_id := pg_temp.id_at(c.stored[2 * c.named - 1]);
        perform pg_temp.want(format('B47.1 %s, %s: id in detail', c.what, way), det::json ->> 'id', got_id::text);
        perform pg_temp.want(format('B47.1 %s, %s: start in detail', c.what, way),
          ((det::json ->> 'start_time')::timestamptz = pg_temp.at(c.stored[2 * c.named - 1]))::text, 'true');
        perform pg_temp.want(format('B47.1 %s, %s: length in detail', c.what, way),
                             det::json ->> 'actual_seconds', c.stored[2 * c.named]);
      end if;
      reset role;
    end loop;
  end loop;
  raise notice 'B47.1 done';
end $$;

-- B47.2 and B47.3. At most 2 hours; one request is all or nothing.
do $$
declare me uuid := pg_temp.person(); hid bigint; two text;
begin
  select min(id) into hid from public.habits where user_id = me;
  perform pg_temp.as_user(me);
  perform pg_temp.marked(true);
  perform pg_temp.want('B47.2 7,200 s', pg_temp.add('1:00', 7200), 'ok');
  perform pg_temp.want('B47.2 7,201 s', pg_temp.add('5:00', 7201), 'PT429 tpom_too_long');
  perform pg_temp.add('8:00', 3600);
  perform pg_temp.want('B47.2 changed to 7,201 s', pg_temp.change(pg_temp.id_at('8:00'), 'actual_seconds = 7201'),
                       'PT429 tpom_too_long');
  perform pg_temp.want('B47.2 changed to 7,200 s', pg_temp.change(pg_temp.id_at('8:00'), 'actual_seconds = 7200'), 'ok');

  two := 'insert into public.sessions (habit_id, planned_minutes, actual_seconds, start_time)
          values (%s, 25, 3600, %L), (%s, 25, 3600, %L)';
  perform pg_temp.want('B47.3 two overlapping in one request',
    pg_temp.tried(format(two, hid, pg_temp.at('14:00'), hid, pg_temp.at('14:30'))), 'PT429 tpom_overlap');
  perform pg_temp.want('B47.3 stored by it',
    (select count(*) from public.sessions where user_id = me and start_time >= pg_temp.at('14:00'))::text, '0');
  perform pg_temp.want('B47.3 two back to back in one request',
    pg_temp.tried(format(two, hid, pg_temp.at('14:00'), hid, pg_temp.at('15:00'))), 'ok');
  reset role;
  raise notice 'B47.2 and B47.3 done';
end $$;

-- B47.5. What was stored before stays, and may be edited as long as the edit
-- takes no new time.
do $$
declare me uuid := pg_temp.person(); a bigint; long bigint; frac bigint;
begin
  perform pg_temp.as_user(me);
  perform pg_temp.marked(false);
  perform pg_temp.add('10:00', 3600);           -- a, overlapped by the next
  perform pg_temp.add('10:30', 3600);
  perform pg_temp.add('12:00', 18000);          -- 5 hours
  perform pg_temp.add('20:00', 3600);           -- a third one
  perform pg_temp.add('22:00:00.7', 600);       -- with a fraction, overlapped by the next
  perform pg_temp.add('22:00:00.7', 600);
  a := pg_temp.id_at('10:00');
  long := pg_temp.id_at('12:00');
  select min(id) into frac from public.sessions where user_id = me and start_time = pg_temp.at('22:00:00.7');
  perform pg_temp.marked(true);

  perform pg_temp.want('B47.5 plan and completed', pg_temp.change(a, 'planned_minutes = 50, completed = true'), 'ok');
  perform pg_temp.want('B47.5 subject of the 5 h', pg_temp.change(long, 'habit_id = habit_id'), 'ok');
  perform pg_temp.want('B47.5 all sent, same time',
    pg_temp.change(a, 'start_time = start_time, actual_seconds = actual_seconds'), 'ok');
  perform pg_temp.want('B47.5 the fraction dropped', pg_temp.change(frac, 'start_time = date_trunc(''second'', start_time)'), 'ok');
  perform pg_temp.want('B47.5 new time next to the overlapped one', pg_temp.change(a, 'actual_seconds = 3700'),
                       'PT429 tpom_overlap');
  perform pg_temp.want('B47.5 shortened', pg_temp.change(a, 'actual_seconds = 3000'), 'ok');
  perform pg_temp.want('B47.5 moved onto a third', pg_temp.change(a, 'start_time = start_time + interval ''10 hours'''),
                       'PT429 tpom_overlap');
  perform pg_temp.want('B47.5 5 h sent with the same length', pg_temp.change(long, 'actual_seconds = 18000'), 'ok');
  perform pg_temp.want('B47.5 5 h moved onto a third', pg_temp.change(long, 'start_time = start_time + interval ''4 hours'''),
                       'PT429 tpom_overlap');
  perform pg_temp.want('B47.5 5 h moved to free time', pg_temp.change(long, 'start_time = start_time - interval ''11 hours'''), 'ok');
  perform pg_temp.want('B47.5 5 h to 3 h', pg_temp.change(long, 'actual_seconds = 10800'), 'PT429 tpom_too_long');
  perform pg_temp.want('B47.5 5 h to 2 h', pg_temp.change(long, 'actual_seconds = 7200'), 'ok');
  reset role;
  raise notice 'B47.5 done';
end $$;

-- B47.6. Another person at the same time is fine. Writing as another person is
-- refused by row-level security, and the reply holds none of their times.
do $$
declare ann uuid := pg_temp.person(); mal uuid := pg_temp.person(); hid bigint; secs int; msg text; det text; n int;
begin
  select min(id) into hid from public.habits where user_id = ann;
  perform pg_temp.as_user(ann);
  perform pg_temp.marked(true);
  perform pg_temp.add('10:00', 3600);
  reset role;
  perform pg_temp.as_user(mal);
  perform pg_temp.want('B47.6 another person, the same time', pg_temp.add('10:00', 3600), 'ok');
  foreach secs in array array[3600, 600] loop
    begin
      insert into public.sessions (user_id, habit_id, planned_minutes, actual_seconds, start_time)
      values (ann, hid, 25, secs, pg_temp.at('10:00'));
      perform pg_temp.want('B47.6 written as another person', 'ok', '42501');
    exception when others then
      get stacked diagnostics msg = message_text, det = pg_exception_detail;
      perform pg_temp.want('B47.6 written as another person', sqlstate, '42501');
      perform pg_temp.want('B47.6 their times in the reply', (msg || det ~ '10:00|3600')::text, 'false');
    end;
  end loop;
  update public.sessions set actual_seconds = 60 where user_id = ann;
  get diagnostics n = row_count;
  perform pg_temp.want('B47.6 rows of another person changed', n::text, '0');
  reset role;
  raise notice 'B47.6 done';
end $$;

-- B47.8. 1,000 rows in one request in under a second, all within the hours that
-- each of them has to search.
do $$
declare me uuid := pg_temp.person(); hid bigint; began timestamptz; took interval;
begin
  select min(id) into hid from public.habits where user_id = me;
  perform pg_temp.as_user(me);
  perform pg_temp.marked(true);
  began := clock_timestamp();
  insert into public.sessions (habit_id, planned_minutes, actual_seconds, start_time)
  select hid, 1, 50, pg_temp.at('1:00') + make_interval(secs => 50 * g) from generate_series(0, 999) g;
  took := clock_timestamp() - began;
  perform pg_temp.want('B47.8 under a second (took ' || took || ')', (took < interval '1 second')::text, 'true');
  reset role;
  raise notice 'B47.8 1,000 rows in %', took;
end $$;

-- B47.9. A session in the future keeps its own message.
do $$
declare me uuid := pg_temp.person(); msg text := 'ok';
begin
  perform pg_temp.as_user(me);
  perform pg_temp.marked(true);
  begin
    insert into public.sessions (habit_id, planned_minutes, actual_seconds, start_time)
    select min(id), 25, 3600, now() from public.habits where user_id = me;
  exception when others then msg := sqlerrm;
  end;
  perform pg_temp.want('B47.9 future', msg, 'session ends in the future');
  reset role;
  raise notice 'B47.9 done';
end $$;

-- B47 generated: 4,000 random new and changed sessions, with and without the
-- header, each against the rules written out a second time: ranges instead of
-- ends, and no 16 hour window.
do $$
declare
  me uuid; hid bigint; i int; yes boolean; upd boolean; old public.sessions; t timestamptz; len int;
  want text; got text; refused int := 0;
begin
  perform setseed(0.47);
  for i in 0 .. 3999 loop
    if i % 100 = 0 then
      reset role;
      me := pg_temp.person();
      select min(id) into hid from public.habits where user_id = me;
      perform pg_temp.as_user(me);
    end if;
    yes := random() < 0.8;
    upd := random() < 0.3;
    old := null;
    if upd then
      select * into old from public.sessions where user_id = me order by random() limit 1;
      upd := old.id is not null;
    end if;
    len := case floor(random() * 4)::int
      when 0 then 1 + floor(random() * 150)::int
      when 1 then 7190 + floor(random() * 20)::int
      else 1 + floor(random() * 5000)::int end;
    t := pg_temp.at('0:00') + random() * interval '4 days';
    if upd and random() < 0.5 then      -- stay near the old time
      t := old.start_time + (random() - 0.5) * interval '4 minutes';
      len := greatest(1, old.actual_seconds + floor(random() * 200 - 150)::int);
    elsif not upd and random() < 0.5 then   -- end near the start of another, or begin near its end
      select case when random() < 0.5 then s.start_time - make_interval(secs => len)
                  else s.start_time + make_interval(secs => s.actual_seconds) end
             + (random() - 0.5) * interval '3 minutes'
        into t from public.sessions s where s.user_id = me order by random() limit 1;
      t := coalesce(t, pg_temp.at('0:00'));
    end if;

    want := case
      when not yes then 'ok'
      when len > 7200 and (not upd or len <> old.actual_seconds) then 'PT429 tpom_too_long'
      when upd and tstzrange(t, t + make_interval(secs => len))
        <@ tstzrange(old.start_time - interval '1 second',
                     old.start_time + make_interval(secs => old.actual_seconds + 1)) then 'ok'
      when exists (
        select 1 from public.sessions s,
          lateral (select tstzrange(t, t + make_interval(secs => len))
            * tstzrange(s.start_time, s.start_time + make_interval(secs => s.actual_seconds)) as r) x,
          lateral (select coalesce(extract(epoch from upper(x.r) - lower(x.r)), 0) as shared) y
        where s.user_id = me and s.id is distinct from old.id
          and (y.shared > 60 or 2 * y.shared > least(len, s.actual_seconds))) then 'PT429 tpom_overlap'
      else 'ok' end;

    perform pg_temp.marked(yes);
    if upd then
      got := pg_temp.change(old.id, format('start_time = %L, actual_seconds = %s', t, len));
    else
      got := pg_temp.tried(format(
        'insert into public.sessions (habit_id, planned_minutes, actual_seconds, start_time)
         values (%s, 25, %s, %L)', hid, len, t));
    end if;
    perform pg_temp.want(format('B47 generated %s (marked %s, changed %s, %s + %s s)', i, yes, upd, t, len), got, want);
    if got <> 'ok' then refused := refused + 1; end if;
  end loop;
  reset role;
  raise notice 'B47 generated: 4000 cases, % refused', refused;
end $$;

rollback;

-- B47.7. Two requests at the same moment: the second waits for the first and is
-- then refused. Another person does not wait. This needs two more connections
-- and committed rows; the made-up accounts are deleted afterwards.
create extension if not exists dblink;
do $$
declare
  ann uuid := gen_random_uuid(); bob uuid := gen_random_uuid(); who uuid; conn text;
  add text := 'insert into public.sessions (habit_id, planned_minutes, actual_seconds, start_time)
    select min(id), 25, 3600, ''2025-03-10 10:00+00'' from public.habits where user_id = auth.uid()';
  waited boolean := false; i int; failed int; msg text;
begin
  foreach conn in array array['first', 'second'] loop
    perform dblink_connect(conn, 'dbname=' || current_database());
  end loop;
  perform dblink_exec('first', format('insert into auth.users (id, email) values (%L, %L), (%L, %L)',
    ann, ann || '@example.com', bob, bob || '@example.com'));
  perform dblink_exec('first', format('insert into public.habits (user_id, name) values (%L, ''maths''), (%L, ''maths'')', ann, bob));
  foreach conn in array array['first', 'second'] loop
    perform dblink_exec(conn, format('set request.jwt.claim.sub = %L', ann));
    perform dblink_exec(conn, $q$set request.headers = '{"x-tpom-rules":"1"}'$q$);
    perform dblink_exec(conn, 'set role authenticated');
    perform dblink_exec(conn, 'set application_name = ''b47-' || conn || '''');
  end loop;

  perform dblink_exec('first', 'begin');
  perform dblink_exec('first', add);
  perform dblink_send_query('second', add);
  for i in 1 .. 200 loop
    perform pg_stat_clear_snapshot();
    waited := exists (select 1 from pg_stat_activity
                      where application_name = 'b47-second' and wait_event = 'advisory');
    exit when waited or dblink_is_busy('second') = 0;
    perform pg_sleep(0.02);
  end loop;
  perform dblink_exec('first', 'commit');
  perform * from dblink_get_result('second', false) as r(status text);
  msg := dblink_error_message('second');
  select count(*) into failed from public.sessions where user_id = ann;
  perform dblink_disconnect('second');

  -- Another person, while the first holds the lock of Ann's sessions.
  perform dblink_connect('second', 'dbname=' || current_database());
  perform dblink_exec('second', format('set request.jwt.claim.sub = %L', bob));
  perform dblink_exec('second', $q$set request.headers = '{"x-tpom-rules":"1"}'$q$);
  perform dblink_exec('second', 'set role authenticated');
  perform dblink_exec('second', 'set statement_timeout = ''5s''');
  perform dblink_exec('first', 'begin');
  perform dblink_exec('first', replace(add, '10:00', '14:00'));
  perform pg_temp.want('B47.6 another person does not wait', dblink_exec('second', add, false), 'INSERT 0 1');
  perform dblink_exec('first', 'commit');

  foreach conn in array array['first', 'second'] loop
    perform dblink_disconnect(conn);
  end loop;
  foreach who in array array[ann, bob] loop
    delete from public.sessions where user_id = who;
    delete from auth.users where id = who;
  end loop;

  perform pg_temp.want('B47.7 the second request waited', waited::text, 'true');
  perform pg_temp.want('B47.7 sessions stored for the same time', failed::text, '1');
  perform pg_temp.want('B47.7 the second was refused', (msg like '%this overlaps another session%')::text, 'true');
  raise notice 'B47.7 done';
end $$;

do $$
begin
  if (select is_called from failed) then
    raise exception 'B47: % checks failed', (select last_value from failed);
  end if;
end $$;
