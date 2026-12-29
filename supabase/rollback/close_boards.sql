-- Emergency stop, for a hidden person who turns out to be visible: nobody sees
-- a board or a profile any more, in an app or on the website. Timers and saving
-- go on. No data is touched.
--
-- To open the boards again, after the repair:
--   grant execute on function public.board_page(text), public.everyone_board(),
--     public.user_profile(uuid) to authenticated;
--   grant execute on function public.public_board_page(text, integer, text),
--     public.public_leaderboard(), public.user_id_for_handle(text) to service_role;
revoke execute on function public.board_page(text), public.everyone_board(), public.user_profile(uuid)
  from public, anon, authenticated;
revoke execute on function public.public_board_page(text, integer, text), public.public_leaderboard(),
  public.user_id_for_handle(text)
  from public, anon, authenticated, service_role;
