-- Read-only checks to run on the live database BEFORE applying
-- 20261226000000_account_limits.sql. Nothing here stops that migration, and it
-- changes no row: sections 1-4 list what breaks a new rule and stays as it is
-- (an account over a limit cannot add more of that kind). Section 5 lists the
-- days that will count as 16 hours on the board and the profiles.

-- 1. Accounts over a limit.
select 'sessions' as what, user_id, count(*) from public.sessions group by user_id having count(*) > 20000
union all
select 'subjects', user_id, count(*) from public.habits group by user_id having count(*) > 200
union all
select 'to-dos', user_id, count(*) from public.todos group by user_id having count(*) > 5000
union all
select 'groups joined', user_id, count(*) from public.group_members group by user_id having count(*) > 5
union all
select 'groups made', created_by, count(*) from public.groups
where created_by is not null group by created_by having count(*) > 5;

-- 2. Colours longer than 32 characters, and names longer than 100 with the
--    spaces around them.
select id, user_id, length(color) from public.habits where length(color) > 32;
select 'subject name' as what, user_id, length(name) from public.habits where length(name) > 100
union all
select 'display name', user_id, length(display_name) from public.user_settings where length(display_name) > 100
union all
select 'group name', created_by, length(name) from public.groups where length(name) > 100;

-- 3. Display names that would now be refused.
select s.user_id, s.display_name
from public.user_settings s
cross join lateral (
  select n !~ '[\u00ad\u034f\u061c\u115f\u1160\u17b4\u17b5\u180e\u200b-\u200f\u2028-\u202e\u2060-\u206f\u2800\u3164\ufeff\uffa0\ufff9-\ufffb\U0001d173-\U0001d17a\U000e0000-\U000e007f]'
     and n !~ '^[\s\u00a0\u1680\u2000-\u200a\u202f\u205f\u3000\ufe00-\ufe0f]*$'
  as ok
  from (select regexp_replace(regexp_replace(s.display_name,
          '([\u2600-\u27bf\u2b00-\u2bff\ufe0f\U0001f000-\U0001faff])\u200d(?=[\u2600-\u27bf\u2b00-\u2bff\U0001f000-\U0001faff])',
          '\1', 'g'),
          '([\u0620-\u064a\u066e\u066f\u0671-\u06d3\u06d5\u06ee\u06ef\u06fa-\u06fc\u06ff\u0750-\u077f\u0870-\u0887\u08a0-\u08c9][\u064b-\u065f\u0670]*)\u200c(?=[\u0620-\u064a\u066e\u066f\u0671-\u06d3\u06d5\u06ee\u06ef\u06fa-\u06fc\u06ff\u0750-\u077f\u0870-\u0887\u08a0-\u08c9])',
          '\1', 'g') as n) x
) c
where not c.ok;

-- 4. Web addresses that are now reserved.
select user_id, public_handle from public.user_settings
where public_handle = any (array[
    'board', 'admin', 'login', 'signup', 'privacy', 'terms', 'rules', 'help', 'about', 'api',
    'app', 'tpom', 'install', 'support', 'contact', 'report', 'settings', 'account', 'www',
    'static', 'assets']);

-- 5. (Information) days with more than 16 hours.
select se.user_id,
       ((se.start_time at time zone s.timezone) - interval '4 hours')::date as day,
       round(sum(se.actual_seconds) / 3600.0, 2) as hours
from public.sessions se
join public.user_settings s on s.user_id = se.user_id
group by 1, 2
having sum(se.actual_seconds) > 57600
order by 1, 2;
