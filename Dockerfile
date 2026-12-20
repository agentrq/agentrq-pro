# Copyright 2026 Contextual, Inc. https://agentrq.com
# This notice may not be modified or removed.
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
# AgentRQ with every add-on here built in: agentrq's own Dockerfile, built
# from this repository with scripts/link.sh run first. The context is this
# repository with its agentrq submodule checked out.

# The build platform, as in agentrq's Dockerfile: the output is JavaScript
# and CSS, the same on every architecture, and Node under QEMU crashes.
FROM --platform=$BUILDPLATFORM node:26-alpine3.22 AS frontendbuild

RUN npm install -g npm@12.2.0
WORKDIR /src

COPY agentrq/frontend/package.json agentrq/frontend/package-lock.json agentrq/frontend/
RUN cd agentrq/frontend && npm ci --no-audit --no-fund

COPY . .
RUN sh scripts/link.sh && cd agentrq/frontend && npm run build

RUN apk add brotli
RUN sh agentrq/scripts/compress-web-build.sh agentrq/frontend/dist


# The build platform too: Go cross-compiles from GOARCH.
FROM --platform=$BUILDPLATFORM golang:1.27-bookworm AS build

WORKDIR /src
COPY go.mod go.sum ./
COPY agentrq/backend/go.mod agentrq/backend/go.sum agentrq/backend/
COPY agentrq/daemon agentrq/daemon
RUN go mod download

COPY . .
RUN sh scripts/link.sh

RUN rm -f agentrq/backend/cmd/server/.env* agentrq/backend/cmd/server/_storage/*.db && \
  rm -rf agentrq/backend/cmd/server/scripts agentrq/backend/cmd/server/public && \
  mkdir -p agentrq/backend/cmd/server/public

# The web build, which go build embeds along with cmd/server/_config.
COPY --from=frontendbuild /src/agentrq/frontend/dist agentrq/backend/cmd/server/public

ARG TARGETOS
ARG TARGETARCH
ENV GOOS=${TARGETOS}
ENV GOARCH=${TARGETARCH}
ENV CGO_ENABLED=0

# This release's version and the agentrq commit it is built from, which the
# server's logs carry in service.version with agentrq's own version:
# v0.3.5-0.27.13-1a2b3c4. A build given none leaves each out.
ARG PRO_VERSION=
ARG AGENTRQ_COMMIT=

# From this module, so the add-ons resolve: see scripts/link.sh.
RUN go build -v -ldflags="-w -s -X github.com/agentrq/agentrq/backend/internal/service/config.ProVersion=${PRO_VERSION} -X github.com/agentrq/agentrq/backend/internal/service/config.Commit=${AGENTRQ_COMMIT}" -o /agentrq github.com/agentrq/agentrq/backend/cmd/server
# Never a QA build: -tags agentrq_qa verifies license keys with a published
# key, so anyone could sign one.
RUN ! go version -m /agentrq | grep -q agentrq_qa

RUN echo "nobody:x:65534:65534:Nobody:/:" > /etc_passwd


FROM scratch

COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /agentrq /
COPY --from=build /etc_passwd /etc/passwd

USER nobody

CMD ["/agentrq"]
