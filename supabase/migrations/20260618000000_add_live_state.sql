-- Single-row-per-user "currently running timer" state (anchor model).
--
-- No per-second writes: consumers (terminal, iOS, web) derive the live clock
-- from started_at + elapsed_base_seconds + wall time. Writers only PATCH on
-- state transitions (start / pause / resume / overtime / stop), ~2-6 writes per
-- pomodoro, plus an occasional heartbeat to updated_at so a crashed client can
-- be detected as stale.
--
-- Live-clock contract (identical on Go / Swift / TS):
--   running|overtime: liveElapsed = elapsed_base_seconds + (now - started_at)
--   paused:           liveElapsed = elapsed_base_seconds            (frozen)
--   plannedSecs = planned_minutes*60
--   remaining = max(0, plannedSecs - liveElapsed)
--   overtime  = max(0, liveElapsed - plannedSecs)
--   stale (treat as inactive) if state <> 'idle' and now - updated_at > ~150s

create table public.live_state (
  user_id              uuid primary key references auth.users(id) on delete cascade default auth.uid(),
  state                text not null default 'idle' check (state in ('idle','running','paused','overtime')),
  habit_id             bigint references public.habits(id) on delete set null,
  planned_minutes      integer not null default 25,
  started_at           timestamptz,                 -- anchor of current running/overtime segment; null when idle/paused
  elapsed_base_seconds integer not null default 0,  -- elapsed accumulated before the current segment (value at last pause)
  source               text not null default 'terminal' check (source in ('terminal','ios')),
  active               boolean not null default false,
  updated_at           timestamptz not null default now()
);

alter table public.live_state enable row level security;

create policy "Users manage own live_state" on public.live_state
  for all using (auth.uid() = user_id)
  with check (auth.uid() = user_id);

alter publication supabase_realtime add table public.live_state;

-- Seed one row per user, like user_settings. Extend the signup trigger.
create or replace function public.handle_new_user()
returns trigger
language plpgsql
security definer set search_path = ''
as $$
begin
  insert into public.habits (user_id, name, color) values
    (new.id, 'programming', '#ff9e64'),
    (new.id, 'mathematics', '#bb9af7'),
    (new.id, 'finance', '#9ece6a'),
    (new.id, 'reading', '#e0af68');
  insert into public.user_settings (user_id) values (new.id);
  insert into public.live_state (user_id) values (new.id);
  return new;
end;
$$;

-- Tidy: this is a trigger function, not an API. Don't expose it via PostgREST
-- RPC. Revoke from PUBLIC (the default grant) so anon/authenticated lose it too.
revoke execute on function public.handle_new_user() from public;

-- Backfill existing users (the trigger only fires for new signups).
insert into public.live_state (user_id)
select id from auth.users
on conflict (user_id) do nothing;
