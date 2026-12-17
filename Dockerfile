# Multi-stage build: compile the Go app in a builder image, then copy only the binary, the
# migrations and the frontend into a small runtime image.

# Both base images are pinned to a version and a digest (the digest is what Docker pulls; the
# tag is for people). A tag can be repointed at a new build, a digest cannot, so a rebuild gives
# the same base. To update one, pull the new tag, take its digest from
# `docker buildx imagetools inspect <image>:<tag>` and change both.
#
# The Go version matches the go directive in go.mod; a plain golang:1.26 can be an older patch
# release than that, and Go would then download the right toolchain on every build.
FROM golang:1.26.12@sha256:5f240956f965ebed294243ca174e775f8357e25d3a7bce8923d69c0909b08f7f AS builder
WORKDIR /app
# Dependencies first, so editing code does not re-download them.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# -trimpath removes the build machine's file paths from the binary (smaller, and the same
# binary from any directory).
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -o /server ./cmd/server

FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e
WORKDIR /
COPY --from=builder /server /server
# --chmod fixes the permissions in the image whatever they were in the checkout: a checkout made
# with a strict umask (027, 077) would otherwise give files nobody but root can read, and the
# non-root user below could not read the migrations.
COPY --chmod=0755 migrations /migrations
COPY --chmod=0755 web /web
EXPOSE 8080
# Run as an unprivileged user, so a bug in the app does not hand an attacker root in the
# container. The ID is a number with no matching account on purpose: the app only reads
# /migrations and /web (readable by everyone, see above) and writes nothing to disk, so it needs
# no home directory, and any other user ID would work as well.
USER 10001:10001
ENTRYPOINT ["/server"]
