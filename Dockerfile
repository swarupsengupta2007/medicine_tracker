# Stage 1: Build React SPA
FROM node:22-alpine AS frontend-builder
WORKDIR /src/frontend
COPY frontend/package*.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

# Stage 2: Build Go backend binary (pure Go SQLite, zero CGO)
FROM golang:alpine AS backend-builder
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/medtracker ./cmd/server

# Stage 3: Minimal single runtime container
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata wget poppler-utils \
    && addgroup -S app && adduser -S app -G app \
    && mkdir -p /data /app/frontend/dist \
    && chown -R app:app /data /app

WORKDIR /app
COPY --from=backend-builder /out/medtracker /app/medtracker
COPY --from=frontend-builder /src/frontend/dist /app/frontend/dist

ENV PORT=8080 \
    DB_PATH=/data/medtracker.db \
    STATIC_DIR=/app/frontend/dist

VOLUME ["/data"]
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8080/api/v1/health || exit 1

USER app
ENTRYPOINT ["/app/medtracker"]
