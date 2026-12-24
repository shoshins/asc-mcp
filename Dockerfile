# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.27.5-bookworm@sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd/ cmd/
COPY internal/ internal/
COPY scripts/collect-go-licenses.sh scripts/collect-go-licenses.sh
RUN CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" \
    go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o /out/asc-mcp ./cmd/asc-mcp
RUN CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" \
    bash scripts/collect-go-licenses.sh /out/licenses/go-modules
RUN set -eu; \
    case "$TARGETOS/$TARGETARCH" in \
      linux/amd64) digest=52d7d7c40829b5bcdcc150a4d73469925d586fdbb0d8ba91026be51247d0d0c6 ;; \
      linux/arm64) digest=dbe428f90d15113c3d3669c4d97631cef801bef953ff329a4a7bc4117364e836 ;; \
      *) echo "Unsupported target" >&2; exit 1 ;; \
    esac; \
    curl --fail --silent --show-error --proto '=https' --tlsv1.2 --location --retry 2 \
      "https://github.com/rorkai/App-Store-Connect-CLI/releases/download/7.21.1/asc_7.21.1_linux_${TARGETARCH}" \
      --output /out/asc; \
    echo "$digest  /out/asc" | sha256sum -c -; \
    chmod 0555 /out/asc /out/asc-mcp; \
    mkdir -p /out/licenses/go; \
    cp /usr/local/go/LICENSE /out/licenses/go/LICENSE
COPY LICENSE /out/licenses/asc-mcp/LICENSE
COPY licenses/ /out/licenses/upstream/

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /usr/share/zoneinfo /usr/share/zoneinfo
COPY --from=build /out/asc /usr/local/bin/asc
COPY --from=build /out/asc-mcp /usr/local/bin/asc-mcp
COPY --from=build /out/licenses/ /usr/share/licenses/
USER 65532:65532
ENV ASC_CLI_PATH=/usr/local/bin/asc TMPDIR=/tmp
ENTRYPOINT ["/usr/local/bin/asc-mcp"]
