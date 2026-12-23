-- No impossible dates in the live status.
--
-- Every signed-in user may write started_at and updated_at in their own
-- live_state row. live_state_to_status copies them, and the board, the
-- profiles and the public leaderboard send them to everybody. The apps cannot
-- read "infinity", a year BC or a year above 9999, so one such row broke the
-- whole board for every user.
--
-- A date is impossible when it is not finite, before 2020 or more than a day
-- ahead. It is corrected, never refused, so no app shows an error:
--   * started_at becomes null (shown as not studying),
--   * updated_at becomes now().

create or replace function public.live_state_sane()
returns trigger
language plpgsql
set search_path = ''
as $$
declare
  first constant timestamptz := timestamptz '2020-01-01 00:00:00+00';
  latest constant timestamptz := now() + interval '1 day';
begin
  if not isfinite(new.started_at) or new.started_at < first or new.started_at > latest then
    new.started_at := null;
  end if;
  if not isfinite(new.updated_at) or new.updated_at < first or new.updated_at > latest then
    new.updated_at := now();
  end if;
  return new;
end;
$$;
revoke execute on function public.live_state_sane() from public, anon, authenticated;

create trigger live_state_sane
  before insert or update on public.live_state
  for each row execute function public.live_state_sane();

-- Rows written before the trigger. live_state first: the trigger corrects each
-- row an update touches.
update public.live_state
set updated_at = updated_at
where not isfinite(started_at) or not isfinite(updated_at)
   or least(started_at, updated_at) < timestamptz '2020-01-01 00:00:00+00'
   or greatest(started_at, updated_at) > now() + interval '1 day';

-- Then the copy: live_state_to_status only moves last_seen forward, so a
-- last_seen far ahead would stay.
update public.live_status
set studying_since = case
      when isfinite(studying_since)
       and studying_since between timestamptz '2020-01-01 00:00:00+00' and now() + interval '1 day'
      then studying_since end,
    last_seen = case
      when isfinite(last_seen)
       and last_seen between timestamptz '2020-01-01 00:00:00+00' and now() + interval '1 day'
      then last_seen else now() end
where not isfinite(studying_since) or not isfinite(last_seen)
   or least(studying_since, last_seen) < timestamptz '2020-01-01 00:00:00+00'
   or greatest(studying_since, last_seen) > now() + interval '1 day';
