-- Every total of the boards and the profile counts all sessions of somebody
-- with 2,500 and with 100,000, the most an account can have. One transaction,
-- rolled back.

begin;

do $$
declare
  ann uuid := gen_random_uuid();
  hid bigint;
  n int;
  want numeric;
  got text;
  began timestamptz;
begin
  insert into auth.users (id, email) values (ann, 'ann@example.com');
  update public.user_settings
  set display_name = 'Ann', timezone = 'UTC', setup_done = true, listed = true where user_id = ann;
  insert into public.habits (user_id, name) values (ann, 'maths') returning id into hid;
  perform set_config('request.jwt.claim.sub', ann::text, true);

  foreach n in array array[2500, 100000] loop
    -- A quarter of an hour every half hour.
    insert into public.sessions (user_id, habit_id, planned_minutes, actual_seconds, start_time)
    select ann, hid, 15, 900, now() - interval '1 hour' - g * interval '30 minutes'
    from generate_series((select count(*) from public.sessions where user_id = ann), n - 1) g;
    want := trim_scale(n / 4.0);
    began := clock_timestamp();
    got := concat_ws(' ',
      (select trim_scale(total_hours) from public.public_leaderboard()),
      (select trim_scale(total_hours) from public.everyone_board()),
      (select trim_scale((r ->> 'minutes')::numeric / 60) from jsonb_array_elements(public.board_page('all') -> 'rows') r),
      (select trim_scale((r ->> 'minutes')::numeric / 60)
         from jsonb_array_elements(public.public_board_page('all', 50, '') -> 'rows') r),
      (select trim_scale((p ->> 'total_hours')::numeric) || ' ' || (p ->> 'session_count') from public.user_profile(ann) p));
    if got is distinct from concat_ws(' ', want, want, want, want, want, n) then
      raise exception '% sessions, % hours: %', n, want, got;
    end if;
    raise notice '% sessions: % (%)', n, got, clock_timestamp() - began;
  end loop;
end $$;

rollback;
