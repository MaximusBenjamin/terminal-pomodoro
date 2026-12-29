-- Tests for the public handles (20261221000001_everyone_listed.sql): made
-- from the display name when setup is done, unique with a number suffix,
-- stable afterwards, and never "board". One transaction, rolled back.

begin;

create temp table t_u (key text primary key, id uuid not null default gen_random_uuid()) on commit drop;
insert into t_u(key) values ('a'),('b'),('c'),('d'),('e'),('f'),('g');
insert into auth.users (id, email) select id, key || '@example.com' from t_u;

create function pg_temp.setup(k text, name text) returns text language sql as $$
  update public.user_settings s set display_name = name, setup_done = true, listed = true
  from t_u where t_u.key = k and s.user_id = t_u.id
  returning s.public_handle
$$;

do $$
declare h text;
begin
  -- Before setup there is no handle.
  if exists (select 1 from public.user_settings s join t_u on t_u.id = s.user_id where s.public_handle is not null) then
    raise exception 'a handle exists before setup';
  end if;

  h := pg_temp.setup('a', ' Hiroki ');
  if h is distinct from 'hiroki' then raise exception 'got %, want hiroki', h; end if;

  -- Same name: number suffix, case and spaces do not make it different.
  h := pg_temp.setup('b', 'HIROKI');
  if h is distinct from 'hiroki-2' then raise exception 'got %, want hiroki-2', h; end if;
  h := pg_temp.setup('c', 'hiroki');
  if h is distinct from 'hiroki-3' then raise exception 'got %, want hiroki-3', h; end if;

  -- Characters outside a-z, 0-9, "-" are dropped.
  h := pg_temp.setup('d', 'José Ünal!');
  if h is distinct from 'josnal' then raise exception 'got %, want josnal', h; end if;

  -- Too short after cleaning: "user"; the website's /board is never a handle.
  h := pg_temp.setup('e', '🙂');
  if h is distinct from 'user' then raise exception 'got %, want user', h; end if;
  h := pg_temp.setup('f', 'Board');
  if h is distinct from 'board-1' then raise exception 'got %, want board-1', h; end if;

  -- The longest name (24) still fits the column's 2..40 rule.
  h := pg_temp.setup('g', repeat('x', 24));
  if length(h) > 40 or h !~ '^[a-z0-9-]{2,40}$' then raise exception 'bad handle %', h; end if;

  -- The handle stays when the name changes or setup is saved again.
  update public.user_settings s set display_name = 'Someone Else', daily_goal_minutes = 120
  from t_u where t_u.key = 'a' and s.user_id = t_u.id;
  if (select s.public_handle from public.user_settings s join t_u on t_u.id = s.user_id where t_u.key = 'a') <> 'hiroki' then
    raise exception 'the handle changed with the name';
  end if;

  -- The lookup finds finished members only.
  if public.user_id_for_handle('hiroki-2') is distinct from (select id from t_u where key = 'b') then
    raise exception 'handle lookup failed';
  end if;
  if public.user_id_for_handle('nobody') is not null then raise exception 'unknown handle resolved'; end if;
end $$;

-- A new account that has not finished setup is not found by any handle.
do $$
declare uid uuid := gen_random_uuid();
begin
  insert into auth.users (id, email) values (uid, 'half@example.com');
  if (select public_handle from public.user_settings where user_id = uid) is not null then
    raise exception 'half-made account got a handle';
  end if;
end $$;

-- Signed in, under row-level security (the user sees only their own row),
-- finishing setup with a name somebody else has still gets a free handle.
insert into auth.users (id, email) values ('00000000-0000-0000-0000-0000000000aa', 'rls@example.com');
select set_config('request.jwt.claim.sub', '00000000-0000-0000-0000-0000000000aa', true);
set local role authenticated;
update public.user_settings set display_name = 'Hiroki', setup_done = true, listed = true
where user_id = '00000000-0000-0000-0000-0000000000aa';
reset role;
do $$
begin
  if (select public_handle from public.user_settings where user_id = '00000000-0000-0000-0000-0000000000aa')
     is distinct from 'hiroki-4' then
    raise exception 'RLS user got %', (select public_handle from public.user_settings where user_id = '00000000-0000-0000-0000-0000000000aa');
  end if;
  -- Nobody can write the reserved handle themselves.
  begin
    update public.user_settings set public_handle = 'board' where user_id = '00000000-0000-0000-0000-0000000000aa';
    raise exception 'board accepted as a handle';
  exception when check_violation then null;
  end;
end $$;

rollback;
