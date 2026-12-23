-- Undo 20261223000000_live_state_dates.sql. Rows it already corrected stay
-- corrected: the impossible dates are not kept anywhere.
drop trigger if exists live_state_sane on public.live_state;
drop function if exists public.live_state_sane();
