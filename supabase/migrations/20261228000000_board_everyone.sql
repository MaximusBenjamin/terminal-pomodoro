-- Everyone is on the board, and the app and the website show the same one.
--
--   * board_ranked() ranks everyone listed, in one place. board_page() (the
--     app) and the new public_board_page() (the website) both read it, so
--     minutes, ranks and the order of ties cannot differ between them.
--   * People without hours in the period are on it too: after the ranked ones,
--     without a rank, by name.
--   * public_board_page() sends the website one page. Before, the website read
--     public_leaderboard() whole and ranked hours rounded per day, which was up
--     to about 2 minutes off in a week and could turn two people around.
--   * public_leaderboard() keeps its columns and gives hours to 6 decimals
--     instead of 2, so that sums over days are right. The board function
--     rounds what it sends, so widgets see the numbers they know.
--
-- everyone_board(), which released apps read, is not touched. board_page() is
-- read by no released app yet; its reply gains "listed", and "position" now
-- numbers everyone listed.
--
-- Deploy order: this migration, then the `board` function, then the website.

-- Everyone board_people() lists, for 'today', 'week' or 'all'. rk is null
-- without minutes in the period; pos numbers everyone, without gaps.
create or replace function public.board_ranked(period text)
returns table (
  user_id        uuid,
  display_name   text,
  handle         text,
  studying_since timestamptz,
  minutes        bigint,
  rk             bigint,
  pos            bigint
)
language sql stable security definer set search_path = '' set work_mem = '32MB'
as $$
  with people as (
    select p.user_id, p.display_name, p.handle, p.timezone as tz,
           ((now() at time zone p.timezone) - interval '4 hours')::date as today
    from public.board_people() p
  ),
  -- What each person logged on each of their 4:00 days, at most 16 hours a day.
  per_day as (
    select se.user_id,
           ((se.start_time at time zone p.tz) - interval '4 hours')::date as day,
           p.today, least(sum(se.actual_seconds), 57600) as secs
    from people p
    join public.sessions se on se.user_id = p.user_id
    -- A week is at most 7 days old; this only lets the index skip the rest.
    where se.start_time > case when period = 'all' then '-infinity'
                               else now() - interval '9 days' end
      and (period = 'all'
           or ((se.start_time at time zone p.tz) - interval '4 hours')::date
              between case when period = 'week' then date_trunc('week', p.today)::date
                           else p.today end
                  and p.today)
    group by 1, 2, 3
  ),
  logged as (
    select d.user_id, sum(d.secs) as secs,
           max(d.secs) filter (where d.day = d.today) as today_secs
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
  )
  select s.*,
         case when s.minutes > 0 then rank() over (order by s.minutes desc) end,
         row_number() over (order by s.minutes desc,
                                     (s.minutes > 0 and s.studying_since is not null) desc,
                                     lower(s.display_name),
                                     s.user_id)
  from scored s;
$$;

revoke execute on function public.board_ranked(text) from public, anon, authenticated;

-- The app's board: as before (see 20261224000000_board_page.sql), and
--   "listed": everyone on it, with hours or without. "people" stays the number
--             of ranked ones.
--   "rows":   everyone up to 30 listed; above that the top 10 and the 3 people
--             on each side of the caller. "rank" is null without hours.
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

  with ranked as materialized (select * from public.board_ranked(period)),
  total as (select count(*) as listed, count(r.rk) as n from ranked r),
  mine as (select * from ranked r where r.user_id = me)
  select jsonb_build_object(
    'listed', t.listed,
    'people', t.n,
    'rank', (select m.rk from mine m),
    'to_next_minutes', (select (select min(r.minutes) from ranked r where r.minutes > m.minutes) - m.minutes
                          from mine m where m.rk is not null),
    'ahead_percent', (select a.pct
                        from (select floor(100.0 * (select count(r.rk) from ranked r where r.minutes < m.minutes)
                                           / (t.n - 1))::int as pct
                                from mine m
                               where m.rk is not null and t.n >= 50) a
                       where a.pct >= 50),
    'rows', coalesce((select jsonb_agg(jsonb_build_object(
                  'user_id', r.user_id,
                  'display_name', r.display_name,
                  'handle', r.handle,
                  'minutes', r.minutes,
                  'studying_since', r.studying_since,
                  'is_me', r.user_id = me,
                  'rank', r.rk,
                  'position', r.pos)
                order by r.pos)
              from ranked r
              where t.listed <= 30
                 or r.pos <= 10
                 or abs(r.pos - (select m.pos from mine m)) <= 3), '[]'::jsonb)
  ) into result
  from total t;

  return result;
end;
$$;

-- The website's board: the first `show` of everyone whose name has `find` in
-- it, for 'today', 'week' or 'all'. Shape: BoardPage in web/src/lib/board.ts.
-- For the board function only.
create or replace function public.public_board_page(period text, show integer, find text)
returns jsonb
language sql stable security definer set search_path = ''
as $$
  with ranked as materialized (select * from public.board_ranked(period)),
  matching as (
    select * from ranked r
    where strpos(lower(r.display_name), lower(btrim(find))) > 0
  ),
  -- A number for each person that is not their user id: their place among
  -- everyone by when they joined, as in public_leaderboard().
  seats as (
    select u.id as user_id, row_number() over (order by u.created_at, u.id) - 1 as id
    from ranked r join auth.users u on u.id = r.user_id
  ),
  studying as (
    select s.id, r.display_name, r.handle, r.studying_since,
           row_number() over (order by r.studying_since, lower(r.display_name), s.id) as nr
    from ranked r join seats s on s.user_id = r.user_id
    where r.studying_since is not null
  )
  select jsonb_build_object(
    'generatedAt', now(),
    'period', period,
    'listed', (select count(*) from ranked),
    'ranked', (select count(r.rk) from ranked r),
    'top', (select coalesce(max(r.minutes), 0) from ranked r),
    'matches', (select count(*) from matching),
    'rows', coalesce((select jsonb_agg(jsonb_build_object(
                  'rank', x.rk,
                  'id', s.id,
                  'name', x.display_name,
                  'handle', x.handle,
                  'minutes', x.minutes,
                  'streak', st.current_streak,
                  'studying', x.studying_since is not null)
                order by x.pos)
              from (select * from matching m order by m.pos limit show) x
              join seats s on s.user_id = x.user_id
              join public.user_settings us on us.user_id = x.user_id
              cross join lateral public.profile_streaks(
                x.user_id, us.timezone, ((now() at time zone us.timezone) - interval '4 hours')::date,
                us.streak_min_minutes, us.leeway_days_per_week) st), '[]'::jsonb),
    'studying', (select count(*) from studying),
    'studyingNow', coalesce((select jsonb_agg(jsonb_build_object(
                  'id', y.id, 'name', y.display_name, 'handle', y.handle, 'since', y.studying_since)
                order by y.nr) from studying y where y.nr <= 5), '[]'::jsonb)
  );
$$;

revoke execute on function public.public_board_page(text, integer, text) from public, anon, authenticated;
grant execute on function public.public_board_page(text, integer, text) to service_role;

-- As in 20261226000000_account_limits.sql; only the two roundings differ.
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
           jsonb_object_agg(pd.day::text, round(pd.secs / 3600.0, 6))
             filter (where pd.day > mb.today - 7 and pd.day <= mb.today) as days
    from per_day pd
    join members mb on mb.user_id = pd.user_id
    group by pd.user_id
  )
  select mb.display_name,
         mb.handle,
         mb.today,
         round(coalesce(t.secs, 0) / 3600.0, 6),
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
