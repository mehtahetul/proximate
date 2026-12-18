# Proximate — Feature Status

_Last updated: Day 13 (18 Dec 2026). Live at `https://proximate-hetul.duckdns.org`. Day 13 code checked against `github.com/mehtahetul/proximate`; deployment checks run and confirmed by Hetul._

Proximate is a proximity-based professional discovery app built as a deep-learning
project targeting 14 core backend/system-design concepts. Stack: Go, Gin, GORM,
PostgreSQL + PostGIS, Redis (`go-redis/v9`), JWT (`golang-jwt`), `godotenv`,
`golang-migrate`, `coder/websocket`. Deployed on one AWS Lightsail server running Docker
Compose, behind Caddy (HTTPS).

---

## ✅ Completed Features (Days 1–13)

### 1. Project Scaffold & Environment (Day 1)
- Go module + Gin server bootstrapped on Mac M1; PostgreSQL and Redis via Homebrew.
- `GET /health` liveness check. Repo pushed to GitHub.

### 2. Core Schema, PostGIS & Auth Endpoints (Day 2)
- PostGIS enabled; `users` table with UUID primary keys (`gen_random_uuid()`); GORM as ORM.
- `POST /auth/register`, `POST /auth/login`, passwords hashed with **bcrypt**.
- Login returns the same `"invalid credentials"` error for unknown email and wrong
  password, so it doesn't leak which one failed.

### 3. JWT Middleware, Location & Nearby Search, Refresh Tokens (Day 3)
- **`RequireAuth`** validates `Authorization: Bearer <token>`, enforces HMAC signing
  (blocks the **`alg:none` attack**), and puts `user_id` on the Gin context.
- Public (`/auth/*`) vs protected route groups.
- `PUT /location`, `GET /nearby` via PostGIS `ST_DWithin` + `ST_Distance`.
- Access token: 15-min HS256 JWT. Refresh token: random 64-char hex (not a JWT),
  stored server-side with 7-day expiry, revocable. `POST /auth/refresh`, `POST /auth/logout`.

### 4. Redis Caching & Rate Limiting (Day 4)
- Cache-aside on `/nearby`: key `nearby:<userID>:<lat>:<lng>:<radius>` (lat/lng rounded
  to 4 dp), 30 s TTL, `X-Cache: HIT/MISS` header.
- Fixed Window rate limiting via Redis `INCR` + `EXPIRE` (made atomic on Day 11), keyed by user ID or client IP.
  `/auth/*` 10/min (split up on Day 13), `/location` and `/nearby` 30/min. **Fail-open** if Redis is down.

### 5. User Profile API (Day 5)
- Separate `profiles` table, one-to-one with `users` (UNIQUE FK, `ON DELETE CASCADE`):
  auth data and identity data change for different reasons.
- Strict REST: `POST /profile` create-only (409 if exists), `PUT /profile` partial update
  via pointer fields, `GET /profile/me`, `GET /profile/:id`.
- `/nearby` uses `INNER JOIN profiles`: no profile → not discoverable.
- Lesson: GORM infers `LinkedInURL` → `linked_in_url`; hand-written SQL uses
  `linkedin_url`. Always add explicit `gorm:"column:..."` tags. (Bit us again on Day 9.)

### 6. Cursor-Based Pagination on `/nearby` (Day 6)
- Opaque base64 cursor of `(distance_metres, user_id)`; `user_id` breaks distance ties.
- Cache stores the **full unpaginated list**; pages are sliced in Go so every page in a
  30 s window comes from one consistent snapshot.
- Response: `{ users, count, next_cursor, has_more }`; limit default 20, max 50.
- Caught a nil-vs-empty bug: `GetNearby` returns `(value, found)` so "zero results" isn't
  mistaken for a cache miss.

### 7. Location Fuzzing / Privacy Layer (Day 7)
- Five-tier distance buckets (Very Close / Short Walk / Nearby / Within 1 km / Over 1 km)
  to defeat **trilateration**.
- Two structs: `models.NearbyUser` (exact distance, used for cache/sort/cursor) and
  `NearbyUserResponse` (bucket only). Bucketing happens only at the response boundary.

### 8. Schema Cleanup & Versioned Migrations (Day 8)
- **golang-migrate** with numbered up/down files (`000001`–`000003`), embedded into the
  binary via `embed.FS` and applied automatically at startup.
- Replaced separate latitude/longitude columns with one **GIST-indexed
  `location GEOGRAPHY(POINT, 4326)`** column, fixing the schema/code mismatch.
