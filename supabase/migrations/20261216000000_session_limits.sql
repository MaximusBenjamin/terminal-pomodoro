-- Sanity limits on what can be logged, and habits that keep their hours.
--
-- Before applying to a project with data, run the checks in
-- supabase/checks/20261216_before_limits.sql: every query there must return
-- no rows, or this migration fails (and changes nothing).

-- 1. A session must use a habit of the same user, and a habit that still has
--    sessions cannot be deleted. Apps archive habits instead
--    (habits.archived = true), so the hours stay.
--    NO ACTION, not RESTRICT: it is checked at the end of the statement, so
--    deleting a whole account (which cascades to habits and sessions) still
--    works.
alter table public.habits
  add constraint habits_id_user_key unique (id, user_id);

alter table public.sessions
  drop constraint sessions_habit_id_fkey;

alter table public.sessions
  add constraint sessions_habit_owner
  foreign key (habit_id, user_id) references public.habits (id, user_id);

-- 2. Lengths a real session can have. 16 hours is the longest single
--    session; the timer asks "Still studying?" every 2 hours long before.
alter table public.sessions
  add constraint sessions_sane check (
    actual_seconds between 1 and 57600
    and overtime_seconds between 0 and actual_seconds
    and planned_minutes between 0 and 1440
  );

alter table public.habits
  add constraint habits_name_length check (length(btrim(name)) between 1 and 40);

-- 3. No sessions that end in the future (5 minutes of grace for clock skew)
--    or start before tpom existed. A CHECK cannot use now(), so a trigger.
create or replace function public.sessions_check_time()
returns trigger
language plpgsql
set search_path = ''
as $$
begin
  if new.start_time < timestamptz '2020-01-01' then
    raise exception 'session starts before 2020'
      using errcode = 'check_violation';
  end if;
  if new.start_time + make_interval(secs => new.actual_seconds) > now() + interval '5 minutes' then
    raise exception 'session ends in the future'
      using errcode = 'check_violation';
  end if;
  return new;
end;
$$;
revoke execute on function public.sessions_check_time() from public, anon, authenticated;

create trigger sessions_check_time
  before insert or update of start_time, actual_seconds on public.sessions
  for each row execute function public.sessions_check_time();
