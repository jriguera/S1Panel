# Builds and tests s1panel, then ships the static binary in a small image.
#
#   docker build -t s1panel .
#   docker build --build-arg GO_VERSION=1.22 -t s1panel .   # minimum supported
#   docker build --target test .                            # tests only
#
# Running it needs the LCD/LED devices, e.g.:
#   docker run --rm --privileged -v /dev:/dev -v /proc:/host/proc:ro \
#     -v $PWD/config.yaml:/etc/s1panel/config.yaml s1panel

ARG GO_VERSION=1.27
ARG VERSION=dev

FROM golang:${GO_VERSION}-bookworm AS build

WORKDIR /src
COPY src/go.mod src/go.sum ./
RUN go mod download

COPY src/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/s1panel ./cmd/s1panel

FROM build AS test
RUN go vet ./... && go test -race ./...

FROM debian:bookworm-slim

RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates systemd && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/s1panel /usr/local/bin/s1panel
COPY examples/ /usr/share/s1panel/examples/
ENTRYPOINT ["/usr/local/bin/s1panel"]
CMD ["--config", "/etc/s1panel/config.yaml"]
