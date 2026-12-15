-- Per-habit toggle: when false, the habit is excluded from the daily-completion
-- check that drives the streak counter. Default true so existing habits keep
-- counting toward streaks (no behavior change for current users).

alter table public.habits
  add column counts_for_streak boolean not null default true;
