# Build context is the repo root (see docker-compose.yml): the service needs pkg/.
FROM golang:1.27.4 AS build
WORKDIR /src/content
COPY pkg/go.mod pkg/go.sum /src/pkg/
COPY content/go.mod content/go.sum ./
RUN go mod download
COPY pkg/ /src/pkg/
COPY content/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/api /api
EXPOSE 8082
ENTRYPOINT ["/api"]
