-- Friends leaderboard: groups joined with a code, daily totals, live status.
--
-- What others can see of you, and only through the functions below:
--   * your display name, daily goal and streak settings,
--   * your hours per day (4:00 day start in your time zone) and all-time total,
--   * while a timer runs: since when you are studying (cleared on pause/stop).
-- Never raw sessions, start times of past sessions, habit names or todos.
--
-- Who can see it:
--   * members of a group you are in;
--   * anyone with the link, for a group its creator made public
--     (groups.public_slug), without logging in, but only members who opted
--     in themselves (group_members.share_public, off by default). Visitors
--     get no user ids or time zones, and the live status only through
--     public_board (polled); Realtime on live_status is for signed-in friends.
--
-- Room for later: a per-user public profile (e.g. a portfolio showcase) can
-- build on user_settings.is_public / public_handle and the stats endpoint,
-- which stay in place; nothing here depends on them.

-- 1. Groups and members ------------------------------------------------------

create table public.groups (
  id          uuid primary key default gen_random_uuid(),
  name        text not null check (length(btrim(name)) between 1 and 40 and name !~ '[[:cntrl:]]'),
  -- 12 random hex characters (48 bits), shown as xxxx-xxxx-xxxx.
  join_code   text not null unique,
  -- Set to publish the board at /board/<slug> for anyone; null = members only.
  public_slug text unique check (public_slug is null or public_slug ~ '^[a-z0-9-]{2,40}$'),
  created_by  uuid references auth.users(id) on delete set null default auth.uid(),
  created_at  timestamptz not null default now()
);

create table public.group_members (
  group_id   uuid not null references public.groups(id) on delete cascade,
  user_id    uuid not null references auth.users(id) on delete cascade default auth.uid(),
  -- Show "studying now" to this group (and its public board, if shown there).
  share_live boolean not null default true,
  -- Appear on this group's public board, if the creator publishes one. Each
  -- member opts in themselves; publishing alone shows nobody.
  share_public boolean not null default false,
  joined_at  timestamptz not null default now(),
  primary key (group_id, user_id)
);
create index group_members_user on public.group_members(user_id);

alter table public.groups        enable row level security;
alter table public.group_members enable row level security;

create or replace function public.is_member(g uuid)
returns boolean
language sql stable security definer set search_path = ''
as $$
  select exists (
    select 1 from public.group_members m
    where m.group_id = g and m.user_id = (select auth.uid())
  );
$$;

create policy "Members see their groups" on public.groups
  for select to authenticated
  using (public.is_member(id));

create policy "Members see each other" on public.group_members
  for select to authenticated
  using (public.is_member(group_id));

create policy "Members leave" on public.group_members
  for delete to authenticated
  using (user_id = (select auth.uid()));

create policy "Members set their own sharing" on public.group_members
  for update to authenticated
  using (user_id = (select auth.uid()))
  with check (user_id = (select auth.uid()));

-- Writes go through the functions below; direct inserts are not allowed, and
-- a member may only change their own share_live and share_public.
revoke insert, update, delete on public.groups from anon, authenticated;
revoke insert, update on public.group_members from anon, authenticated;
grant update (share_live, share_public) on public.group_members to authenticated;
revoke all on public.group_members, public.groups from anon;

create or replace function public.create_group(group_name text)
returns table (id uuid, join_code text)
language plpgsql security definer set search_path = ''
as $$
declare
  uid  uuid := (select auth.uid());
  code text := substr(replace(gen_random_uuid()::text, '-', ''), 1, 12);
  g    uuid;
begin
  if uid is null then raise exception 'sign in first'; end if;
  insert into public.groups (name, join_code, created_by)
    values (group_name, code, uid) returning groups.id into g;
  insert into public.group_members (group_id, user_id) values (g, uid);
  return query select g, code;
end;
$$;

create or replace function public.join_group(code text)
returns uuid
language plpgsql security definer set search_path = ''
as $$
declare
  uid uuid := (select auth.uid());
  g   uuid;
