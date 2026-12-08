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
| 013b | Cross-service events: deletion + DLQ | Core + Content / Go | 013a | done |
| 014 | Enrollment verification in gateway | Gateway / Nginx | 011 | done |
| 015 | Progress tracking | Core / Go | 006, 003 | done |
| 016 | Course completion | Core / Go | 015, 013a | done |
| 017 | Media Service scaffolding + MinIO | Media / Go | 006, 012 | done |
| 018 | File upload | Media / Go | 017 | done |
| 019a | HLS transcoding: ffmpeg + local | Media / Go | 018 | done |
| 019b | HLS async pipeline: Kafka + MinIO | Media / Go | 019a | done |
| 020 | HLS streaming + enrollment check | Media / Go | 019b, 014 | done |
| 021 | Nginx response caching for media | Gateway / Nginx | 020 | done |
| 022 | Observability stack | Infra | 002 | done |
| 023a | Structured logging (slog) | All / Go | 002 | done |
| 023b | Metrics + tracing + Grafana dashboard | All / Go | 022, 023a | done |
| 024 | CI/CD pipeline | Infra | 002 | done |
| 025 | Web UI scaffold + auth pages | Web / React | 006 | done |
| 026 | Web UI: catalog, enrollment, lessons | Web / React | 025, 011, 014 | done |
| 027 | Web UI: progress | Web / React | 026, 016 | done |
| 028 | Web UI: video player | Web / React | 026, 020, 030, 033 | done |
| 029 | Admin read API | Content / Go | 009 | done |
| 030 | Lesson media links | Content / Go | 019b, 029 | done |
| 031 | Web UI: admin course and lesson editor | Web / React | 025, 029 | done |
| 032 | Web UI: admin media upload | Web / React | 031, 018, 030 | done |
| 033 | Web UI: authenticated media images | Web / React + Gateway | 026, 020 | done |
| 034 | k6 student load scenarios | Load test / k6 (JS) | 016, 021, 033 | done |

**Parallelism**: Tasks 007 (Content scaffolding), 012 (Kafka), 022 (observability), 023a (logging), and 024 (CI/CD) can all start as soon as 002 is done. Auth chain (003–006) and Content chain (007–011) run in parallel, merging at 008 when admin endpoints need JWT. Web UI tasks (025–028, [ADR-0004](adr/0004-web-frontend.md)) each follow the API they consume; 025 is the first browser-testable milestone. Admin pages (029–033, [ADR-0006](adr/0006-admin-web-pages.md)): 029 and 031 can start now, so course and lesson editing works in the browser before any media task; 032 waits for the media pipeline (019b → 030).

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
- [x] Core produces `lesson.completed` → Content consumes (tracks completion stats)
- [x] Consumers are idempotent (upsert by entity ID)
- [x] Shared Kafka producer/consumer Go package usable by all services

### Task 013b: Cross-service events — deletion + DLQ
**Service**: Core + Content / Go
**Dependencies**: 013a
**Description**: Wire deletion events and configure dead-letter topic for poison messages.
**Acceptance criteria**:
- [x] Content produces `lesson.deleted` → Core consumes (cleans up progress)
- [x] Content produces `course.deleted` → Core consumes (cleans up progress and cached metadata)
- [x] Dead-letter topic configured for all consumers
- [x] Poison messages (deserialization failures, repeated processing errors) routed to DLT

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
- [x] `POST /progress` marks a lesson as started or completed
- [x] `GET /users/me/progress` returns progress across all enrolled courses (paginated)
- [x] Migration creates `user_progress` table (id, user_id, lesson_id, status, completed_at)
- [x] Duplicate progress update is idempotent
- [x] Core produces `lesson.completed` event to Kafka

### Task 016: Course completion
**Service**: Core / Go
**Dependencies**: 015, 013a
**Description**: Compute course completion from lesson-level progress.
**Acceptance criteria**:
- [x] `GET /users/me/progress` includes per-course completion percentage
- [x] Course is complete when all its lessons are marked completed
- [x] Completion computed on read (no separate storage)
- [x] Course metadata (total lessons) cached from `course.published` events

