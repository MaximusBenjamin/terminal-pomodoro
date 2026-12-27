-- The two boards of the old groups (20261216000002_friends_board.sql) returned
-- each member's daily goal, which is private: public_board(slug) to anyone,
-- without logging in, and group_board(g) to the other members of a group.
-- No app or page from v0.8.2 on calls either; v0.8.1's Board screen calls
-- group_board and now shows an error. The functions and their data stay; only
-- the grants go.
revoke execute on function public.public_board(text), public.group_board(uuid)
  from public, anon, authenticated;
