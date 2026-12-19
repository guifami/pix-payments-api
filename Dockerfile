FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /api ./cmd/api

FROM alpine:3.22
RUN adduser -D -H app
USER app
COPY --from=build /api /api
ENV GIN_MODE=release
EXPOSE 8000
HEALTHCHECK --interval=5s --timeout=3s --retries=20 CMD wget -qO- http://127.0.0.1:${APP_PORT:-8000}/health || exit 1
ENTRYPOINT ["/api"]
