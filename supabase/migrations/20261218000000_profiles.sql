-- Profiles, and a board about hours only.
--
-- 1. everyone_board() no longer shows others' daily goal or streak settings:
--    the board compares hours studied, and nobody's goal is anyone else's
--    business. The columns stay (so tpom 0.8.2 keeps working) but are null,
--    or empty, for everyone but the caller.
-- 2. user_profile(uid): one person's profile, for any signed-in user. tpom
--    is used by a few friends and everything about study time is public
--    among them:
--      * display name, when they joined, hours per day (4:00 day start in
--        their time zone) since their first session, all-time totals,
--      * current and best streak (worked out here: their streak settings
--        stay private),
--      * hours per subject (names and colours), and per hour of the day,
--      * their 10 latest sessions (subject, start in their own clock, length),
--      * while a timer runs: since when, and on which subject; while it is
--        paused: how long it ran, and on which subject.
--    Hours per subject of everyone are public among signed-in users on
--    purpose (the captain's choice for tpom's small group of friends).
--    Never their daily goal, streak settings, time zone, todos or email.
--    Listed people only: those who finished setup, and the caller.

-- 1. The board, without others' goals ---------------------------------------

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

revoke execute on function public.everyone_board() from public, anon, authenticated;
grant execute on function public.everyone_board() to authenticated;

-- 2. Streaks, worked out on the server ---------------------------------------
--
-- The rule shared with the apps (internal/stats/streak.go): a day counts when
-- its time on habits that count for the streak (archived ones always count)
-- reaches the person's minimum, or any time when the minimum is 0. Today
-- counts once it qualifies and never breaks the streak. Walking back from
-- yesterday, a day that does not count uses one leeway day of its ISO week;
-- with none left, the streak ends.
--
-- Best streak: the longest run by the same rule, walking forward through all
-- history (a broken run starts its leeway afresh).

create or replace function public.profile_streaks(p_user uuid, p_tz text, p_today date,
                                                  p_min integer, p_leeway integer,
                                                  out current_streak integer, out best_streak integer)
language plpgsql stable set search_path = ''
as $$
declare
  counted date[];
  need integer := greatest(1, coalesce(p_min, 0) * 60);
  leeway integer := greatest(0, coalesce(p_leeway, 0));
  used jsonb := '{}'::jsonb;
  wk text;
  d date;
  run integer := 0;
  first_day date;
begin
  select coalesce(array_agg(day order by day), '{}')
    into counted
  from (
    select ((se.start_time at time zone p_tz) - interval '4 hours')::date as day
    from public.sessions se
    join public.habits h on h.id = se.habit_id
    where se.user_id = p_user and (h.counts_for_streak or h.archived)
    group by 1
    having sum(se.actual_seconds) >= need
  ) q;

  -- Current: back from today, as in the apps.
  current_streak := case when p_today = any(counted) then 1 else 0 end;
  for i in 1..366 loop
    d := p_today - i;
    if d = any(counted) then
      current_streak := current_streak + 1;
      continue;
    end if;
    wk := to_char(d, 'IYYY-IW');
    if coalesce((used ->> wk)::int, 0) >= leeway then
      exit;
    end if;
    used := used || jsonb_build_object(wk, coalesce((used ->> wk)::int, 0) + 1);
  end loop;

  -- Best: forward through all history.
  best_streak := 0;
  first_day := counted[1];
  if first_day is not null then
    used := '{}'::jsonb;
    d := first_day;
    while d <= p_today loop
      if d = any(counted) then
        run := run + 1;
        best_streak := greatest(best_streak, run);
      elsif d < p_today then
        wk := to_char(d, 'IYYY-IW');
        if coalesce((used ->> wk)::int, 0) < leeway then
          used := used || jsonb_build_object(wk, coalesce((used ->> wk)::int, 0) + 1);
        else
          run := 0;
          used := '{}'::jsonb;
        end if;
      end if;
      d := d + 1;
    end loop;
  end if;
  best_streak := greatest(best_streak, current_streak);
end;
$$;

revoke execute on function public.profile_streaks(uuid, text, date, integer, integer) from public, anon, authenticated;

-- 3. One person's profile ----------------------------------------------------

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

revoke execute on function public.user_profile(uuid) from public, anon, authenticated;
grant execute on function public.user_profile(uuid) to authenticated;
