# syntax=docker/dockerfile:1
# The API image: the Go binary with the web app embedded (ADR-010).
# Build from the repository root: docker build -f apps/api/Dockerfile .

FROM node:24-slim AS web
ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0
WORKDIR /web
COPY apps/web/package.json apps/web/pnpm-lock.yaml ./
RUN --mount=type=cache,target=/root/.local/share/pnpm/store \
    corepack enable && pnpm install --frozen-lockfile
COPY apps/web ./
RUN pnpm build

FROM golang:1.26 AS api
WORKDIR /src
COPY apps/api/go.mod apps/api/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY apps/api ./
COPY --from=web /web/dist ./internal/web/dist
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /cvops-api ./cmd/cvops-api
# The notices of the Go modules in the binary (MIT and BSD ask copies to carry them);
# fails the build on a license outside the allowed ones.
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go run ./cmd/licenses -o /THIRD_PARTY_NOTICES.txt

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=api /cvops-api /usr/local/bin/cvops-api
COPY --from=api /THIRD_PARTY_NOTICES.txt /usr/share/doc/cvops-api/THIRD_PARTY_NOTICES.txt
COPY LICENSE /usr/share/doc/cvops-api/LICENSE
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s CMD ["cvops-api", "healthcheck"]
ENTRYPOINT ["cvops-api"]
