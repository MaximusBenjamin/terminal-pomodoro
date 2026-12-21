-- Public leaderboard: one board anyone can read without logging in, at
-- /board on the website and as JSON from supabase/functions/board for
-- friends' own widgets and pages.
--
-- Opt-in only. user_settings.on_public_board is off for everyone, and only
-- people who turn it on AND finished setup are ever listed. It is its own
-- flag, separate from is_public: is_public opens the /<handle> stats page
-- (with subject names), which is more than the board shows, and saying yes
-- to one is not saying yes to the other. You turn it on for your own row:
--
--   update user_settings set on_public_board = true where user_id = auth.uid();
--
-- What the public board shows of you, and nothing else: your display name,
-- your public handle (only if is_public is on, so the board can link to your
-- page), your hours per day for the last 7 days (4:00 day start in your time
-- zone), your all-time total, your current streak, and, while a timer runs,
-- since when you are studying (cleared on pause or stop). That is no more
-- than everyone_board() and user_profile() already show to every signed-in
-- user. Never raw sessions, subject names, todos, your time zone, your goal
-- or streak settings, your user id or when you joined.
--
-- Only the service role (the board endpoint) can call public_leaderboard():
-- the endpoint is the one door, so it can set its own cache and CORS headers.

alter table public.user_settings
  add column if not exists on_public_board boolean not null default false;

comment on column public.user_settings.on_public_board is
  'Listed on the public leaderboard (supabase/functions/board, web /board). Off by default.';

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
           case when s.is_public then s.public_handle end as handle,
           coalesce(s.timezone, 'Europe/Amsterdam') as tz,
           coalesce(s.streak_min_minutes, 0) as streak_min,
           coalesce(s.leeway_days_per_week, 0) as leeway,
           ((now() at time zone coalesce(s.timezone, 'Europe/Amsterdam')) - interval '4 hours')::date as today
    from public.user_settings s
    join auth.users u on u.id = s.user_id
    where s.on_public_board and s.setup_done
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

revoke execute on function public.public_leaderboard() from public, anon, authenticated;
grant execute on function public.public_leaderboard() to service_role;
