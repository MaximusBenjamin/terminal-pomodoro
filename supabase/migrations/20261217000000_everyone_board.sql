-- One board of everyone: tpom is used by a few friends, so every signed-in
-- user sees every user's daily hours, streak and "studying now". This
-- replaces friends groups in the apps. The group tables, their data and
-- their functions stay as they are (nothing is dropped); the apps simply no
-- longer use them.
--
-- What others can see of you, only through everyone_board():
--   * your display name, daily goal and streak settings,
--   * your hours per day (4:00 day start in your time zone) and all-time total,
--   * while a timer runs: since when you are studying (cleared on pause/stop).
-- Never raw sessions, start times of past sessions, habit names, todos,
-- your time zone, when you joined, or when you last had tpom open.
-- Only signed-in users can call it; nothing here is readable without an
-- account.
--
-- Listed: people who finished setup (so half-made accounts do not show as
-- "Someone"), and always the caller.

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
           coalesce(s.leeway_days_per_week, 0) as leeway
    from auth.users u
    left join public.user_settings s on s.user_id = u.id
    where coalesce(s.setup_done, false) or u.id = (select auth.uid())
  ),
  per_day as (
    select mb.user_id,
           ((se.start_time at time zone mb.tz) - interval '4 hours')::date as day,
           sum(se.actual_seconds) as secs,
           -- archived habits always count (their hours were real study)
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
         mb.user_id = (select auth.uid()),
         -- When others joined and their time zone are not needed by the
         -- board (today_key carries the day): only your own.
         case when mb.user_id = (select auth.uid()) then mb.joined_at end,
         case when mb.user_id = (select auth.uid()) then mb.tz end,
         ((now() at time zone mb.tz) - interval '4 hours')::date,
         mb.goal,
         mb.streak_min,
         mb.leeway,
         round(coalesce(t.secs, 0) / 3600.0, 2),
         coalesce(t.days, '{}'::jsonb),
         coalesce(t.streak_days, '{}'::jsonb),
         -- A status older than 3 minutes is a crashed client: not studying.
         -- last_seen only while studying: when someone last had tpom open
         -- is not shared.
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
