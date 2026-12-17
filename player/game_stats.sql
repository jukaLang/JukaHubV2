-- Table for storing game stats (rating, description, device compatibility, play count).
-- Run this in the Supabase SQL editor.

create table if not exists public.game_stats (
  game text primary key,
  rating integer,
  description text,
  device_compat text,
  plays integer not null default 0,
  last_play timestamptz,
  updated_at timestamptz not null default now()
);

-- Allow anonymous read/write via RLS policies (adjust to your security needs).
alter table public.game_stats enable row level security;

create policy "Allow anon read game_stats"
  on public.game_stats for select
  using (true);

create policy "Allow anon upsert game_stats"
  on public.game_stats for insert
  with check (true);

create policy "Allow anon update game_stats"
  on public.game_stats for update
  using (true);
