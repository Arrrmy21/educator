# Implementation Plan

## Tasks

| ID | Title | Service/Language | Dependencies | Status |
|----|-------|-----------------|--------------|--------|
| 001 | Repo setup: AGENTS.md and CLAUDE.md | — | — | done |
| 002 | Walking skeleton | Core / Go | 001 | done |
| 003 | Database migrations setup | Core / Go | 002 | done |
| 004 | User registration + login + JWT | Core / Go | 003 | done |
| 005 | Refresh tokens + token lifecycle | Core / Go | 004 | done |
| 006 | JWT validation + claims injection | Gateway / Nginx | 005 | done |
| 007 | Content Service scaffolding | Content / Go | 002 | done |
| 008 | Course CRUD (admin) | Content / Go | 006, 007 | done |
| 009 | Lesson CRUD (admin) | Content / Go | 008 | done |
| 010 | Course listing + detail (student) | Content / Go | 009 | done |
| 011 | Enrollment | Content / Go | 010 | done |
| 012 | Kafka infrastructure | Infra | 002 | done |
| 013a | Cross-service events: enrollment + publish | Core + Content / Go | 011, 012 | done |
| 013b | Cross-service events: deletion + DLQ | Core + Content / Go | 013a | todo |
| 014 | Enrollment verification in gateway | Gateway / Nginx | 011 | done |
| 015 | Progress tracking | Core / Go | 006, 003 | todo |
| 016 | Course completion | Core / Go | 015, 013a | todo |
| 017 | Media Service scaffolding + MinIO | Media / Go | 006, 012 | todo |
| 018 | File upload | Media / Go | 017 | todo |
| 019a | HLS transcoding: ffmpeg + local | Media / Go | 018 | todo |
| 019b | HLS async pipeline: Kafka + MinIO | Media / Go | 019a | todo |
| 020 | HLS streaming + enrollment check | Media / Go | 019b, 014 | todo |
| 021 | Nginx response caching for media | Gateway / Nginx | 020 | todo |
| 022 | Observability stack | Infra | 002 | todo |
| 023a | Structured logging (slog) | All / Go | 002 | todo |
| 023b | Metrics + tracing + Grafana dashboard | All / Go | 022, 023a | todo |
| 024 | CI/CD pipeline | Infra | 002 | todo |
| 025 | Web UI scaffold + auth pages | Web / React | 006 | done |
| 026 | Web UI: catalog, enrollment, lessons | Web / React | 025, 011, 014 | todo |
| 027 | Web UI: progress | Web / React | 026, 016 | todo |
| 028 | Web UI: video player | Web / React | 026, 020 | todo |

**Parallelism**: Tasks 007 (Content scaffolding), 012 (Kafka), 022 (observability), 023a (logging), and 024 (CI/CD) can all start as soon as 002 is done. Auth chain (003–006) and Content chain (007–011) run in parallel, merging at 008 when admin endpoints need JWT. Web UI tasks (025–028, [ADR-0004](adr/0004-web-frontend.md)) each follow the API they consume; 025 is the first browser-testable milestone.

---

### Task 001: Repo setup
**Service**: —
**Description**: Generate project `AGENTS.md` from `docs/architecture.md` and project `CLAUDE.md` referencing it. Set up Go workspace for multi-service monorepo.
**Acceptance criteria**:
- [x] `AGENTS.md` exists with build/test/lint commands, layer boundaries, prohibitions
- [x] `CLAUDE.md` exists and includes `@AGENTS.md`
- [x] Go workspace (`go.work`) configured for multi-module monorepo
- [x] Directory layout created: `core/`, `content/`, `media/`, `gateway/`
- [x] Each service module has `cmd/api/main.go` as entrypoint

