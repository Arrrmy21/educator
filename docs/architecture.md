# Architecture

## Overview

Domain-grouped microservices: three business services behind an API gateway, communicating synchronously via REST and asynchronously via Kafka. All services written in Go. A React single-page app, served as static files by the gateway, is the student-facing UI. See [ADR-0001](adr/0001-domain-grouped-microservices.md), [ADR-0002](adr/0002-go-for-all-services.md), [ADR-0004](adr/0004-web-frontend.md).

## Components

```mermaid
graph TD
    Client[Web Browser<br/>React SPA] --> GW[API Gateway<br/>Nginx · serves SPA]
    GW --> Core[Core Service<br/>auth · users · progress · stats]
    GW --> Content[Content Service<br/>courses · lessons]
    GW --> Media[Media Service<br/>upload · streaming]

    Core --> PG_Core[(PostgreSQL<br/>core_db)]
    Content --> PG_Content[(PostgreSQL<br/>content_db)]
    Media --> PG_Media[(PostgreSQL<br/>media_db)]
    Media --> MinIO[(MinIO)]

    Core --> Redis[(Redis<br/>refresh tokens · online)]

    Core --> Kafka{Kafka}
    Content --> Kafka
    Media --> Kafka

    subgraph Observability
        Prometheus
        Grafana
        Loki
        Jaeger
    end
```

| Component | Language | Responsibility |
|-----------|----------|---------------|
| Web UI | TypeScript (React + Vite) | Student-facing SPA: catalog, lessons, progress, HLS player. Built into static files served by the gateway |
| API Gateway | Nginx | Routing, rate limiting, JWT validation, CORS, response caching, serving the web UI |
| Core Service | Go | User registration/login, JWT issuance, user profiles, progress tracking |
| Content Service | Go | Course and lesson CRUD, curriculum structure, enrollment |
| Media Service | Go | File upload to MinIO, HLS transcoding, video streaming, image serving |

## Data Model

```mermaid
erDiagram
    users ||--o{ enrollments : enrolls
    users ||--o{ user_progress : tracks
    courses ||--o{ lessons : contains
    courses ||--o{ enrollments : has
    lessons ||--o{ user_progress : tracked_by
    lessons ||--o{ lesson_media : has
    lesson_media }o--|| media_items : references
    lesson_media }o--|| media_cache : "status from"

    users {
        uuid id PK
        string email
        string password_hash
        string role
        timestamp created_at
    }

    courses {
        uuid id PK
        string title
        string description
        string status
        timestamp created_at
    }

    lessons {
        uuid id PK
        uuid course_id FK
        string title
        text content
        int sort_order
        string status
    }

    media_items {
        uuid id PK
        string type
        string storage_key
        string content_type
        bigint size_bytes
        string status
        timestamp created_at
    }

    lesson_media {
        uuid lesson_id PK,FK
        uuid media_id PK
        int sort_order
    }

    media_cache {
        uuid media_id PK
        string type
        string status
    }

    enrollments {
        uuid id PK
        uuid user_id FK
        uuid course_id FK
        timestamp enrolled_at
    }

    user_progress {
        uuid id PK
        uuid user_id FK
        uuid lesson_id FK
        uuid course_id
        string status
        timestamp completed_at
        timestamp updated_at
    }
```

### Storage Decisions

| Store | Technology | Owns | Rationale |
|-------|-----------|------|-----------|
| core_db | PostgreSQL | users, user_progress | User data and progress are tightly coupled |
| content_db | PostgreSQL | courses, lessons, enrollments, lesson_media, media_cache | Content domain owns curriculum, enrollment, and lesson-media links; media_cache is its copy of each media item's type and status, fed by `media.processed` |
| media_db | PostgreSQL | media_items | Media Service owns upload state, processing status, storage keys |
| Object storage | MinIO | HLS segments, images | S3-compatible, free, handles large binary files |
| Cache | Redis | Sessions, online presence (Core only) | Refresh tokens (stored hashed, single-use) and online students (sorted set `presence:students`, last-seen time per student): short-lived data with expiry, shared by all Core replicas. Nothing else is cached in Redis; video is cached on the gateway's disk |

## API Contracts

### API Gateway
All routes prefixed with `/api/v1`. Gateway validates JWT on protected routes and attaches user claims (`X-User-ID`, `X-User-Role`) to forwarded request headers. For enrollment-restricted routes, the gateway calls Content Service to verify enrollment for the specific course in the request path and sets `X-Enrollment-Verified: true` on success (403 otherwise). This avoids passing full enrollment lists in headers and uses Content as the enrollment source of truth (no race condition after enrollment).

All list endpoints use cursor-based pagination: `?cursor=<opaque>&limit=<n>` (default limit 20, max 100). Response envelope: `{ "data": [...], "next_cursor": "..." }`.

### Core Service (`:8081`)

