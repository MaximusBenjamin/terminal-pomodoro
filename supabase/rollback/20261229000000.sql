-- Undo 20261229000000_close_group_boards.sql. This lets anyone read the daily
-- goals of a public group's listed members again, and members of a group read
-- each other's. No data is touched.
grant execute on function public.public_board(text) to anon, authenticated;
grant execute on function public.group_board(uuid) to authenticated;
