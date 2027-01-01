# Public bases, each pinned by version and digest so a rebuild takes the same bytes.
# Nothing here builds on the dev-base image (COI-3183). See docs/sirens-echo-deploy.md.
ARG GO_IMAGE=golang:1.25.4-bookworm@sha256:e17419604b6d1f9bc245694425f0ec9b1b53685c80850900a376fb10cb0f70cb
ARG TOOLS_IMAGE=debian:bookworm-20261027-slim@sha256:99c0b25c46d0214d5a2091092e7908907dcaecd6a962cde0ac700acee222b6f3

# ca-certificates is what the shipped image needs beyond the base. Nothing here composes a bundle: the
# bundles are committed under agent/bundles (COI-4978).
FROM ${TOOLS_IMAGE} AS tools
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates \
    && rm -rf /var/lib/apt/lists/*

FROM ${GO_IMAGE} AS build

USER root
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY agent ./agent
COPY agents ./agents
COPY .agents/skills ./.agents/skills
COPY docs ./docs
ARG SIRENS_ECHO_REVISION=
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags "-X github.com/coilyco/sirens-echo/internal/community.buildRevision=${SIRENS_ECHO_REVISION}" \
    -o /out/sirens-echo ./cmd/sirens-echo \
    && CGO_ENABLED=0 go build -trimpath -o /out/sirens-echo-policy-check ./cmd/sirens-echo-policy-check \
    && CGO_ENABLED=0 go build -trimpath -o /out/sirens-echo-prompt ./cmd/sirens-echo-prompt \
    && CGO_ENABLED=0 go build -trimpath -o /out/sirens-echo-access-check ./cmd/sirens-echo-access-check \
    && CGO_ENABLED=0 go build -trimpath -o /out/sirens-echo-slack-access-check ./cmd/sirens-echo-slack-access-check \
    && CGO_ENABLED=0 go build -trimpath -o /out/sirens-echo-definition-check ./cmd/sirens-echo-definition-check \
    && CGO_ENABLED=0 go build -trimpath -o /out/sirens-echo-intake ./cmd/sirens-echo-intake \
    && CGO_ENABLED=0 go build -trimpath -o /out/sirens-echo-law-seed ./cmd/sirens-echo-law-seed \
    && /out/sirens-echo-policy-check \
    && /out/sirens-echo-prompt --bundles agent/bundles
# Makes this stage's image id unique per publish run. See scripts/publish-image.sh.
ARG SIRENS_ECHO_BUILD_NONCE=
RUN echo "${SIRENS_ECHO_BUILD_NONCE}" > /tmp/.build-nonce

FROM tools

USER root
WORKDIR /app
COPY --from=build --chown=1000:1000 /out/sirens-echo /usr/local/bin/sirens-echo
# Deploy's CI invokes this against the ConfigMap before applying it, so it has
# to reach the released image and not only the build stage.
COPY --from=build --chown=1000:1000 /out/sirens-echo-access-check /usr/local/bin/sirens-echo-access-check
COPY --from=build --chown=1000:1000 /out/sirens-echo-slack-access-check /usr/local/bin/sirens-echo-slack-access-check
# The same shape, for the field where divergence from the image is a bug rather
# than a preference. Run from the image it compares a deploy-owned definition
# against the tree this image actually carries.
COPY --from=build --chown=1000:1000 /out/sirens-echo-definition-check /usr/local/bin/sirens-echo-definition-check
# The gateway intake, run as its own Deployment from this image.
COPY --from=build --chown=1000:1000 /out/sirens-echo-intake /usr/local/bin/sirens-echo-intake
# A one-off Job runs this next to the database, because the Postgres is ClusterIP only.
COPY --from=build --chown=1000:1000 /out/sirens-echo-law-seed /usr/local/bin/sirens-echo-law-seed
COPY --chown=1000:1000 agent /app/agent
# Definitions only. A wildcard would flatten them onto one path, so each is
# named, and TestTheImageShipsEveryDefinition holds the list complete.
COPY --chown=1000:1000 agents/echo/definition.yaml /app/agents/echo/definition.yaml
COPY --chown=1000:1000 .agents/skills /app/.agents/skills
# A wildcard here copies each root's contents rather than the root, flattening
# the tree, and a definition naming a root then crashes at startup. deploy#666.
RUN set -eu; \
    for root in /app/.agents/skills/*/; do \
      [ -f "${root}SKILL.md" ] || { echo "skill root ${root} lost its SKILL.md" >&2; exit 1; }; \
    done; \
    [ ! -e /app/.agents/skills/SKILL.md ] || \
      { echo "a SKILL.md landed at the skills root, so the tree was flattened" >&2; exit 1; }
USER 1000:1000
ENTRYPOINT ["/usr/local/bin/sirens-echo"]