### Task 017: Media Service scaffolding + MinIO
**Service**: Media / Go
**Dependencies**: 006, 012
**Description**: New service: Media. Docker Compose integration with MinIO, its own PostgreSQL database (media_db), health/ready endpoints, Nginx routing.
**Acceptance criteria**:
- [x] Media Service starts in Docker Compose on port 8083
- [x] MinIO container runs in Docker Compose
- [x] media_db created in PostgreSQL, golang-migrate configured with `media/migrations/`
- [x] `GET /api/v1/media/health` returns 200 through gateway
- [x] `GET /api/v1/media/ready` checks MinIO, media_db, and Kafka connectivity
- [x] Nginx routes `/api/v1/media/*` to Media Service
- [x] Multi-stage Dockerfile follows the pattern from Task 002

### Task 018: File upload
**Service**: Media / Go
**Dependencies**: 017
**Description**: Admin uploads media files (video, images) via multipart streaming to MinIO. Media metadata stored in media_db (owned by Media Service).
**Acceptance criteria**:
- [x] `POST /media/upload` accepts multipart file upload — admin only
- [x] File streamed to MinIO (not buffered in memory)
- [x] Max file size: 2 GB, accepted types: video/mp4, image/jpeg, image/png
- [x] Returns media ID, status=processing (or status=ready for images)
- [x] Migration creates `media_items` table in media_db (id, type, storage_key, status, created_at)
- [x] Rejects oversized or wrong-type files with 400

### Task 019a: HLS transcoding — ffmpeg integration
**Service**: Media / Go
**Dependencies**: 018
**Description**: Integrate ffmpeg for video-to-HLS transcoding. Test locally: given a video file, produce `.m3u8` playlist + `.ts` segments and store in MinIO.
**Acceptance criteria**:
- [x] ffmpeg available in Media Service Docker image
- [x] Go function: takes video from MinIO, runs ffmpeg, outputs HLS segments
- [x] HLS segments (6s each) stored in MinIO under `media/{id}/`
- [x] `.m3u8` playlist generated and stored in MinIO
- [x] On failure, media status set to `failed` in media_db
- [x] Unit/integration test with a sample video file

### Task 019b: HLS async pipeline — Kafka trigger
**Service**: Media / Go
**Dependencies**: 019a
**Description**: Wire transcoding to Kafka: upload triggers async processing, completion fires `media.processed` event.
**Acceptance criteria**:
- [x] Upload produces `media.uploaded` event to Kafka
- [x] Media consumer picks up the event and runs transcoding (from 019a)
- [x] Media status updated to `ready` (or `failed`) in media_db
- [x] `media.processed` (media ID, type, status; key = media ID) produced through the outbox for every item once its status is final: images right after upload, videos after transcoding or on failure ([ADR-0006](adr/0006-admin-web-pages.md)). Media stores no lesson IDs; linking is Content's job (task 030)

### Task 020: HLS streaming + enrollment check
**Service**: Media / Go
**Dependencies**: 019b, 014
**Description**: Serve HLS playlists and segments. Enrollment verified via gateway's `X-Enrollment-Verified` header.
**Acceptance criteria**:
- [x] `GET /media/courses/:courseId/:id/stream/index.m3u8` returns HLS playlist (`.m3u8`); the course is in the path so the gateway can check enrollment in it
- [x] Client fetches `.ts` segments referenced in playlist
- [x] Enrollment verified via `X-Enrollment-Verified` header
- [x] Unenrolled user gets 403
- [x] `GET /media/:id/thumbnail` serves image from MinIO
- [x] Proper `Cache-Control` headers on segments (immutable, long max-age)

### Task 021: Nginx response caching for media
**Service**: Gateway / Nginx
**Dependencies**: 020
**Description**: Configure Nginx proxy cache for HLS segments and thumbnails.
**Acceptance criteria**:
- [x] Nginx caches HLS `.ts` segment responses
- [x] Nginx caches thumbnail responses
- [x] Cache follows Media's caching headers: `X-Accel-Expires` (Media marks responses `Cache-Control: private` so no cache outside the gateway stores them)
- [x] Cache hit ratio measurable via Nginx logs or headers
- [x] Playlists (`.m3u8`) not cached (or short TTL) to allow updates

### Task 022: Observability stack
**Service**: Infra
**Dependencies**: 002
**Description**: Add Prometheus, Grafana, Loki, and Jaeger to Docker Compose.
**Acceptance criteria**:
- [x] All four containers run in Docker Compose
- [x] Grafana accessible on port 3000 with pre-configured data sources (Prometheus, Loki, Jaeger)
- [x] Prometheus scrapes all service `/metrics` endpoints (scrape config for every service; the endpoints themselves are task 023b)
- [x] Loki receives logs from all containers (via Grafana Alloy, which replaced the end-of-life Promtail)
- [x] Jaeger UI accessible, ready to receive traces

