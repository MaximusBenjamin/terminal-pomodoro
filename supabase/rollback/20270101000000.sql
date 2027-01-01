-- Undo 20270101000000_more_sessions.sql: at most 20,000 sessions per account
-- again. No data is touched; an account that has more keeps them and cannot add.
create or replace trigger sessions_limit after insert on public.sessions
  referencing new table as added for each statement
  execute function public.account_limit('user_id', 20000, 'sessions');
