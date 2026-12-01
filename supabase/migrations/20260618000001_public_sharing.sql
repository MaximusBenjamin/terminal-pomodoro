-- Opt-in public sharing.
--
-- A user can expose a curated, read-only view of their stats + current live
-- timer under a public handle (e.g. /maximus). Everything stays private by
-- default; the anon role can only read rows of users who set is_public = true.
--
-- Two read paths are provided:
--   1. Anon SELECT policies on the RAW tables (habits, sessions, live_state) so
--      the website can subscribe to Realtime (you cannot subscribe to a view).
--   2. Curated security_invoker views (public_*) for a clean REST/edge shape
--      that never leaks private columns.
-- todos are deliberately NOT exposed (free-text personal notes).

-- 1) Opt-in flag + public handle on the existing per-user settings row.
alter table public.user_settings
  add column if not exists is_public boolean not null default false,
  add column if not exists public_handle text;

alter table public.user_settings
  add constraint user_settings_handle_format
    check (public_handle is null or public_handle ~ '^[a-z0-9-]{2,40}$');

create unique index user_settings_public_handle_uniq
  on public.user_settings (public_handle)
  where public_handle is not null;

alter table public.user_settings
  add constraint user_settings_public_needs_handle
    check (not is_public or public_handle is not null);

-- 2) Helpers. SECURITY DEFINER so anon RLS / the edge function can resolve
--    publicness + handle without anon being able to read user_settings directly.
create or replace function public.is_user_public(uid uuid)
returns boolean
language sql
stable
security definer
set search_path = ''
as $$
  select exists (
    select 1 from public.user_settings s
    where s.user_id = uid and s.is_public = true
  );
$$;
revoke all on function public.is_user_public(uuid) from public;
grant execute on function public.is_user_public(uuid) to anon, authenticated;

create or replace function public.user_id_for_handle(handle text)
returns uuid
language sql
stable
security definer
set search_path = ''
as $$
  select s.user_id from public.user_settings s
  where s.public_handle = handle and s.is_public = true
  limit 1;
$$;
revoke all on function public.user_id_for_handle(text) from public;
grant execute on function public.user_id_for_handle(text) to anon, authenticated;

-- 3) Anon SELECT policies on raw tables (additive to the existing owner
--    policies). Gated per-row on the owner being public.
create policy "Public can read public habits" on public.habits
  for select to anon
  using (public.is_user_public(user_id));

create policy "Public can read public sessions" on public.sessions
  for select to anon
  using (public.is_user_public(user_id));

create policy "Public can read public live_state" on public.live_state
  for select to anon
  using (public.is_user_public(user_id));

-- Anon may read only the public-safe columns of public users' settings row
-- (for streak leeway + handle). Column-level grant limits exposure.
create policy "Public can read public settings" on public.user_settings
  for select to anon
  using (is_public = true);
revoke select on public.user_settings from anon;
grant select (user_id, public_handle, leeway_days_per_week, is_public)
  on public.user_settings to anon;

-- 4) Curated views (clean shape for REST/edge consumers). security_invoker = on
--    so RLS is evaluated as the caller (anon) and the policies above apply.
create view public.public_habits with (security_invoker = on) as
  select user_id, id, name, color, counts_for_streak
  from public.habits
  where archived = false;

create view public.public_sessions with (security_invoker = on) as
  select user_id, habit_id, actual_seconds, overtime_seconds, completed, start_time
  from public.sessions;

create view public.public_live_state with (security_invoker = on) as
  select user_id, active, state, habit_id, planned_minutes, started_at,
         elapsed_base_seconds, source, updated_at
  from public.live_state;

create view public.public_profile with (security_invoker = on) as
  select user_id, public_handle, leeway_days_per_week
  from public.user_settings
  where is_public = true;

grant select on public.public_habits, public.public_sessions,
                public.public_live_state, public.public_profile to anon, authenticated;
