-- Undo 20261225000000_live_state_limits.sql: the trigger function goes back to
-- what 20261223000000 made it. Rows already corrected stay corrected.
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