### Task 002: Walking skeleton
**Service**: Core / Go
**Dependencies**: 001
**Description**: Minimal end-to-end: Docker Compose with Nginx gateway, Core Service (health endpoint), PostgreSQL, Redis. One HTTP request goes through the gateway to the service and back. Establishes the Dockerfile pattern (multi-stage build) and config loading used by all services.
**Acceptance criteria**:
- [x] `docker-compose up` starts Nginx, Core Service, PostgreSQL, Redis
- [x] `GET /api/v1/health` returns 200 through Nginx → Core Service
- [x] `GET /api/v1/ready` checks DB and Redis connectivity
- [x] Core Service reads config from environment variables
- [x] Graceful shutdown on SIGTERM
- [x] Multi-stage Dockerfile for Core Service
- [x] Nginx configured with CORS headers (allow all origins for dev)
- [x] HTTP router: `net/http` stdlib (or chi — decide in AGENTS.md)
- [x] Rate limiting on auth endpoints (`limit_req_zone` in Nginx)

### Task 003: Database migrations setup
**Service**: Core / Go
**Dependencies**: 002
**Description**: Set up golang-migrate for Core Service. Create initial migration with `users` table.
**Acceptance criteria**:
- [x] golang-migrate integrated, migrations in `core/migrations/`
- [x] Migrations run on service startup
- [x] Initial migration creates `users` table (id, email, password_hash, role, created_at)
- [x] Rollback works (`migrate down`)

### Task 004: User registration + login + JWT
**Service**: Core / Go
**Dependencies**: 003
**Description**: Auth endpoints: register a user (email + password), login and receive a JWT access token.
**Acceptance criteria**:
- [x] `POST /auth/register` creates a user with hashed password (bcrypt)
- [x] `POST /auth/login` returns JWT access token on valid credentials
- [x] JWT contains user ID, role, expiry (15 min)
- [x] Duplicate email returns 409
- [x] Invalid credentials return 401
- [x] Input validation on email and password

### Task 005: Refresh tokens + token lifecycle
**Service**: Core / Go
**Dependencies**: 004
**Description**: Add refresh tokens to the auth flow. Refresh tokens are stored in Redis, single-use, rotated on each refresh, and travel only in an httpOnly cookie ([ADR-0004](adr/0004-web-frontend.md)).
**Acceptance criteria**:
- [x] `POST /auth/login` returns the access token (15 min) in the body and sets the refresh token (7 day) as a cookie: `HttpOnly; Secure; SameSite=Strict; Path=/api/v1/auth`
- [x] `POST /auth/refresh` reads the refresh-token cookie, returns a new access token in the body and sets a new refresh-token cookie
- [x] Used refresh tokens are invalidated (single-use)
- [x] Missing, expired or reused refresh tokens return 401
- [x] `POST /auth/logout` revokes the refresh token and clears the cookie
- [x] Refresh tokens stored in Redis

### Task 006: JWT validation + claims injection
**Service**: Gateway / Nginx
**Dependencies**: 005
**Description**: Configure Nginx to validate JWT on protected routes and inject user claims into upstream request headers. Use `auth_request` module with a subrequest to Core Service's `/auth/validate` endpoint (Core decodes the JWT and returns claims). This avoids adding Lua dependencies to Nginx.
**Acceptance criteria**:
- [x] Core Service exposes `GET /auth/validate` (decodes JWT, returns user ID and role in response headers)
- [x] Nginx `auth_request` subrequests to `/auth/validate` on protected routes
- [x] Valid JWT: `X-User-ID` and `X-User-Role` headers forwarded to upstream
- [x] Requests without JWT to protected routes get 401
- [x] Requests with expired/invalid JWT get 401
- [x] Public routes (`/auth/register`, `/auth/login`, `/auth/refresh`, `/auth/logout`, `/health`, `/ready`) bypass auth
- [x] Core exposes `GET /users/me` (protected): returns the current user from `X-User-ID`; 404 if the user no longer exists
- [x] Rate limiting on `/auth/*` endpoints

