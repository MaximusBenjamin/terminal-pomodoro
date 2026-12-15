-- Per-person settings for first-run setup, the streak rule and the friends board.
--
-- They live on the existing user_settings row (one per user, created at
-- sign-up), which every app already reads.

alter table public.user_settings
  -- Name shown to friends on the board. Null until first-run setup.
  add column display_name text
    check (display_name is null
           or (length(btrim(display_name)) between 1 and 24 and display_name !~ '[[:cntrl:]]')),
  -- IANA time zone. Days start at 4:00 in this zone, for this person's
  -- streak, totals and board rows. Validated by the trigger below.
  add column timezone text not null default 'Europe/Amsterdam',
  add column daily_goal_minutes integer not null default 240
    check (daily_goal_minutes between 15 and 960),
  -- Streak rule: a day counts when it has at least this many minutes on
  -- habits that count for the streak. 0 means any session counts.
  add column streak_min_minutes integer not null default 0
    check (streak_min_minutes between 0 and 960),
  -- False until the person has gone through first-run setup (name, subjects,
  -- daily goal, time zone). Existing users see the setup once too, to pick
  -- a name for the board; it skips subjects when they already have habits.
  add column setup_done boolean not null default false;

alter table public.user_settings
  add constraint user_settings_leeway_range check (leeway_days_per_week between 0 and 7);

create or replace function public.user_settings_check_timezone()
returns trigger
language plpgsql
set search_path = ''
as $$
begin
  -- Raises "time zone ... not recognized" for anything Postgres cannot use.
  perform now() at time zone new.timezone;
  return new;
end;
$$;
revoke execute on function public.user_settings_check_timezone() from public, anon, authenticated;

create trigger user_settings_check_timezone
  before insert or update of timezone on public.user_settings
  for each row execute function public.user_settings_check_timezone();

-- New accounts no longer get four fixed habits: first-run setup asks for the
-- person's own subjects.
create or replace function public.handle_new_user()
returns trigger
language plpgsql
security definer set search_path = ''
as $$
begin
  insert into public.user_settings (user_id) values (new.id);
  insert into public.live_state (user_id) values (new.id);
  return new;
end;
$$;
revoke execute on function public.handle_new_user() from public, anon, authenticated;
