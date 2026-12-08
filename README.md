# Educator

An online learning platform. Admins build courses out of lessons with text, images and
video; students enroll, read the lessons, watch the videos and track their progress.

It is built as a production-style system: three Go microservices behind an Nginx gateway,
REST for requests, Kafka for events, HLS video streaming with caching, and full
observability (metrics, logs, traces). Load tests with k6 simulate students watching courses.

## What it does

**Students**
- Register, log in, browse the course catalog and enroll
- Read lessons with text and images, watch videos streamed in 6-second HLS chunks
- Mark lessons completed and follow their progress per course

**Admins**
- Create, edit, publish and delete courses and lessons in the web editor
- Upload videos and images; videos are transcoded to HLS with a thumbnail in the background
- See per-course statistics: enrolled students, not started / in progress / completed, per-lesson progress

**Everyone** sees how many students are online (active in the last 5 minutes).

## Architecture

```mermaid
graph LR
    Browser[Browser<br/>React SPA] -->|HTTPS /api/v1| GW[Gateway<br/>Nginx]

    subgraph Services
        Core[Core<br/>auth · users · progress · stats]
        Content[Content<br/>courses · lessons · enrollment]
        Media[Media<br/>upload · transcoding · streaming]
    end

    GW -->|every protected request:<br/>validate JWT| Core
    GW --> Core
    GW --> Content
    GW --> Media

    Core --> CoreDB[(PostgreSQL<br/>core_db)]
    Core --> Redis[(Redis<br/>refresh tokens · online)]
    Content --> ContentDB[(PostgreSQL<br/>content_db)]
    Media --> MediaDB[(PostgreSQL<br/>media_db)]
    Media --> MinIO[(MinIO<br/>originals · HLS)]

    Content -. events .-> Kafka{{Kafka}}
    Media -. events .-> Kafka
    Core -. events .-> Kafka
    Kafka -. events .-> Core
    Kafka -. events .-> Content
    Kafka -. events .-> Media
```

| Part | Role |
|---|---|
| **Gateway** (Nginx) | Single entry point: serves the web UI, routes `/api/v1/*`, checks every protected request's token with Core (`auth_request`), checks enrollment for lesson content and video, rate-limits login, caches video segments |
| **Core** | Accounts, login (short-lived JWT + refresh cookie), lesson progress, admin statistics, online counter |
| **Content** | Courses, lessons, which media a lesson shows, enrollments; source of truth for the curriculum |
| **Media** | Streams uploads to MinIO, transcodes videos to HLS with ffmpeg, serves playlists, segments and thumbnails |
| **Kafka** | Carries events between services; each service writes events in the same transaction as its change (transactional outbox) |

Each service owns its own database; services never read each other's data. They share
information only through the gateway or Kafka events:

| Event | From → To | Purpose |
|---|---|---|
| `course.published`, `course.deleted`, `lesson.deleted` | Content → Core | Core keeps a copy of the published lessons to validate progress |
| `user.enrolled` | Content → Core | Core knows who may record progress in a course |
| `lesson.completed` | Core → Content | Content records lesson completions |
| `media.uploaded` | Media → Media | Starts transcoding in the background |
| `media.processed` | Media → Content | Content learns that a video is ready (or failed) |

## Main flows

### A student watches a lesson

```mermaid
sequenceDiagram
    actor S as Student
    participant GW as Gateway
    participant Core
    participant Content
    participant Media

    S->>GW: POST /auth/login
    GW->>Core: credentials
    Core-->>S: access token (15 min) + refresh cookie

    S->>GW: POST /content/courses/{id}/enroll
    GW->>Core: validate token
    GW->>Content: enroll
    Content-->>Core: user.enrolled (Kafka)

    S->>GW: GET /content/courses/{id}/content
    GW->>Core: validate token
    GW->>Content: is the student enrolled?
    GW->>Content: lessons with text and media
    Content-->>S: lessons

    loop every 6-second chunk
        S->>GW: GET /media/courses/{id}/{media}/stream/seg_N.ts
        GW->>Core: validate token
        GW->>Content: enrolled, and media on a published lesson?
        GW->>Media: segment (cached by the gateway after the first viewer)
        Media-->>S: video chunk
    end

    S->>GW: POST /progress (completed)
    GW->>Core: validate token, record progress
    Core-->>Content: lesson.completed (Kafka)
```

### An admin publishes a video lesson

```mermaid
sequenceDiagram
    actor A as Admin
    participant Content
    participant Media
    participant K as Kafka

    A->>Content: create course and lesson (draft)
    A->>Media: upload video (streamed to MinIO)
    Media->>K: media.uploaded
    A->>Content: attach media to lesson
    K->>Media: media.uploaded
    Media->>Media: ffmpeg → HLS segments + thumbnail
    Media->>K: media.processed (ready)
    K->>Content: media.processed
    A->>Content: publish lesson and course
    Content->>K: course.published (snapshot for Core)
```

## Tech stack

| Area | Technology |
|---|---|
| Services | Go (standard library `net/http`), PostgreSQL (pgx, golang-migrate), Redis, Kafka (franz-go), MinIO, ffmpeg |
| Gateway | Nginx: routing, `auth_request`, rate limiting, proxy cache, CSP |
| Web UI | React, TypeScript, Vite, hls.js |
| Observability | Prometheus, Grafana, Loki + Alloy (logs), Jaeger (OpenTelemetry traces), cAdvisor, node-exporter |
| Testing | Go tests with testcontainers, Vitest + Testing Library, k6 load tests |
| CI | GitHub Actions: vet, race tests, lint, web build, Docker images to GHCR |

## Quick start

Requires Docker.

```bash
cp .env.example .env              # then set real values
docker compose up -d --build      # everything; the app is on http://localhost:8080
curl localhost:8080/api/v1/health
```

Register in the web UI at http://localhost:8080. Every new account is a student; to make
yourself an admin, see "Run Locally" in [AGENTS.md](AGENTS.md).

| URL | What |
|---|---|
| http://localhost:8080 | Web UI and API (`/api/v1`) |
| http://localhost:3000 | Grafana: dashboards "Educator services" and "Educator resources", logs, traces |
| http://localhost:9090 | Prometheus |
| http://localhost:16686 | Jaeger |

Try the API by hand with [`api.http`](api.http) (IntelliJ HTTP Client). Load-test it with k6:
see [`loadtest/README.md`](loadtest/README.md).

## Repository layout

```
core/ content/ media/   Go services (one module each): cmd/api, internal/<domain>, migrations
pkg/                    shared Go code: logging, telemetry, Kafka, outbox, HTTP helpers, test helpers
gateway/                Nginx config and the image that also serves the built web UI
web/                    React single-page app
deploy/                 database init and observability config
loadtest/               k6 student scenarios
docs/                   requirements, architecture, ADRs, task plan
```

## Documentation

- [Requirements](docs/requirements.md): what the platform must do
- [Architecture](docs/architecture.md): components, data model, API contracts, failure handling
- [Architecture decisions](docs/adr/): why microservices, Go, chunked streaming, the outbox, the web UI
- [Plan](docs/plan.md): the task list the project was built from
- [AGENTS.md](AGENTS.md): commands, conventions and how to develop, test and run everything
