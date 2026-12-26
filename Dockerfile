# One static, CGO-free binary with the dashboard embedded.
FROM --platform=$BUILDPLATFORM node:24-alpine AS web
WORKDIR /web
RUN corepack enable && corepack prepare pnpm@12.26.0 --activate
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY web ./
RUN pnpm build

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY api api
COPY cmd cmd
COPY docs docs
COPY internal internal
COPY migrations migrations
COPY --from=web /web/dist ./internal/webui/dist
ARG VERSION=dev
ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT
RUN mkdir -p /out/data
RUN if [ "$TARGETARCH" = "arm" ] && [ -n "$TARGETVARIANT" ]; then \
      CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/crowsnest ./cmd/crowsnest; \
    else \
      CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/crowsnest ./cmd/crowsnest; \
    fi

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/crowsnest /crowsnest
COPY --from=build --chown=65532:65532 /out/data /data
ENV CROWSNEST_DATA_DIR=/data
LABEL org.opencontainers.image.source="https://github.com/Dvorinka/crowsnest" \
      org.opencontainers.image.licenses="MIT"
EXPOSE 8080
ENTRYPOINT ["/crowsnest"]
CMD ["serve"]
