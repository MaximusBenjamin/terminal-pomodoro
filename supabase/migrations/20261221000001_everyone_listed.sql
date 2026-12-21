-- Everyone who finished setup is on the public leaderboard and has a public
-- profile page. There is no opt-in any more: tpom is used by a few friends
-- under user names, so listing is not a choice per person.
--
-- This replaces user_settings.on_public_board (public_leaderboard migration)
-- and user_settings.is_public (public_sharing migration); both columns are
-- dropped. Every member gets a public_handle, made from the display name:
-- lowercased, only a-z, 0-9 and "-" kept (the rule the column already has),
-- and "-2", "-3"... after it when somebody has the name already. The handle
-- is made once, when setup is done, and kept when the name changes later, so
-- links to /<handle> keep working.
--
-- Who is listed: people with setup_done. Half-made accounts never appear.
--
-- What is public of a listed member (unchanged from before, only now for
-- everyone): display name, handle, hours per day for the last 7 days, all-time
-- total, current streak and, while a timer runs, since when. The profile page
-- (the stats endpoint) adds subject names and totals. Never todos, notes,
-- session start/end times, the time zone, goal or streak settings, the user
-- id, the email or when somebody joined.

-- 1) Handle generator. Names that leave less than 2 characters (all emoji,
--    one letter) become "user"; "board" is a page of the website.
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
revoke execute on function public.make_public_handle(text, uuid) from public, anon, authenticated;

-- 2) Existing members who finished setup get a handle, oldest first, so the
--    first of two equal names keeps the plain one. Handles already set stay.
do $$
declare r record;
begin
  for r in
    select s.user_id, s.display_name
    from public.user_settings s
    join auth.users u on u.id = s.user_id
    where s.setup_done and s.public_handle is null
    order by u.created_at, s.user_id
  loop
    update public.user_settings
    set public_handle = public.make_public_handle(r.display_name, r.user_id)
    where user_id = r.user_id;
  end loop;
end $$;

-- 3) New members get theirs the moment setup is done (the apps save
--    setup_done together with the name, so no app needs to know about this).
create or replace function public.user_settings_set_handle()
returns trigger
language plpgsql
security definer
set search_path = ''
as $$
begin
  if new.setup_done and new.public_handle is null then
    new.public_handle := public.make_public_handle(new.display_name, new.user_id);
  end if;
  return new;
end;
$$;
revoke execute on function public.user_settings_set_handle() from public, anon, authenticated;

create trigger user_settings_set_handle
  before insert or update on public.user_settings
  for each row execute function public.user_settings_set_handle();

-- "board" is the website's leaderboard page: nobody may take it as a handle,
-- not even by writing their own row.
alter table public.user_settings
  add constraint user_settings_handle_not_reserved
    check (public_handle is distinct from 'board');

-- 4) The handle lookup and the "is public" check no longer ask for a flag.
create or replace function public.is_user_public(uid uuid)
returns boolean
language sql
stable
security definer
set search_path = ''
as $$
  select exists (
    select 1 from public.user_settings s
    where s.user_id = uid and s.setup_done
  );
$$;

create or replace function public.user_id_for_handle(handle text)
returns uuid
language sql
stable
security definer
set search_path = ''
as $$
  select s.user_id from public.user_settings s
  where s.public_handle = handle and s.setup_done
$$;

-- 5) The leaderboard lists everyone who finished setup (same columns as
--    before, so the endpoint and the page do not change).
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

revoke execute on function public.public_leaderboard() from public, anon, authenticated;
grant execute on function public.public_leaderboard() to service_role;

-- 6) The opt-in columns go (with the handle-needs-is_public constraint).
alter table public.user_settings
  drop column on_public_board,
  drop column is_public;
