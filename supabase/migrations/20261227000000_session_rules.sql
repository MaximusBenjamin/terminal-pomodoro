-- The rules for sessions, for apps that know them: a session is at most 2
-- hours, and two sessions of one person do not overlap. Two sessions overlap
-- when they share more than 60 seconds, or more than half of the shorter one
-- if that is less (Overlaps in internal/api/overlap.go).
--
-- Checked only for requests with the header X-Tpom-Rules. Versions up to 0.9.1
-- never send it, so nothing changes for them: they delete a waiting session on
-- a 4xx and retry a 429 for ever, so no refusal is safe there. Apps that do
-- send it check for themselves first; this stops two devices that save at the
-- same moment from both storing the same time.
--
-- Stored rows are not changed, and may be edited as long as the edit takes no
-- new time: hence a trigger and not an exclusion constraint. Not security
-- definer: row-level security then keeps another person's times out of the
-- error text. Every refusal is HTTP 429 (sqlstate PT429), with a hint.

create or replace function public.sessions_rules()
returns trigger
language plpgsql
set search_path = ''
as $$
declare
  marked boolean := nullif(current_setting('request.headers', true), '')::json ->> 'x-tpom-rules' is not null;
  new_end timestamptz := new.start_time + make_interval(secs => new.actual_seconds);
  other record;
begin
  if not marked then
    return new;
  end if;
  if new.actual_seconds > 7200
     and (tg_op = 'INSERT' or new.actual_seconds <> old.actual_seconds) then
    raise sqlstate 'PT429' using
      message = 'a session lasts at most 2 hours', hint = 'tpom_too_long';
  end if;
  if tg_op = 'UPDATE'
     and new.start_time >= old.start_time - interval '1 second'
     and new_end <= old.start_time + make_interval(secs => old.actual_seconds) + interval '1 second' then
    return new;
  end if;
  perform pg_advisory_xact_lock(hashtext('tpom.sessions_rules'), hashtext(new.user_id::text));
  select s.id, s.start_time, s.actual_seconds into other
  from public.sessions s
  where s.user_id = new.user_id
    and s.id is distinct from new.id
    and s.start_time < new_end
    and s.start_time > new.start_time - interval '16 hours'
    and extract(epoch from least(new_end, s.start_time + make_interval(secs => s.actual_seconds))
                         - greatest(new.start_time, s.start_time))
        > least(60, new.actual_seconds / 2.0, s.actual_seconds / 2.0)
  order by s.start_time
  limit 1;
  if found then
    raise sqlstate 'PT429' using
      message = 'this overlaps another session', hint = 'tpom_overlap',
      detail = json_build_object('id', other.id, 'start_time', other.start_time,
                                 'actual_seconds', other.actual_seconds)::text;
  end if;
  return new;
end;
$$;
revoke execute on function public.sessions_rules() from public, anon, authenticated;
create trigger sessions_rules
  before insert or update of start_time, actual_seconds on public.sessions
  for each row execute function public.sessions_rules();
