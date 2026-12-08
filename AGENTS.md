# AGENTS.md

Online learning platform: three Go services behind an Nginx gateway, REST for sync calls, Kafka for async events. The web UI is a React SPA served by the gateway ([ADR-0004](docs/adr/0004-web-frontend.md)).
Source of truth for design: `docs/architecture.md`, `docs/adr/`. Task list: `docs/plan.md`.

## Repository Layout

```
go.work              # Go workspace: one module per service
core/                # Core Service (:8081) — auth, users, progress. Module: educator/core
content/             # Content Service (:8082) — courses, lessons, enrollment. Module: educator/content
media/               # Media Service (:8083) — upload, HLS transcoding, streaming. Module: educator/media
pkg/                 # Shared Go code (health, migrate, logging, telemetry, httpx, identity, validation, page, kafka, events, outbox, testdb, testkafka). Module: educator/pkg
gateway/             # Nginx config + Dockerfile (builds web/ in) — routing, JWT check (auth_request), rate limiting, SPA serving
web/                 # Web UI: React + TypeScript + Vite SPA, npm
deploy/              # create-databases.sh, run by the db-init compose service
loadtest/            # k6 student scenarios (own docker run, not compose or CI), reset-progress.sh, create-users.sh, run-segments.sh
docs/                # requirements, architecture, ADRs, plan
```

Each Go service follows the same layout:

```
<service>/
  cmd/api/main.go    # entrypoint: config, wiring, graceful shutdown
  internal/<domain>/ # packages grouped by domain, not by layer
    handler.go       # HTTP: decode, validate, call service, encode
    service.go       # business logic
    repository.go    # data access (PostgreSQL, Redis, MinIO)
    model.go         # domain types
  migrations/        # golang-migrate SQL files, owned by this service only
  Dockerfile         # multi-stage build; context is the repo root (it copies pkg/)
  Dockerfile.dockerignore  # limits that context to <service>/ and pkg/
```

Code shared by several services goes into the `pkg/` module (`educator/pkg`): `health` (/health, /ready), `migrate` (golang-migrate runner), `logging` (JSON logger with `request_id`, `LOG_LEVEL` parsing, `RequestID` middleware), `telemetry` (Prometheus metrics, OTLP tracing, the HTTP `Middleware`), `httpx` (JSON responses, error envelope, `DecodeJSON`), `identity` (caller from gateway headers, `RequireUser` / `RequireAdmin`), `validation` (`validation.Error`, mapped to 400 `validation_failed`), `page` (`?cursor=&limit=` parsing, list envelope), `kafka` (franz-go client, topic names, `EnsureTopics`, group consumer `Consume`), `events` (event envelope and payload structs), `outbox` (transactional outbox `Add` and `Relay`), `testdb` (PostgreSQL testcontainer), `testkafka` (Kafka testcontainer, same image as compose). Domain code and each service's `apierr` mapping stay in the service. A module using `pkg` needs `require educator/pkg v0.0.0` plus `replace educator/pkg => ../pkg` in its `go.mod` (`go mod tidy` ignores `go.work`), and its Docker build uses the repo root as context.

## Commands

Run from the repo root. Commands that take `./...` must run inside each module, because the root is a workspace, not a module.

```bash
# Build all services
go build ./core/... ./content/... ./media/... ./pkg/...

# Vet
go vet ./core/... ./content/... ./media/... ./pkg/...

# Test (per module, always with -race; -race needs cgo, so a C compiler must be on PATH).
# Integration tests start containers via testcontainers-go, so Docker must be running.
for m in core content media pkg; do (cd $m && go test -race -count=1 ./...); done

# Unit tests only (skips integration tests that need Docker)
for m in core content media pkg; do (cd $m && go test -race -short -count=1 ./...); done

# Lint (golangci-lint v2, per module)
for m in core content media pkg; do (cd $m && golangci-lint run ./...); done

# Format
goimports -w core content media pkg

# Tidy dependencies (per module)
(cd <service> && go mod tidy)
```