| Method | Path | Auth | Description |
|--------|------|------|-------------|
| POST | /auth/register | no | Register a new user |
| POST | /auth/login | no | Login, receive access + refresh tokens |
| POST | /auth/refresh | no | Exchange the refresh-token cookie for a new access token; rotates the cookie |
| POST | /auth/logout | no | Revoke the refresh token from the cookie and clear the cookie |
| GET | /users/me | yes | Get current user profile |
| GET | /stats/courses?ids=a,b,... | admin | Enrollment and progress figures of up to 100 courses (enrolled; not started, in progress, completed as count and % of enrolled; average completion %). Students only, published lessons only; unknown or draft courses are zeros |
| GET | /stats/courses/:courseId | admin | The same for one course, plus per published lesson: students in progress and completed (count and %) |
| GET | /stats/online | no | Number of students with an authenticated request in the last 5 minutes (`{"students_online": N}`); 503 while Redis is down |
| GET | /users/me/progress | yes | Get progress across all courses (paginated), with per-course completion |
| GET | /users/me/progress/:courseId | yes | Get progress in one enrolled course (403 until Core has seen the enrollment) |
| POST | /progress | yes | Mark a lesson as started/completed |
| GET | /health | no | Liveness check |
| GET | /ready | no | Readiness check (DB, Redis, Kafka connectivity) |

### Content Service (`:8082`)

| Method | Path | Auth | Description |
|--------|------|------|-------------|
| GET | /courses | yes | List published courses (paginated) |
| GET | /courses/:id | yes | Get course preview (title, description, lesson titles, lesson count) |
| GET | /courses/:id/content | enrolled | Get full course content: lesson bodies and each lesson's `ready` media (`id`, `type`, `status`) |
| POST | /courses | admin | Create a course |
| PUT | /courses/:id | admin | Update a course |
| DELETE | /courses/:id | admin | Delete a course |
| POST | /courses/:id/lessons | admin | Add a lesson |
| PUT | /lessons/:id | admin | Update a lesson |
| DELETE | /lessons/:id | admin | Delete a lesson |
| GET | /admin/courses | admin | List all non-deleted courses in any status (paginated) |
| GET | /admin/courses/:id | admin | Get a course with all non-deleted lessons, drafts, bodies and media of any status included (`type` null and status `processing` until `media.processed` arrives) |
| POST | /lessons/:id/media | admin | Attach an uploaded media item (`{"media_id"}`) after the lesson's last one; 409 `media_already_attached` |
| PUT | /lessons/:id/media | admin | Reorder a lesson's media (`{"media_ids": [...]}`, exactly the attached items; 409 `media_list_mismatch` otherwise) |
| DELETE | /lessons/:id/media/:mediaId | admin | Detach a media item from a lesson (the file stays in Media) |
| POST | /courses/:id/enroll | yes | Enroll in a course |
| GET | /courses/:id/enrollment | yes | Check enrollment status |
| GET | /health | no | Liveness check |
| GET | /ready | no | Readiness check (DB, Kafka connectivity) |

