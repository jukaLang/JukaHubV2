-- Run this in Supabase SQL Editor.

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

alter table jukaland_worlds enable row level security;
alter table jukaland_blocks enable row level security;
alter table jukaland_players enable row level security;

create policy "anon all worlds" on jukaland_worlds for all to anon using (true) with check (true);
create policy "anon all blocks" on jukaland_blocks for all to anon using (true) with check (true);
create policy "anon all players" on jukaland_players for all to anon using (true) with check (true);