On Windows without a C compiler, run race tests in a container instead (the socket mount lets testcontainers start sibling containers; the repo root is mounted because modules use `../pkg`):
`docker run --rm -v /var/run/docker.sock:/var/run/docker.sock -v "$PWD:/src" -v educator-gomod:/go/pkg/mod -w /src/<module> golang:1.27.4 go test -race -count=1 ./...`

Media's transcoding tests run the `ffmpeg` binary and are skipped when it is not on PATH (the stock `golang` image has none). To run them in a container, use an image with both, e.g. built from `FROM golang:1.27.4` plus `RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg`.

Tools: `go install golang.org/x/tools/cmd/goimports@latest`, `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest`.

Web UI (Node 24, run inside `web/`):

```bash
npm ci               # install exactly what package-lock.json pins
npm run dev          # Vite on :5173, proxies /api to the gateway on :8080 (start the stack first)
npm run build        # type-check (tsc -b) + production build into web/dist
npm run lint         # oxlint, warnings fail
npm test             # Vitest + Testing Library (jsdom); npm run test:watch while developing
```

## CI

`.github/workflows/ci.yml` runs on pull requests and on pushes to `master`: per Go module `go vet`, `go test -race` (testcontainers on the runner's Docker; ffmpeg installed for media) and golangci-lint (version pinned in the workflow; keep it in step with your local one); for `web/` `npm ci`, lint, test and build. After both pass it builds the four images (`core`, `content`, `media`, `gateway`, context = repo root); on a push to `master` it pushes them to `ghcr.io/<owner>/educator-<image>` tagged `sha-<commit>` and `latest`, then runs the deploy job, a placeholder (GitHub environment `production`) until there is a server. Validate workflow changes with `docker run --rm -v "$PWD:/repo" -w /repo rhysd/actionlint:latest`.

## Run Locally

```bash
cp .env.example .env                 # then set real values; .env is gitignored
docker compose up -d --build         # gateway on http://localhost:8080
curl localhost:8080/api/v1/health
docker compose down                  # add -v to also drop the postgres and kafka volumes
```

The gateway image contains the built web UI and `gateway/nginx.conf`: after changing either, run `docker compose up -d --build gateway`.

Only the gateway publishes a port for clients. The observability UIs are published on localhost only: Grafana http://localhost:3000 (login `GRAFANA_ADMIN_USER` / `GRAFANA_ADMIN_PASSWORD` from `.env`, applied only when the `grafanadata` volume is first created; Prometheus, Loki and Jaeger data sources are provisioned from `deploy/observability/`), Prometheus http://localhost:9090, Jaeger http://localhost:16686. Grafana Alloy ships the logs of every container of this compose project to Loki (labels `service`, `level`), so in Grafana's Explore use e.g. `{service="media", level="ERROR"}`. Services send traces to `jaeger:4317`/`4318` (OTLP) and are scraped at `<service>:<port>/metrics` on the compose network. The dashboard "Educator resources" shows host CPU and memory against capacity (node-exporter, job `host`) and CPU, memory and network per compose service (cAdvisor, job `containers`, labels `project` and `service`); host network comes from cAdvisor's root cgroup (`id="/"`, interface `eth0`), because node-exporter in a container sees only its own interfaces. On Docker Desktop the host is the WSL2 VM, not Windows. GPU is not monitored: nothing in the stack uses it. The one-shot `db-init` service creates each service's database if it is missing, on every `up`, so a new database also appears on an existing volume; add new ones to its `DATABASES` list in `docker-compose.yml`.

Manual API checks: `api.http` in the repo root (IntelliJ HTTP Client). Add requests for every new endpoint.

Load tests (`loadtest/README.md`): simulated students read lessons, watch videos to the end and mark them completed, against whatever is published locally. With the stack running, from Git Bash:
`MSYS_NO_PATHCONV=1 docker run --rm --network educator_default -v "$(pwd -W)/loadtest/k6:/scripts" -e LT_PASSWORD=<test password> -e USERS=10 grafana/k6:2.4.0 run /scripts/student.js` (`SPEED=20` for a quick check). `loadtest/reset-progress.sh` deletes every user's progress between runs (local only). Large runs (thousands of students): `loadtest/create-users.sh N` creates the accounts in bulk, the gateway's `LOADTEST_KEY` (load tests only, never production) lets k6 requests with that `X-Loadtest-Key` skip the login rate limit so `LOGIN_RATE` can go above 4, and `loadtest/run-segments.sh` splits k6 into parts for several machines (README "Large runs"). When an API the web UI uses for students changes, update `loadtest/k6/lib/api.js` too.

There is no endpoint that creates admins; registration always creates a student. Promote a user locally with:
`docker compose exec postgres psql -U "$POSTGRES_USER" -d core_db -c "UPDATE users SET role = 'admin' WHERE lower(email) = 'you@example.com'"` (log in again to get a token with the new role).

## Database Migrations

- Files: `<service>/migrations/NNNNNN_<name>.up.sql` and `.down.sql`, next number after the highest existing one. They are embedded into the binary (`migrations/embed.go`) and applied on service startup; a failed migration stops the service.
- Roll back or repair with the golang-migrate CLI image (local use only: the password ends up in the container's args; example for core, credentials from your `.env`):

```bash
docker run --rm -v "$PWD/core/migrations:/migrations:ro" --network educator_default \
  migrate/migrate:v4.20.1 -path=/migrations \
  -database "postgres://$POSTGRES_USER:$POSTGRES_PASSWORD@postgres:5432/core_db?sslmode=disable" down 1
```

- A failed migration N leaves the database marked dirty at version N. Each file runs as one implicit transaction, so N is normally rolled back completely: run the same command with `force <N-1>`, fix the file, restart. Repair the schema by hand first only if N used non-transactional statements (e.g. `CREATE INDEX CONCURRENTLY`).
- Never edit a migration that has been committed; add a new one.
- Restarting the service re-applies anything that was rolled back.

## Conventions

- **HTTP router**: standard library `net/http` with Go 1.22+ patterns (`mux.HandleFunc("GET /courses/{id}", h)`, `r.PathValue("id")`). No third-party router.
- **Layers**: handler → service → repository. Handlers never touch the database; repositories hold no business rules. No skipping layers.
- **Interfaces**: small, defined by the consumer (service defines the repository interface it needs).
- **Context**: `context.Context` is the first parameter of every function that does I/O.
- **Errors**: wrap with `fmt.Errorf("...: %w", err)`. Domain errors are sentinel or typed errors; they are mapped to HTTP status codes in one place per service (`internal/apierr`). Handlers write responses only through `httpx.Responder`; unknown errors become an opaque 500 and are logged.
- **Error responses**: `{"error": {"code": "<snake_case>", "message": "...", "fields": {"<field>": "..."}}}`; `fields` only for `validation_failed`. Request bodies are decoded with `httpx.DecodeJSON` (JSON only, 1 MB limit, unknown fields rejected).
- **Logging**: `log/slog` JSON logger from `logging.New`; level from `LOG_LEVEL` (debug, info, warn, error; default info), applied after the config loads. The gateway sends its `$request_id` as `X-Request-ID` (replacing any client value) and logs it as `rid=`; `logging.RequestID` wraps each service's mux, puts the ID into the request context and the response header (a new UUIDv7 if missing or malformed; behind the gateway the client gets the gateway's own `X-Request-ID`, since a cached response would carry an old one), and every record logged with `*Context(ctx, ...)` gets `request_id`, so one ID links the gateway log, every service hop and the client. Always log with the `Context` variants in request paths. Each `http.Server` sets `ErrorLog` to slog, so net/http's own messages are JSON too.
- **Metrics and tracing** (`pkg/telemetry`): each service's mux is wrapped in `telemetry.Middleware` (a server span that starts a new trace per request, keeping a client's W3C `traceparent` only as a span link because the gateway passes client headers through, then `logging.RequestID`, recorded on the span as `request.id`, then metrics) and serves `GET /metrics` (`http_requests_total{method,route,code}` (unknown methods counted as `OTHER`, a panicking handler as 500), `http_request_duration_seconds{method,route}`, Go and process metrics; the `service` label comes from the Prometheus target). `route` is the matched ServeMux pattern (`unmatched` for 404/405), never the raw path, so add routes as patterns. Spans are exported with OTLP/HTTP to `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` (compose: Jaeger); unset means no spans; a URL without an http(s) scheme and host fails at startup, and OpenTelemetry's own errors are logged through slog. `/health`, `/ready` and `/metrics` are not traced. Log records in a span this service records carry `trace_id` and `span_id`, so a log line leads to its trace in Jaeger and its `request_id` to the gateway log. `/metrics` must not be reachable through the gateway: a service whose gateway location forwards any path needs a `location = /api/v1/<service>/metrics` returning 404 (content and media have one). The Grafana dashboards "Educator services" and "Educator traffic" live in `deploy/observability/grafana/dashboards/` (provisioned, read-only in the UI). "Educator traffic" shows gateway requests and bytes by cache status and API area (`gateway_requests_total`, `gateway_response_bytes_total`: Alloy counts them from the gateway access log, since nginx OSS has no cache metrics, and Prometheus scrapes `alloy:12345`; the log format must keep `"<request>" <status> <bytes> ... cache=<status> rid=`), origin load on Media, internal access checks per client request, and PostgreSQL memory hits and scanned rows (`postgres-exporter`, job `postgres`).
- **Config**: environment variables, read once at startup into a config struct passed down explicitly. No global config, no config files with secrets.
- **Shutdown**: `signal.NotifyContext` + `http.Server.Shutdown(ctx)`.
- **Migrations**: golang-migrate, SQL files in `<service>/migrations/`, run on startup. Every up migration has a working down migration.
- **API**: all client routes are under `/api/v1` at the gateway. List endpoints use cursor pagination (`?cursor=&limit=`, default 20, max 100) and the envelope `{ "data": [...], "next_cursor": "..." }`.
- **Sessions** (Core, [ADR-0004](docs/adr/0004-web-frontend.md)): access token = HS256 JWT in the response body (15 min), kept in client memory. Refresh token = random opaque string in the `refresh_token` cookie (`HttpOnly; Secure; SameSite=Strict; Path=/api/v1/auth`, 7 days), stored in Redis as `refresh:<sha256>`; consumed with `GETDEL` so it works once. Never put a refresh token in a response body or log line. Refresh consumes the old token only after the new one is saved, so a failed refresh leaves the old cookie valid; a 401 from refresh never touches the cookie (it may be a lost race). Without Redis, login still issues an access token (no cookie), refresh returns 503, and logout clears the cookie but cannot revoke the token, which stays valid until it expires. Not implemented yet: reuse detection (token families), an absolute session limit, revoke-all-sessions per user.
- **Online counter** (Core, `internal/presence`): every valid student token seen by `/auth/validate` (so every authenticated request, video segments included) counts as activity; admins never count. `Seen` never blocks the token check: it skips users written in the last minute (per Core instance) and queues the write for a background worker, dropping it when the queue is full. Redis keeps one sorted set `presence:students` (score = last seen, Unix ms). The public `GET /api/v1/stats/online` returns `{"students_online": N}` for the last 5 minutes, cached 10 s in Core, 503 without Redis; the web UI shows it in the top bar on every page (`OnlineCount.tsx`, polled each minute while the tab is visible, hidden on errors).
- **Course statistics** (Core, `internal/stats`, admin only): computed on read from Core's copies (`enrollments`, `course_cache_lessons`) and `user_progress`, so they lag Content by the event delay. Only students count (joined to `users`, so admins and deleted users drop out) and only published lessons. `GET /stats/courses?ids=` takes the IDs of the courses the admin list shows (Content pages the list; Core does not), up to 100; `GET /stats/courses/{id}` adds per-lesson figures. Percentages are of enrolled students, rounded down. Web: `admin/CourseStats.tsx`, `admin/useStatsSummaries.ts`.
- **Identity**: services trust the `X-User-ID`, `X-User-Role` and `X-Enrollment-Verified` headers set by the gateway. They do not parse JWTs, except Core's `/auth/validate`. Handlers get the caller by wrapping routes in `identity.RequireUser` (401 without `X-User-ID`) or `identity.RequireAdmin` (also 403 for any other role) or `identity.RequireEnrollment` (also 403 `not_enrolled` unless `X-Enrollment-Verified: true`; admins included), and read it with `identity.FromContext`. This trust is only safe because the gateway always overwrites or clears these headers before proxying (never forwards client-supplied values), and services are reachable only through the gateway.
- **Protected routes** (`gateway/nginx.conf`): every route not explicitly public needs a location with `auth_request /_auth/validate`, the two `auth_request_set $auth_user_*` lines and the two `error_page` lines (401 → `@unauthenticated`, 500 → `@auth_unavailable`); copy the `/api/v1/users/` block. Never add `proxy_set_header` inside a proxied route location: it silently discards the server-level headers, including the ones that clear client-supplied identity. A prefix that maps to a service root (like `/api/v1/content/` → `content/`) needs a `.../internal/` location returning 404 before it, so `/internal/*` stays unreachable. Internal auth locations that must set headers (like `/_auth/validate`) re-clear the identity headers themselves. **Enrolled-only routes** use `auth_request /_auth/enrolled` instead: a regex location captures the course ID as `$enroll_course` (UUID characters only, so it is safe in URLs), sets the three `auth_request_set` lines (`$auth_user_id`, `$auth_user_role`, `$auth_enrollment_verified`), adds `error_page 403 = @not_enrolled`, and names the captured ID in `proxy_pass` so the course checked is the course served; copy the `/courses/.../content` block. nginx allows one `auth_request` per location and skips it in subrequests, so `/_auth/enrolled` goes to a second server on `127.0.0.1:8090` (gateway loopback only), which validates the JWT and then calls Content's `/internal/enrollment-check`. The HLS stream location uses `/_auth/enrolled-media` (also passes the captured `$stream_media` and the caller's role, so Content checks the media is on a published lesson of that course; for admins, previewing in the editor, on any non-deleted lesson of it without enrollment), and the thumbnail location `/_auth/media-access` (Content's `/internal/media-access`: admins, or users enrolled in a course showing the item). Validation is stateless (no DB hit): a token stays valid until expiry even if the user is deleted or demoted. Services still return 401 if `X-User-ID` is missing.
- **Web UI** (`web/src/`): `api/` holds the fetch wrapper (`client.ts`) and one function per endpoint; pages call those, never `fetch` directly. The access token lives only in `client.ts` memory (never localStorage); requests that need it pass `auth: true`, which on 401 refreshes once (one refresh at a time across tabs) and retries. Errors are `ApiError` with the API's `code` and `fields`. `<img>` cannot send the token, so media images (exactly `/api/v1/media/{id}/thumbnail`, the form the editor inserts) are fetched with `apiBlob` and shown from blob URLs (`lessons/useMediaUrl.ts`, also for video posters and lesson-list thumbnails); the CSP allows `img-src blob:` for that. Videos play with hls.js (`lessons/VideoPlayer.tsx`, the light build, imported dynamically so it loads only with a video): `lessons/streamAuth.ts` adds the token in `xhrSetup` (renewing it first when about to expire) and turns a 401 into one session refresh and one retry; there is no native-HLS fallback, because the browser's own player cannot send the token. hls.js runs without its worker and plays from a MediaSource blob URL (CSP `media-src 'self' blob:`). Admin pages ([ADR-0006](docs/adr/0006-admin-web-pages.md)) live in `admin/` under `/admin/*`, guarded by `RequireAdmin` (role from `GET /users/me`, exposed by the auth context as `user`; convenience only, the server enforces the role) and loaded with `React.lazy`, so nothing outside `admin/` may import from it or the code lands in the student bundle; they use `api/admin.ts`. Uploads go through `api/media.ts` (`XMLHttpRequest`, for progress and cancel; `withAuthRetry` from `client.ts` gives it the token and the one refresh on 401), then the item is attached with `POST /content/lessons/{id}/media`; the lesson editor reloads every 5 s while any attached item is `processing`. No inline scripts or `style` attributes: the gateway's CSP allows only same-origin scripts and stylesheets. Tests sit next to the code (`*.test.ts(x)`) and stub `fetch` with `src/test/fetch.ts`.
- **MinIO** (Media): single node in compose (`minio:9000`, not published), image `cgr.dev/chainguard/minio` pinned by digest (MinIO no longer publishes official images; the same digest is in `media/internal/storage/storage_test.go`), client `github.com/minio/minio-go/v7`. Media uses one bucket (`MINIO_BUCKET`, default `media`), created at startup; access goes through `media/internal/storage`. MinIO is a required `/ready` check, and Media exits at startup while it is unreachable (the restart policy retries). Credentials: `MINIO_ROOT_USER` / `MINIO_ROOT_PASSWORD` in `.env`.
- **Uploads** (Media, `POST /api/v1/media/upload`): the body is read part by part with `r.MultipartReader()` and the file streamed to MinIO (`storage.Put`, unknown length, 16 MiB parts, so about 16 MiB of memory per upload); never `ParseMultipartForm`, which spools the whole file. The type comes from sniffing the first 512 bytes, never from the client's Content-Type (`http.DetectContentType`: an MP4 is recognized only if its `ftyp` box lists an `mp4*` brand, which ffmpeg output does). A rejected upload reads and discards the rest of the body before answering (`Handler.reject`): replying mid-upload makes the server close the connection, and clients that read the response only after sending (browsers, curl, Docker Desktop's port proxy) see a reset or hang instead of the 400. Sources handed to `storage.Put` must not return a bare `io.ErrUnexpectedEOF`: minio-go takes it for the end of the stream and stores a truncated object (`media.limitedReader` wraps it). The upload handler lifts the server's 15s read/write timeouts per request with `http.ResponseController`. In nginx the upload location has `proxy_request_buffering off` and its own `client_max_body_size`; `/_auth/validate` has `client_max_body_size 0`, because the auth subrequest checks the client's Content-Length against its own location's limit. An upload cut off by shutdown (the drain is `SHUTDOWN_TIMEOUT`, uploads may take hours) leaves its multipart parts in MinIO until MinIO's stale-upload cleanup (24h); no object or row is created.
- **Transcoding** (Media, `media.Processor` + `transcode.FFmpeg`): videos become a VOD HLS playlist with 6 s segments (H.264 at most 720 lines, a keyframe per segment; stereo AAC) and a JPEG thumbnail. Storage keys: original `{id}/original.<ext>`, HLS `{id}/hls/index.m3u8` + `seg_NNNNN.ts`, video thumbnail `{id}/thumbnail.jpg` (`media.PlaylistKey`, `HLSPrefix`, `ThumbnailKey`); the playlist is uploaded last. The input is opened as `-f mov` with `-protocol_whitelist file`, so a crafted upload cannot make ffmpeg fetch URLs or read other files. The item is marked `failed` only when retrying cannot help: `transcode.ErrInvalidInput` (ffmpeg exited with an error), the 2h `processTimeout`, or a missing original. Any other error, including an ffmpeg killed by a signal (OOM, container stop), leaves it `processing` for a retry. The status leaves `processing` only once (`FinishProcessing`), so repeated runs are harmless. The Media image is Alpine with the `ffmpeg` package instead of distroless. Pipeline: `Repository.Create` queues `media.uploaded` (video) or `media.processed` (image, final at once) in the insert's transaction; Media's own consumer (group `media`) runs `Processor.Process` for `media.uploaded`; `FinishProcessing` queues `media.processed` with the outcome. Media checks `FFMPEG_PATH` (default `ffmpeg`) at startup. Videos are transcoded one at a time per consumer, and each retry redoes the whole transcode, so the group gives up after 3 attempts; a dead-lettered video stays `processing` (no `media.processed`) until `media.dlt` is replayed. A transcode holds off group rebalances (`BlockRebalanceOnPoll`) only for franz-go's 60 s rebalance timeout: with several Media replicas, a member still transcoding is then removed from the group and its uncommitted batch is redelivered to another member, which repeats the work (`FinishProcessing` still sends one event). With one replica this does not happen.
- **Streaming** (Media, `media.Delivery`): HLS files are served at `/media/courses/{courseId}/{mediaId}/stream/{index.m3u8|seg_NNNNN.ts}`; the gateway's regex location checks enrollment in `courseId` and that the media is attached to a published lesson of that course (Media cannot: it knows no courses or lessons). Only those file names are served, and only for a `ready` video (409 `media_not_ready` otherwise). Segments and thumbnails are `Cache-Control: private, immutable`, the playlist `private, max-age=60`: no CDN or proxy in front of the gateway may store them. Only the gateway's cache (`proxy_cache media_cache`, keyed by URI, on the stream and thumbnail locations) does, opted in by `X-Accel-Expires` (nginx reads and strips it), and it runs `auth_request` before every lookup; responses without that header (errors) are not stored. The outcome is logged as `cache=` in the gateway's access log (not sent to clients: a HIT would tell a user that someone else fetched the file). Entries live up to a year and nginx OSS cannot purge them, so access rules for cached routes belong in the gateway's auth step, never only in Media; recreating the gateway container empties the cache (it is not on a volume). An image's thumbnail is the original file, so one large image can take much of the 2 GB cache. `/thumbnail` (images and video thumbnails) is served to admins and to users enrolled in a course that shows the item on a published lesson.
- **Access-check cache** (gateway): positive answers of `/_auth/validate`, `/_auth/enrolled-media` and `/_auth/media-access` are cached in `auth_cache` (tmpfs, keys contain the token) for as long as Core's `X-Accel-Expires` on `/auth/validate` allows: at most 60 s and never past the token's expiry (`auth.cacheSeconds`). The loopback server forwards that header from its own uncached token check, so combined checks are never cached longer than the token check. 401 and 403 are never cached; losing access reaches video and images within 60 s. auth_request subrequests are always GET, so POST routes use the cache too. JSON responses are gzipped, except `/api/v1/auth/*` (tokens: BREACH).
- **Kafka**: single KRaft broker in compose (`kafka:9092`, not published), client `github.com/twmb/franz-go`, brokers from `KAFKA_BROKERS`. Automatic topic creation is off: topic names live in `pkg/kafka`, and each service creates the topics it produces at startup (`kafka.EnsureTopicsUntilDone`, retried in the background so the service starts without Kafka). Kafka is an optional `/ready` check: down means degraded, not unavailable.
- **Producing events** ([ADR-0005](docs/adr/0005-transactional-outbox.md)): never produce to Kafka from a request path. Write the event with `outbox.Add` in the transaction of the change; the service's `outbox.Relay` publishes it. Payloads are structs in `pkg/events`; the record key is the entity consumers order by. `course.published` is a full snapshot, and writes that emit it lock the course row first (`content/internal/snapshot`).
- **Kafka consumers**: idempotent (upsert by entity ID; for snapshots, keep the highest `version`), at-least-once delivery, poison messages go to the group's dead-letter topic `<group>.dlt` (`kafka.DeadLetterTopic`; undecodable records at once, failing handlers after about a minute of retries, see ADR-0005). Run them with `kafka.NewConsumer` + `kafka.Consume` and typed handlers (`kafka.HandlerFor`); offsets are committed only after the handler succeeded or the record was dead-lettered. The consuming service creates its DLT at startup.

## Tests

- Table-driven tests.
- Handlers: `httptest.NewRecorder` / `httptest.NewServer`.
- Database code: integration tests against real PostgreSQL via `pkg/testdb` (`testdb.Migrated(t, migrations.FS)`). Each service tests its own schema in `<service>/migrations/migrations_test.go`.
- Behavior change → add or update tests. Bug fix → reproduce in a failing test first.

## Prohibitions

- No imports across service modules. Services talk only via HTTP (through the gateway or internal endpoints) or Kafka.
- No service reads or writes another service's database. Each service owns its database (`core_db`, `content_db`, `media_db`).
- No `fmt.Print*`, `log.Print*` or `log.Fatal*` in production code; use `slog` (in `main`: `slog.Error(...)` then `os.Exit(1)`).
- No secrets in code, config files, or Docker images; use environment variables.
- No third-party router. New dependencies (including any ORM or query generator) need approval.
- No buffering whole uploads in memory in the Media Service; stream to MinIO.
- No editing applied migrations; add a new migration instead.
- No publishing service ports (8081–8083) outside the Docker network except for local debugging. `/internal/*` and `/auth/validate` must not be routable from outside the gateway.
