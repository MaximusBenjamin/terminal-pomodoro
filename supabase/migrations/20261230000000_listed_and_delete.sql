-- Being on the board is a choice, and an account can be deleted.
--
-- One rule for who is shown: people who finished setup and are listed
-- (user_settings.listed), and always the caller. Everyone who had finished
-- setup before this migration is listed, as before. New accounts are not until
-- they say so; apps that do not know the column therefore make hidden ones.
--
-- A hidden person's page address stays theirs and is not found, like one that
-- never existed. A new hidden account gets none.
--
-- delete_my_account() removes the caller's account and everything in it.
--
-- Nobody can ask the database how many rows somebody else has (section 3).
--
-- The way back is supabase/rollback/20261230000000.sql; the emergency stop is
-- supabase/rollback/close_boards.sql.

-- 1. The choice ---------------------------------------------------------------

-- Existing accounts are listed only when the column is new: applied again after
-- a way back, this must not list anyone who is hidden.
do $$
begin
  if not exists (select 1 from information_schema.columns
                 where table_schema = 'public' and table_name = 'user_settings' and column_name = 'listed') then
    alter table public.user_settings add column listed boolean not null default false;
    update public.user_settings set listed = true where setup_done;
  end if;
end $$;

comment on column public.user_settings.listed is
  'On the public board: name, hours, subjects and latest sessions are shown to anyone. Off by default.';