### Task 023a: Structured logging (slog)
**Service**: All / Go
**Dependencies**: 002
**Description**: Set up `log/slog` with JSON output across all services. Establish the logging pattern early so all subsequent tasks use it.
**Acceptance criteria**:
- [x] All services use `log/slog` with JSON handler
- [x] Request ID generated per request and included in all log entries
- [x] Log level configurable via environment variable
- [x] No `fmt.Print` or `log.Print` in production code

### Task 023b: Metrics + tracing + Grafana dashboard
**Service**: All / Go
**Dependencies**: 022, 023a
**Description**: Add Prometheus metrics export and OpenTelemetry tracing to all services. Build a Grafana dashboard.
**Acceptance criteria**:
- [x] All services export Prometheus metrics at `/metrics` (request count, latency histogram, error rate)
- [x] All services propagate trace context (OpenTelemetry → Jaeger)
- [x] Request ID in logs correlates with trace IDs
- [x] Grafana dashboard shows request rate, error rate, latency per service

### Task 024: CI/CD pipeline
**Service**: Infra
**Dependencies**: 002
**Description**: GitHub Actions workflow: merge to main triggers build, test, lint, push images. Deploy step is a placeholder for future server.
**Acceptance criteria**:
- [x] GitHub Actions workflow on push to the default branch (`master`)
- [x] Builds Docker images for all services
- [x] Runs `go test -race ./...` for each service
- [x] Runs `golangci-lint` for each service
- [x] Builds, lints and tests `web/` once it exists (`npm ci`, `npm run lint`, `npm test`, `npm run build`)
- [x] Pushes images to GitHub Container Registry
- [x] Deploy step is a placeholder, ready to wire to a server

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
- [x] Course list with cursor pagination ("load more")
- [x] Course preview page (title, description, lesson titles); Enroll button, or "Enrolled" state
- [x] Lesson page for enrolled users renders text and images from `GET /courses/:id/content`
- [x] Unenrolled access to content shows a clear message (gateway 403)
- [x] Loading and error states on every page

### Task 027: Web UI — progress
**Service**: Web / React
**Dependencies**: 026, 016
**Description**: Show and update learning progress.
**Acceptance criteria**:
- [x] "Mark as completed" on a lesson calls `POST /progress`
- [x] Progress bar per course from `GET /users/me/progress` completion percentage
- [x] "My courses" page lists enrolled courses with progress
- [x] Completed course is visibly marked

### Task 028: Web UI — video player
**Service**: Web / React
**Dependencies**: 026, 020, 030, 033
**Description**: Play lesson videos via HLS. The lesson response lists each lesson's media with type and status (task 030); thumbnails load with the access token like lesson images (task 033).
**Acceptance criteria**:
- [x] hls.js player for lesson media. No native HLS fallback: the browser's own player cannot send the access token, so where hls.js cannot run a message shows instead
- [x] Access token added to playlist and segment requests (`xhrSetup`); refresh on 401
- [x] Media with status `processing` shows a placeholder instead of the player (students are sent only `ready` media, task 030, so this shows in the admin preview)
- [x] Thumbnails shown in the lesson list of the lesson reader (enrolled users; the course preview cannot load them)
- [x] Admins preview videos in the lesson editor, drafts included: the stream check lets admins play any video attached to a non-deleted lesson of the course

### Task 029: Admin read API
**Service**: Content / Go
**Dependencies**: 009
**Description**: Read endpoints for the admin editor ([ADR-0006](adr/0006-admin-web-pages.md)). The student endpoints show only published courses and lessons, and lesson bodies only to enrolled users.
**Acceptance criteria**:
- [x] `GET /admin/courses` — admin only; all non-deleted courses in any status, newest first, cursor pagination and the list envelope
- [x] `GET /admin/courses/{id}` — admin only; the course with all non-deleted lessons (drafts included) in `sort_order`, with lesson bodies and status; 404 `course_not_found` for a missing or deleted course
- [x] Reachable at `/api/v1/content/admin/*` through the existing protected gateway location; 401 without a token, 403 for students
- [x] Handler and repository tests; requests in `api.http`

