# One image for api, worker, migrate and seed (same Go module, different entrypoints).
FROM golang:1.27.4-alpine3.24 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/...

FROM alpine:3.24
# ffmpeg turns the voice messages and videos of the rider chat into formats every phone plays
RUN apk add --no-cache ca-certificates tzdata ffmpeg && adduser -D -u 10001 app
COPY --from=build /out/ /usr/local/bin/
USER app
EXPOSE 8080
CMD ["api"]
