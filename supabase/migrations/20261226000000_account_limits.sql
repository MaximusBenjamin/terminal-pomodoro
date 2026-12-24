-- Limits on absurd data and names, so that one account cannot fill the
-- database or ruin the board.
--
--   * Per account at most 20,000 sessions, 200 subjects, 5,000 to-dos and
--     5 groups; a subject colour of at most 32 characters.
--   * Subject, display and group names of at most 100 characters, the spaces
--     around them included.
--   * Display names without invisible or direction-changing characters.
--     Letters of every language stay allowed.
--   * Web addresses of the website's own pages are reserved.
--   * board_page, everyone_board, public_leaderboard and user_profile count
--     at most 16 hours per person per day. A person's own Stats (read from
--     their own sessions) stay complete. profile_streaks needs no change: a
--     day counts from at most 960 minutes, which is those 16 hours.
--
-- Every new refusal is HTTP 429 (sqlstate PT429): released apps keep what they
-- tried to save and try again, and throw it away on other 4xx errors. Nothing
-- already stored is changed or refused; only new and changed values are
-- checked. supabase/checks/20261226_before_account_limits.sql lists the rows
-- that break a rule.

-- 1. How much one account may have -------------------------------------------

-- After a whole statement, so the limit also holds for many rows in one
-- request. Arguments: the column that names the account, and the limit.
-- Definer: row-level security shows people only the groups they are in, not
-- all those they made.
create or replace function public.account_limit()
returns trigger
language plpgsql
security definer
set search_path = ''
as $$
declare
  who uuid;
  n bigint;
begin
  for who in execute format('select distinct %I from added where %1$I is not null order by 1', tg_argv[0]) loop
    -- One insert at a time per account: two requests that cannot see each
    -- other's rows could both pass.
    perform pg_advisory_xact_lock(hashtext('tpom.account_limit'), hashtext(who::text));
    execute format('select count(*) from public.%I where %I = $1', tg_table_name, tg_argv[0])
      into n using who;
    if n > tg_argv[1]::bigint then
      raise sqlstate 'PT429' using
        message = format('limit reached: at most %s %s per account', tg_argv[1], tg_argv[2]);
    end if;
  end loop;
  return null;
end;
$$;
revoke execute on function public.account_limit() from public, anon, authenticated;

create trigger sessions_limit after insert on public.sessions
  referencing new table as added for each statement
  execute function public.account_limit('user_id', 20000, 'sessions');
create trigger habits_limit after insert on public.habits
  referencing new table as added for each statement
  execute function public.account_limit('user_id', 200, 'subjects');
create trigger todos_limit after insert on public.todos
  referencing new table as added for each statement
  execute function public.account_limit('user_id', 5000, 'to-dos');
-- Groups one is in, and groups one made: without the second, making and
-- leaving could go on for ever.
create trigger group_members_limit after insert on public.group_members
  referencing new table as added for each statement
  execute function public.account_limit('user_id', 5, 'groups');
create trigger groups_limit after insert on public.groups
  referencing new table as added for each statement
  execute function public.account_limit('created_by', 5, 'groups');

create or replace function public.habits_check_color()
returns trigger
language plpgsql
set search_path = ''
as $$
begin
  if length(new.color) > 32 and (tg_op = 'INSERT' or new.color is distinct from old.color) then
    raise sqlstate 'PT429' using message = 'a colour is at most 32 characters';
  end if;
  -- habits_name_length counts without the spaces around the name.
  if length(new.name) > 100 and (tg_op = 'INSERT' or new.name is distinct from old.name) then
    raise sqlstate 'PT429' using message = 'a subject name is at most 40 characters';
  end if;
  return new;
end;
$$;
revoke execute on function public.habits_check_color() from public, anon, authenticated;

create trigger habits_check_color
  before insert or update of color, name on public.habits
  for each row execute function public.habits_check_color();

