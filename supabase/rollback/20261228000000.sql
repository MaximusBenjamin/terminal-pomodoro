-- Undo 20261228000000_board_everyone.sql: put back the two functions it
-- replaced (as 20261226000000_account_limits.sql made them) and drop the two it
-- added. Deploy the previous `board` function first: the new one reads
-- public_board_page(). No data is touched.
-- Afterwards also run, or the migration stays recorded as applied and cannot be
-- applied again:
--   supabase migration repair --status reverted 20261228000000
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

drop function if exists public.public_board_page(text, integer, text);
drop function if exists public.board_ranked(text);
