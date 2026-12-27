-- Daily goals are private: neither board of the old groups can be read any more
-- (20261229000000_close_group_boards.sql), and a visitor without a login can
-- execute no function at all. One transaction, rolled back.

begin;

do $$
declare
  open text;
begin
  select string_agg(oid::regprocedure::text, ', ') into open
  from pg_proc
  where pronamespace = 'public'::regnamespace
    and has_function_privilege('anon', oid, 'execute');
  if open is not null then
    raise exception 'a visitor without a login can execute: %', open;
  end if;

  if has_function_privilege('authenticated', 'public.public_board(text)', 'execute')
     or has_function_privilege('authenticated', 'public.group_board(uuid)', 'execute') then
    raise exception 'a group board gives goals to an app';
  end if;
end $$;

rollback;
