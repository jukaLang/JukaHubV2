-- Run this in the Supabase SQL Editor (same project as the other JukaHub
-- community features). It creates and secures the table Plug AI uses to share
-- plugins. Every statement is safe to run again.

create table if not exists public.community_plugins (
  id text primary key,
  title text not null default '',
  version text not null default '',
  author text not null default '',
  description text not null default '',
  permissions jsonb not null default '[]'::jsonb,
  manifest jsonb not null,
  files jsonb not null,
  updated_at timestamptz not null default now()
);

-- Keep existing tables in line with the limits the app uses. NOT VALID avoids
-- failing on older rows while still checking every new write.
do $$
begin
  if not exists (
    select 1 from pg_constraint
    where conname = 'community_plugins_id_format'
      and conrelid = 'public.community_plugins'::regclass
  ) then
    alter table public.community_plugins add constraint community_plugins_id_format
      check (id ~ '^[a-z0-9][a-z0-9_-]{0,31}$') not valid;
  end if;
  if not exists (
    select 1 from pg_constraint
    where conname = 'community_plugins_text_limits'
      and conrelid = 'public.community_plugins'::regclass
  ) then
    alter table public.community_plugins add constraint community_plugins_text_limits
      check (
        char_length(title) <= 120 and
        char_length(version) <= 32 and
        char_length(author) <= 80 and
        char_length(description) <= 500
      ) not valid;
  end if;
  if not exists (
    select 1 from pg_constraint
    where conname = 'community_plugins_shape'
      and conrelid = 'public.community_plugins'::regclass
  ) then
    alter table public.community_plugins add constraint community_plugins_shape
      check (
        jsonb_typeof(permissions) = 'array' and
        jsonb_typeof(manifest) = 'object' and
        jsonb_typeof(files) = 'object'
      ) not valid;
  end if;
  if not exists (
    select 1 from pg_constraint
    where conname = 'community_plugins_size'
      and conrelid = 'public.community_plugins'::regclass
  ) then
    alter table public.community_plugins add constraint community_plugins_size
      check (
        octet_length(permissions::text) <= 8192 and
        octet_length(manifest::text) <= 131072 and
        octet_length(files::text) <= 1048576
      ) not valid;
  end if;
end $$;

-- Newest first, for the Download list.
create index if not exists community_plugins_updated_at_idx
  on public.community_plugins (updated_at desc);

-- The server stamps updated_at, so a shared update always moves to the top.
create or replace function public.community_plugins_touch()
returns trigger
language plpgsql
as $$
begin
  new.updated_at = now();
  return new;
end;
$$;

drop trigger if exists community_plugins_touch on public.community_plugins;
create trigger community_plugins_touch
  before insert or update on public.community_plugins
  for each row execute function public.community_plugins_touch();

alter table public.community_plugins enable row level security;

-- Anyone with the public app key may read and share (insert or replace by id).
-- Delete is not given to the public key, so a visitor cannot clear the table.
drop policy if exists "anon all community_plugins" on public.community_plugins;
drop policy if exists "community_plugins read" on public.community_plugins;
drop policy if exists "community_plugins insert" on public.community_plugins;
drop policy if exists "community_plugins update" on public.community_plugins;

create policy "community_plugins read" on public.community_plugins
  for select to anon, authenticated
  using (true);

create policy "community_plugins insert" on public.community_plugins
  for insert to anon, authenticated
  with check (true);

create policy "community_plugins update" on public.community_plugins
  for update to anon, authenticated
  using (true)
  with check (true);

revoke delete, truncate on public.community_plugins from anon, authenticated;
grant select, insert, update on public.community_plugins to anon, authenticated;
