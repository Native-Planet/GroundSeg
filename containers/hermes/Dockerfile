ARG HERMES_IMAGE=nousresearch/hermes-agent:v1.0.8@sha256:9e2becbb852d515be0261ae813bffbfc5bd0389446e90e7518f93b4d58be90a0
ARG TLON_APPS_REF=8d3a03f4144997dab5f41dcacce7aea6a6313f6c
ARG HERMES_LCM_REF=49e99a272d2d461e5c90732e7ef2bc20e96f0826

FROM node:24.22.1-bookworm-slim AS tlon
ARG TLON_APPS_REF
ARG HERMES_LCM_REF

RUN apt-get update \
  && apt-get install -y --no-install-recommends ca-certificates git \
  && npm install -g pnpm@11.9.0 bun@1.3.14

WORKDIR /opt/tlon-apps
RUN git init \
  && git fetch --depth=1 https://github.com/tloncorp/tlon-apps.git "${TLON_APPS_REF}" \
  && git checkout --detach FETCH_HEAD \
  && pnpm install --filter @tloncorp/tlon-skill... --frozen-lockfile --ignore-scripts \
  && pnpm --filter @tloncorp/api build \
  && cd packages/tlon-skill \
  && version="$(node -p "require('./package.json').version")" \
  && bun build scripts/main.ts --compile --outfile /usr/local/bin/tlon --define "__VERSION__=\"${version}\""

WORKDIR /opt/lcm
RUN git init \
  && git fetch --depth=1 https://github.com/stephenschoettler/hermes-lcm.git "${HERMES_LCM_REF}" \
  && git checkout --detach FETCH_HEAD \
  && rm -rf .git

FROM ${HERMES_IMAGE}
ARG HERMES_AGENT_REF=a6a705983d77be85fa50121eb5f7768f4f6c321d
ARG HERMES_LCM_REF
ARG TLON_APPS_REF

LABEL org.opencontainers.image.title="NativePlanet Hermes Tlon"
LABEL org.opencontainers.image.description="Hermes Agent with the Tlon platform adapter and tlon CLI"
LABEL org.opencontainers.image.source="https://github.com/Native-Planet/GroundSeg"
LABEL org.nativeplanet.hermes.agent-ref="${HERMES_AGENT_REF}"
LABEL org.nativeplanet.hermes.lcm-ref="${HERMES_LCM_REF}"
LABEL org.nativeplanet.hermes.tlon-apps-ref="${TLON_APPS_REF}"

ENV HERMES_AGENT_DIR=/opt/hermes
ENV TLON_ADAPTER_DIR=/opt/tlon-apps/packages/hermes-tlon-adapter
ENV TLON_CLI=/usr/local/bin/tlon
ENV TLON_SKILL_PATH=/opt/tlon-apps/packages/tlon-skill/SKILL.md
ENV HERMES_WORKSPACE=/workspace
ENV HERMES_CONTAINER_HOME=/workspace/home
ENV HERMES_DASHBOARD=1
ENV HERMES_DASHBOARD_HOST=0.0.0.0
ENV HERMES_DASHBOARD_PORT=9119
ENV HERMES_MODEL_PROVIDER=openrouter
ENV HERMES_MODEL=deepseek/deepseek-v4-flash
ENV TLON_TELEMETRY=false
ENV TERMINAL_ENV=local
ENV TERMINAL_CWD=/workspace
ENV TERMINAL_LOCAL_PERSISTENT=true
ENV TERMINAL_TIMEOUT=180
ENV TERMINAL_MAX_FOREGROUND_TIMEOUT=900

# The base image ships an s6 dispatcher at /usr/bin/tini. GroundSeg supervises the gateway in tmux.
RUN apt-get update \
  && apt-get install -y --no-install-recommends tini \
  && rm -rf /var/lib/apt/lists/*

RUN python3 -c 'import json, os; assert json.load(open("install-stamp.json"))["commit"] == os.environ["HERMES_AGENT_REF"]'

COPY --from=tlon /opt/lcm /opt/hermes/plugins/context_engine/lcm
COPY --from=tlon /opt/tlon-apps/packages/hermes-tlon-adapter /opt/tlon-apps/packages/hermes-tlon-adapter
COPY --from=tlon /opt/tlon-apps/packages/tlon-skill/SKILL.md /opt/tlon-apps/packages/tlon-skill/
COPY --from=tlon /opt/tlon-apps/packages/tlon-skill/references /opt/tlon-apps/packages/tlon-skill/references
COPY --from=tlon /opt/tlon-apps/packages/openclaw/skills/tlon-product-guide /opt/tlon-apps/packages/openclaw/skills/tlon-product-guide
COPY --from=tlon /usr/local/bin/tlon /usr/local/bin/tlon
COPY --chmod=755 entrypoint.sh /usr/local/bin/hermes-tlon-entrypoint

VOLUME [ "/workspace" ]
WORKDIR /workspace
RUN tlon --help >/dev/null && python3 -c 'import aiohttp, yaml'

ENTRYPOINT ["/usr/bin/tini", "-g", "--", "/usr/local/bin/hermes-tlon-entrypoint"]
CMD ["gateway", "run", "--replace", "--accept-hooks"]
