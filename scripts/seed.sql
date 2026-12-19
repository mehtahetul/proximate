-- Local test data. NEVER run against production.
-- Every user's password is: password123
-- Run AFTER the server has started once (so migrations have created the tables):
--   psql -d proximate_db -f scripts/seed.sql

BEGIN;

TRUNCATE users CASCADE;  -- wipes users + their profiles + refresh tokens

INSERT INTO users (email, password, location, location_updated_at, is_visible) VALUES
  -- Bob and Charlie Lee share an IDENTICAL point on purpose: equal distance
  -- from any searcher, so they exercise the (distance, id) cursor tiebreak.
  ('bob123@test.com',     '$2a$10$WiSjjL.1HMzv/JhNjpXIMO.jGHxlPgxNelxOTDAeVE2APh7qrkPAu', ST_SetSRID(ST_MakePoint(77.5950, 12.9720), 4326)::geography, NOW(), true),
  ('charlie123@test.com', '$2a$10$WiSjjL.1HMzv/JhNjpXIMO.jGHxlPgxNelxOTDAeVE2APh7qrkPAu', ST_SetSRID(ST_MakePoint(77.5950, 12.9720), 4326)::geography, NOW(), true),
  ('hetul123@test.com',   '$2a$10$WiSjjL.1HMzv/JhNjpXIMO.jGHxlPgxNelxOTDAeVE2APh7qrkPAu', ST_SetSRID(ST_MakePoint(77.5946, 12.9716), 4326)::geography, NOW(), true),
  ('evan@test.com',       '$2a$10$WiSjjL.1HMzv/JhNjpXIMO.jGHxlPgxNelxOTDAeVE2APh7qrkPAu', ST_SetSRID(ST_MakePoint(77.5955, 12.9725), 4326)::geography, NOW(), true),
  ('dana@test.com',       '$2a$10$WiSjjL.1HMzv/JhNjpXIMO.jGHxlPgxNelxOTDAeVE2APh7qrkPAu', ST_SetSRID(ST_MakePoint(77.5940, 12.9710), 4326)::geography, NOW(), true),
  -- Should NEVER appear in /nearby, each for a different reason:
  ('charlie@test.com',    '$2a$10$WiSjjL.1HMzv/JhNjpXIMO.jGHxlPgxNelxOTDAeVE2APh7qrkPAu', ST_SetSRID(ST_MakePoint(77.5948, 12.9718), 4326)::geography, NOW(), true),   -- no profile
  ('ghost@test.com',      '$2a$10$WiSjjL.1HMzv/JhNjpXIMO.jGHxlPgxNelxOTDAeVE2APh7qrkPAu', ST_SetSRID(ST_MakePoint(77.5947, 12.9717), 4326)::geography, NOW(), false),  -- is_visible = false
  ('raj@test.com',        '$2a$10$WiSjjL.1HMzv/JhNjpXIMO.jGHxlPgxNelxOTDAeVE2APh7qrkPAu', ST_SetSRID(ST_MakePoint(72.5812, 23.0328), 4326)::geography, NOW(), true),   -- in Ahmedabad, far outside radius
  ('nolocation@test.com', '$2a$10$WiSjjL.1HMzv/JhNjpXIMO.jGHxlPgxNelxOTDAeVE2APh7qrkPAu', NULL, NULL, true);                                                       -- never set a location

INSERT INTO profiles (user_id, name, headline, company_name, skills)
SELECT u.id, p.name, p.headline, p.company, p.skills
FROM (VALUES
  ('bob123@test.com',     'Bob Smith',   'Product Manager',          'Acme Corp',     ARRAY['roadmaps','sql']),
  ('charlie123@test.com', 'Charlie Lee', 'Backend Engineer',         'Initech',       ARRAY['go','postgres','redis']),
  ('hetul123@test.com',   'Hetul Mehta', 'Senior Backend Developer', 'Proximate Inc', ARRAY['go','postgis','system design']),
  ('evan@test.com',       'Evan Ross',   'DevOps Lead',              'Umbrella',      ARRAY['docker','kubernetes']),
  ('dana@test.com',       'Dana Kapoor', 'Data Scientist',           'Globex',        ARRAY['python','ml']),
  ('ghost@test.com',      'Ghost User',  'Hidden',                   'Nowhere',       ARRAY['stealth']),
  ('raj@test.com',        'Raj Patel',   'Frontend Engineer',        'Ahmedabad Labs',ARRAY['javascript','css']),
  ('nolocation@test.com', 'Nora Null',   'Designer',                 'Nomad Studio',  ARRAY['figma'])
) AS p(email, name, headline, company, skills)
JOIN users u ON u.email = p.email;

-- One person for each farther distance group. Same password as the others.
INSERT INTO users (email, password, location, location_updated_at)
SELECT v.email, me.password, ST_SetSRID(ST_MakePoint(v.lng, v.lat), 4326)::geography, NOW()
FROM users me, (VALUES
  ('meera@test.com', 77.595, 12.973),
  ('arjun@test.com', 77.596, 12.975),
  ('sana@test.com',  77.593, 12.979),
  ('kabir@test.com', 77.599, 12.999)
) AS v(email, lng, lat)
WHERE me.email = 'hetul123@test.com';

INSERT INTO profiles (user_id, name, headline, company_name, bio, skills, linkedin_url)
SELECT u.id, p.name, p.headline, p.company, p.bio, p.skills, p.linkedin
FROM (VALUES
  ('meera@test.com', 'Meera Iyer',  'M.Tech student',            'IIIT Bangalore', '', ARRAY['machine learning','python'], ''),
  ('arjun@test.com', 'Arjun Nair',  'Site Reliability Engineer', 'Hooli', 'Happy to talk about on-call, Linux and filter coffee.', ARRAY['linux','terraform'], 'https://www.linkedin.com/in/example'),
  ('sana@test.com',  'Sana Sheikh', 'Product Designer',          'Pied Piper',     '', ARRAY['figma','user research'], ''),
  ('kabir@test.com', 'Kabir Anand', 'Engineering Manager',       'Stark Labs',     '', ARRAY['hiring','java'], '')
) AS p(email, name, headline, company, bio, skills, linkedin)
JOIN users u ON u.email = p.email;

-- Meera has asked to connect with Hetul, and Arjun is already connected.
INSERT INTO connections (user_low_id, user_high_id, status, actor_id)
SELECT LEAST(me.id, u.id), GREATEST(me.id, u.id), s.status, u.id
FROM (VALUES ('meera@test.com', 'PENDING'), ('arjun@test.com', 'ACCEPTED')) AS s(email, status)
JOIN users u ON u.email = s.email
JOIN users me ON me.email = 'hetul123@test.com';

-- The app only ever saves rounded positions, so do the same here.
UPDATE users SET location = ST_SnapToGrid(location::geometry, 0.001)::geography WHERE location IS NOT NULL;

COMMIT;