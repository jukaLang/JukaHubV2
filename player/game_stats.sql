-- Tables for game stats (play count), shared game descriptions and shared game
-- reviews. A shared description is a game_stats row whose game is
-- 'description:' plus the game_reviews game key, with the text in description
-- (player/game_descriptions.go); the existing policies below already allow
-- every user to read and edit it.
-- Run this in the Supabase SQL editor. Every statement is safe to run again.

create table if not exists public.game_stats (
  game text primary key,
  rating integer,
  description text,
  device_compat text,
  plays integer not null default 0,
  last_play timestamptz,
  updated_at timestamptz not null default now()
);

-- One review per Jukahub user and game. user_id is an anonymous id the device
-- makes once for itself (no account). A row may hold only stars, only text, or
-- both.
create table if not exists public.game_reviews (
  game_key text not null,
  user_id text not null,
  system text not null default '',
  game text not null default '',
  rating integer check (rating is null or (rating >= 1 and rating <= 5)),
  review text not null default '',
  updated_at timestamptz not null default now(),
  primary key (game_key, user_id)
);

create index if not exists game_reviews_game_key_idx
  on public.game_reviews (game_key, updated_at desc);

alter table public.game_stats enable row level security;
alter table public.game_reviews enable row level security;

drop policy if exists "Allow anon read game_stats" on public.game_stats;
create policy "Allow anon read game_stats"
  on public.game_stats for select
  using (true);

drop policy if exists "Allow anon upsert game_stats" on public.game_stats;
create policy "Allow anon upsert game_stats"
  on public.game_stats for insert
  with check (true);

drop policy if exists "Allow anon update game_stats" on public.game_stats;
create policy "Allow anon update game_stats"
  on public.game_stats for update
  using (true);

drop policy if exists "Allow anon read game_reviews" on public.game_reviews;
create policy "Allow anon read game_reviews"
  on public.game_reviews for select
  using (true);

drop policy if exists "Allow anon insert game_reviews" on public.game_reviews;
create policy "Allow anon insert game_reviews"
  on public.game_reviews for insert
  with check (true);

drop policy if exists "Allow anon update game_reviews" on public.game_reviews;
create policy "Allow anon update game_reviews"
  on public.game_reviews for update
  using (true)
  with check (true);

drop policy if exists "Allow anon delete game_reviews" on public.game_reviews;
create policy "Allow anon delete game_reviews"
  on public.game_reviews for delete
  using (true);

-- The average of the stars each user gave, and how many users gave stars or
-- wrote a review. This is the rating the game page shows.
create or replace view public.game_rating_summary
  with (security_invoker = true) as
select game_key,
       round(avg(rating)::numeric, 2) as avg_rating,
       count(rating) as rating_count,
       count(*) filter (where review <> '') as review_count
from public.game_reviews
group by game_key;

grant select on public.game_rating_summary to anon;
