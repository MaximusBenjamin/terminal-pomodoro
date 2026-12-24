-- No faked live status.
--
-- live_state_sane (20261223000000_live_state_dates.sql) only refused dates the
-- apps cannot read. Anyone could still claim to have been studying since 2020,
-- or to have been seen tomorrow. Now:
--   * updated_at is the server's clock,
--   * elapsed_base_seconds is 0 to 2 hours, the longest a session may be,
--   * started_at is such that the running time, elapsed_base_seconds plus the
--     time since started_at, is 0 to 2 hours.
-- Values are corrected, never refused, so no app shows an error. A timer that
-- really runs longer stays at 2 hours. This is the live status only: no
-- session is changed or refused here.

-- Rows written before, once. First, while the old trigger still leaves
-- updated_at as written: a timer that died long ago must not look alive again.
update public.live_state
set elapsed_base_seconds = least(greatest(elapsed_base_seconds, 0), 7200),
    started_at = case when started_at is not null then
      greatest(least(started_at, now()),
               now() - make_interval(secs => 7200 - least(greatest(elapsed_base_seconds, 0), 7200)))
    end,
    updated_at = least(updated_at, now())
where elapsed_base_seconds not between 0 and 7200
   or started_at > now()
   or started_at < now() - make_interval(secs => 7200::bigint - elapsed_base_seconds)
   or updated_at > now();
-- live_state_to_status only moves last_seen forward.
update public.live_status set last_seen = now() where last_seen > now();

create or replace function public.live_state_sane()
returns trigger
language plpgsql
set search_path = ''
as $$
begin
  new.updated_at := now();
  new.elapsed_base_seconds := least(greatest(new.elapsed_base_seconds, 0), 7200);
  if not isfinite(new.started_at)
     or new.started_at < timestamptz '2020-01-01 00:00:00+00'
     or new.started_at > now() + interval '1 day' then
    new.started_at := null;
  elsif new.started_at is not null then
    new.started_at := greatest(least(new.started_at, now()),
                               now() - make_interval(secs => 7200 - new.elapsed_base_seconds));
  end if;
  return new;
end;
$$;