### Task 007: Content Service scaffolding
**Service**: Content / Go
**Dependencies**: 002
**Description**: New service: Content. Docker Compose integration, its own PostgreSQL database (content_db), golang-migrate, health/ready endpoints, Nginx routing. No JWT needed yet — just the service skeleton.
**Acceptance criteria**:
- [x] Content Service starts in Docker Compose on port 8082
- [x] `GET /api/v1/content/health` returns 200 through gateway
- [x] `GET /api/v1/content/ready` checks content_db connectivity
- [x] golang-migrate configured with `content/migrations/`
- [x] Initial migration creates `courses` table
- [x] Nginx routes `/api/v1/content/*` to Content Service
- [x] Multi-stage Dockerfile follows the pattern from Task 002

### Task 008: Course CRUD (admin)
**Service**: Content / Go
**Dependencies**: 006, 007
**Description**: Admin endpoints to create, update, and delete courses. Requires JWT validation (006) for admin role check.
**Acceptance criteria**:
- [x] `POST /courses` creates a course (title, description) — admin only (checked via `X-User-Role`)
- [x] `PUT /courses/:id` updates a course — admin only
- [x] `DELETE /courses/:id` soft-deletes a course — admin only
- [x] Non-admin requests return 403
- [x] Input validation on title (required, max length)
- [x] Course has status: draft, published

### Task 009: Lesson CRUD (admin)
**Service**: Content / Go
**Dependencies**: 008
**Description**: Admin endpoints to add, update, and delete lessons within a course.
**Acceptance criteria**:
- [x] `POST /courses/:id/lessons` adds a lesson (title, content, sort_order) — admin only
- [x] `PUT /lessons/:id` updates a lesson — admin only
- [x] `DELETE /lessons/:id` soft-deletes a lesson — admin only
- [x] Migration creates `lessons` table (id, course_id, title, content, sort_order, status)
- [x] Lessons belong to a course (FK)

### Task 010: Course listing + detail (student)
**Service**: Content / Go
**Dependencies**: 009
**Description**: Student-facing read endpoints with cursor-based pagination. Course detail split into public preview and enrolled-only full content.
**Acceptance criteria**:
- [x] `GET /courses` returns published courses, paginated (cursor + limit)
- [x] `GET /courses/:id` returns course preview (title, description, lesson titles, lesson count) — any authenticated user
- [x] `GET /courses/:id/content` returns full content (lesson bodies, media links) — enrolled only. Media links are deferred to task 019b (`lesson_media`); the gateway sets `X-Enrollment-Verified` since task 014
- [x] Response envelope: `{ "data": [...], "next_cursor": "..." }`
- [x] Draft courses not visible to students
- [x] Pagination defaults: limit=20, max=100

### Task 011: Enrollment
**Service**: Content / Go
**Dependencies**: 010
**Description**: Students can enroll in courses. Enrollment stored in content_db. Content Service exposes an internal enrollment check endpoint for the gateway.
**Acceptance criteria**:
- [x] `POST /courses/:id/enroll` enrolls the current user
- [x] `GET /courses/:id/enrollment` returns enrollment status
- [x] Duplicate enrollment returns 409
- [x] Migration creates `enrollments` table (id, user_id, course_id, enrolled_at)
- [x] User ID read from `X-User-ID` header (injected by gateway)
- [x] Internal endpoint `GET /internal/enrollment-check?user_id=X&course_id=Y` for gateway subrequests

### Task 012: Kafka infrastructure
**Service**: Infra
**Dependencies**: 002
**Description**: Add Kafka (KRaft mode, no Zookeeper) to Docker Compose. Verify producer/consumer connectivity from Go.
**Acceptance criteria**:
- [x] Kafka container runs in KRaft mode in Docker Compose
- [x] Go test program can produce and consume a message
- [x] Kafka health visible in service `/ready` endpoints (when connected)
- [x] Topics auto-created or created on startup

