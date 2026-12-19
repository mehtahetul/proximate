# Proximate — Feature Status

_Last updated: Day 7 (verified against `github.com/mehtahetul/proximate` on 2026-08-19)_

Proximate is a proximity-based professional discovery app built as a deep-learning
project targeting 14 core backend/system-design concepts. Stack: Go, Gin, GORM,
PostgreSQL + PostGIS, Redis (`go-redis/v9`), JWT (`golang-jwt`), `godotenv`.
Deployment target: Railway.

---

## ✅ Completed Features (Days 1–7)

### 1. Project Scaffold & Environment (Day 1)
- Go module + Gin server bootstrapped on Mac M1.
- PostgreSQL and Redis installed and connected via Homebrew.
- `GET /health` endpoint for basic liveness check.
- Repo pushed to GitHub.

### 2. Core Schema, PostGIS & Auth Endpoints (Day 2)
- PostGIS extension enabled.
- `users` table with UUID primary keys (`gen_random_uuid()`).
- GORM wired up as ORM layer.
- `POST /auth/register`, `POST /auth/login` implemented.
- Passwords hashed with **bcrypt** (`bcrypt.DefaultCost`) — never stored in plaintext.
- Login intentionally returns the same `"invalid credentials"` error whether the
  email doesn't exist or the password is wrong, to avoid leaking which one failed.

### 3. JWT Middleware, Location & Nearby Search, Refresh Tokens (Day 3)
- **`RequireAuth` middleware** (`internal/middleware/auth.go`):
  - Validates `Authorization: Bearer <token>` header.
  - Explicitly checks the JWT's signing method is HMAC, blocking the classic
    **`alg:none` attack** where an attacker submits an unsigned token.
  - Injects `user_id` into the Gin context (`c.Set("user_id", ...)`) for
    downstream handlers.
- Routes split into a **public group** (`/auth/*`) and a **protected group**
  (everything else) using `RequireAuth` middleware on the group.
- **`PUT /location`** — updates a user's `latitude`/`longitude`.
- **`GET /nearby`** — returns nearby users using PostGIS `ST_DWithin` (radius
  filter) and `ST_Distance` (ordering by distance), computed on the fly via
  `ST_MakePoint(longitude, latitude)::geography`.
- **Refresh token system**:
  - Access token (JWT): 15-minute expiry, signed HS256, `sub` claim = user ID.
  - Refresh token: a cryptographically random 64-character hex string (32
    random bytes, **not** a JWT), stored server-side in a `refresh_tokens`
    table with a 7-day expiry, and revocable by deleting the row.
  - `POST /auth/refresh` — exchanges a valid, unexpired refresh token for a
    new access token.
  - `POST /auth/logout` — deletes the refresh token row, killing the session.

### 4. Redis Caching & Rate Limiting (Day 4)
- **Caching on `GET /nearby`**:
  - Cache key: `nearby:<userID>:<lat>:<lng>:<radius>`, with lat/lng rounded to
    4 decimal places (~11 m precision) so near-identical requests share a
    cache entry.
  - TTL: 30 seconds.
  - `X-Cache: HIT` / `X-Cache: MISS` response header for observability during
    testing.
