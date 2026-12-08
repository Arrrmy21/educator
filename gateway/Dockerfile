# Build context is the repo root (see docker-compose.yml): the image needs web/ and gateway/.
FROM node:24-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM nginx:1.29-alpine
RUN rm -rf /usr/share/nginx/html/*
COPY gateway/nginx.conf /etc/nginx/nginx.conf
# Writes loadtest-key.conf at startup; LOADTEST_KEY (load tests only) turns on the exemption.
COPY --chmod=755 gateway/loadtest-key.sh /docker-entrypoint.d/40-loadtest-key.sh
COPY --from=web /web/dist /usr/share/nginx/html