### Task 013a: Cross-service events — enrollment + publish
**Service**: Core + Content / Go
**Dependencies**: 011, 012
**Description**: Wire Kafka producers and consumers for enrollment and publish events. Establish the shared event framework (serialization, consumer group config, idempotent handlers).
**Acceptance criteria**:
- [x] Content produces `user.enrolled` → Core consumes (caches enrollment data)
- [x] Content produces `course.published` → Core consumes (caches course metadata)
- [ ] Core produces `lesson.completed` → Content consumes (tracks completion stats). Content consumer done; Core produces it from progress, task 015
- [x] Consumers are idempotent (upsert by entity ID)
- [x] Shared Kafka producer/consumer Go package usable by all services

### Task 013b: Cross-service events — deletion + DLQ
**Service**: Core + Content / Go
**Dependencies**: 013a
**Description**: Wire deletion events and configure dead-letter topic for poison messages.
**Acceptance criteria**:
- [ ] Content produces `lesson.deleted` → Core consumes (cleans up progress)
- [ ] Content produces `course.deleted` → Core consumes (cleans up progress and cached metadata)
- [ ] Dead-letter topic configured for all consumers
- [ ] Poison messages (deserialization failures, repeated processing errors) routed to DLT

### Task 014: Enrollment verification in gateway
**Service**: Gateway / Nginx
**Dependencies**: 011
**Description**: For enrollment-restricted routes, the gateway calls Content Service to verify enrollment for the specific course in the request path and sets `X-Enrollment-Verified: true`. Uses `auth_request` module with a subrequest to Content's internal enrollment-check endpoint.
**Acceptance criteria**:
- [x] Nginx subrequests to Content's `/internal/enrollment-check` for enrollment-restricted routes
- [x] `X-Enrollment-Verified: true` header set on success
- [x] Unenrolled user gets 403 (gateway returns it, not upstream)
- [x] `GET /courses/:id/content` requires enrollment
- [x] `GET /courses/:id` (preview) and `GET /courses` remain open to all authenticated users

### Task 015: Progress tracking
**Service**: Core / Go
**Dependencies**: 006, 003
**Description**: Track per-lesson progress for enrolled users. Core Service owns progress data.
**Acceptance criteria**:
- [ ] `POST /progress` marks a lesson as started or completed
- [ ] `GET /users/me/progress` returns progress across all enrolled courses (paginated)
- [ ] Migration creates `user_progress` table (id, user_id, lesson_id, status, completed_at)
- [ ] Duplicate progress update is idempotent
- [ ] Core produces `lesson.completed` event to Kafka

### Task 016: Course completion
**Service**: Core / Go
**Dependencies**: 015, 013a
**Description**: Compute course completion from lesson-level progress.
**Acceptance criteria**:
- [ ] `GET /users/me/progress` includes per-course completion percentage
- [ ] Course is complete when all its lessons are marked completed
- [ ] Completion computed on read (no separate storage)
- [ ] Course metadata (total lessons) cached from `course.published` events

### Task 017: Media Service scaffolding + MinIO
**Service**: Media / Go
**Dependencies**: 006, 012
**Description**: New service: Media. Docker Compose integration with MinIO, its own PostgreSQL database (media_db), health/ready endpoints, Nginx routing.
**Acceptance criteria**:
- [ ] Media Service starts in Docker Compose on port 8083
- [ ] MinIO container runs in Docker Compose
- [ ] media_db created in PostgreSQL, golang-migrate configured with `media/migrations/`
- [ ] `GET /api/v1/media/health` returns 200 through gateway
- [ ] `GET /api/v1/media/ready` checks MinIO, media_db, and Kafka connectivity
- [ ] Nginx routes `/api/v1/media/*` to Media Service
- [ ] Multi-stage Dockerfile follows the pattern from Task 002

