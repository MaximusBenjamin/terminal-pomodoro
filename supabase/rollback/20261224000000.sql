-- Undo 20261224000000_board_page.sql. It only added two functions, which no
-- released app calls, so no data is touched.
drop function if exists public.board_page(text);
drop function if exists public.board_people();
