-- Undo 20261229000000_close_public_group_board.sql. This lets anyone read the
-- daily goals of a public group's listed members again. No data is touched.
grant execute on function public.public_board(text) to anon, authenticated;
