-- Undo 20261227000000_session_rules.sql. It changed no stored row.
drop trigger if exists sessions_rules on public.sessions;
drop function if exists public.sessions_rules();