- `(distance, id)` tiebreak moved into the SQL `ORDER BY`; skills scan fix.
- `SetTrustedProxies(nil)` so `ClientIP()` can't be spoofed via `X-Forwarded-For`
  (matters for IP-based rate limiting). Configurable since Day 13.
- `scripts/seed.sql`: 9 test users covering edge cases (identical location for tiebreak,
  no profile, invisible, far away, no location). Password for all: `password123`.

### 9. Connection State Machine (Day 9)
- **Table `connections`** (migration `000004`): one row per *pair*, IDs stored
  smallest-first (`user_low_id < user_high_id` CHECK + UNIQUE pair), so A→B and B→A are
  the same row. Columns: `status`, `actor_id` (who made the last move),
  `declined_by`/`declined_at`, `version`.
- **States:** `PENDING`, `ACCEPTED`, `DECLINED`, `CANCELLED`, `REMOVED`, `BLOCKED`.
- **Rules live in a pure package** (`internal/connection`, `Next(state, actor, action, now)`)
  with no DB/HTTP code, covered by **table-driven unit tests** (first tests in the project).
- **Product decisions:**
  - **Silent decline:** the sender keeps seeing `pending_outgoing`; the decliner sees nothing.
  - **3-day cooldown** after a decline. It survives cancel + re-send: inside the cooldown a
    new request is recorded as declined immediately and never reaches the receiver.
  - **Mutual requests auto-accept** (B requests A while A's request to B is pending).
  - **Blocking** from any state, by either person; hides both people from each other in
    `/nearby`, `/profile/:id` and connection actions, always as a plain **404** so the
    blocked person can't tell. Only the blocker can unblock (→ `REMOVED`).
  - **LinkedIn URL visible only to connections** (in `/nearby` and `/profile/:id`).
- **Viewer-relative statuses** returned to clients: `none`, `pending_outgoing`,
  `pending_incoming`, `connected`, `blocked` (blocker only). Raw DB statuses never leak.
- **Concurrency:** optimistic locking. `UPDATE ... WHERE id = ? AND version = ?` bumps the
  version; zero rows updated → 409 "changed at the same moment". First insert uses
  `ON CONFLICT DO NOTHING` on the pair. Verified: two simultaneous accepts → one 200, one 409.
- **Cache invalidation:** every transition deletes both users' `/nearby` cache entries using
  Redis `SCAN` (not `KEYS`, which blocks Redis).
- `/nearby` query now uses named parameters, `LEFT JOIN connections` with `LEAST/GREATEST`,
  excludes blocked pairs, and returns `is_connected`.
- **Bug found and fixed:** `NearbyUser.LinkedInURL` was missing its
  `gorm:"column:linkedin_url"` tag since Day 5, so `/nearby` never actually returned LinkedIn URLs.
- **Gotcha:** GORM named params end only at space/comma/bracket/newline, so `@me::uuid`
  breaks — use `CAST(@me AS uuid)`.

### 10. Real-Time 1:1 Chat over WebSockets (Day 10)
- **Table `messages`** (migration `000005`), linked to the pair's existing `connections`
  row, so there is no separate conversations table. `id` is an increasing `BIGINT`:
  display order now, pagination cursor on Day 11.
- **Socket auth:** `GET /ws`, then the access token as the **first message** within 10 s.
  Browsers can't set headers on a WebSocket, and a token in the URL would land in logs.
  Token checks live in `internal/auth`, shared with `RequireAuth`.
- **Client sends:** `{type:"auth", token}`, `{type:"send", to, client_id, body}`.
  **Server sends:** `ready`, `sent`, `message`, `error`.
- **Close codes:** `4001` bad or missing token, `4002` token expired (refresh and
  reconnect), `4003` device too slow (reconnect and reload history).
- **Hub** (`internal/chat`): in-memory map of user → open sockets, guarded by a mutex.
  Delivers to all of the recipient's devices and the sender's other devices.
- **Slow devices:** delivery never waits. A device that falls 64 events behind is disconnected.
- **Send flow:** check connected → save → deliver. "Sent" means stored in Postgres.
- **Idempotent sends:** UNIQUE `(sender_id, client_id)`. A retry returns the original
  message and isn't delivered again.
- **Concurrency:** saving a message takes `SELECT ... FOR UPDATE` on the pair's
  connection row, so a block or removal happens fully before or fully after it, and IDs
  within a chat commit in order.
- **Product decisions:**
  - Text only, 2,000 characters max. Connections only.
  - Sender sees "sent" only, no "delivered".
  - Removing a connection keeps the history but stops new messages.
  - **Blocking permanently deletes the chat**, in the same transaction as the block. The
    blocked person gets no live signal; their next send returns "user not found".
- The who-may-message rule is a pure function (`connection.CanMessage`) with table-driven
  tests; the hub is tested with `-race`.
- `go run ./scripts/chat hetul123 bob123`: terminal chat client for testing seeded users.
- **Limitation:** the hub is per process, so this works on one server only. Several servers
  would need Redis pub/sub (cut from scope; interview answer).

### 11. Chat History, Read Receipts, Chat List & Message Limits (Day 11)
- **History:** `GET /chats/:userId/messages?cursor=`, newest first, 30 per page. The cursor
  is just the message ID: IDs are unique and increasing, so there is no tiebreak and new
  messages can't shift older pages. One extra row is fetched to work out `has_more`.
  Returns `connected` and `their_read_up_to` too.
- **Read markers** (migration `000006`): `low_read_id` and `high_read_id` on the pair's
  `connections` row, one number per person.
  - Client sends `{type:"read", with, up_to}`. The other person's devices and the
    reader's own other devices get `{type:"read", with, user_id, up_to}` live.
  - One conditional `UPDATE`: the marker only moves forward, and can't pass the newest
    real message.
  - Markers freeze when a connection is removed. A read that changes nothing gets no
    reply, so it can't reveal a block or removal.
- **Chat list:** `GET /chats`, most recent first, with last message and unread count
  (stops at 100, shown as "99+"). Includes removed people with `connected: false` and
  0 unread. Uses `LATERAL` joins to get each chat's last message from the index.
- **Message limits:** 60 sends/min and 120 read updates/min per user, across all devices.
  Counting lives in `internal/ratelimit`, shared by the HTTP middleware and the socket.
- **Bug found and fixed:** since Day 4 the limiter ran `INCR` and `EXPIRE` separately. A
  crash between them would leave a counter that never reset, locking that person out.
  Both now run in one Redis transaction, with `EXPIRE NX`.
- **Product decisions:** read receipts are visible and live, with no off switch. Removed
  people stay in the chat list.
- Test client gained `/read`, `/chats`, `/history` and `/history <cursor>`.

### 12. Cleanup Worker, Structured Logs, Visibility & Graceful Shutdown (Day 12)
- **24-hour location rule** (migration `000007`): new `users.location_updated_at`. `/nearby`
  ignores anyone whose last `PUT /location` is over 24 hours old. A CHECK constraint keeps
  `location` and its time both set or both empty, so no location can escape expiry.
- **Cleanup worker** (`internal/worker`): a goroutine that runs at startup and every
  10 minutes. Deletes expired refresh tokens and **erases** locations over 24 hours old.
  The query enforces the cutoff exactly; the worker only removes the data.
- **Structured JSON logs** (`slog`): one line per request with request ID, method, route
  pattern, status, duration and user ID. The ID is also returned as `X-Request-ID`.
  IP addresses are logged for `/auth/*` only. Successful `/health` calls are not logged.
- **Real causes for every 500:** `serverError(c, message, err)` sends the client a safe
  message and puts the real error on the request's log line.
- **Privacy leaks found and fixed:** Gin's default logger printed `/nearby?lat=..&lng=..`
  (exact positions), and GORM's printed failed queries with emails and refresh tokens
  filled in. Both are replaced. A test checks that coordinates never reach the logs.
- **Bug found and fixed:** login, refresh, register and profile lookups treated *any*
  database error as "invalid credentials", "invalid refresh token", "already registered"
  or "not found". An outage now returns 500. Logout reports a failed delete.
- **Visibility:** `GET/PUT /visibility`. Hidden people don't appear in `/nearby` and can't
  use it (403), so nobody can watch unseen. Connections, chats and profile links still work.
  Checked before the cache, so it applies to the hidden person at once; others may see
  them for up to 30 s.
- **Graceful shutdown** on Ctrl+C or SIGTERM: finish running requests, close chat sockets
  with code `1001`, stop the worker, all within 10 seconds.
- **Testing note:** seeded locations also expire, so re-run `scripts/seed.sql` before testing
  `/nearby` on a later day.

### 13. Docker, HTTPS & Cloud Deployment (Day 13)
- **Checked settings** (`internal/config`): `.env` is now optional, since containers get their
  settings from the environment. All missing settings are reported at once. New optional
  settings: `PORT`, `TRUSTED_PROXIES`, `DB_SSLMODE`.
- **Security hole closed:** nothing checked `JWT_SECRET`, so an empty one would have let anyone
  sign a token for any user. The server now refuses to start with fewer than 32 characters.
- **Login limits:** the shared 10/min per IP on `/auth/*` could lock out a whole campus on one
  address. Login is now 10/min per **email + IP** (hashed, so no emails in Redis) plus 100/min
  per IP. Limiting by email alone would let a stranger lock someone out. Trade-off: an
  attacker with many IPs gets more guesses at one account.
- **Docker Compose**, four containers: Caddy, the app, Postgres 17 + PostGIS, Redis. Only Caddy
  is reachable from outside.
  - The app image is built in two stages: compile with Go, then copy the binary into a small
    Alpine image that runs as a non-root user.
  - The PostGIS image is our own, so one file works on both ARM and Intel.
  - The database health check uses TCP, because first-time setup answers on the local socket
    before Postgres is really ready.
  - The app gets 15 s to stop. Docker's default of 10 s equals our own shutdown limit and
    could kill it mid-shutdown.
- **Caddy** gets and renews the HTTPS certificate and redirects HTTP to HTTPS. Request details
  are removed from its logs, because it logs failed requests with the full URL and
  `/nearby` has coordinates in its URL.
- **Real client IPs:** the app believes `X-Forwarded-For` only from the Compose network
  (`172.30.0.0/24`), and Caddy overwrites any value a client sends.
- **Hosting:** AWS Lightsail, 2 GB RAM, Ubuntu 24.04, static IP, 2 GB swap, free DuckDNS name.
  Region is Sydney, because AWS assigns it to new Indian accounts.
- **Checked live:** HTTPS works, only ports 80 and 443 answer (plus 22 for SSH), a forged
  `X-Forwarded-For` is ignored, and the app comes back by itself after a reboot.
- **Run locally:** `docker compose up -d --build`, then `http://localhost:8080`. Docker has its
  own database, separate from Homebrew's.
- **Deploy a new version** (on the server): `cd ~/proximate && git pull && docker compose up -d --build`
- **Never on the server:** `scripts/seed.sql` (deletes every user and adds public passwords) or
  `docker compose down -v` (deletes the database).

---

## 📋 Full Current API Surface

| Method | Path | Auth | Rate Limit | Notes |
|---|---|---|---|---|
| GET | `/health` | No | — | Liveness check |
| POST | `/auth/register` | No | 30/min (IP) | Returns access + refresh token |
| POST | `/auth/login` | No | 10/min (email + IP) and 100/min (IP) | Returns access + refresh token |
| POST | `/auth/refresh` | No (token in body) | 300/min (IP, shared with logout) | New access token |
| POST | `/auth/logout` | No (token in body) | 300/min (IP, shared with refresh) | Deletes refresh token |
| PUT | `/location` | Yes | 30/min | Updates location |
| GET | `/nearby` | Yes | 30/min | Paginated, cached, bucketed; hides blocked and locations over 24 h old; 403 if you are hidden; `is_connected`; LinkedIn for connections only |
| GET | `/visibility` | Yes | — | `{visible}` |
| PUT | `/visibility` | Yes | — | `{visible: true/false}` |
| POST | `/profile` | Yes | — | Create-only, 409 if exists |
| PUT | `/profile` | Yes | — | Partial update |
| GET | `/profile/me` | Yes | — | Own profile |
| GET | `/profile/:id` | Yes | — | 404 if blocked either way; LinkedIn for connections only |
| GET | `/connections?status=` | Yes | — | `connected` (default), `incoming`, `outgoing`, `blocked`; max 100 |
| GET | `/connections/:userId` | Yes | — | Viewer-relative status |
| POST | `/connections/:userId` | Yes | 20/min | Send request (auto-accepts if they already asked you) |
| POST | `/connections/:userId/accept` | Yes | — | Receiver only |
| POST | `/connections/:userId/decline` | Yes | — | Receiver only, silent |
| POST | `/connections/:userId/cancel` | Yes | — | Sender only |
| DELETE | `/connections/:userId` | Yes | — | Remove a connection |
| POST | `/connections/:userId/block` | Yes | — | Block; permanently deletes the chat |
| DELETE | `/connections/:userId/block` | Yes | — | Unblock (blocker only) |
| GET | `/chats` | Yes | — | Chat list with last message and unread count; max 100 |
| GET | `/chats/:userId/messages?cursor=` | Yes | — | History, 30 per page; 404 if they blocked you |
| GET | `/ws` | Token as first message | 60 sends/min, 120 reads/min | WebSocket chat and read receipts |

---

## 🧠 Concept Coverage

- ✅ Geospatial systems · ✅ JWT auth · ✅ Redis caching · ✅ Rate limiting
- ✅ Normalized DB design · ✅ Cursor-based pagination · ✅ Privacy by design
- ✅ **Connection state machine** (Day 9; plus optimistic locking and cache invalidation)
- ✅ **WebSocket real-time** (Day 10; plus idempotent sends and row locking)
- ✅ **Async background jobs** (Day 12) · ✅ **Observability basics** (Day 12)
- ✅ **Containerized cloud deployment** (Day 13; plus HTTPS and trusted proxies)

---

## 🚧 Remaining Plan (agreed 14 Dec 2026: 2–2.5 h/day, finish within 10 days)

| Day | Work | Status |
|---|---|---|
| 9 | Connection state machine + blocking + LinkedIn gating | ✅ Done |
| 10 | WebSocket hub, authenticated socket, saving and sending 1:1 messages (connections only, text only) | ✅ Done |
| 11 | Chat history pagination, live read receipts, chat list with unread counts, message rate limit | ✅ Done |
| 12 | Cleanup worker, 24-hour location rule, structured logs, request IDs, visibility switch, graceful shutdown | ✅ Done |
| 13 | Docker Compose, checked settings, new login limits, AWS Lightsail, domain and HTTPS | ✅ Done |
| 14–15 | Minimal frontend (login, nearby, connections, chat) in plain HTML/CSS/JS | Next |
| 16 | Google OAuth | — |
| 17 | README, architecture diagram, updated resume bullets | — |

**Cut (14 Dec 2026):** email verification, S3 photo uploads, Prometheus/Grafana, typing
indicators, online/offline presence, group chat, multi-server chat via Redis pub/sub
(to be explained in interviews as the scaling answer, not built).

**Kept:** Google OAuth (Day 16).

**Hosting decision (18 Dec 2026, replaces Azure):** AWS Lightsail on the AWS free plan. $12/month,
about $72 of the $100 credit over six months. Lightsail over EC2 for its flat price on a
single server. Everything runs in Docker Compose, so it can move to another host.

**⚠️ Deadline:** the AWS free plan ends around **18 June 2027**. AWS then closes the account and
the app goes offline. By 1 June, upgrade to the paid plan or move to another host.

**Not done yet:** there are no database backups. Add them before real users join.

**Known, not fixed:** login answers faster for an unknown email than for a wrong password
(no bcrypt check), so timing can reveal whether an email is registered.

---

## 🛠️ Key Engineering Principles Established

1. **Struct separation over field tags** when cached/internal data and API data diverge.
2. **Cache the full result set, paginate in application code** for live ordered lists.
3. **`INNER JOIN` as an implicit business rule** (must have a profile to be discoverable).
4. **Explicit GORM column tags** for every compound field name on any struct that scans
   hand-written SQL, including read-only DTOs like `NearbyUser`.
5. **No hot-reload in Go** — restart after every change.
6. **Fail-open on Redis downtime** (stricter production choice: fail closed on auth limits).
7. **Privacy decisions at the response boundary only** (distance buckets, LinkedIn gating).
8. **Keep business rules pure** (no DB/HTTP) so they can be unit-tested in isolation.
9. **Optimistic locking with a version column** for state transitions that can race.
10. **Uniform 404s for blocked and non-existent users**, so privacy features can't be probed.
11. **`SCAN`, never `KEYS`,** for pattern-based Redis deletes.
12. **Save first, then deliver.** Never tell a client something happened before it is stored.
13. **Optimistic locking when a clash should fail; row locks when a clash should wait.**
14. **One slow client must never hold up the others.**
15. **Pick the simplest cursor the ordering allows.** A unique, increasing ID needs no tiebreak.
16. **Put "only move forward" rules inside the `UPDATE` itself,** not in a read followed by a write.
17. **Redis commands that must both happen go in one transaction.**
18. **Enforce time rules in the query; use the worker only to remove data.** A late worker must never change behaviour.
19. **Logs are a place data leaks.** Log route patterns, never URLs, and never query values.
20. **Only "not found" means not found.** Any other database error is a 500, logged with its cause.
21. **Refuse to start with unsafe settings.** A missing secret should stop the server, not weaken it quietly.
22. **Trust forwarded IPs only from your own proxy.** Trust everyone and limits can be dodged; trust no one and all users share one.
23. **Expose one container.** Everything else stays on the private network.
