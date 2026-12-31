-- JukaLand shared world — run this in the Supabase SQL Editor.
--
-- Safe to run again: tables, indexes, triggers and policies are all replaced
-- or skipped if they already exist.
--
-- What each table is for:
--   jukaland_worlds   the shared world's row (id = seed, w, h). JukaLand reads
--                     the oldest row, so id 1 is seeded below as the shared
--                     world every player lands in.
--   jukaland_blocks   one row per changed cell of a world. A placed block is a
--                     row with its tile; a broken block is a row with tile 0
--                     (air), so deletes reach everyone through the same
--                     upsert. updated_at is the cursor devices poll with.
--   jukaland_players  one row per player: world, position, facing and
--                     updated_at. A player quiet for 12 seconds drops out.
--   jukaland_chat     one row per message said in the shared world, so players
--                     see each other's chat without hosting a session.

create table if not exists jukaland_worlds (
  id bigint primary key,
  w int not null,
  h int not null,
  updated_at timestamptz default now()
);

create table if not exists jukaland_blocks (
  world_id bigint not null references jukaland_worlds(id) on delete cascade,
  x int not null,
  y int not null,
  tile int not null,
  updated_at timestamptz default now(),
  primary key (world_id, x, y)
);

create table if not exists jukaland_players (
  id text primary key,
  world_id bigint not null references jukaland_worlds(id) on delete cascade,
  x double precision not null,
  y double precision not null,
  facing int not null default 0,
  updated_at timestamptz default now()
);

create table if not exists jukaland_chat (
  id bigint generated always as identity primary key,
  world_id bigint not null references jukaland_worlds(id) on delete cascade,
  name text not null,
  text text not null,
  created_at timestamptz not null default now()
);

-- The shared world row. 160 x 64 is JukaLand's default world size; an older
-- row with the same id is left as it is.
insert into jukaland_worlds (id, w, h)
values (1, 160, 64)
on conflict (id) do nothing;

-- The block poll reads "world_id = ? and updated_at >= ? ordered by
-- updated_at", and the player poll reads "world_id = ? ordered by
-- updated_at desc".
create index if not exists jukaland_blocks_world_updated
  on jukaland_blocks (world_id, updated_at);
create index if not exists jukaland_players_world_updated
  on jukaland_players (world_id, updated_at);

-- The chat poll reads "world_id = ? and id > ? ordered by id".
create index if not exists jukaland_chat_world_id
  on jukaland_chat (world_id, id);

-- A row changed by an upsert must get a fresh updated_at, or devices polling
-- for newer rows never see the change. The trigger sets it from the server
-- clock on every insert and update, so a device with a wrong clock cannot
-- hide its own edits and every device compares against the same clock.
create or replace function jukaland_touch_updated_at() returns trigger
language plpgsql as $$
begin
  new.updated_at = now();
  return new;
end
$$;

drop trigger if exists jukaland_worlds_touch on jukaland_worlds;
create trigger jukaland_worlds_touch before insert or update on jukaland_worlds
  for each row execute function jukaland_touch_updated_at();

drop trigger if exists jukaland_blocks_touch on jukaland_blocks;
create trigger jukaland_blocks_touch before insert or update on jukaland_blocks
  for each row execute function jukaland_touch_updated_at();

drop trigger if exists jukaland_players_touch on jukaland_players;
create trigger jukaland_players_touch before insert or update on jukaland_players
  for each row execute function jukaland_touch_updated_at();

-- Row level security: JukaLand uses the publishable (anon) key with no sign-in,
-- so the anon and authenticated roles get full access to these three tables.
alter table jukaland_worlds enable row level security;
alter table jukaland_blocks enable row level security;
alter table jukaland_players enable row level security;
alter table jukaland_chat enable row level security;

drop policy if exists "jukaland anon worlds" on jukaland_worlds;
create policy "jukaland anon worlds" on jukaland_worlds
  for all to anon, authenticated using (true) with check (true);

drop policy if exists "jukaland anon blocks" on jukaland_blocks;
create policy "jukaland anon blocks" on jukaland_blocks
  for all to anon, authenticated using (true) with check (true);

drop policy if exists "jukaland anon players" on jukaland_players;
create policy "jukaland anon players" on jukaland_players
  for all to anon, authenticated using (true) with check (true);

drop policy if exists "jukaland anon chat" on jukaland_chat;
create policy "jukaland anon chat" on jukaland_chat
  for all to anon, authenticated using (true) with check (true);

grant usage on schema public to anon, authenticated;
grant select, insert, update, delete
  on jukaland_worlds, jukaland_blocks, jukaland_players, jukaland_chat
  to anon, authenticated;
grant usage, select on all sequences in schema public to anon, authenticated;

-- Let the API see schema changes now.
notify pgrst, 'reload schema';
