-- Tests for 20261230000000_listed_and_delete.sql: who is shown (those who are
-- listed, and always yourself), that applying the migration again lists nobody
-- who is hidden, and delete_my_account(). One transaction, rolled back.

begin;

create temp table t_who (key text primary key, id uuid not null default gen_random_uuid()) on commit drop;
insert into t_who (key) values ('hanna'), ('bob'), ('half');
grant select on t_who to anon, authenticated, service_role;

create function pg_temp.id(k text) returns uuid language sql as $$ select id from t_who where key = k $$;

-- Every later statement runs as this person; 'nobody' is a visitor with the
-- publishable key only.
create function pg_temp.become(k text) returns void language plpgsql as $$
begin
  perform set_config('request.jwt.claim.sub', coalesce((select id::text from t_who where key = k), ''), true);
  perform set_config('role', case when k = 'nobody' then 'anon' else 'authenticated' end, true);
end $$;

-- The rows of a query as one text, or 'refused'.
create function pg_temp.reply(q text) returns text language plpgsql as $$
declare r text;
begin
  execute format('select coalesce(string_agg(x::text, ''|'' order by x::text), '''') from (%s) x', q) into r;
  return r;
exception when insufficient_privilege then
  return 'refused';
end $$;

create function pg_temp.eq(what text, got anyelement, want anyelement) returns void language plpgsql as $$
begin
  if got is distinct from want then raise exception '%: got %, want %', what, got, want; end if;
end $$;

create function pg_temp.settings(k text) returns public.user_settings language sql as $$
  select * from public.user_settings where user_id = pg_temp.id(k)
$$;

-- A read policy as Postgres prints it: the rule, and the four terms that are
-- always true and keep the row estimate at 1 (no_row_estimates_test.sql).
create function pg_temp.read(rule text, c text) returns text language sql as $$
  select format('(%1$s AND (num_nonnulls(%2$s) = 1) AND (num_nonnulls(%2$s, %2$s) = 2) AND '
    '(num_nonnulls(%2$s, %2$s, %2$s) = 3) AND (num_nonnulls(%2$s, %2$s, %2$s, %2$s) = 4))', rule, c)
$$;

-- People ----------------------------------------------------------------------

insert into auth.users (id, email) select id, key || '@example.com' from t_who;
update public.user_settings set display_name = 'Hanna Qx', setup_done = true, listed = true
where user_id = pg_temp.id('hanna');
update public.user_settings set display_name = 'Bob', setup_done = true, listed = true
where user_id = pg_temp.id('bob');

insert into public.habits (user_id, name) values (pg_temp.id('hanna'), 'XYZZYSUBJ'), (pg_temp.id('bob'), 'maths');
insert into public.sessions (user_id, habit_id, planned_minutes, actual_seconds, start_time)
select user_id, id, 25, 600, now() - interval '1 hour' from public.habits;
insert into public.todos (user_id, text, effective_date) values (pg_temp.id('hanna'), 'XYZZYTODO', current_date);
update public.live_state set active = true, state = 'running', started_at = now(),
  habit_id = (select id from public.habits where user_id = pg_temp.id('hanna'))
where user_id = pg_temp.id('hanna');

-- An old group with both in it, both sharing, made by Hanna.
insert into public.groups (name, join_code, created_by) values ('study group', 'aaaaaaaaaaaa', pg_temp.id('hanna'));
insert into public.group_members (group_id, user_id)
select g.id, pg_temp.id(k) from public.groups g, unnest(array['hanna', 'bob']) k;

-- 1. The reads ----------------------------------------------------------------

-- Everything a signed-in person can ask about others, in one text.
create function pg_temp.all_replies() returns text language sql as $$
  select concat_ws(' ',
    pg_temp.reply('select * from public.user_settings where user_id <> auth.uid()'),
    pg_temp.reply('select * from public.habits where user_id <> auth.uid()'),
    pg_temp.reply('select * from public.sessions where user_id <> auth.uid()'),
    pg_temp.reply('select * from public.todos where user_id <> auth.uid()'),
    pg_temp.reply('select * from public.live_state where user_id <> auth.uid()'),
    pg_temp.reply('select * from public.live_status where user_id <> auth.uid()'),
    pg_temp.reply('select * from public.group_members'),
    pg_temp.reply('select public.board_page(''week'')'),
    pg_temp.reply('select public.board_page(''all'')'),
    pg_temp.reply('select * from public.everyone_board()'),
    pg_temp.reply(format('select public.user_profile(%L)', pg_temp.id('hanna'))),
    pg_temp.reply('select * from public.my_groups()'))
$$;

do $$
declare
  hanna uuid := pg_temp.id('hanna');
  own text;
  listed boolean;
  page jsonb;
  web jsonb;
  t text;
  f text;
begin
  foreach listed in array array[true, false] loop
    reset role;
    update public.user_settings s set listed = x.listed from (select listed) x where s.user_id = hanna;
    t := case when listed then 'listed' else 'hidden' end;

    -- A visitor without a login.
    perform pg_temp.become('nobody');
    foreach f in array array['user_settings', 'habits', 'sessions', 'todos', 'live_state', 'live_status', 'group_members', 'groups'] loop
      own := pg_temp.reply(format('select * from public.%I', f));
      if own not in ('', 'refused') then raise exception 'a visitor reads % while %: %', f, t, own; end if;
    end loop;
    foreach f in array array['board_page(''all'')', 'everyone_board()', format('user_profile(%L)', hanna),
                             format('can_see_live(%L)', hanna), 'my_groups()'] loop
      perform pg_temp.eq('visitor ' || f || ' ' || t, pg_temp.reply('select public.' || f), 'refused');
    end loop;

    -- Bob, in her old group.
    perform pg_temp.become('bob');
    foreach f in array array['user_settings', 'habits', 'sessions', 'todos', 'live_state'] loop
      perform pg_temp.eq('Bob reads her ' || f, pg_temp.reply(format('select * from public.%I where user_id = %L', f, hanna)), '');
    end loop;
    perform pg_temp.eq('Bob reads her live_status while ' || t,
      (select count(*) from public.live_status where user_id = hanna), case when listed then 1 else 0 end::bigint);
    perform pg_temp.eq('Bob reads group_members',
      (select array_agg(user_id) from public.group_members), array[pg_temp.id('bob')]);
    perform pg_temp.eq('Bob reads groups',
      (select array_agg(created_by) from public.groups), array[hanna]);
    perform pg_temp.eq('Bob counts the group', (select members from public.my_groups()), 2::bigint);
    perform pg_temp.eq('Bob can_see_live while ' || t, public.can_see_live(hanna), listed);
    perform pg_temp.eq('Bob user_profile while ' || t, public.user_profile(hanna) ->> 'display_name',
      case when listed then 'Hanna Qx' end);
    page := public.board_page('all');
    perform pg_temp.eq('Bob board_page counts while ' || t,
      array[(page ->> 'listed')::int, (page ->> 'people')::int],
      case when listed then array[2, 2] else array[1, 1] end);
    perform pg_temp.eq('Bob board_page has her while ' || t, page::text like '%' || hanna || '%', listed);
    perform pg_temp.eq('Bob everyone_board has her while ' || t,
      exists (select 1 from public.everyone_board() where user_id = hanna), listed);
    if not listed then
      own := pg_temp.all_replies();
      foreach f in array array[hanna::text, 'Hanna', 'XYZZY', 'hannaqx'] loop
        if own like '%' || f || '%' then raise exception 'Bob still finds % in: %', f, own; end if;
      end loop;
    end if;

    -- Hanna herself sees all of her own, listed or not.
    perform pg_temp.become('hanna');
    foreach f in array array['user_settings', 'habits', 'sessions', 'todos', 'live_state', 'live_status', 'group_members'] loop
      perform pg_temp.eq('Hanna reads her ' || f || ' while ' || t,
        (select pg_temp.reply(format('select * from public.%I where user_id = %L', f, hanna)) <> ''), true);
    end loop;
    perform pg_temp.eq('Hanna group_members', (select array_agg(user_id) from public.group_members), array[hanna]);
    perform pg_temp.eq('Hanna groups', (select count(*) from public.groups), 1::bigint);
    perform pg_temp.eq('Hanna my_groups', (select members from public.my_groups()), 2::bigint);
    perform pg_temp.eq('Hanna can_see_live while ' || t, public.can_see_live(hanna), true);
    perform pg_temp.eq('Hanna user_profile while ' || t, public.user_profile(hanna) ->> 'studying_subject', 'XYZZYSUBJ');
    page := public.board_page('all');
    perform pg_temp.eq('Hanna board_page while ' || t, array[(page ->> 'listed')::int, (page ->> 'people')::int], array[2, 2]);
    perform pg_temp.eq('Hanna everyone_board while ' || t,
      (select count(*) from public.everyone_board() where user_id in (hanna, pg_temp.id('bob'))), 2::bigint);

    -- The website, which reads with the service key.
    reset role;
    perform set_config('request.jwt.claim.sub', '', true);
    set local role service_role;
    foreach f in array array['', 'hanna'] loop
      web := public.public_board_page('all', 50, f);
      if not listed and web::text like '%Hanna%' then raise exception 'the web board names her: %', web; end if;
      perform pg_temp.eq(format('web board "%s" while %s', f, t),
        array[(web ->> 'listed')::int, (web ->> 'matches')::int, (web ->> 'studying')::int],
        case when not listed then array[1, case when f = '' then 1 else 0 end, 0]
             else array[2, case when f = '' then 2 else 1 end, 1] end);
    end loop;
    perform pg_temp.eq('public_leaderboard while ' || t,
      exists (select 1 from public.public_leaderboard() where display_name = 'Hanna Qx'), listed);
    perform pg_temp.eq('handle lookup while ' || t, public.user_id_for_handle('hannaqx'),
      case when listed then hanna end);
    perform pg_temp.eq('is_user_public while ' || t, public.is_user_public(hanna), listed);
    reset role;
  end loop;
end $$;

-- 2. Every way out, so that a new one fails here -------------------------------

do $$
declare got text[];
begin
  select array_agg(oid::regprocedure::text order by oid::regprocedure::text collate "C") into got
  from pg_proc where pronamespace = 'public'::regnamespace and has_function_privilege('anon', oid, 'execute');
  perform pg_temp.eq('functions a visitor can execute', got, null);

  select array_agg(oid::regprocedure::text order by oid::regprocedure::text collate "C") into got
  from pg_proc where pronamespace = 'public'::regnamespace and has_function_privilege('authenticated', oid, 'execute');
  perform pg_temp.eq('functions a signed-in person can execute', got, array[
    'board_page(text)', 'can_see_live(uuid)', 'create_group(text)', 'delete_my_account()', 'everyone_board()',
    'is_member(uuid)', 'join_group(text)', 'my_groups()', 'set_group_public(uuid,text)', 'user_profile(uuid)']);

  select array_agg(format('%s | %s | %s %s | %s | %s', tablename, policyname, cmd, roles, qual, with_check)
                   order by tablename collate "C", policyname collate "C") into got
  from pg_policies where schemaname = 'public';
  perform pg_temp.eq('policies', got, array[
    'group_members | Members leave | DELETE {authenticated} | (user_id = ( SELECT auth.uid() AS uid)) | ',
    'group_members | Members see each other | SELECT {authenticated} | ' || pg_temp.read('(user_id = ( SELECT auth.uid() AS uid))', 'user_id') || ' | ',
    'group_members | Members set their own sharing | UPDATE {authenticated} | (user_id = ( SELECT auth.uid() AS uid)) | (user_id = ( SELECT auth.uid() AS uid))',
    'groups | Members see their groups | SELECT {authenticated} | ' || pg_temp.read('is_member(id)', 'id') || ' | ',
    'habits | Users manage own habits | ALL {public} | ' || pg_temp.read('(auth.uid() = user_id)', 'user_id') || ' | (auth.uid() = user_id)',
    'live_state | Users manage own live_state | ALL {public} | ' || pg_temp.read('(auth.uid() = user_id)', 'user_id') || ' | (auth.uid() = user_id)',
    'live_status | Live status for friends | SELECT {authenticated} | ' || pg_temp.read('can_see_live(user_id)', 'user_id') || ' | ',
    'sessions | Users manage own sessions | ALL {public} | ' || pg_temp.read('(auth.uid() = user_id)', 'user_id') || ' | (auth.uid() = user_id)',
    'todos | Users manage own todos | ALL {public} | ' || pg_temp.read('(auth.uid() = user_id)', 'user_id') || ' | (auth.uid() = user_id)',
    'user_settings | Users manage own settings | ALL {public} | ' || pg_temp.read('(auth.uid() = user_id)', 'user_id') || ' | (auth.uid() = user_id)']);

  select array_agg(relname::text) into got from pg_class
  where relnamespace = 'public'::regnamespace
    and (relkind in ('v', 'm', 'f') or (relkind in ('r', 'p') and not relrowsecurity));
  perform pg_temp.eq('views, and tables without row-level security', got, null);
end $$;

-- 3. Somebody else's subject number in your own live status --------------------

do $$
declare
  paused boolean;
  p jsonb;
begin
  foreach paused in array array[false, true] loop
    reset role;
    perform set_config('tpom.habit', (select id::text from public.habits where user_id = pg_temp.id('hanna')), true);
    perform pg_temp.become('bob');
    update public.live_state set active = true,
      state = case when paused then 'paused' else 'running' end,
      started_at = case when not paused then now() end,
      habit_id = current_setting('tpom.habit')::bigint
    where user_id = pg_temp.id('bob');
    p := public.user_profile(pg_temp.id('bob'));
    if p::text like '%XYZZY%' then raise exception 'Bob reads her subject name: %', p; end if;
    perform pg_temp.eq('Bob still shows as ' || case when paused then 'paused' else 'studying' end,
      p ->> case when paused then 'paused_seconds' else 'studying_since' end is not null, true);
  end loop;
  reset role;
end $$;

-- 4. Listed or not -------------------------------------------------------------

do $$
declare
  half uuid := pg_temp.id('half');
  uid uuid := gen_random_uuid();
  n bigint;
begin
  perform pg_temp.eq('a new account is listed', (pg_temp.settings('half')).listed, false);

  -- Finishing setup without saying anything, as older apps do.
  perform pg_temp.become('half');
  update public.user_settings set display_name = 'Hanna', setup_done = true where user_id = half;
  reset role;
  perform pg_temp.eq('listed by an old app', (pg_temp.settings('half')).listed, false);
  perform pg_temp.eq('a hidden account has an address', (pg_temp.settings('half')).public_handle, null);

  -- A listed namesake is not given "-2" and learns nothing.
  insert into auth.users (id, email) values (uid, 'namesake@example.com');
  update public.user_settings set display_name = 'Hanna', setup_done = true, listed = true where user_id = uid;
  perform pg_temp.eq('the namesake''s address',
    (select public_handle from public.user_settings where user_id = uid), 'hanna');

  -- On: an address. Off: kept, and not found. On: the same one.
  update public.user_settings set listed = true where user_id = half;
  perform pg_temp.eq('the address', (pg_temp.settings('half')).public_handle, 'hanna-2');
  update public.user_settings set listed = false where user_id = half;
  perform pg_temp.eq('the address while hidden', (pg_temp.settings('half')).public_handle, 'hanna-2');
  perform pg_temp.eq('found while hidden', public.user_id_for_handle('hanna-2'), null);
  update public.user_settings set listed = true where user_id = half;
  perform pg_temp.eq('the address again', public.user_id_for_handle('hanna-2'), half);

  -- A settings row removed and made again is hidden.
  perform pg_temp.become('half');
  delete from public.user_settings where user_id = half;
  insert into public.user_settings (user_id, display_name, setup_done) values (half, 'Hanna', true);
  reset role;
  perform pg_temp.eq('listed in a row made again', (pg_temp.settings('half')).listed, false);

  -- Nobody can list another person.
  update public.user_settings set listed = false where user_id = pg_temp.id('hanna');
  perform pg_temp.become('bob');
  update public.user_settings set listed = true where user_id = pg_temp.id('hanna');
  get diagnostics n = row_count;
  reset role;
  perform pg_temp.eq('rows Bob changed', n, 0::bigint);
end $$;

-- 5. Applying the migration: what was there before is listed; again, nobody ----

update public.user_settings set setup_done = false, public_handle = null where user_id = pg_temp.id('half');
alter table public.user_settings drop column listed;
\i /supabase/migrations/20261230000000_listed_and_delete.sql

do $$
begin
  perform pg_temp.eq('a finished account after the move', (pg_temp.settings('hanna')).listed, true);
  perform pg_temp.eq('a half-made account after the move', (pg_temp.settings('half')).listed, false);
  update public.user_settings set listed = false where user_id = pg_temp.id('hanna');
  update public.user_settings set setup_done = true where user_id = pg_temp.id('half');
end $$;

\i /supabase/migrations/20261230000000_listed_and_delete.sql

do $$
begin
  perform pg_temp.eq('hidden, after applying again', (pg_temp.settings('hanna')).listed, false);
  perform pg_temp.eq('from an old app, after applying again', (pg_temp.settings('half')).listed, false);
  perform pg_temp.eq('listed, after applying again', (pg_temp.settings('bob')).listed, true);
end $$;

-- 6. Deleting an account ------------------------------------------------------

-- What the database holds of one person, to compare.
create function pg_temp.holds(k text) returns text language plpgsql as $$
declare
  t text;
  got text := '';
  rows text;
begin
  for t in select unnest(array['auth.users', 'public.user_settings', 'public.habits', 'public.sessions',
                               'public.todos', 'public.live_state', 'public.live_status',
                               'public.group_members', 'public.groups', 'auth.audit_log_entries']) loop
    execute format('select coalesce(string_agg(x::text, '','' order by x::text), '''') from %s x where x::text like %L',
                   t, '%' || pg_temp.id(k) || '%') into rows;
    got := got || t || ':' || rows || chr(10);
  end loop;
  return got;
