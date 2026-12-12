# Cross-compiles on the build platform, so multi-arch builds need no emulation.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# nodynamic: always use the bundled libwebp, never a system one, so output is reproducible.
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -tags nodynamic -trimpath -ldflags "-s -w" -o /assetgen ./cmd/assetgen

# static + CA certificates + /tmp; nothing else.
FROM gcr.io/distroless/static-debian12
LABEL org.opencontainers.image.source="https://github.com/BPL-v2/assetgen" \
      org.opencontainers.image.description="Generates the static assets BPL repos consume"
COPY --from=build /assetgen /usr/local/bin/assetgen
# Mount the repo at /work and a persistent cache at /cache:
#   docker run --rm --user "$(id -u):$(id -g)" -v "$PWD:/work" -v ~/.cache/assetgen:/cache ghcr.io/bpl-v2/assetgen sync
ENV ASSETGEN_CACHE=/cache
WORKDIR /work
ENTRYPOINT ["assetgen"]
CMD ["sync"]