create or replace function public.groups_check_name()
returns trigger
language plpgsql
set search_path = ''
as $$
begin
  if length(new.name) > 100 then
    raise sqlstate 'PT429' using message = 'a group name is at most 40 characters';
  end if;
  return new;
end;
$$;
revoke execute on function public.groups_check_name() from public, anon, authenticated;

create trigger groups_check_name
  before insert on public.groups
  for each row execute function public.groups_check_name();

-- 2. Names and web addresses -------------------------------------------------

-- False for a name with a character that cannot be seen or that turns the
-- text around, and for a name of nothing but blanks.
create or replace function public.display_name_ok(name text)
returns boolean
language sql
immutable
set search_path = ''
as $$
  -- Two invisible characters belong to the text around them; take those out
  -- first: the zero-width joiner inside an emoji such as a family or a flag,
  -- and the zero-width non-joiner between two Arabic-script letters, which
  -- Persian spelling needs (a vowel or hamza mark may sit before it).
  select n !~ '[\u00ad\u034f\u061c\u115f\u1160\u17b4\u17b5\u180e\u200b-\u200f\u2028-\u202e\u2060-\u206f\u2800\u3164\ufeff\uffa0\ufff9-\ufffb\U0001d173-\U0001d17a\U000e0000-\U000e007f]'
     and n !~ '^[\s\u00a0\u1680\u2000-\u200a\u202f\u205f\u3000\ufe00-\ufe0f]*$'
  from (select regexp_replace(regexp_replace(name,
          '([\u2600-\u27bf\u2b00-\u2bff\ufe0f\U0001f000-\U0001faff])\u200d(?=[\u2600-\u27bf\u2b00-\u2bff\U0001f000-\U0001faff])',
          '\1', 'g'),
          '([\u0620-\u064a\u066e\u066f\u0671-\u06d3\u06d5\u06ee\u06ef\u06fa-\u06fc\u06ff\u0750-\u077f\u0870-\u0887\u08a0-\u08c9][\u064b-\u065f\u0670]*)\u200c(?=[\u0620-\u064a\u066e\u066f\u0671-\u06d3\u06d5\u06ee\u06ef\u06fa-\u06fc\u06ff\u0750-\u077f\u0870-\u0887\u08a0-\u08c9])',
          '\1', 'g') as n) x;
$$;
revoke execute on function public.display_name_ok(text) from public, anon, authenticated;

create or replace function public.handle_reserved(handle text)
returns boolean
language sql
immutable
set search_path = ''
as $$
  select handle = any (array[
    'board', 'admin', 'login', 'signup', 'privacy', 'terms', 'rules', 'help', 'about', 'api',
    'app', 'tpom', 'install', 'support', 'contact', 'report', 'settings', 'account', 'www',
    'static', 'assets']);
$$;
revoke execute on function public.handle_reserved(text) from public, anon, authenticated;

-- Definer: a signed-in person may not call the two functions above.
create or replace function public.user_settings_limits()
returns trigger
language plpgsql
security definer
set search_path = ''
as $$
begin
  -- Only what changes: apps save settings with the name they read.
  if not public.display_name_ok(new.display_name)
     and (tg_op = 'INSERT' or new.display_name is distinct from old.display_name) then
    raise sqlstate 'PT429' using message = 'this name has characters that cannot be shown';
  end if;
  if length(new.display_name) > 100
     and (tg_op = 'INSERT' or new.display_name is distinct from old.display_name) then
    raise sqlstate 'PT429' using message = 'a name is at most 24 characters';
  end if;
  -- 'board' is refused by user_settings_handle_not_reserved, as before.
  if public.handle_reserved(new.public_handle) and new.public_handle <> 'board'
     and (tg_op = 'INSERT' or new.public_handle is distinct from old.public_handle) then
    raise sqlstate 'PT429' using message = 'this web address is reserved';
  end if;
  return new;
end;
$$;
revoke execute on function public.user_settings_limits() from public, anon, authenticated;

