-- A board that ranks on the server, so the reply stays small and always
-- contains the caller, however many people there are. everyone_board() sends
-- every person with 400 days of hours and is cut at max_rows (1000); it stays
-- as it is for the released apps, and nothing else is changed here either.
--
-- board_page('week' | 'all'), for signed-in users:
--
--   { "people": 189,          -- ranked people: those with hours in the period
--     "rank": 41,             -- the caller's; null without hours
--     "to_next_minutes": 12,  -- to the next rank up; null when first/unranked
--     "ahead_percent": 78,    -- of the others; only from 50 ranked, only >= 50
--     "rows": [{ "user_id", "display_name", "handle", "minutes",
--                "studying_since", "is_me", "rank", "position" }] }
--
-- Rows: every ranked person up to 30 of them; above that the top 10 plus the
-- 3 people on each side of the caller. "position" numbers the ranked people
-- 1..people without gaps, so a jump between two rows is where the app draws
-- its gap line (ranks cannot say that: equal ranks repeat and skip). A caller
-- without hours comes last, with rank and position null.
--
-- Counted as the apps count the board today (internal/board/data.go): a week
-- runs from Monday 4:00 in each person's own time zone, and a running timer
-- (status seen in the last 3 minutes) adds its whole length. Minutes are
-- rounded to whole ones, and equal minutes share a rank.

-- Who is listed, in one place: everyone who finished setup, plus the caller.
-- Change the rule here and every board that calls this follows.
create or replace function public.board_people()
returns table (
  user_id      uuid,
  display_name text,
  handle       text,
  timezone     text
)
language sql stable security definer set search_path = ''
as $$
  select u.id,
         coalesce(nullif(btrim(s.display_name), ''), 'Someone'),
         s.public_handle,
         coalesce(s.timezone, 'Europe/Amsterdam')
  from auth.users u
  left join public.user_settings s on s.user_id = u.id
  where coalesce(s.setup_done, false) or u.id = (select auth.uid());
$$;

revoke execute on function public.board_people() from public, anon, authenticated;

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

revoke execute on function public.board_page(text) from public, anon, authenticated;
grant execute on function public.board_page(text) to authenticated;
