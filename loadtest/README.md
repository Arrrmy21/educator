# Load tests

[k6](https://k6.io) scripts that simulate students: each one logs in, opens a course,
enrolls, reads lessons, watches every video to the end and marks the lessons completed.
They make the same HTTP requests as the web UI, with realistic pauses. k6 runs in its
own container; it is not part of `docker-compose.yml` or CI.

## Prerequisites

- The stack is running (`docker compose up -d --build`).
- At least one **published** course with **published** lessons. Videos must be `ready`
  (students only get finished media). Images are optional but exercise the thumbnail path.

The script discovers the courses through the student API, so it works with whatever is
published locally. Give Core a few seconds after publishing or editing a course: it learns
of lessons from a Kafka event, and until then `POST /progress` answers 404.

## Run

From the repo root (Git Bash on Windows: keep `MSYS_NO_PATHCONV=1` and `$(pwd -W)`, so
the volume path is not rewritten; on Linux or macOS use `$PWD`):

```bash
MSYS_NO_PATHCONV=1 docker run --rm --network educator_default \
  -v "$(pwd -W)/loadtest/k6:/scripts" \
  -e LT_PASSWORD=<test password, 8+ chars> -e USERS=10 \
  grafana/k6:2.4.0 run /scripts/student.js
```

Scenarios: `USERS=5`, `USERS=10`, `USERS=50` (any number works). Each user is one VU
that runs one session and stops.

| Variable | Default | Meaning |
|---|---|---|
| `LT_PASSWORD` | — (required) | Password of the test students `loadtest-NNN@loadtest.local`, created on the first run. Keep it the same between runs. |
| `USERS` | 5 | Simultaneous students |
| `LESSONS` | 4 | Lessons per student. User n starts at lesson n of the list of all published lessons (all courses, in order) and continues, wrapping around, so users spread over different lessons and videos. |
| `SPEED` | 1 | Divides every wait (reading, playback). `SPEED=20` for quick checks; at high values playback outruns the downloads and `video_stalls` stops meaning anything. |
| `READ_WPM` | 200 | Reading speed; the reading pause is the lesson's word count at this speed, ±30 % |
| `MAX_READ_SECONDS` | 30 | Longest reading pause per lesson (text and images), so long texts do not stretch a run; videos are still watched in full |
| `BUFFER_SECONDS` | 30 | Seconds of video the player keeps buffered ahead |
| `MAX_DURATION` | 2h | Hard stop for a run |
| `BASE_URL` | `http://gateway/api/v1` | API base; the container joins the compose network |
| `LOGIN_RATE` | 4 | Students starting (logging in) per second. Above 4 needs `LOADTEST_KEY`, see [Large runs](#large-runs) |
| `LOADTEST_KEY` | — | Sent as `X-Loadtest-Key` on login and registration; must match the gateway's `LOADTEST_KEY` |
| `SLICE` | — | `i/n`: run only part i of n of the students (k6 execution segments), one part per machine |

At `SPEED=1` a run lasts as long as the longest session: the reading time (at most
`MAX_READ_SECONDS` per lesson) plus the full length of every video the user watches.

## What one student does

1. Logs in (logins are spaced 1/`LOGIN_RATE` s apart, 250 ms by default, to stay under the gateway's auth limit of
   5 requests/s per IP, which all VUs share; a 429 is retried). Logs in again before the
   15-minute token expiry.
2. Opens the catalog, the course preview and its enrollment status; enrolls if needed and
   waits until Core has seen the enrollment (a Kafka event); loads the course content and
   progress.
3. Per lesson: `POST /progress` `started`; loads its images (image media, video posters,
   thumbnail links in the text) in parallel; reads (at most `MAX_READ_SECONDS`); plays each video like hls.js (playlist,
   then segments until `BUFFER_SECONDS` are buffered, then one segment as the playhead
   needs it, until the end); `POST /progress` `completed`; reloads the course progress.

## Results

The run fails (non-zero exit) when a threshold breaks:

| Threshold | Limit |
|---|---|
| `http_req_failed` | < 1 % |
| `http_req_duration{kind:api}` p95 | < 500 ms |
| `http_req_duration{kind:playlist}`, `{kind:segment}`, `{kind:image}` p95 | < 1 s |
| `video_stalls` | 0 (the playhead caught up with the buffer) |
| `video_failures` | 0 (a video could not be played to the end) |
| `lessons_completed` | at least `USERS × LESSONS` (every session finished) |
| `auth_rate_limited` | 0 (a login hit the gateway's auth limit and was retried) |
| `checks` | > 99 % |

`video_startup_time` is the time from the playlist request to the first segment. Requests
are tagged `name` (endpoint pattern, e.g. `GET /content/courses/{id}`) and `kind`.

During a run, watch Grafana (http://localhost:3000): "Educator services" for request rate,
errors and latency per service, "Educator resources" for CPU and memory. k6 shares the
machine with the stack, so local results show relative limits, not production capacity.
Video segments mostly come from the gateway's cache after the first viewer, so these runs
mainly load the gateway, its auth subrequests and Content, not MinIO.

## Large runs

Without help, one k6 machine cannot start more than 4 students per second: the gateway
allows 5 auth requests per second per IP, and all of k6's students share one IP. With
sessions of a few minutes that caps a run at roughly a thousand students online at once.
Real students each have their own IP, so for large runs the limit is lifted for k6 only:

1. **Gateway key.** Put `LOADTEST_KEY=<32-100 characters of A-Z a-z 0-9 _ ->` in `.env`
   (`openssl rand -hex 32`) and recreate the gateway: `docker compose up -d gateway`.
   Requests with `X-Loadtest-Key: <that key>` then skip the auth limit; any other request,
   including a wrong or empty key, is limited as before. An invalid key stops the gateway
   at startup. **Never set it in production**: the key lets anyone bypass the login limit.
   Remove it and recreate the gateway after testing.
2. **Accounts in bulk.** `LT_PASSWORD=<password> loadtest/create-users.sh 10000` creates
   (or resets the password of) `loadtest-000` … `loadtest-9999` in under a second: it
   registers one throwaway account through the API and copies its password hash with SQL.
   The k6 setup then sees that the last account logs in and skips registration.
3. **Start fast, split the work.** Set `LOGIN_RATE` (e.g. 40: 10,000 students start within
   about 4 minutes; each login costs Core a bcrypt check, so watch Core's CPU) and run k6 in
   parts with `loadtest/run-segments.sh`, which passes the variables above by name:

```bash
export LT_PASSWORD=<password> LOADTEST_KEY=<key> USERS=10000 LOGIN_RATE=40
loadtest/run-segments.sh 4          # all 4 parts on this machine, in parallel
loadtest/run-segments.sh 5 2        # part 2 of 5, here; run parts 1..5 on 5 machines
```

On other machines set `BASE_URL=http://<gateway host>:8080/api/v1` (without it k6 joins
the local compose network), and give every part the same `USERS`, `LOGIN_RATE` and
password: each student keeps its account and its login slot however the run is split
(`vu.idInTest` is global across parts). Each part prints its own summary and thresholds;
the total `lessons_completed` check applies only to an unsplit run, and every run checks
`sessions_incomplete` = 0 instead. Watch the whole run in Grafana, which sees the server
side of all parts together.

Capacity: a k6 student took about 0.6 MB (280 MB for 500 VUs, measured locally), so
10,000 need about 6 GB across the k6 parts. Each student also downloads all of its videos
(about 50 MB for 4 lessons of the local course), so 10,000 students move about 500 GB
through the gateway, mostly from its cache, and k6 and the stack compete for the same CPU
when they share a machine. For results that mean something at that size, run k6 on other
machines than the stack.

## Reset progress

```bash
loadtest/reset-progress.sh
```

Deletes the lesson progress of **all** users (`user_progress` in core_db,
`lesson_completions` in content_db); users, courses and enrollments stay. Local use only.
Run it between runs, not during one.
