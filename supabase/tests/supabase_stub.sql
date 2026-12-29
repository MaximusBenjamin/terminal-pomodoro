-- The few Supabase pieces the migrations expect, for a plain Postgres in a
-- throwaway container (see run-sql-tests.sh). Never run this on a real
-- Supabase project: it already has all of these.

create role anon nologin;
create role authenticated nologin;
create role service_role nologin bypassrls;

create schema auth;
grant usage on schema auth to anon, authenticated, service_role;

create table auth.users (
  id         uuid primary key default gen_random_uuid(),
  email      text,
  created_at timestamptz not null default now()
);

-- As in Supabase: the caller's user id from the request's JWT claims.
create function auth.uid() returns uuid
language sql stable
as $$
  select nullif(current_setting('request.jwt.claim.sub', true), '')::uuid;
$$;

-- The sign-in service's log, which holds email addresses.
create table auth.audit_log_entries (
  id      uuid primary key,
  payload json
);

create publication supabase_realtime;

grant usage on schema public to anon, authenticated, service_role;
alter default privileges in schema public grant all on tables to anon, authenticated, service_role;
alter default privileges in schema public grant all on functions to anon, authenticated, service_role;
alter default privileges in schema public grant all on sequences to anon, authenticated, service_role;