begin
  if uid is null then raise exception 'sign in first'; end if;
  select gr.id into g from public.groups gr
    where gr.join_code = lower(replace(btrim(code), '-', ''));
  if g is null then raise exception 'unknown code'; end if;
  insert into public.group_members (group_id, user_id) values (g, uid)
    on conflict do nothing;
  return g;
end;
$$;

-- Creator only: publish the board under a slug, or pass null to make it
-- members-only again.
create or replace function public.set_group_public(g uuid, slug text)
returns void
language plpgsql security definer set search_path = ''
as $$
begin
  update public.groups set public_slug = slug
    where id = g and created_by = (select auth.uid());
  if not found then raise exception 'only the group creator can do this'; end if;
end;
$$;

-- 2. Live status -------------------------------------------------------------
-- One row per user, kept by a trigger on live_state, so the board can
-- subscribe to Realtime and show "studying now for 1 h 12 min" the moment a
-- timer starts, pauses or stops. It holds no habit and no history.
-- studying_since is when the running session began (pauses before it shift
-- it later, so now - studying_since is the timer's elapsed time). last_seen
-- follows the timer's heartbeat at most once a minute; treat the row as not
-- studying when last_seen is more than 3 minutes old (a crashed client).

create table public.live_status (
  user_id        uuid primary key references auth.users(id) on delete cascade,
  studying_since timestamptz,
  last_seen      timestamptz not null default now()
);
alter table public.live_status enable row level security;
revoke insert, update, delete on public.live_status from anon, authenticated;

-- Whether the signed-in caller may see uid's live status: themselves, or a
-- fellow member of a group where uid shares live status. Visitors read the
-- status only through public_board.
create or replace function public.can_see_live(uid uuid)
returns boolean
language sql stable security definer set search_path = ''
as $$
  select uid = (select auth.uid())
      or exists (
           select 1
           from public.group_members theirs
           where theirs.user_id = uid
             and theirs.share_live
             and public.is_member(theirs.group_id)
         );
$$;

create policy "Live status for friends" on public.live_status
  for select to authenticated
  using (public.can_see_live(user_id));
revoke all on public.live_status from anon;

create or replace function public.live_state_to_status()
returns trigger
language plpgsql security definer set search_path = ''
as $$
declare
  since timestamptz;
begin
  if new.active and new.state in ('running', 'overtime') and new.started_at is not null then
    since := new.started_at - make_interval(secs => new.elapsed_base_seconds);
  end if;
  insert into public.live_status as ls (user_id, studying_since, last_seen)
    values (new.user_id, since, new.updated_at)
  on conflict (user_id) do update
    set studying_since = excluded.studying_since,
        last_seen      = excluded.last_seen
    where ls.studying_since is distinct from excluded.studying_since
       or excluded.last_seen > ls.last_seen + interval '60 seconds';
  return new;
end;
$$;
revoke execute on function public.live_state_to_status() from public, anon, authenticated;

create trigger live_state_to_status
  after insert or update on public.live_state
  for each row execute function public.live_state_to_status();

-- Backfill from the current live_state rows.
update public.live_state set updated_at = updated_at;

alter publication supabase_realtime add table public.live_status;

-- 3. The board ---------------------------------------------------------------
-- One row per member, with the days packed into JSON, so the reply stays far
-- below PostgREST's max_rows (1000) however long the group runs.
--   days:        {"2026-12-15": 2.5, ...} hours per day for the last 400 days
--   streak_days: the same, counting only habits with counts_for_streak
--                (archived habits always count), for the streak rule
--   total_hours: all time
-- The page derives today, this week, streak and heatmap from these, using
-- the member's own today_key, streak_min_minutes and leeway_days_per_week.

create or replace function public.board_rows(g uuid)
returns table (
  user_id              uuid,
  display_name         text,
  is_me                boolean,
  joined_at            timestamptz,
  share_public         boolean,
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
    select m.user_id, m.joined_at, m.share_live, m.share_public,
           coalesce(nullif(btrim(s.display_name), ''), 'Someone') as display_name,
           coalesce(s.timezone, 'Europe/Amsterdam') as tz,
           coalesce(s.daily_goal_minutes, 240) as goal,
           coalesce(s.streak_min_minutes, 0) as streak_min,
           coalesce(s.leeway_days_per_week, 0) as leeway
    from public.group_members m
    left join public.user_settings s on s.user_id = m.user_id
    where m.group_id = g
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
         mb.joined_at,
         mb.share_public,
         mb.tz,
         ((now() at time zone mb.tz) - interval '4 hours')::date,
         mb.goal,
         mb.streak_min,
         mb.leeway,
         round(coalesce(t.secs, 0) / 3600.0, 2),
         coalesce(t.days, '{}'::jsonb),
         coalesce(t.streak_days, '{}'::jsonb),
         case when mb.share_live and ls.last_seen > now() - interval '3 minutes'
              then ls.studying_since end,
         case when mb.share_live then ls.last_seen end
  from members mb
  left join totals t on t.user_id = mb.user_id
  left join public.live_status ls on ls.user_id = mb.user_id
  order by mb.joined_at;
$$;
revoke execute on function public.board_rows(uuid) from public, anon, authenticated;

-- Board of a group you are a member of.
create or replace function public.group_board(g uuid)
returns table (
  user_id uuid, display_name text, is_me boolean, joined_at timestamptz,
  share_public boolean, timezone text, today_key date, daily_goal_minutes integer,
  streak_min_minutes integer, leeway_days_per_week integer,
  total_hours numeric, days jsonb, streak_days jsonb,
  studying_since timestamptz, last_seen timestamptz
)
language plpgsql stable security definer set search_path = ''
as $$
begin
  if not public.is_member(g) then raise exception 'not a member of this group'; end if;
  return query select * from public.board_rows(g);
end;
$$;

-- Public board by slug, readable without logging in: only members who opted
-- in (share_public), without user ids or time zones, and last_seen only while
-- studying. member_no is a stable position for the page's keys. Returns no
-- rows for an unknown or members-only group.
create or replace function public.public_board(slug text)
returns table (
  group_name text, member_no bigint, display_name text, joined_at timestamptz,
  today_key date, daily_goal_minutes integer,
  streak_min_minutes integer, leeway_days_per_week integer,
  total_hours numeric, days jsonb, streak_days jsonb,
  studying_since timestamptz, last_seen timestamptz
)
language sql stable security definer set search_path = ''
as $$
  select g.name,
         row_number() over (order by b.joined_at),
         b.display_name, b.joined_at, b.today_key, b.daily_goal_minutes,
         b.streak_min_minutes, b.leeway_days_per_week,
         b.total_hours, b.days, b.streak_days,
         b.studying_since,
         case when b.studying_since is not null then b.last_seen end
  from public.groups g
  cross join lateral public.board_rows(g.id) b
  where g.public_slug = slug
    and b.share_public;
$$;

-- My groups, with their join codes (to invite friends).
create or replace function public.my_groups()
returns table (id uuid, name text, join_code text, public_slug text, is_creator boolean, members bigint)
language sql stable security definer set search_path = ''
as $$
  select g.id, g.name, g.join_code, g.public_slug,
         g.created_by = (select auth.uid()),
         (select count(*) from public.group_members x where x.group_id = g.id)
  from public.groups g
  join public.group_members m on m.group_id = g.id and m.user_id = (select auth.uid())
  order by g.created_at;
$$;

revoke execute on function
  public.is_member(uuid), public.create_group(text), public.join_group(text),
  public.set_group_public(uuid, text), public.group_board(uuid), public.my_groups(),
  public.can_see_live(uuid), public.public_board(text)
  from public, anon, authenticated;
grant execute on function
  public.is_member(uuid), public.create_group(text), public.join_group(text),
  public.set_group_public(uuid, text), public.group_board(uuid), public.my_groups(),
  public.can_see_live(uuid)
  to authenticated;
grant execute on function public.public_board(text) to anon, authenticated;
