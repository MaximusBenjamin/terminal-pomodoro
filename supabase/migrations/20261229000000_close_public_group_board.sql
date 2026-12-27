-- public_board(slug) (20261216000002_friends_board.sql) could be called without
-- logging in and returned each listed member's daily goal, which is private.
-- No app or page calls it: the public replies come from the stats and board
-- Edge Functions. The function and its data stay; only the grant goes.
-- group_board, for signed-in members of a group, is unchanged.
revoke execute on function public.public_board(text) from public, anon, authenticated;
