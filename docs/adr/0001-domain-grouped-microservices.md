# ADR-0001: Domain-Grouped Microservices

**Status**: Accepted
**Date**: 2026-12-04

## Context

The platform needs a service architecture that supports independent scaling, clear ownership boundaries, and high-load scenarios — while remaining operable by a solo developer.

## Options Considered

### Option A: Fine-grained microservices (6 services)
- Pros: maximum isolation, independent scaling per function
- Cons: high operational overhead, many inter-service calls, 4+ databases to manage solo

### Option B: Domain-grouped microservices (3 services + gateway)
- Pros: real service boundaries with manageable operational cost, can split further later
- Cons: some coupling within grouped domains (auth + users + progress share a DB)

### Option C: Modular monolith + media service
- Pros: simplest to operate, minimal network overhead
- Cons: limited independent scaling, doesn't exercise microservice patterns in production

## Decision

Option B — three domain services plus an API gateway:

- **API Gateway**: routing, rate limiting, JWT validation, CORS
- **Core Service**: authentication, user management, progress tracking
- **Content Service**: courses, lessons, curriculum structure
- **Media Service**: upload, storage, video streaming, image serving

Each service owns its data store. Services communicate synchronously via REST through the gateway, and asynchronously via Kafka events.

## Consequences

- Core and Content need Kafka events for cross-domain data (e.g., enrollment, lesson completion)
- Core Service groups auth + users + progress; if progress becomes a bottleneck under load, it can be extracted into its own service along existing module boundaries
- Media Service scales independently — its I/O profile (streaming, large uploads) differs from the other services