**Lesson content** is plain text with a small Markdown-like subset, rendered by the web UI (`web/src/lessons/format.ts`). Blocks are separated by blank lines: `# Heading`, `## Subheading`, `![alt](/path)` on its own line for an image, and anything else is a paragraph. Nothing is rendered as HTML. Image sources must be same-origin paths (the gateway's CSP allows `img-src 'self' data: blob:`); other sources are shown as text. Media images (`/api/v1/media/{id}/thumbnail`) need the access token, so the renderer fetches them through the API client and shows blob URLs, revoked when the image leaves the page ([ADR-0006](adr/0006-admin-web-pages.md)).

### Media Service (`:8083`)

Upload constraints: max file size 2 GB, accepted types: `video/mp4`, `image/jpeg`, `image/png`. Uploads use multipart streaming (not buffered in memory).

| Method | Path | Auth | Description |
|--------|------|------|-------------|
| POST | /media/upload | admin | Upload a file (returns media ID, processing is async) |
| GET | /media/:id | yes | Get media metadata |
| GET | /media/courses/:courseId/:id/stream/{index.m3u8,seg_NNNNN.ts} | enrolled | Stream video via HLS; the gateway checks enrollment in `courseId` and that the media is on a published lesson of it (Content's `/internal/enrollment-check?media_id=&role=`, `X-Enrollment-Verified`); admins need no enrollment and may play videos of draft lessons of the course (editor preview). Segments are `immutable`, the playlist cached for 60 s; 409 `media_not_ready` while processing. The gateway caches a positive access check per token and media item for up to 60 s (never past the token's expiry), so losing access reaches a running video within 60 s |
| GET | /media/:id/thumbnail | enrolled or admin | Get the image, or the thumbnail of a ready video (`immutable`); the gateway lets admins through, and other users only if enrolled in a course that shows the item on a published lesson (Content's `/internal/media-access`) |
| GET | /health | no | Liveness check |
| GET | /ready | no | Readiness check (MinIO, Kafka connectivity) |

## Communication Patterns

**Synchronous**: Client → Gateway → Service (REST/JSON). All client-facing requests.

**Asynchronous (Kafka)**:

| Event | Producer | Consumer | Purpose |
|-------|----------|----------|---------|
| `media.uploaded` | Media | Media | A video waits for transcoding; keeps ffmpeg off the request path (consumer group `media`) |
| `media.processed` | Media | Content | Final status of a media item (images at upload, videos after transcoding or on failure); Content updates `media_cache`. Lesson links are made explicitly via `POST /lessons/:id/media` ([ADR-0006](adr/0006-admin-web-pages.md)) |
| `lesson.completed` | Core | Content | Content can track completion stats |
| `user.enrolled` | Content | Core | Core knows which courses the user is in (for progress queries) |
| `course.published` | Content | Core | Core can cache course metadata for progress display |
| `lesson.deleted` | Content | Core | Core cleans up or soft-deletes orphaned progress records |
| `course.deleted` | Content | Core | Core cleans up enrollments and progress for deleted course |

Consumers must be idempotent (upsert by entity ID, not blind insert). Delivery guarantee: at-least-once. Poison messages go to a dead-letter topic. Producers write events through a transactional outbox, so a change and its event commit together and events survive a Kafka outage ([ADR-0005](adr/0005-transactional-outbox.md)).

**Course completion**: computed on read. Core Service derives course completion from lesson-level progress — when all lessons in a course are marked completed, the course is complete. No separate event needed.

## Failure Modes

| Failure | Impact | Mitigation |
|---------|--------|------------|
| API Gateway down | Total outage — no requests reach any service | Docker restart policy (always), health check probe from external monitor |
| Core Service down | No auth, no progress tracking | Gateway returns 503 for new tokens; a token checked in the last minute keeps working until its cached answer expires (at most 60 s, never past the token's expiry) |
| Content Service down | Can't browse or manage courses | Gateway returns 503; future enhancement: Redis cache for course listings |
| Media Service down | No video/image delivery | Text content still available; gateway returns 503 for media routes |
| Kafka down | Async events delayed | Sync paths unaffected; events replayed when Kafka recovers |
| Redis down | No refresh tokens, no online counter | Core keeps running (Redis is an optional readiness check). Login still returns an access token (no refresh cookie), refresh returns 503, logout clears the cookie but cannot revoke the token; `/stats/online` returns 503 and the web UI hides the counter. Other services do not use Redis |
| PostgreSQL (core_db) down | No auth, no progress | Critical — no mitigation beyond restart/failover |
| PostgreSQL (content_db) down | No course data | Critical — no mitigation beyond restart/failover |
| MinIO down | No media storage/streaming | Text content unaffected; uploads and streaming fail |

## Security

- **Authentication**: JWT issued by Core Service, validated at the API Gateway
- **Token lifecycle**: access token (15 min expiry) + refresh token (7 day expiry). The access token is returned in the response body and kept in browser memory only. The refresh token is set as an `HttpOnly; Secure; SameSite=Strict` cookie scoped to `/api/v1/auth`, so page scripts cannot read it ([ADR-0004](adr/0004-web-frontend.md)). Client uses `POST /auth/refresh` to get a new access token. Refresh tokens are single-use (rotated on each refresh). Access tokens are validated at the gateway without a database or Redis lookup and cannot be revoked; the 15-minute expiry bounds how long a stolen one stays useful.
- **Authorization**: role-based (student, admin) checked in each service. Enrollment-restricted endpoints rely on `X-Enrollment-Verified` header set by the gateway after checking with Content Service.
- **Secrets management**: environment variables, not in code or config files
- **Data encryption**: TLS between client and gateway; internal network is trusted (Docker network)

## Database Migrations

Schema migrations managed with [golang-migrate](https://github.com/golang-migrate/migrate). Each service owns its migrations in `migrations/`. Migrations run on service startup (or via CLI for manual control).

## Deployment

```mermaid
graph LR
    subgraph Docker Compose
        GW[Nginx Gateway<br/>+ web UI static files]
        Core[Core Service]
        Content[Content Service]
        Media[Media Service]
        PG[(PostgreSQL<br/>core_db + content_db + media_db)]
        Redis[(Redis)]
        MinIO[(MinIO)]
        Kafka[Kafka KRaft]
        Prometheus
        Grafana
        Loki
        Alloy
        Jaeger
    end
```

One PostgreSQL instance hosts three logical databases (core_db, content_db, media_db). Kafka runs in KRaft mode (no Zookeeper).

- **Local**: `docker-compose up` runs the full stack
- **CI/CD**: merge to main triggers build → push images → deploy to server
- **Observability**: Prometheus scrapes all services, Grafana dashboards, Loki for logs (shipped from every container by Grafana Alloy), Jaeger for traces (OTLP)

## Key ADRs

- [ADR-0001](adr/0001-domain-grouped-microservices.md) — Domain-grouped microservices (3 services + gateway)
- [ADR-0002](adr/0002-go-for-all-services.md) — Go for all services
- [ADR-0003](adr/0003-chunked-video-streaming.md) — HLS video streaming with caching
- [ADR-0004](adr/0004-web-frontend.md) — React SPA served by the gateway; refresh token in an httpOnly cookie