### Task 030: Lesson media links
**Service**: Content / Go
**Dependencies**: 019b, 029
**Description**: Content owns which media a lesson shows ([ADR-0006](adr/0006-admin-web-pages.md)). The admin attaches an uploaded media ID to a lesson; Content learns each item's type and status from `media.processed`.
**Acceptance criteria**:
- [x] Migration creates `lesson_media` (lesson_id, media_id, sort_order; one row per lesson and media) and `media_cache` (media_id, type, status)
- [x] `POST /lessons/{id}/media` (`{"media_id"}`) — admin only; 404 for a missing or deleted lesson; attaching the same media twice is a 409
- [x] `DELETE /lessons/{id}/media/{mediaId}` and a reorder endpoint — admin only
- [x] Consumer for `media.processed` upserts `media_cache` (idempotent; failing records go to the DLT per AGENTS.md)
- [x] `GET /admin/courses/{id}` and `GET /courses/{id}/content` list each lesson's media (ID, type, status; `processing` while no event has arrived); students see only `ready` media
- [x] The streaming enrollment check (task 020's `/media/courses/{courseId}/{mediaId}/stream/...`) also verifies the media is attached to a lesson of that course, so enrollment in one course does not unlock another course's videos. Also decide how lesson images are protected: `/media/{id}/thumbnail` serves an image to any logged-in user
- [x] Unit, repository and consumer tests; requests in `api.http`

### Task 031: Web UI — admin course and lesson editor
**Service**: Web / React
**Dependencies**: 025, 029
**Description**: Create and edit courses and lessons in the browser instead of through the API ([ADR-0006](adr/0006-admin-web-pages.md)).
**Acceptance criteria**:
- [x] Auth context exposes the current user's role; admins see an "Admin" nav link, `/admin/*` routes are guarded for admins and loaded with `React.lazy` (not in the student bundle)
- [x] Admin course list (drafts included, status shown, "load more") from `GET /admin/courses`
- [x] Create, edit, publish/unpublish and delete a course, with field errors from `validation_failed` and a confirmation before delete
- [x] Within a course: add, edit, reorder, publish/unpublish and delete lessons
- [x] Lesson text editor with a live preview rendered by the student `LessonContent` component, so admins see what students will see
- [x] Loading and error states; tests next to the components with the `fetch` stub

### Task 032: Web UI — admin media upload
**Service**: Web / React
**Dependencies**: 031, 018, 030
**Description**: Upload videos and images from the lesson editor and attach them to the lesson ([ADR-0006](adr/0006-admin-web-pages.md)).
**Acceptance criteria**:
- [x] `api/media.ts` uploads with `XMLHttpRequest`: progress and cancel, access token from `client.ts`, one refresh and re-send on 401
- [x] File picker checks type (MP4, JPEG, PNG) and size (2 GB) before sending; server errors (`validation_failed`) are shown too
- [x] After upload the file is attached with `POST /lessons/{id}/media`; the lesson's media list shows type and status (`processing`, `ready`, `failed`) and updates without a full reload
- [x] Detach and reorder media in the editor
- [x] For an attached image, "insert into text" adds `![alt](/api/v1/media/{id}/thumbnail)` at the cursor
- [x] Tests for the upload function (progress, cancel, 401 retry) and the editor flow

### Task 033: Web UI — authenticated media images
**Service**: Web / React + Gateway
**Dependencies**: 026, 020
**Description**: Media images need the access token, which `<img>` cannot send ([ADR-0006](adr/0006-admin-web-pages.md)). The lesson renderer fetches them with the token and shows blob URLs.
**Acceptance criteria**:
- [x] `LessonContent` loads `/api/v1/media/...` image sources through the API client (token, refresh on 401) and renders them via `URL.createObjectURL`; other same-origin paths stay plain `<img>`
- [x] Blob URLs are revoked when the image leaves the page
- [x] Loading placeholder and an alt-text fallback when an image fails
- [x] Gateway CSP allows `img-src 'self' data: blob:`; nothing else is loosened
- [x] Tests with the `fetch` stub

### Task 034: k6 student load scenarios
**Service**: Load test / k6 (JavaScript)
**Dependencies**: 016, 021, 033
**Description**: Simulate 5, 10 or 50 students at once who read lessons, watch their videos to the end and mark them completed, to get a latency baseline (open question in `requirements.md`). k6 runs in its own `docker run`, not in compose and not in CI, against the gateway on the compose network. It finds the content through the student API, so it works with whatever courses are published locally (created by hand for now). A script resets everyone's progress between runs.
**Acceptance criteria**:
- [x] `loadtest/k6/student.js` (helpers in `loadtest/k6/lib/`) runs with `docker run --rm --network educator_default -v <repo>/loadtest/k6:/scripts grafana/k6:<pinned version> run /scripts/student.js`; `BASE_URL` defaults to `http://gateway/api/v1`. No compose, CI or service changes
- [x] Each VU is one student `loadtest-NNN@loadtest.local`, registered in `setup()` if missing (409 is fine), password from env `LT_PASSWORD` (never in the script). Registration and VU logins are paced under the gateway's auth limit (5 r/s, burst 10), so no run gets a 429
- [x] Discovery: the VU lists published courses (all pages), opens the course preview, enrolls (201 or 409), loads `/content/courses/{id}/content`, the same requests the web UI makes for these pages. A run with no published course, or no lesson, fails in `setup()` with a clear message
- [x] Different lessons per VU: all lessons of all published courses form one ordered list; VU n starts at lesson `n mod total` and continues through the next `LESSONS` lessons (env, default 4, wrapping around), so the load spreads over every video
- [x] Per lesson: `POST /progress` `started`; fetch the lesson's images (thumbnails of attached image media and `/api/v1/media/{id}/thumbnail` links in the text); "read" for a time from the word count (`READ_WPM`, default 200, ±30 % random); watch every attached `ready` video to the end; `POST /progress` `completed`; `GET /users/me/progress/{courseId}`
- [x] Video playback imitates hls.js: fetch the playlist, parse `#EXTINF` durations and segment names, fetch segments ahead until about `BUFFER_SECONDS` (default 30) are buffered, then keep that buffer while a simulated playhead advances in real time until the last segment. Custom metrics: `video_startup_time` (playlist request to first segment received), `video_stalls` (the playhead reached the end of the buffer)
- [x] Access tokens are renewed by logging in again before the 15-minute expiry (still within the auth limit), so sessions longer than 15 minutes do not fail with 401
- [x] Scenarios picked with env `USERS` (5, 10 or 50; other values allowed): each VU runs one session; logins are staggered at the start. `SPEED` (default 1) divides every wait (reading, playback), for quick checks
- [x] Requests are tagged (`name` per endpoint pattern, not per ID) and thresholds make the run fail when broken: `http_req_failed` < 1 %; p95 < 500 ms for API calls, < 1 s for segments and playlists; `video_stalls` = 0
- [x] `loadtest/reset-progress.sh` empties `user_progress` in `core_db` and `lesson_completions` in `content_db` through `docker compose exec postgres psql` (credentials from `.env`, never printed); users, courses and enrollments stay. Local use only, said so in the script
- [x] `loadtest/README.md`: prerequisites (stack running, at least one published course with ready videos and images), how to run each scenario, the env variables, how to reset, where to look in Grafana during a run, and that results on one machine show relative limits only (k6 shares the CPU with the stack). AGENTS.md lists `loadtest/` in the layout and the run command
- [x] Verified: `k6 inspect` accepts the script; a run with `USERS=5 SPEED=20` passes against a local course with at least one video and one image, every VU completes its lessons (progress shows them completed), and a run after `reset-progress.sh` starts from zero again

### Task 035: Online students counter
**Service**: Core / Go + Gateway + Web / React
**Dependencies**: 006, 025
**Description**: Show everyone, logged in or not, how many students are online: students with an authenticated request in the last 5 minutes. Login time alone would not do: the refresh cookie keeps sessions going for days without a new login. Core already checks the token of every authenticated request (the gateway's `auth_request`), so that check records the activity; no client heartbeat.
**Acceptance criteria**:
- [x] `/auth/validate` reports each valid student token to `internal/presence` without blocking: at most one write per user per minute per Core instance, queued for a background worker; admins and invalid tokens are not recorded
- [x] Redis sorted set `presence:students` (member = user ID, score = last seen); entries older than 5 minutes are removed when counting; the key expires when nobody is active
- [x] `GET /stats/online` → `{"students_online": N}`, public at `/api/v1/stats/online` through the gateway; the count is cached 10 s in Core; 503 `unavailable` while Redis is down
- [x] Web UI shows "N students online" in the top bar on every page, including login and register; refreshed every minute while the tab is visible and at once when it becomes visible again; hidden while loading and on errors
- [x] Unit tests (throttle, queue, count cache), Redis integration test, handler test, auth test (students only), web tests; request in `api.http`

### Task 036: Admin course statistics
**Service**: Core / Go + Gateway + Web / React
**Dependencies**: 016, 031
**Description**: Admins see how many students enrolled in each course and how far they got. Core already holds copies of the enrollments and published lessons and all progress records, so it computes the figures on read; Content and Media do not change.
**Acceptance criteria**:
- [x] `GET /stats/courses/{id}` — admin only: total published lessons, enrolled students, not started / in progress / completed (count and % of enrolled), average completion %, and per lesson the students in progress and completed (count and %); unknown or draft course → zeros; non-UUID → 400
- [x] `GET /stats/courses?ids=a,b,...` — admin only: the same totals for up to 100 courses in the order asked, duplicates dropped
- [x] Only students count (admins and deleted users do not); only published lessons count, progress on unpublished ones is ignored; percentages rounded down
- [x] Gateway: protected `/api/v1/stats/courses` and `/api/v1/stats/courses/` locations; 401 without a token, 403 for students
- [x] Admin course page shows a "Statistics" section with the totals and a per-lesson table, with Refresh and a retry on errors; the admin course list shows enrolled, completed and average progress per course, fetched once per course as pages load
- [x] Repository test against PostgreSQL, service, view and handler tests; web tests; requests in `api.http`

### Task 037: Load tests with thousands of students
**Service**: Load test / k6 + Gateway
**Dependencies**: 034
**Description**: The k6 scenario cannot go much above a thousand simultaneous students: every k6 student shares one IP, and the gateway's auth limit (5/s per IP) allows 4 logins per second; registering accounts through the API takes over 40 minutes for 10,000; and one machine cannot run the stack plus 10,000 VUs. Real students have their own IPs, so the limit is lifted only for load tests that present a secret key, accounts are created in bulk, and k6 runs split over machines.
**Acceptance criteria**:
- [x] Gateway: with `LOADTEST_KEY` set (32–100 characters of `A-Za-z0-9_-`), requests with exactly that `X-Loadtest-Key` skip the auth limit; without the variable, or with a missing, empty or wrong header, the limit applies as before; an invalid key stops the gateway at startup; the header is not forwarded to services. Empty by default in compose and `.env.example`, documented as never for production
- [x] `loadtest/create-users.sh N` creates or updates `loadtest-000` … `loadtest-(N-1)` with `LT_PASSWORD` in one transaction, hashing through Core's own registration (one throwaway account, deleted again); local only; the password is never printed
- [x] k6: `LOGIN_RATE` (default 4; above 4 requires `LOADTEST_KEY`), the key sent only on auth requests, setup skips registration when the last account can log in, `SLICE=i/n` runs part i of n via execution segments with accounts and login slots unchanged, `sessions_incomplete` = 0 threshold for every run
- [x] `loadtest/run-segments.sh n [i]` runs all parts locally in parallel, or one part per machine, passing settings by name only
- [x] README "Large runs": the key, bulk accounts, splitting, other machines, capacity limits of one machine
- [x] Verified: limit kept without a key and with a wrong one, skipped with the right key; invalid keys rejected at startup; 1,000 students in 2 parts at 40 logins/s

### Task 038: Traffic metrics and cheaper requests
**Service**: Gateway + Core / Go + Observability
**Dependencies**: 021, 023b, 037
**Description**: The 1,000-student load test showed video is 99.95 % of the bytes and 99.9 % of it comes from the gateway cache, but every video request still costs two internal calls (Core validates the token, Content checks enrollment), and nothing showed cache hits or database load as metrics. Count traffic by cache status, cache the access checks briefly, and compress JSON.
**Acceptance criteria**:
- [x] Alloy turns the gateway access log into `gateway_requests_total` and `gateway_response_bytes_total` by API area and cache status; Loki streams unchanged; Prometheus scrapes Alloy
- [x] `postgres-exporter` (pinned) reports PostgreSQL memory hits vs disk reads and rows scanned vs used per database
- [x] Grafana dashboard "Educator traffic": cache hit ratio, data from cache, internal checks per client request, PostgreSQL memory hits; requests and bytes by cache status and by API area; Media origin load; internal checks; PostgreSQL per database
- [x] Core's `/auth/validate` sends `X-Accel-Expires` on success: 60 s, or less so the cache never outlives the token; none on 401
- [x] The gateway caches positive token, video and image access checks per token (and media) in a tmpfs cache for that time; 401 and 403 are not cached; the combined checks take their lifetime from an uncached token check
- [x] JSON responses gzipped, except `/api/v1/auth/*`
- [x] Verified: repeated requests with one token reach Core and Content once; invalid tokens and denials reach them every time; a cached answer expires after 60 s; gzip on JSON and not on auth or video; 1,000-student run compared with Task 037's
