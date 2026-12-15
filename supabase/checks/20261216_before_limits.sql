-- Read-only checks to run on the live database BEFORE applying
-- 20261216000000_session_limits.sql and 20261216000001_profile_settings.sql.
-- Each query lists rows that break a new rule. Sections 1-4 must return no
-- rows, or the migration stops with an error (and changes nothing); fix or
-- delete those rows first. Section 5 only informs: the trigger checks new and
-- edited rows, not old ones.

-- 1. Session lengths outside the limits (1 s to 16 h, overtime 0..length,
--    planned 0..1440 min).
select id, user_id, start_time, actual_seconds, overtime_seconds, planned_minutes
from public.sessions
where actual_seconds not between 1 and 57600
   or overtime_seconds not between 0 and actual_seconds
   or planned_minutes not between 0 and 1440
order by start_time;

-- 2. Sessions on a habit that belongs to someone else.
select s.id, s.user_id as session_user, h.user_id as habit_user, s.habit_id
from public.sessions s
join public.habits h on h.id = s.habit_id
where h.user_id <> s.user_id;

-- 3. Habit names that are empty or longer than 40 characters.
select id, user_id, name from public.habits
where length(btrim(name)) not between 1 and 40;

-- 4. Leeway outside 0..7 days a week.
select user_id, leeway_days_per_week from public.user_settings
where leeway_days_per_week not between 0 and 7;

-- 5. (Information) sessions that end in the future or start before 2020.
select id, user_id, start_time, actual_seconds
from public.sessions
where start_time < timestamptz '2020-01-01'
   or start_time + make_interval(secs => actual_seconds) > now() + interval '5 minutes';

-- Size of what the migration touches, for the record.
select (select count(*) from public.sessions) as sessions,
       (select count(*) from public.habits) as habits,
       (select count(*) from public.user_settings) as settings_rows,
       (select count(*) from auth.users) as users;
