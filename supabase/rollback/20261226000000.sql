-- Undo 20261226000000_account_limits.sql: drop its triggers and functions and
-- put back the five functions it replaced. No data is touched.
drop trigger if exists sessions_limit on public.sessions;
drop trigger if exists habits_limit on public.habits;
drop trigger if exists todos_limit on public.todos;
drop trigger if exists group_members_limit on public.group_members;
drop trigger if exists groups_limit on public.groups;
drop trigger if exists habits_check_color on public.habits;
drop trigger if exists groups_check_name on public.groups;
drop trigger if exists user_settings_limits on public.user_settings;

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
  if base = 'board' then base := 'board-1'; end if;

  candidate := base;
  while candidate = 'board' or exists (
    select 1 from public.user_settings s
    where s.public_handle = candidate and s.user_id is distinct from uid
  ) loop
    n := n + 1;
    candidate := base || '-' || n;
  end loop;
  return candidate;
end;
$$;

create or replace function public.board_page(period text)
returns jsonb
language plpgsql stable security definer set search_path = ''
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
  -- One of the two branches runs.
  logged as (
    select se.user_id, sum(se.actual_seconds) as secs
    from public.sessions se
    where period = 'all'
    group by se.user_id
    union all
    select se.user_id, sum(se.actual_seconds)
    from people p
    join public.sessions se on se.user_id = p.user_id
    where period = 'week'
      -- A week is at most 7 days old; this only lets the index skip the rest.
      and se.start_time > now() - interval '9 days'
      and ((se.start_time at time zone p.tz) - interval '4 hours')::date
          between date_trunc('week', p.today)::date and p.today
    group by se.user_id
  ),
  scored as (
    select p.user_id, p.display_name, p.handle, ls.studying_since,
           round((coalesce(l.secs, 0)
                  -- greatest ignores the null of someone not studying.
                  + greatest(extract(epoch from now() - ls.studying_since), 0)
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
           sum(se.actual_seconds) as secs,
           sum(se.actual_seconds) filter (where h.counts_for_streak or h.archived) as streak_secs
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
           sum(se.actual_seconds) as secs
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
    select se.actual_seconds as secs, se.start_time,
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
                  'day', day, 'seconds', secs)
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

drop function if exists public.account_limit();
drop function if exists public.habits_check_color();
drop function if exists public.groups_check_name();
drop function if exists public.user_settings_limits();
drop function if exists public.display_name_ok(text);
drop function if exists public.handle_reserved(text);
