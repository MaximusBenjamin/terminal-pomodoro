-- Per account at most 100,000 sessions instead of the 20,000 of
-- 20261226000000_account_limits.sql. The other limits stay.

create or replace trigger sessions_limit after insert on public.sessions
  referencing new table as added for each statement
  execute function public.account_limit('user_id', 100000, 'sessions');
