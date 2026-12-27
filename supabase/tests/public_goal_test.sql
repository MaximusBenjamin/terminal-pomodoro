-- Daily goals are private: a visitor without a login can read none, not even
-- through the old public group board (20261229000000_close_public_group_board.sql).
-- One transaction, rolled back.

begin;

-- A member of a public group who chose to be listed on it.
insert into auth.users (id, email) values ('00000000-0000-0000-0000-0000000000bb', 'goal@example.com');
update public.user_settings set display_name = 'Goal', setup_done = true, daily_goal_minutes = 137
where user_id = '00000000-0000-0000-0000-0000000000bb';
with g as (
  insert into public.groups (name, join_code, public_slug, created_by)
  values ('Open', '0123456789ab', 'open-goals', '00000000-0000-0000-0000-0000000000bb') returning id
)
insert into public.group_members (group_id, user_id, share_public)
select id, '00000000-0000-0000-0000-0000000000bb', true from g;

do $$
begin
  if has_function_privilege('anon', 'public.public_board(text)', 'execute')
     or has_function_privilege('authenticated', 'public.public_board(text)', 'execute') then
    raise exception 'public_board gives goals to an app';
  end if;
end $$;

-- As a visitor calls it: with the anon role, not the owner's.
set local role anon;
do $$
begin
  perform * from public.public_board('open-goals');
  raise exception 'anon read the public group board';
exception when insufficient_privilege then
  null;
end $$;
reset role;

rollback;