create trigger user_settings_limits
  before insert or update on public.user_settings
  for each row execute function public.user_settings_limits();

create or replace function public.make_public_handle(name text, uid uuid)
returns text
language plpgsql
-- Definer: the uniqueness check must see everyone's handles, but row-level
-- security lets a signed-in user see only their own row.
security definer
set search_path = ''
as $$
declare
  base text;
  candidate text;
  n integer := 1;
begin
  -- One handle is made at a time, so two sign-ups with the same name cannot
  -- both pick the same one (the unique index would refuse the second).
  perform pg_advisory_xact_lock(hashtext('tpom.public_handle'));

  base := regexp_replace(lower(btrim(coalesce(name, ''))), '[^a-z0-9-]+', '', 'g');
  base := left(base, 34);
  if length(base) < 2 then base := 'user'; end if;
  if public.handle_reserved(base) then base := base || '-1'; end if;

  candidate := base;
  while exists (
    select 1 from public.user_settings s
    where s.public_handle = candidate and s.user_id is distinct from uid
  ) loop
    n := n + 1;
    candidate := base || '-' || n;
  end loop;
  return candidate;
end;
$$;

-- 3. At most 16 hours a day count --------------------------------------------

create or replace function public.board_page(period text)
returns jsonb
language plpgsql stable security definer set search_path = '' set work_mem = '32MB'
as $$
declare
  me uuid := (select auth.uid());
  result jsonb;
begin
  if me is null then
    return null;
  end if;
  if period is null or period not in ('week', 'all') then
    raise exception 'period must be week or all';
  end if;

  with people as (
    select p.user_id, p.display_name, p.handle, p.timezone as tz,
           ((now() at time zone p.timezone) - interval '4 hours')::date as today
    from public.board_people() p
  ),
  -- What each person logged on each of their 4:00 days.
  per_day as (
    select se.user_id,
           ((se.start_time at time zone p.tz) - interval '4 hours')::date as day,
           p.today, sum(se.actual_seconds) as secs
    from people p
    join public.sessions se on se.user_id = p.user_id
    -- A week is at most 7 days old; this only lets the index skip the rest.
    where se.start_time > case when period = 'week' then now() - interval '9 days'
                               else '-infinity' end
      and (period = 'all'
           or ((se.start_time at time zone p.tz) - interval '4 hours')::date
              between date_trunc('week', p.today)::date and p.today)
    group by 1, 2, 3
  ),
  -- At most 16 hours a day count.
  logged as (
    select d.user_id, sum(least(d.secs, 57600)) as secs,
           max(least(d.secs, 57600)) filter (where d.day = d.today) as today_secs
    from per_day d
    group by d.user_id
  ),
  scored as (
    select p.user_id, p.display_name, p.handle, ls.studying_since,
           -- A running timer counts on today, under the same 16 hours.
           -- greatest ignores the null of someone not studying.
           round((coalesce(l.secs, 0) - coalesce(l.today_secs, 0)
                  + least(coalesce(l.today_secs, 0)
                          + greatest(extract(epoch from now() - ls.studying_since), 0), 57600)
                 ) / 60.0)::bigint as minutes
    from people p
    left join logged l on l.user_id = p.user_id
    left join public.live_status ls
      on ls.user_id = p.user_id
     and ls.last_seen > now() - interval '3 minutes'
     -- People write their own status: an infinite start would make the
     -- minutes fail to convert, and with it everyone's board.
     and isfinite(ls.studying_since)
  ),
  ranked as (
    select s.*,
           rank() over (order by s.minutes desc) as rk,
           row_number() over (order by s.minutes desc,
                                       (s.studying_since is not null) desc,
                                       lower(s.display_name),
                                       s.user_id) as pos
    from scored s
    where s.minutes > 0
  ),
  total as (select count(*) as n from ranked),
  mine as (select * from ranked r where r.user_id = me),
  shown as (
    select r.*
    from ranked r
    where (select n from total) <= 30
       or r.pos <= 10
       or abs(r.pos - (select pos from mine)) <= 3
    union all
    select s.*, null, null
    from scored s
    where s.user_id = me and s.minutes = 0
  )
  select jsonb_build_object(
    'people', (select n from total),
    'rank', (select rk from mine),
    'to_next_minutes', (select (select min(r.minutes) from ranked r where r.minutes > m.minutes) - m.minutes
                          from mine m),
    'ahead_percent', (select a.pct
                        from (select floor(100.0 * (select count(*) from ranked r where r.minutes < m.minutes)
                                           / (t.n - 1))::int as pct
                                from mine m cross join total t
                               where t.n >= 50) a
                       where a.pct >= 50),
    'rows', coalesce((select jsonb_agg(jsonb_build_object(
                  'user_id', x.user_id,
                  'display_name', x.display_name,
                  'handle', x.handle,
                  'minutes', x.minutes,
                  'studying_since', x.studying_since,
                  'is_me', x.user_id = me,
                  'rank', x.rk,
                  'position', x.pos)
                order by x.pos nulls last) from shown x), '[]'::jsonb)
  ) into result;

  return result;
