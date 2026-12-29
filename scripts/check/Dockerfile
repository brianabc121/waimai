# The tools of docker-compose.check.yml: the PostgreSQL of docker-compose.yml with the Go of the main Dockerfile, make,
# node, git, and what the tests of voices, videos and PDFs call.
FROM golang:1.27.5-alpine3.24 AS go
FROM postgres:16-alpine
COPY --from=go /usr/local/go /usr/local/go
ENV PATH=/go/bin:/usr/local/go/bin:$PATH GOPATH=/go GOTOOLCHAIN=local
RUN apk add --no-cache ca-certificates coreutils findutils grep tar make git nodejs ffmpeg poppler-utils
