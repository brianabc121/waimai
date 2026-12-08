# One image for api, worker, migrate and seed (same Go module, different
# entrypoints), and a second one, target media, for the media container.
FROM golang:1.27.4-alpine3.24 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app/ $(go list ./cmd/... | grep -v '/cmd/media$') && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/media ./cmd/media

# The media container (docs/SECURITY_DESIGN.md Q18): ffmpeg for the voice
# messages, videos and stickers of the chats and the training videos,
# poppler for the pages of training PDFs (docs/TRAINING_DESIGN.md §12), and
# the reader of .xlsx files. No database, no key, no internet; docker compose
# build --target media. /work is where a large video is turned (TMPDIR).
FROM alpine:3.24 AS media
RUN apk add --no-cache ffmpeg poppler-utils && adduser -D -u 10002 media && mkdir /work && chown media /work
COPY --from=build /out/media /usr/local/bin/media
USER media
EXPOSE 8090
CMD ["media"]

# api, worker, migrate, seed, admin: no ffmpeg here, the media container
# does that work (MEDIA_URL).
FROM alpine:3.24
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 app
COPY --from=build /out/app/ /usr/local/bin/
USER app
EXPOSE 8080
CMD ["api"]
