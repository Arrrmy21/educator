# Requirements

## Overview

Educator is a course-based educational platform. Users browse and enroll in courses containing text, images, and streamed video. The system is designed as a production-grade microservices architecture to handle high load — load balancing, caching, CDN, and observability are first-class concerns.

## Users & Personas

| Persona | Description | Key needs |
|---------|-------------|-----------|
| Student | End user consuming courses | Browse courses, watch videos, read content, track progress |
| Admin | Content creator and platform manager | Create and manage courses, lessons, and media via the web UI or the API |

## Core Flows

### Flow: Browse and consume a course
1. Student browses available courses.
2. Student enrolls in a course.
3. Student opens a lesson (text, images, or video).
4. Video streams with chunked delivery and caching.
5. Progress is tracked and displayed (progress bar).
6. Student completes the course.

### Flow: Create a course (admin)
1. Admin logs in (web UI admin pages or the API; see [ADR-0006](adr/0006-admin-web-pages.md)).
2. Admin creates a course with metadata.
3. Admin adds lessons with text/images/video: uploads a file to Media, then attaches it to the lesson.
4. Admin publishes the course.

## Non-Functional Requirements

- **Load**: designed for high concurrency; load testing will determine limits and drive optimization
- **Latency**: **OPEN QUESTION** — targets to be derived from load testing baseline
- **Availability**: design for graceful degradation under load
- **Data retention**: no policy required
- **Compliance**: none

## Integrations

| System | Direction | Protocol | Purpose |
|--------|-----------|----------|---------|
| PostgreSQL | read/write | TCP | Primary data store |
| Redis | read/write | TCP | Caching, sessions |
| S3-compatible (MinIO) | read/write | HTTP | Media storage (videos, images) |
| Kafka | pub/sub | TCP | Async communication between services |

## Observability

- **Metrics**: Prometheus + Grafana
- **Logging**: Grafana Loki (centralized, searchable logs across all services)
- **Tracing**: Jaeger (distributed request tracing across microservices)
- All tools Dockerized, sharing the Grafana UI.

## Constraints

- **Budget**: zero (all free/open-source tooling; MinIO instead of AWS S3)
- **Team**: solo developer + AI agents
- **Timeline**: open-ended
- **Deployment**: Docker Compose locally; CI/CD pipeline triggered by merge to main for future server deployment; no Kubernetes

## Non-Goals

- No real payments or billing
- No real security hardening (no OAuth2 providers, no Google accounts — simple JWT auth)
- No multi-tenancy
- No i18n / localization
- No mobile apps in initial scope (web browser only)
- Not a commercial product

## Open Questions

- [ ] Specific latency targets (p50, p99) — to be derived from load testing baseline
- [ ] Server rental specs and provider — when moving beyond local Docker Compose
- [ ] CDN strategy — self-hosted (Nginx caching layer) vs external; decide during video streaming service design
- [ ] Load testing tool — k6, Gatling, Locust, or custom