### Task 018: File upload
**Service**: Media / Go
**Dependencies**: 017
**Description**: Admin uploads media files (video, images) via multipart streaming to MinIO. Media metadata stored in media_db (owned by Media Service).
**Acceptance criteria**:
- [ ] `POST /media/upload` accepts multipart file upload — admin only
- [ ] File streamed to MinIO (not buffered in memory)
- [ ] Max file size: 2 GB, accepted types: video/mp4, image/jpeg, image/png
- [ ] Returns media ID, status=processing (or status=ready for images)
- [ ] Migration creates `media_items` table in media_db (id, type, storage_key, status, created_at)
- [ ] Rejects oversized or wrong-type files with 400

### Task 019a: HLS transcoding — ffmpeg integration
**Service**: Media / Go
**Dependencies**: 018
**Description**: Integrate ffmpeg for video-to-HLS transcoding. Test locally: given a video file, produce `.m3u8` playlist + `.ts` segments and store in MinIO.
**Acceptance criteria**:
- [ ] ffmpeg available in Media Service Docker image
- [ ] Go function: takes video from MinIO, runs ffmpeg, outputs HLS segments
- [ ] HLS segments (6s each) stored in MinIO under `media/{id}/`
- [ ] `.m3u8` playlist generated and stored in MinIO
- [ ] On failure, media status set to `failed` in media_db
- [ ] Unit/integration test with a sample video file

### Task 019b: HLS async pipeline — Kafka trigger
**Service**: Media / Go
**Dependencies**: 019a
**Description**: Wire transcoding to Kafka: upload triggers async processing, completion fires `media.processed` event.
**Acceptance criteria**:
- [ ] Upload produces `media.uploaded` event to Kafka
- [ ] Media consumer picks up the event and runs transcoding (from 019a)
- [ ] On completion, produces `media.processed` event → Content consumes (creates lesson_media link)
- [ ] Content migration creates `lesson_media` table (id, lesson_id, media_id, sort_order)
- [ ] Media status updated to `ready` in media_db

### Task 020: HLS streaming + enrollment check
**Service**: Media / Go
**Dependencies**: 019b, 014
**Description**: Serve HLS playlists and segments. Enrollment verified via gateway's `X-Enrollment-Verified` header.
**Acceptance criteria**:
- [ ] `GET /media/:id/stream` returns HLS playlist (`.m3u8`)
- [ ] Client fetches `.ts` segments referenced in playlist
- [ ] Enrollment verified via `X-Enrollment-Verified` header
- [ ] Unenrolled user gets 403
- [ ] `GET /media/:id/thumbnail` serves image from MinIO
- [ ] Proper `Cache-Control` headers on segments (immutable, long max-age)

### Task 021: Nginx response caching for media
**Service**: Gateway / Nginx
**Dependencies**: 020
**Description**: Configure Nginx proxy cache for HLS segments and thumbnails.
**Acceptance criteria**:
- [ ] Nginx caches HLS `.ts` segment responses
- [ ] Nginx caches thumbnail responses
- [ ] Cache respects `Cache-Control` headers from Media Service
- [ ] Cache hit ratio measurable via Nginx logs or headers
- [ ] Playlists (`.m3u8`) not cached (or short TTL) to allow updates

### Task 022: Observability stack
**Service**: Infra
**Dependencies**: 002
**Description**: Add Prometheus, Grafana, Loki, and Jaeger to Docker Compose.
**Acceptance criteria**:
- [ ] All four containers run in Docker Compose
- [ ] Grafana accessible on port 3000 with pre-configured data sources (Prometheus, Loki, Jaeger)
- [ ] Prometheus scrapes all service `/metrics` endpoints
- [ ] Loki receives logs from all containers (via Docker logging driver or Promtail)
- [ ] Jaeger UI accessible, ready to receive traces

### Task 023a: Structured logging (slog)
**Service**: All / Go
**Dependencies**: 002
**Description**: Set up `log/slog` with JSON output across all services. Establish the logging pattern early so all subsequent tasks use it.
**Acceptance criteria**:
- [ ] All services use `log/slog` with JSON handler
- [ ] Request ID generated per request and included in all log entries
- [ ] Log level configurable via environment variable
- [ ] No `fmt.Print` or `log.Print` in production code

