# Stage 1: Build frontend
FROM node:22-alpine AS frontend
WORKDIR /app/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Stage 2: Build Go binary
FROM golang:1.26-alpine AS builder
RUN apk add --no-cache git
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend /app/web/dist ./internal/assets/dist
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /chatplatform-server ./cmd/server
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /chatui ./cmd/cli

# Stage 3: Runtime
FROM registry.access.redhat.com/ubi9/ubi-minimal:latest
RUN microdnf install -y shadow-utils && microdnf clean all
RUN useradd -r -u 1001 chatplatform
WORKDIR /app
COPY --from=builder /chatplatform-server /usr/local/bin/chatplatform-server
COPY --from=builder /chatui /usr/local/bin/chatui
COPY internal/platform/db/migrations /app/internal/platform/db/migrations
RUN mkdir -p /var/lib/chatplatform/uploads && chown -R 1001:0 /var/lib/chatplatform && chmod -R g=u /var/lib/chatplatform
ENV CHATPLATFORM_UPLOAD_DIR=/var/lib/chatplatform/uploads
USER 1001
EXPOSE 8080
ENTRYPOINT ["chatplatform-server"]