end $$;

-- Bob is in Hanna's group, and made one of his own that he is alone in.
insert into public.groups (name, join_code, created_by) values ('alone', 'bbbbbbbbbbbb', pg_temp.id('bob'));
insert into public.group_members (group_id, user_id)
select id, pg_temp.id('bob') from public.groups where name = 'alone';
update public.groups set created_by = pg_temp.id('bob') where name = 'study group';
-- A paused timer.
update public.live_state set active = true, state = 'paused', started_at = null where user_id = pg_temp.id('bob');
-- The sign-in service's log, as it writes a sign-in and an admin's change.
insert into auth.audit_log_entries (id, payload)
select gen_random_uuid(), p
from t_who w, lateral (values
  (json_build_object('action', 'login', 'actor_id', w.id, 'actor_username', w.key || '@example.com')),
  (json_build_object('action', 'user_modified', 'actor_id', '00000000-0000-0000-0000-000000000000',
                     'traits', json_build_object('user_id', w.id, 'user_email', w.key || '@example.com')))) x(p);

do $$
declare
  hanna text;
  bob uuid := pg_temp.id('bob');
begin
  if (select count(*) from pg_proc where proname = 'delete_my_account' and pronargs = 0) <> 1
     or (select count(*) from pg_proc where proname = 'delete_my_account') <> 1 then
    raise exception 'delete_my_account must take no arguments';
  end if;

  -- Nobody signed in.
  perform pg_temp.become('nobody');
  perform pg_temp.eq('a visitor deletes', pg_temp.reply('select public.delete_my_account()'), 'refused');
  perform pg_temp.become('no such person');
  begin
    perform public.delete_my_account();
    raise exception 'deleted without a person';
  exception when raise_exception then
    if sqlerrm <> 'sign in first' then raise; end if;
  end;
  reset role;

  hanna := pg_temp.holds('hanna');
  perform pg_temp.become('bob');
  perform public.delete_my_account();
  perform public.delete_my_account();
  reset role;

  perform pg_temp.eq('what is left of Bob', pg_temp.holds('bob'),
    (select string_agg(t || ':' || chr(10), '' order by n)
     from unnest(array['auth.users', 'public.user_settings', 'public.habits', 'public.sessions',
                       'public.todos', 'public.live_state', 'public.live_status',
                       'public.group_members', 'public.groups', 'auth.audit_log_entries']) with ordinality u(t, n)));
  -- Hanna's rows are as they were. The group Bob made with her in it stays, without a maker.
  perform pg_temp.eq('the shared group', (select created_by is null from public.groups where name = 'study group'), true);
  perform pg_temp.eq('the group he was alone in', (select count(*) from public.groups where name = 'alone'), 0::bigint);
  perform pg_temp.eq('Hanna''s rows', pg_temp.holds('hanna'), hanna);
end $$;

rollback;
