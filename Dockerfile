FROM node:26-alpine AS frontend
RUN npm install -g pnpm@11.9.0
WORKDIR /app/frontend
COPY frontend/package.json frontend/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY frontend/ ./
RUN pnpm vite build

FROM golang:1.26-alpine AS backend
WORKDIR /app/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -o /server ./cmd/server

FROM gcr.io/distroless/static-debian12
USER nonroot:nonroot
COPY --from=backend /server /server
COPY --from=frontend /app/frontend/dist /app/dist
ENV SERVER_ADDR=:8080 \
    STATIC_DIR=/app/dist
EXPOSE 8080
ENTRYPOINT ["/server"]