end;
$$;

create or replace function public.everyone_board()
returns table (
  user_id              uuid,
  display_name         text,
  is_me                boolean,
  joined_at            timestamptz,
  timezone             text,
  today_key            date,
  daily_goal_minutes   integer,
  streak_min_minutes   integer,
  leeway_days_per_week integer,
  total_hours          numeric,
  days                 jsonb,
  streak_days          jsonb,
  studying_since       timestamptz,
  last_seen            timestamptz
)
language sql stable security definer set search_path = ''
as $$
  with members as (
    select u.id as user_id, u.created_at as joined_at,
           coalesce(nullif(btrim(s.display_name), ''), 'Someone') as display_name,
           coalesce(s.timezone, 'Europe/Amsterdam') as tz,
           coalesce(s.daily_goal_minutes, 240) as goal,
           coalesce(s.streak_min_minutes, 0) as streak_min,
           coalesce(s.leeway_days_per_week, 0) as leeway,
           u.id = (select auth.uid()) as me
    from auth.users u
    left join public.user_settings s on s.user_id = u.id
    where coalesce(s.setup_done, false) or u.id = (select auth.uid())
  ),
  per_day as (
    select mb.user_id,
           ((se.start_time at time zone mb.tz) - interval '4 hours')::date as day,
           -- At most 16 hours a day count.
           least(sum(se.actual_seconds), 57600) as secs,
           -- coalesce: least() would turn "none" into 16 hours.
           least(coalesce(sum(se.actual_seconds) filter (where h.counts_for_streak or h.archived), 0), 57600) as streak_secs
    from members mb
    join public.sessions se on se.user_id = mb.user_id
    join public.habits h on h.id = se.habit_id
    group by 1, 2
  ),
  totals as (
    select pd.user_id,
           sum(pd.secs) as secs,
           jsonb_object_agg(pd.day::text, round(pd.secs / 3600.0, 2))
             filter (where pd.day > current_date - 400) as days,
           jsonb_object_agg(pd.day::text, round(pd.streak_secs / 3600.0, 2))
             filter (where pd.day > current_date - 400 and pd.streak_secs > 0) as streak_days
    from per_day pd
    group by 1
  )
  select mb.user_id,
         mb.display_name,
         mb.me,
         case when mb.me then mb.joined_at end,
         case when mb.me then mb.tz end,
         ((now() at time zone mb.tz) - interval '4 hours')::date,
         -- Goals and streak settings: your own only.
         case when mb.me then mb.goal end,
         case when mb.me then mb.streak_min end,
         case when mb.me then mb.leeway end,
         round(coalesce(t.secs, 0) / 3600.0, 2),
         coalesce(t.days, '{}'::jsonb),
         case when mb.me then coalesce(t.streak_days, '{}'::jsonb) else '{}'::jsonb end,
         case when ls.last_seen > now() - interval '3 minutes' then ls.studying_since end,
         case when ls.last_seen > now() - interval '3 minutes' and ls.studying_since is not null then ls.last_seen end
  from members mb
  left join totals t on t.user_id = mb.user_id
  left join public.live_status ls on ls.user_id = mb.user_id
  where (select auth.uid()) is not null
  order by mb.joined_at, mb.user_id;