- **Rate limiting** (`internal/middleware/ratelimit.go`), Fixed Window
  algorithm via Redis `INCR` + `EXPIRE`:
  - Key: `ratelimit:<endpoint>:<userID or client IP>`.
  - `/auth/*` routes: 10 requests/minute.
  - `/location` and `/nearby`: 30 requests/minute.
  - Falls back to client IP for unauthenticated requests (e.g. `/auth/*`,
    where there's no `user_id` yet).
  - **Fail-open**: if Redis is unreachable, `Incr` errors out and the request
    is let through rather than blocked — a deliberate availability-over-strictness
    choice, including on the auth routes. (Noted as a place where a production
    system would likely fail closed instead, especially for auth.)

### 5. User Profile API (Day 5)
- New **`profiles` table**, one-to-one with `users` via a `UNIQUE` foreign key
  (`user_id → users.id`, `ON DELETE CASCADE`).
  - **Why a separate table instead of more columns on `users`**: auth data
    (email, password) and identity/presentation data (name, bio, skills,
    headline) change for different reasons and at different rates. Keeping
    them separate is a normalization decision, not just tidiness.
  - `Name`, `Bio`, `Skills` were fully removed from the `User` model/table and
    moved into `Profile`.
- Profile fields: `Name`, `Headline`, `CompanyName`, `Bio`, `Skills`
  (`text[]`), `LinkedInURL`, `ProfilePhotoURL` (plain URL string — no S3/file
  upload yet).
- **Strict REST semantics**:
  - `POST /profile` — create only. Returns `409 Conflict` if a profile
    already exists for that user.
  - `PUT /profile` — partial update via **pointer fields** (`*string`,
    `*[]string`) in the request DTO, so the handler can distinguish "field
    not sent" (`nil`) from "field explicitly sent as empty string" (`&""`).
    Only fields that were actually sent get written.
  - `GET /profile/me` — fetch the authenticated user's own profile.
  - `GET /profile/:id` — fetch another user's profile by user ID.
- **Privacy stance for now**: any authenticated user can view any full
  profile via `GET /profile/:id`. Field-level privacy is deferred until a
  connection/trust model exists (not built yet).
- **`/nearby` rewritten** to `INNER JOIN users u ON profiles p`. This has a
  side effect used deliberately as a feature: a user with no profile row is
  automatically excluded from discovery results, with no extra `WHERE`
  clause needed — the join itself gates discoverability.
- No rate limiting added on profile routes (low expected call frequency).
- **Bug lesson learned**: GORM's automatic snake_case inference for Go field
  names is a landmine for compound names — e.g. `LinkedInURL` auto-infers to
  `linked_in_url`, but the hand-written SQL migration used `linkedin_url`.
  Fix: always add explicit `gorm:"column:..."` tags when the migration was
  hand-written rather than GORM-generated. Also re-confirmed: **Go has no
  hot-reload** — the server must be restarted after every code change before
  retesting, or you'll be debugging a stale binary.

### 6. Cursor-Based Pagination on `/nearby` (Day 6)
- **Opaque, base64-encoded cursor** encoding `(distance_metres, user_id)` as
  a compound sort key with `user_id` as a tiebreak for equal distances.
  - Chosen over raw/plain query params (e.g. `?offset=20`) specifically for
    portfolio and interview signal — this mirrors patterns used by Stripe,
    GitHub, and Twitter APIs, and avoids the classic offset-pagination bug
    where items shift between pages as the underlying data changes.
- **Caching strategy**: the cache still stores the **full unpaginated nearby
  list** under one key (same key pattern as Day 4), and pagination/slicing
  happens in Go application code after the list is fetched (from cache or DB).
  - **Why not cache per-page slices**: nearby results are a live, constantly
    updating ordered list (people move). Caching individual page slices would
    reintroduce the exact skip/duplicate consistency bug that cursors exist
    to prevent, just relocated to the cache layer instead of the DB layer.
    One cache key per `(user, location, radius)` means every page requested
    within the same 30-second TTL window is sliced from one consistent
    snapshot.
- Linear scan is used to find the cursor's position in the in-memory list —
  acceptable because the full list is already fully materialized in memory
  (from one Redis read or one DB query), and realistic result-set sizes for
  a proximity feed don't justify a fancier data structure.
- Response shape: `{ users: [...], count, next_cursor, has_more }`. Page size
  defaults to 20, capped at 50 via `?limit=`.
- **Bug caught before it shipped**: a nil-slice vs. empty-slice ambiguity —
  a genuine "zero nearby users" result looks identical to a cache miss unless
  the cache lookup separately reports whether the key existed at all. Fixed
  by having `GetNearby` return a `(value, found bool)` pair instead of relying
  on an empty string/slice as a miss signal.

### 7. Location Fuzzing / Privacy Layer (Day 7)
- **Problem being solved**: exposing exact distance (or worse, exact
  coordinates) in the `/nearby` response lets a client run multiple queries
  from different points and **trilaterate** another user's precise location.
- **Solution**: a five-tier distance bucketing system
  (`models.BucketDistance`), applied **only at the final response-building
  step** — never in the DB query, cache, or sort/pagination logic:
  - `📍 Very Close (0–100 m)`
  - `🚶 Short Walk (100–250 m)`
  - `🚶‍♂️ Nearby (250–500 m)`
  - `🏙️ Within 1 km (500 m–1 km)`
  - `📡 Over 1 km (1 km+)`
- **Two-struct solution**, deliberately not solved with a single struct and a
  `json:"-"` tag:
  - `models.NearbyUser` — internal shape, used for DB scanning, Redis
    caching, sorting, and cursor pagination. Carries the **exact**
    `DistanceMetres float64`, because cursor pagination needs exact,
    stable ordering.
  - `NearbyUserResponse` (in `handlers/location.go`) — the client-facing
    shape. Same fields, but `DistanceBucket string` instead of an exact
    distance.
  - **Why not `json:"-"` on one shared struct**: that approach would have
    silently zeroed out the exact distance on cache hits (since the cached
    JSON blob is unmarshalled straight into the struct), breaking cursor
    pagination anytime results were served from cache instead of freshly
    queried.
  - Verified working on both the cache-miss (fresh DB query) and cache-hit
    (Redis-served) code paths.

---

## 📋 Full Current API Surface

*(Verified directly against the current repo, not from memory.)*

| Method | Path | Auth | Rate Limit | Notes |
|---|---|---|---|---|
| GET | `/health` | No | — | Liveness check |
| POST | `/auth/register` | No | 10/min (by IP) | Creates user, returns access + refresh token |
| POST | `/auth/login` | No | 10/min (by IP) | Returns access + refresh token |
| POST | `/auth/refresh` | No (refresh token in body) | 10/min (by IP) | Issues new access token |
| POST | `/auth/logout` | No (refresh token in body) | 10/min (by IP) | Deletes refresh token row |
| PUT | `/location` | Yes | 30/min | Updates lat/lng |
| GET | `/nearby` | Yes | 30/min | Paginated, cached, bucketed-distance nearby search |
| POST | `/profile` | Yes | None | Create-only, 409 if exists |
| PUT | `/profile` | Yes | None | Partial update via pointer-field DTO |
| GET | `/profile/me` | Yes | None | Fetch own profile |
| GET | `/profile/:id` | Yes | None | Fetch another user's profile by user ID |

**`GET /nearby` query params**: `lat`, `lng` (required), `radius` (default
500 m, capped at 50,000 m), `limit` (default 20, capped at 50), `cursor`
(opaque, from a previous response's `next_cursor`).

**Note on discoverability**: `/nearby` only returns users where
`is_visible = true` on the `users` table, excludes the requesting user, and
requires the user to have both a location set and a `profiles` row (via the
`INNER JOIN`).

---

## 🧠 Concept Coverage So Far

Of the 14 target concepts, these have been touched:

- ✅ Geospatial systems (PostGIS `ST_DWithin`, `ST_Distance`, `ST_MakePoint`)
- ✅ JWT auth (access + refresh token pattern, `alg:none` mitigation)
- ✅ Redis caching (cache-aside pattern on `/nearby`)
- ✅ Rate limiting (Fixed Window via Redis `INCR`/`EXPIRE`)
- ✅ Normalized DB design (auth vs. profile table split)
- ✅ Cursor-based pagination (opaque compound cursor)
- ✅ Privacy by design (distance bucketing to prevent trilateration)

Not yet touched:

- ⬜ WebSocket real-time
- ⬜ Connection state machine
- ⬜ Async background jobs
- ⬜ Observability basics
- ⬜ Containerized cloud deployment

---

## 🚧 Remaining Work

| Days | Feature | Status |
|---|---|---|
| 8–9 | WebSockets (real-time layer) | Not started |
| 10–11 | Connection state machine | Not started |
| 12 | Async background jobs | Not started |
| 13 | Observability basics | Not started |
| 14 | Docker + Railway deployment | Not started (Docker deliberately deferred until this phase) |
| 15–19 | Frontend — plain HTML/CSS/vanilla JS | Not started |

**Explicitly scoped out / deferred:**
- **Google OAuth** — deferred until the frontend exists (needs a redirect flow to build against).
- **Email verification** — scoped out entirely; adds an external dependency (email provider) without teaching a new core backend concept.
- **Field-level profile privacy** (e.g. hiding LinkedIn URL from non-connections) — deferred until the connection/trust model (Days 10–11) exists.
- **Profile photo storage via S3** — currently just a plain URL string field; no actual file upload/storage implemented.

**Open item carried from Day 7 (unresolved):**
- `charlie123@test.com` does not appear in `/nearby` results. Suspected cause:
  missing `profiles` row for that user, which would silently exclude them via
  the `INNER JOIN` in `FindNearby` — consistent with how that join is
  designed to work. Not yet confirmed with a direct DB query.

---

## 🛠️ Key Engineering Principles Established

These are patterns established during Days 1–7 that should carry forward:

1. **Struct separation over field tags** when cached/internal data and
   API-response data need to diverge in shape (e.g. exact distance vs.
   bucketed label). A `json:"-"` tag on a shared struct silently corrupts
   data read back from cache; two distinct structs don't.
2. **Cache the full result set, paginate in application code** — for any
   live-updating ordered list, caching per-page slices reintroduces
   consistency bugs that cursor pagination is meant to solve.
3. **`INNER JOIN` as an implicit business rule** — a join can enforce a
   business constraint (e.g. "must have a profile to be discoverable")
   without an explicit `WHERE` clause.
4. **Explicit GORM column tags for hand-written migrations** — never trust
   GORM's snake_case auto-inference for compound field names when the schema
   was written by hand in SQL rather than generated by GORM.
5. **No hot-reload in Go** — always restart the server after any code change
   before retesting.
6. **Fail-open on Redis downtime** (caching and rate limiting, including
   auth routes) — current choice favors availability; a stricter production
   setup would likely fail closed on auth-related rate limits specifically.
7. **Privacy bucketing at the response boundary only** — never bucket in the
   DB query, cache, or sort logic; only at the last step before sending JSON
   to the client, so internal precision (needed for pagination/sorting) is
   preserved.

---

*Generated by pulling and reading the actual source from
`github.com/mehtahetul/proximate` (routes, handlers, models, middleware,
cache, pagination, repository, and migration files) rather than from memory
alone.*
