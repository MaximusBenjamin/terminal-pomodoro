-- The database guesses 1 row for every read a visitor or a stranger makes, so
-- "Prefer: count=planned" tells nobody how much somebody else has (the guess
-- ignores row-level security). Held over every table they can read and many
-- generated filters. Also: everybody still reads all of their own, and by index.
-- One transaction, rolled back.

begin;

-- People: one of them hidden with much more than the others. The text and name
-- columns repeat, so that the column statistics have something to tell.
create temp table t_who (n int primary key, id uuid not null default gen_random_uuid()) on commit drop;
insert into t_who (n) select generate_series(0, 60);
grant select on t_who to anon, authenticated;

insert into auth.users (id, email) select id, 'est' || n || '@example.com' from t_who;
update public.user_settings s set display_name = 'P' || w.n % 7, setup_done = true, listed = w.n <> 0
from t_who w where s.user_id = w.id;
insert into public.habits (user_id, name, color)
select w.id, 'subject ' || g, '#ff0000' from t_who w, generate_series(1, 3) g;
insert into public.sessions (user_id, habit_id, planned_minutes, actual_seconds, start_time)
select h.user_id, h.id, 25, 60, now() - g * interval '2 minutes'
from public.habits h join t_who w on w.id = h.user_id,
     generate_series(1, case when w.n = 0 then 500 else 30 end) g;
insert into public.todos (user_id, text, effective_date)
select w.id, case when w.n = 0 then 'secret ' || g else 'todo ' || g % 9 end, current_date - g % 5
from t_who w, generate_series(1, 40) g;
update public.live_state set active = true, state = 'running', started_at = now();
insert into public.groups (name, join_code, created_by)
select 'g' || n, 'code-number-' || n, id from t_who where n < 20;
insert into public.group_members (group_id, user_id)
select g.id, g.created_by from public.groups g
union select g.id, w.id from public.groups g, t_who w where w.n = 0 and g.name in ('g1', 'g2', 'g3');

analyze public.user_settings, public.habits, public.sessions, public.todos, public.live_state,
        public.live_status, public.groups, public.group_members;

-- Values that are in the tables, the hidden person's first: what a filter asks for.
create temp table t_val (tab text, col text, val text) on commit drop;
do $$
declare r record;
begin
  for r in select c.relname as tab, a.attname as col
           from pg_class c join pg_attribute a on a.attrelid = c.oid and a.attnum > 0 and not a.attisdropped
           where c.relnamespace = 'public'::regnamespace and c.relkind in ('r', 'v', 'm', 'p') loop
    execute format('insert into t_val select %L, %L, v from (select distinct %I::text as v from public.%I) x
                    order by v is null, md5(v) limit 6', r.tab, r.col, r.col, r.tab);
    execute format('insert into t_val select %L, %L, %I::text from public.%I x where x::text like %L limit 3',
                   r.tab, r.col, r.col, r.tab, '%' || (select id from t_who where n = 0) || '%');
  end loop;
end $$;
grant select on t_val to anon, authenticated;

create function pg_temp.guess(q text) returns numeric language plpgsql as $$
declare plan json;
begin
  execute 'explain (format json) ' || q into plan;
  return (plan -> 0 -> 'Plan' ->> 'Plan Rows')::numeric;
end $$;

create function pg_temp.check_guess(q text) returns void language plpgsql as $$
declare got numeric := pg_temp.guess(q);
begin
  -- 0 is a filter that contradicts itself.
  if got > 1 then raise exception '% as %: the database guesses % rows', q, current_user, got; end if;
end $$;

do $$
declare
  role text;
  t_name text;
  cols text[];
  part text;
  filter text;
  hidden uuid := (select id from t_who where n = 0);
  asked int := 0;
begin
  perform setseed(0.5);
  foreach role in array array['anon', 'authenticated'] loop
    perform set_config('request.jwt.claim.sub',
      case when role = 'anon' then '' else (select id::text from t_who where n = 30) end, true);
    perform set_config('role', role, true);

    for t_name in select c.relname from pg_class c
               where c.relnamespace = 'public'::regnamespace and c.relkind in ('r', 'v', 'm', 'p')
                 and has_any_column_privilege(c.oid, 'select') order by 1 loop
      select array_agg(attname::text order by attnum) into cols from pg_attribute
      where attrelid = format('public.%I', t_name)::regclass and attnum > 0 and not attisdropped
        and has_column_privilege(attrelid, attnum, 'select');
      perform pg_temp.check_guess(format('select 1 from public.%I', t_name));
      -- The hidden person's id, the question that must never be answered.
      for part in select unnest(cols) intersect select unnest(array['user_id', 'created_by']) loop
        perform pg_temp.check_guess(format('select 1 from public.%I where %I = %L', t_name, part, hidden));
      end loop;
      for i in 1..300 loop
        filter := null;
        for p in 1..1 + floor(random() * 3)::int loop
          select format('%I %s', v.col, case floor(random() * 6)::int
                   when 0 then coalesce('<> ' || quote_literal(v.val), 'is not null')
                   when 1 then coalesce('< ' || quote_literal(v.val), 'is null')
                   when 2 then coalesce('>= ' || quote_literal(v.val), 'is not null')
                   else coalesce('= ' || quote_literal(v.val), 'is null') end)
            into part
          from t_val v where v.tab = t_name and v.col = any (cols) order by random() limit 1;
          filter := case when filter is null then part
                         else format('(%s %s %s)', filter, case when random() < 0.7 then 'and' else 'or' end, part) end;
        end loop;
        perform pg_temp.check_guess(format('select 1 from public.%I where %s', t_name, filter));
        asked := asked + 1;
      end loop;
    end loop;

    -- Joins, as PostgREST makes them for embedded rows.
    perform pg_temp.check_guess(format('select 1 from public.habits h join public.sessions s on s.habit_id = h.id
                                        where h.user_id = %L', hidden));
    perform pg_temp.check_guess(format('select 1 from public.sessions s left join public.habits h on h.id = s.habit_id
                                        where s.user_id = %L', hidden));
    reset role;
  end loop;
  if asked < 3000 then raise exception 'only % filters were tried', asked; end if;
end $$;

-- Everybody reads all of their own and nothing else, and their rows are found by
-- index, not by reading the whole table.
do $$
declare
  me uuid := (select id from t_who where n = 0);
  plan text := '';
  line text;
begin
  perform set_config('request.jwt.claim.sub', me::text, true);
  set local role authenticated;
  if (select count(*) from public.sessions) <> 1500 or (select count(*) from public.todos) <> 40
     or (select count(*) from public.habits) <> 3 or (select count(*) from public.user_settings) <> 1
     or (select count(*) from public.live_state) <> 1 then
    raise exception 'the hidden person no longer reads all of their own';
  end if;
  set local enable_seqscan = off;
  for line in explain select * from public.sessions loop plan := plan || line || chr(10); end loop;
  if plan not like '%Index Cond%' then raise exception 'sessions are not found by index: %', plan; end if;
  reset role;
end $$;

rollback;