$$;

create or replace function public.public_leaderboard()
returns table (
  display_name   text,
  handle         text,
  today_key      date,
  total_hours    numeric,
  days           jsonb,
  current_streak integer,
  studying_since timestamptz
)
language sql stable security definer set search_path = ''
as $$
  with members as (
    select s.user_id, u.created_at,
           coalesce(nullif(btrim(s.display_name), ''), 'Someone') as display_name,
           s.public_handle as handle,
           coalesce(s.timezone, 'Europe/Amsterdam') as tz,
           coalesce(s.streak_min_minutes, 0) as streak_min,
           coalesce(s.leeway_days_per_week, 0) as leeway,
           ((now() at time zone coalesce(s.timezone, 'Europe/Amsterdam')) - interval '4 hours')::date as today
    from public.user_settings s
    join auth.users u on u.id = s.user_id
    where s.setup_done
  ),
  per_day as (
    select mb.user_id,
           ((se.start_time at time zone mb.tz) - interval '4 hours')::date as day,
           -- At most 16 hours a day count.
           least(sum(se.actual_seconds), 57600) as secs
    from members mb
    join public.sessions se on se.user_id = mb.user_id
    group by 1, 2
  ),
  totals as (
    select pd.user_id,
           sum(pd.secs) as secs,
           jsonb_object_agg(pd.day::text, round(pd.secs / 3600.0, 2))
             filter (where pd.day > mb.today - 7 and pd.day <= mb.today) as days
    from per_day pd
    join members mb on mb.user_id = pd.user_id
    group by pd.user_id
  )
  select mb.display_name,
         mb.handle,
         mb.today,
         round(coalesce(t.secs, 0) / 3600.0, 2),
         coalesce(t.days, '{}'::jsonb),
         st.current_streak,
         -- A status older than 3 minutes is a crashed client: not studying.
         case when ls.last_seen > now() - interval '3 minutes' then ls.studying_since end
  from members mb
  left join totals t on t.user_id = mb.user_id
  left join public.live_status ls on ls.user_id = mb.user_id
  cross join lateral public.profile_streaks(mb.user_id, mb.tz, mb.today, mb.streak_min, mb.leeway) st
  order by mb.created_at, mb.user_id;
$$;

create or replace function public.user_profile(p_user uuid)
returns jsonb
language plpgsql stable security definer set search_path = ''
as $$
declare
  me uuid := (select auth.uid());
  who record;
  today date;
  streaks record;
  result jsonb;