### Task 023b: Metrics + tracing + Grafana dashboard
**Service**: All / Go
**Dependencies**: 022, 023a
**Description**: Add Prometheus metrics export and OpenTelemetry tracing to all services. Build a Grafana dashboard.
**Acceptance criteria**:
- [ ] All services export Prometheus metrics at `/metrics` (request count, latency histogram, error rate)
- [ ] All services propagate trace context (OpenTelemetry → Jaeger)
- [ ] Request ID in logs correlates with trace IDs
- [ ] Grafana dashboard shows request rate, error rate, latency per service

### Task 024: CI/CD pipeline
**Service**: Infra
**Dependencies**: 002
**Description**: GitHub Actions workflow: merge to main triggers build, test, lint, push images. Deploy step is a placeholder for future server.
**Acceptance criteria**:
- [ ] GitHub Actions workflow on push to main
- [ ] Builds Docker images for all services
- [ ] Runs `go test -race ./...` for each service
- [ ] Runs `golangci-lint` for each service
- [ ] Builds, lints and tests `web/` once it exists (`npm ci`, `npm run lint`, `npm test`, `npm run build`)
- [ ] Pushes images to GitHub Container Registry
- [ ] Deploy step is a placeholder, ready to wire to a server

### Task 025: Web UI scaffold + auth pages
**Service**: Web / React
**Dependencies**: 006
**Description**: Create the React + TypeScript + Vite app in `web/` and serve it from the gateway ([ADR-0004](adr/0004-web-frontend.md)). First browser-testable flow: register, log in, stay logged in across reloads, log out.
**Acceptance criteria**:
- [x] `web/` builds with `npm ci && npm run build`; `npm run lint` and `npm test` pass
- [x] Gateway gets its own multi-stage Dockerfile (Node build → Nginx with the static files and `nginx.conf`)
- [x] Nginx serves the SPA at `/` with `index.html` fallback; `/api/v1/*` still proxied; hashed assets cached `immutable`, `index.html` `no-cache`
- [x] `npm run dev` proxies `/api` to `localhost:8080`
- [x] Register and login pages with validation and API error messages (409, 401, 429)
- [x] Access token kept in memory only; on page load and on 401 the app calls `POST /auth/refresh` once, then retries or sends the user to login
- [x] Logout calls `POST /auth/logout`
- [x] Protected placeholder page shows the current user from `GET /users/me`
- [x] AGENTS.md documents web build/test/lint commands and conventions

### Task 026: Web UI — catalog, enrollment, lessons
**Service**: Web / React
**Dependencies**: 025, 011, 014
**Description**: The student flow without video: browse courses, open a course preview, enroll, read lesson content.
**Acceptance criteria**:
- [ ] Course list with cursor pagination ("load more")
- [ ] Course preview page (title, description, lesson titles); Enroll button, or "Enrolled" state
- [ ] Lesson page for enrolled users renders text and images from `GET /courses/:id/content`
- [ ] Unenrolled access to content shows a clear message (gateway 403)
- [ ] Loading and error states on every page

### Task 027: Web UI — progress
**Service**: Web / React
**Dependencies**: 026, 016
**Description**: Show and update learning progress.
**Acceptance criteria**:
- [ ] "Mark as completed" on a lesson calls `POST /progress`
- [ ] Progress bar per course from `GET /users/me/progress` completion percentage
- [ ] "My courses" page lists enrolled courses with progress
- [ ] Completed course is visibly marked

### Task 028: Web UI — video player
**Service**: Web / React
**Dependencies**: 026, 020
**Description**: Play lesson videos via HLS.
**Acceptance criteria**:
- [ ] hls.js player for lesson media; native HLS fallback where supported
- [ ] Access token added to playlist and segment requests (`xhrSetup`); refresh on 401
- [ ] Media with status `processing` shows a placeholder instead of the player
- [ ] Thumbnails shown in lesson lists
