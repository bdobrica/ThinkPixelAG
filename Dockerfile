FROM --platform=$BUILDPLATFORM golang:1.26.12-alpine3.24@sha256:331a6c8bb44067c328e5bf9b1dece056b1583432ece8f14fd160166c12fc98ef AS build

ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG REVISION=unknown

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY migrations/ ./migrations/
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build \
    -trimpath -buildvcs=false \
    -ldflags "-s -w -X main.version=${VERSION} -X main.revision=${REVISION}" \
    -o /out/thinkpixelag ./cmd/thinkpixelag
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build \
    -trimpath -buildvcs=false \
    -ldflags "-s -w -X main.version=${VERSION} -X main.revision=${REVISION}" \
    -o /out/thinkpixelag-migrate ./cmd/thinkpixelag-migrate

RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build \
    -trimpath -buildvcs=false -ldflags "-s -w" \
    -o /out/thinkpixelag-operator ./cmd/thinkpixelag-operator

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

ARG VERSION=dev
ARG REVISION=unknown
ARG CREATED=unknown

LABEL org.opencontainers.image.title="ThinkPixelAG" \
      org.opencontainers.image.description="Agent governance and lifecycle control plane" \
      org.opencontainers.image.source="https://github.com/bdobrica/ThinkPixelAG" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.created=$CREATED \
      org.opencontainers.image.version=$VERSION \
      org.opencontainers.image.revision=$REVISION

COPY --from=build --chown=65532:65532 /out/thinkpixelag /thinkpixelag
COPY --from=build --chown=65532:65532 /out/thinkpixelag-migrate /thinkpixelag-migrate
COPY --from=build --chown=65532:65532 /out/thinkpixelag-operator /thinkpixelag-operator
COPY --from=build --chown=65532:65532 /src/migrations /migrations

USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/thinkpixelag"]