begin
  if me is null or p_user is null then
    return null;
  end if;

  select u.id, u.created_at,
         coalesce(nullif(btrim(s.display_name), ''), 'Someone') as display_name,
         coalesce(s.timezone, 'Europe/Amsterdam') as tz,
         coalesce(s.streak_min_minutes, 0) as streak_min,
         coalesce(s.leeway_days_per_week, 0) as leeway
    into who
  from auth.users u
  left join public.user_settings s on s.user_id = u.id
  where u.id = p_user
    and (coalesce(s.setup_done, false) or u.id = me);
  if not found then
    return null;
  end if;

  today := ((now() at time zone who.tz) - interval '4 hours')::date;
  select * into streaks from public.profile_streaks(who.id, who.tz, today, who.streak_min, who.leeway);

  with ses as (
    select se.actual_seconds as length,
           -- At most 16 hours a day count: of a longer day every session
           -- counts in proportion, so subjects and hours add up to it too.
           se.actual_seconds * least(1, 57600.0 / sum(se.actual_seconds) over (
             partition by ((se.start_time at time zone who.tz) - interval '4 hours')::date)) as secs,
           se.start_time,
           (se.start_time at time zone who.tz) as local_start,
           ((se.start_time at time zone who.tz) - interval '4 hours')::date as day,
           h.name as subject, h.color, h.archived
    from public.sessions se
    join public.habits h on h.id = se.habit_id
    where se.user_id = who.id
  ),
  per_day as (
    select day, sum(secs) as secs from ses group by day
  ),
  subjects as (
    select subject, color, bool_and(archived) as archived,
           sum(secs) as secs,
           -- this week: Monday to today, as the apps count a week
           sum(secs) filter (where day >= date_trunc('week', today)::date) as week_secs,
           sum(secs) filter (where day > today - 30) as month_secs,
           count(*) as sessions,
           max(day) as last_day
    from ses group by subject, color
  ),
  recent as (
    select * from ses order by start_time desc limit 10
  ),
  live as (
    select ls.studying_since, h.name as subject, h.color
    from public.live_status ls
    left join public.live_state st on st.user_id = ls.user_id
    left join public.habits h on h.id = st.habit_id
    where ls.user_id = who.id
      and ls.last_seen > now() - interval '3 minutes'
      and ls.studying_since is not null
  ),
  -- A paused timer is frozen: no heartbeat. Shown for 12 hours at most, so
  -- a client that died while paused is not "paused" for ever.
  paused as (
    select st.elapsed_base_seconds as secs, h.name as subject, h.color
    from public.live_state st
    left join public.habits h on h.id = st.habit_id
    where st.user_id = who.id
      and st.active and st.state = 'paused'
      and st.updated_at > now() - interval '12 hours'
  )
  select jsonb_build_object(
    'user_id', who.id,
    'display_name', who.display_name,
    'is_me', who.id = me,
    'joined_at', who.created_at,
    'today_key', today,
    'total_hours', (select round(coalesce(sum(secs), 0) / 3600.0, 2) from ses),
    'session_count', (select count(*) from ses),
    'days_studied', (select count(*) from per_day),
    'first_day', (select min(day) from per_day),
    'current_streak', streaks.current_streak,
    'best_streak', streaks.best_streak,
    'best_day', (select jsonb_build_object('day', day, 'hours', round(secs / 3600.0, 2))
                   from per_day order by secs desc, day desc limit 1),
    'days', coalesce((select jsonb_object_agg(day::text, round(secs / 3600.0, 2))
                        from per_day), '{}'::jsonb),
    'subjects', coalesce((select jsonb_agg(jsonb_build_object(
                    'name', subject, 'color', color, 'archived', archived,
                    'hours', round(secs / 3600.0, 2),
                    'week_hours', round(coalesce(week_secs, 0) / 3600.0, 2),
                    'month_hours', round(coalesce(month_secs, 0) / 3600.0, 2),
                    'sessions', sessions, 'last_day', last_day)
                  order by secs desc, subject) from subjects), '[]'::jsonb),
    'by_hour', (select jsonb_agg(round(coalesce(x.secs, 0) / 3600.0, 2) order by hr)
                  from generate_series(0, 23) hr
                  left join (select extract(hour from local_start)::int as h, sum(secs) as secs
                               from ses group by 1) x on x.h = hr),
    'recent', coalesce((select jsonb_agg(jsonb_build_object(
                  'subject', subject, 'color', color,
                  'start', to_char(local_start, 'YYYY-MM-DD"T"HH24:MI'),
                  'day', day, 'seconds', length)
                order by start_time desc) from recent), '[]'::jsonb),
    'studying_since', (select studying_since from live),
    'studying_subject', (select subject from live),
    'studying_color', (select color from live),
    'paused_seconds', (select secs from paused),
    'paused_subject', (select subject from paused),
    'paused_color', (select color from paused)
  ) into result;

  return result;
end;
$$;