-- 2. Who is shown -------------------------------------------------------------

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
  where (s.setup_done and s.listed) or u.id = (select auth.uid());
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
    where (s.setup_done and s.listed) or u.id = (select auth.uid())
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
    and ((s.setup_done and s.listed) or u.id = me);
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
    left join public.habits h on h.id = st.habit_id and h.user_id = st.user_id
    where ls.user_id = who.id
      and ls.last_seen > now() - interval '3 minutes'
      and ls.studying_since is not null
  ),
  -- A paused timer is frozen: no heartbeat. Shown for 12 hours at most, so
  -- a client that died while paused is not "paused" for ever.
  paused as (
    select st.elapsed_base_seconds as secs, h.name as subject, h.color
    from public.live_state st
    left join public.habits h on h.id = st.habit_id and h.user_id = st.user_id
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
    where s.setup_done and s.listed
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

create or replace function public.is_user_public(uid uuid)
returns boolean
language sql
stable
security definer
set search_path = ''
as $$
  select exists (
    select 1 from public.user_settings s
    where s.user_id = uid and s.setup_done and s.listed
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
  where s.public_handle = handle and s.setup_done and s.listed
$$;

create or replace function public.can_see_live(uid uuid)
returns boolean
language sql stable security definer set search_path = ''
as $$
  select uid = (select auth.uid())
      or exists (
           select 1
           from public.group_members theirs
           join public.user_settings s on s.user_id = theirs.user_id
           where theirs.user_id = uid
             and s.setup_done and s.listed
             and theirs.share_live
             and public.is_member(theirs.group_id)
         );
$$;

-- A page address is made when somebody is first shown.
create or replace function public.user_settings_set_handle()
returns trigger
language plpgsql
security definer
set search_path = ''
as $$
begin
  if new.setup_done and new.listed and new.public_handle is null then
    new.public_handle := public.make_public_handle(new.display_name, new.user_id);
  end if;
  return new;
end;
$$;

-- 3. What the tables give -----------------------------------------------------

-- PostgREST answers "Prefer: count=planned" with the planner's guess of how many
-- rows match, and the guess does not care who may see them: anyone could count a
-- hidden person's sessions, to-dos and subjects, and test other people's to-do
-- texts by range filters, which the planner answers from a sample of them.
--
-- So every read policy ends in four terms that are true for every row, but that
-- the planner expects 1 row in 200 to pass, each. Its guess is then always 1.
-- They belong inside the policy: in a restrictive policy of their own they keep
-- auth.uid() = user_id from using its index. A new table that can be read needs
-- them too (supabase/tests/no_row_estimates_test.sql fails without).
--
-- group_members: members no longer read each other's rows, which hold their
-- user ids.
alter policy "Users manage own sessions" on public.sessions using (
  auth.uid() = user_id
  and num_nonnulls(user_id) = 1 and num_nonnulls(user_id, user_id) = 2
  and num_nonnulls(user_id, user_id, user_id) = 3 and num_nonnulls(user_id, user_id, user_id, user_id) = 4);
alter policy "Users manage own habits" on public.habits using (
  auth.uid() = user_id
  and num_nonnulls(user_id) = 1 and num_nonnulls(user_id, user_id) = 2
  and num_nonnulls(user_id, user_id, user_id) = 3 and num_nonnulls(user_id, user_id, user_id, user_id) = 4);
alter policy "Users manage own todos" on public.todos using (
  auth.uid() = user_id
  and num_nonnulls(user_id) = 1 and num_nonnulls(user_id, user_id) = 2
  and num_nonnulls(user_id, user_id, user_id) = 3 and num_nonnulls(user_id, user_id, user_id, user_id) = 4);
alter policy "Users manage own live_state" on public.live_state using (
  auth.uid() = user_id
  and num_nonnulls(user_id) = 1 and num_nonnulls(user_id, user_id) = 2
  and num_nonnulls(user_id, user_id, user_id) = 3 and num_nonnulls(user_id, user_id, user_id, user_id) = 4);
alter policy "Users manage own settings" on public.user_settings using (
  auth.uid() = user_id
  and num_nonnulls(user_id) = 1 and num_nonnulls(user_id, user_id) = 2
  and num_nonnulls(user_id, user_id, user_id) = 3 and num_nonnulls(user_id, user_id, user_id, user_id) = 4);
alter policy "Live status for friends" on public.live_status using (
  public.can_see_live(user_id)
  and num_nonnulls(user_id) = 1 and num_nonnulls(user_id, user_id) = 2
  and num_nonnulls(user_id, user_id, user_id) = 3 and num_nonnulls(user_id, user_id, user_id, user_id) = 4);
alter policy "Members see their groups" on public.groups using (
  public.is_member(id)
  and num_nonnulls(id) = 1 and num_nonnulls(id, id) = 2
  and num_nonnulls(id, id, id) = 3 and num_nonnulls(id, id, id, id) = 4);
alter policy "Members see each other" on public.group_members using (
  user_id = (select auth.uid())
  and num_nonnulls(user_id) = 1 and num_nonnulls(user_id, user_id) = 2
  and num_nonnulls(user_id, user_id, user_id) = 3 and num_nonnulls(user_id, user_id, user_id, user_id) = 4);

-- 4. Delete your own account --------------------------------------------------

create or replace function public.delete_my_account()
returns void
language plpgsql
security definer
set search_path = ''
as $$
declare
  me uuid := (select auth.uid());
begin
  if me is null then
    raise exception 'sign in first';
  end if;
  -- Groups with nobody else in them. A group with others stays, without a maker.
  delete from public.groups g
  where g.created_by = me
    and not exists (select 1 from public.group_members m where m.group_id = g.id and m.user_id <> me);
  -- The sign-in service's log holds the email address and has no foreign key.
  delete from auth.audit_log_entries
  where payload ->> 'actor_id' = me::text or payload -> 'traits' ->> 'user_id' = me::text;
  -- Everything else goes with the account, by its foreign keys.
  delete from auth.users where id = me;
end;
$$;

revoke execute on function public.delete_my_account() from public, anon, authenticated;
grant execute on function public.delete_my_account() to authenticated;

-- The function runs as postgres. Without these rights it would fail every time,
-- so then the migration fails instead.
do $$
begin
  if not has_table_privilege('postgres', 'auth.users', 'delete')
     or not has_table_privilege('postgres', 'auth.audit_log_entries', 'delete') then
    raise exception 'postgres may not delete from auth.users and auth.audit_log_entries';
  end if;
end $$;
