-- Close the visitor (anon) read paths opened by 20260618000001_public_sharing.
--
-- Those policies let anyone without a login read a public user's raw rows:
-- every session with its start time, archived habit names, the live_state
-- row, and the list of all public users. The views on top did not help,
-- because the policies opened the tables themselves.
--
-- What stays public afterwards:
--   * the stats endpoint (supabase/functions/stats), which reads with the
--     service role and returns only totals for a handle with is_public = true;
--     the web page /<handle> now reads that endpoint;
--   * public group boards (public_board) and live_status, see
--     20261216000002_friends_board.sql.
-- user_settings.is_public / public_handle stay, as the base for a later
-- opt-in public profile.

drop policy if exists "Public can read public habits"     on public.habits;
drop policy if exists "Public can read public sessions"   on public.sessions;
drop policy if exists "Public can read public live_state" on public.live_state;
drop policy if exists "Public can read public settings"   on public.user_settings;

drop view if exists public.public_habits;
drop view if exists public.public_sessions;
drop view if exists public.public_live_state;
drop view if exists public.public_profile;

revoke select on public.user_settings from anon;

-- Only the endpoint (service role) resolves handles now. Signed-in users and
-- visitors cannot list public users or probe handles for user ids.
revoke execute on function public.user_id_for_handle(text) from public, anon, authenticated;
revoke execute on function public.is_user_public(uuid)     from public, anon, authenticated;
grant execute on function public.user_id_for_handle(text) to service_role;
grant execute on function public.is_user_public(uuid)     to service_role;
