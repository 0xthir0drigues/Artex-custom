# syntax=docker/dockerfile:1.7@sha256:a57df69d0ea827fb7266491f2813635de6f17269be881f696fbfdf2d83dda33e

ARG NODE_IMAGE=node:22-bookworm-slim@sha256:bb1bfa8eeb0ecbb463fc52f1b689d147b73f53cc57ab6cf0d22eb27504e27070
ARG GO_IMAGE=golang:1.26.11-bookworm@sha256:ea47ee45f1284d60f9cc09cb2c3bb4f508c256b640bd8bb30342ff13d1adcb52
ARG PYTHON_IMAGE=python:3.11.14-slim-bookworm@sha256:65a93d69fa75478d554f4ad27c85c1e69fa184956261b4301ebaf6dbb0a3543d
ARG RUNTIME_IMAGE=debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e
ARG PLAYWRIGHT_IMAGE=mcr.microsoft.com/playwright:v1.57.0-noble@sha256:3bed4b1a12f2338642f3d8cba28e291deef3c66bd4a964bbeb3e57bbff511dbd
ARG ALPINE_IMAGE=alpine:3.22@sha256:49340b346798875b5592e5d420241f2f9cfba5f47e62ebb1446a1b34734e898f
ARG POSTGRES_IMAGE=postgres:18-bookworm@sha256:e742a2668255221388004f3a42b6150a2103f5054ab3a4a93ae9e4f01e551c35
ARG KALI_IMAGE=kalilinux/kali-last-release@sha256:cdda98c7353ef45095010e35a3dd1a45e432383a47712cf2accf5fdcbc31e635

FROM ${NODE_IMAGE} AS web-deps
WORKDIR /src/web
COPY web/package.json web/package-lock.json web/.npmrc ./
RUN --mount=type=cache,id=artex-web-npm-v2,target=/root/.npm,sharing=locked \
    npm ci --ignore-scripts

FROM web-deps AS web-source
COPY --chown=node:node web/ ./
RUN chown node:node /src/web

FROM web-source AS web-test
USER node
ENV NEXT_TELEMETRY_DISABLED=1
RUN npm test
RUN npm run build:static

FROM web-test AS web-build

FROM ${GO_IMAGE} AS go-deps
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

FROM go-deps AS go-source
COPY . .

FROM go-source AS go-test
ENV CGO_ENABLED=0
CMD ["go", "test", "-p", "1", "-count=1", "./..."]

FROM go-source AS go-build
ARG VERSION=dev
ENV CGO_ENABLED=0
COPY --from=web-build /src/web/out/ /src/server/webui/dist/
RUN --network=none --mount=type=cache,target=/root/.cache/go-build \
    go build -tags embedui -trimpath \
      -ldflags="-s -w -X main.version=${VERSION}" \
      -o /out/artex ./cmd/artex

FROM go-source AS tool-runner-build
ENV CGO_ENABLED=0
RUN --network=none --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags="-s -w" -o /out/artex-tool-runner ./cmd/tool-runner

FROM ${KALI_IMAGE} AS ysoserial-runtime
RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      openjdk-21-jre-headless=21.0.13.1+2-1 \
    && rm -rf /var/lib/apt/lists/* \
    && install -d -o root -g root -m 0755 /opt/artex/ysoserial
ADD --checksum=sha256:2c9bddd6a1a4ec66c1078ea97dacb61eb66d1c41aec7b6d21e3c72214ce170f1 \
    https://github.com/frohoff/ysoserial/releases/download/v0.0.6/ysoserial-all.jar \
    /opt/artex/ysoserial/ysoserial-all.jar
RUN chmod 0444 /opt/artex/ysoserial/ysoserial-all.jar

FROM ${KALI_IMAGE} AS jdbc-client-build
RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      openjdk-21-jdk-headless=21.0.13.1+2-1 \
    && rm -rf /var/lib/apt/lists/*
COPY deploy/tool-runner/jdbc-client/JdbcQuery.java /src/JdbcQuery.java
RUN install -d -m 0755 /out \
    && javac --release 17 -d /out /src/JdbcQuery.java \
    && find /out -type f -exec chmod 0444 {} +

FROM ${KALI_IMAGE} AS jdbc-runtime
RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      openjdk-25-jre-headless=25.0.5.1+2-1 \
    && rm -rf /var/lib/apt/lists/*

FROM jdbc-client-build AS jdbc-test-driver-build
COPY qa/fixtures/FakeSolidDriver.java /src/qa/FakeSolidDriver.java
RUN install -d -m 0755 /fixture/classes /fixture/jars \
    && javac --release 17 -d /fixture/classes /src/qa/FakeSolidDriver.java \
    && jar --create --file /fixture/jars/fake-solid-driver.jar -C /fixture/classes . \
    && chmod 0444 /fixture/jars/fake-solid-driver.jar

FROM ${KALI_IMAGE} AS bbot-runtime
COPY deploy/tool-runner/requirements-bbot.lock /tmp/requirements-bbot.lock
COPY deploy/tool-runner/requirements-bbot-meteorjson.lock /tmp/requirements-bbot-meteorjson.lock
RUN sed -i 's/\r$//' /tmp/requirements-bbot.lock /tmp/requirements-bbot-meteorjson.lock \
    && apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get -o Acquire::Retries=5 install -y --no-install-recommends \
      gcc=4:16.2.0-1 \
      python3-dev=3.14.8-1 \
      python3-venv=3.14.8-1 \
    && python3 -m venv /opt/artex/bbot \
    && /opt/artex/bbot/bin/python -m pip install \
      --disable-pip-version-check \
      --no-cache-dir \
      --no-compile \
      --require-hashes \
      --requirement /tmp/requirements-bbot.lock \
    && /opt/artex/bbot/bin/python -m pip install \
      --disable-pip-version-check \
      --no-cache-dir \
      --no-compile \
      --require-hashes \
      --requirement /tmp/requirements-bbot-meteorjson.lock \
    && /opt/artex/bbot/bin/python -m pip uninstall --yes orjson \
    && /opt/artex/bbot/bin/python -c 'import bbot, meteorjson, orjson; assert bbot.__version__ == "3.1.0"; assert orjson is meteorjson' \
    && rm -rf /var/lib/apt/lists/* /tmp/requirements-bbot.lock /tmp/requirements-bbot-meteorjson.lock

FROM ${KALI_IMAGE} AS tool-runner
ARG TARGETARCH
ARG NUCLEI_TEMPLATES_VERSION=v10.5.4
ARG NUCLEI_TEMPLATES_SHA256=403b5f3f23386ff59f044f374206125f75d8f777af844c53af12e498a8dc88e2
LABEL org.opencontainers.image.title="Artex Kali Tool Runner" \
      org.opencontainers.image.description="Isolated argv-only penetration-testing tool service"
COPY deploy/tool-runner/packages.txt /tmp/tool-runner-packages.txt
COPY deploy/runtime/python-requirements.txt /tmp/requirements-runtime.txt
COPY --chown=root:root deploy/tool-runner/wordlists/ /opt/artex/wordlists/
ADD --checksum=sha256:6f0b70aabf747de592445a690281897eebbc45927e9264185d34ffb11637613b \
    https://github.com/assetnote/kiterunner/releases/download/v1.0.2/kiterunner_1.0.2_linux_amd64.tar.gz \
    /tmp/kiterunner-amd64.tar.gz
ADD --checksum=sha256:ec763297e1a9da49c06fc7853418e5839b03b2326204e7d2dde592f521eddd28 \
    https://github.com/assetnote/kiterunner/releases/download/v1.0.2/kiterunner_1.0.2_linux_arm64.tar.gz \
    /tmp/kiterunner-arm64.tar.gz
ADD --checksum=sha256:0f8c32aa9f67cea4312e5df81d48f72dc5daf57f3cc0ce09d67db78e23fbe451 \
    https://github.com/ticarpi/jwt_tool/archive/refs/tags/v2.3.0.tar.gz \
    /tmp/jwt-tool.tar.gz
ADD --checksum=sha256:83469274db24939b27a9b3a03d5298fec6f07408c3175dc0fc21d5ba206f51c8 \
    https://files.pythonhosted.org/packages/source/c/cprint/cprint-1.2.2.tar.gz \
    /tmp/cprint.tar.gz
RUN sed -i 's/\r$//' /tmp/tool-runner-packages.txt /tmp/requirements-runtime.txt \
    && apt-get update \
    && packages="$(tr '\n' ' ' < /tmp/tool-runner-packages.txt)" \
    && installed=false \
    && for attempt in 1 2 3; do \
         if DEBIAN_FRONTEND=noninteractive apt-get -o Acquire::Retries=5 install -y --no-install-recommends ${packages}; then installed=true; break; fi; \
         apt-get clean; \
         rm -f /var/cache/apt/archives/*.deb; \
       done \
    && test "${installed}" = true \
    && python3 -m pip install \
      --break-system-packages \
      --disable-pip-version-check \
      --root-user-action=ignore \
      --no-cache-dir \
      --no-compile \
      --only-binary=:all: \
      --require-hashes \
      --target /opt/artex/python \
      --requirement /tmp/requirements-runtime.txt \
    && case "${TARGETARCH}" in \
         amd64) tar -xzf /tmp/kiterunner-amd64.tar.gz -C /usr/local/bin kr ;; \
         arm64) tar -xzf /tmp/kiterunner-arm64.tar.gz -C /usr/local/bin kr ;; \
         *) echo "unsupported Kiterunner architecture: ${TARGETARCH}" >&2; exit 1 ;; \
       esac \
    && chmod 0755 /usr/local/bin/kr \
    && install -d -o root -g root -m 0755 /opt/artex/jwt-tool/app /opt/artex/jwt-tool/vendor \
    && tar -xzf /tmp/jwt-tool.tar.gz --strip-components=1 -C /opt/artex/jwt-tool/app \
    && tar -xzf /tmp/cprint.tar.gz --strip-components=1 -C /opt/artex/jwt-tool/vendor cprint-1.2.2/cprint \
    && chmod -R a+rX /opt/artex/jwt-tool /opt/artex/wordlists \
    && find /opt/artex/wordlists -type f -exec chmod 0444 {} + \
    && rm -rf /var/lib/apt/lists/* /tmp/tool-runner-packages.txt /tmp/requirements-runtime.txt \
      /tmp/kiterunner-amd64.tar.gz /tmp/kiterunner-arm64.tar.gz /tmp/jwt-tool.tar.gz /tmp/cprint.tar.gz \
    && groupadd --gid 10001 artex-runner \
    && useradd --uid 10001 --gid 10001 --no-create-home --home-dir /workspace --shell /usr/sbin/nologin artex-runner \
    && install -d -o artex-runner -g artex-runner -m 0700 /workspace \
    && curl --fail --show-error --location \
      --output /tmp/nuclei-templates.tar.gz \
      "https://github.com/projectdiscovery/nuclei-templates/archive/refs/tags/${NUCLEI_TEMPLATES_VERSION}.tar.gz" \
    && echo "${NUCLEI_TEMPLATES_SHA256}  /tmp/nuclei-templates.tar.gz" | sha256sum --check --strict \
    && install -d -o root -g root -m 0755 /opt/artex/nuclei-templates \
    && tar -xzf /tmp/nuclei-templates.tar.gz --strip-components=1 -C /opt/artex/nuclei-templates \
    && rm /tmp/nuclei-templates.tar.gz \
    # Remove every inherited setuid/setgid path before permitting file
    # capabilities. Only the audited network binaries below may acquire raw
    # socket access, and only when Compose retains NET_RAW in the bounding set.
    && find / -xdev -type f \( -perm -4000 -o -perm -2000 \) -exec chmod a-s {} + \
    && sh -c 'setcap -r /usr/bin/nmap 2>/dev/null || true'
COPY --from=ysoserial-runtime --chown=root:root /usr/lib/jvm/java-21-openjdk-${TARGETARCH}/ /opt/artex/java/
COPY --from=ysoserial-runtime --chown=root:root /etc/java-21-openjdk/ /etc/java-21-openjdk/
COPY --from=ysoserial-runtime --chown=root:root /etc/ssl/certs/java/ /etc/ssl/certs/java/
COPY --from=ysoserial-runtime --chown=root:root /opt/artex/ysoserial/ /opt/artex/ysoserial/
COPY --from=jdbc-client-build --chown=root:root /out/ /opt/artex/jdbc-client/
COPY --from=jdbc-runtime --chown=root:root /usr/lib/jvm/java-25-openjdk-${TARGETARCH}/ /opt/artex/jdbc-java/
COPY --from=jdbc-runtime --chown=root:root /etc/java-25-openjdk/ /etc/java-25-openjdk/
COPY --from=bbot-runtime --chown=root:root /opt/artex/bbot/ /opt/artex/bbot/
COPY --chown=root:root --chmod=0755 deploy/tool-runner/ysoserial /usr/local/bin/ysoserial
COPY --chown=root:root --chmod=0755 deploy/tool-runner/jwt_tool /usr/local/bin/jwt_tool
COPY --chown=root:root --chmod=0755 deploy/tool-runner/jdbc-query /usr/local/bin/jdbc-query
RUN install -d -o root -g root -m 0555 /opt/artex/operator-drivers \
    && find /opt/artex/java /opt/artex/jdbc-java /opt/artex/ysoserial /opt/artex/jdbc-client /etc/java-21-openjdk /etc/java-25-openjdk -type f \( -perm -4000 -o -perm -2000 \) -exec chmod a-s {} +
RUN install -m 0755 /usr/share/doc/python3-impacket/examples/GetNPUsers.py /usr/local/bin/impacket-GetNPUsers \
    && install -m 0755 /usr/share/doc/python3-impacket/examples/GetUserSPNs.py /usr/local/bin/impacket-GetUserSPNs \
    && install -m 0755 /usr/share/doc/python3-impacket/examples/lookupsid.py /usr/local/bin/impacket-lookupsid \
    && install -m 0755 /usr/share/doc/python3-impacket/examples/mssqlclient.py /usr/local/bin/impacket-mssqlclient \
    && install -m 0755 /usr/share/doc/python3-impacket/examples/ntlmrelayx.py /usr/local/bin/impacket-ntlmrelayx \
    && install -m 0755 /usr/share/doc/python3-impacket/examples/psexec.py /usr/local/bin/impacket-psexec \
    && install -m 0755 /usr/share/doc/python3-impacket/examples/rpcdump.py /usr/local/bin/impacket-rpcdump \
    && install -m 0755 /usr/share/doc/python3-impacket/examples/samrdump.py /usr/local/bin/impacket-samrdump \
    && install -m 0755 /usr/share/doc/python3-impacket/examples/secretsdump.py /usr/local/bin/impacket-secretsdump \
    && install -m 0755 /usr/share/doc/python3-impacket/examples/smbexec.py /usr/local/bin/impacket-smbexec \
    && install -m 0755 /usr/share/doc/python3-impacket/examples/wmiexec.py /usr/local/bin/impacket-wmiexec \
    && sed -i '1s|/usr/bin/env python$|/usr/bin/env python3|' /usr/local/bin/impacket-* \
    && install -d -m 0755 /tmp/netexec-home \
    && sh -ec 'HOME=/tmp/netexec-home nxc --version >/dev/null 2>&1 || test -d /tmp/netexec-home/.nxc' \
    && install -d -m 0755 /opt/artex/netexec-home \
    && mv /tmp/netexec-home/.nxc /opt/artex/netexec-home/.nxc \
    && rm -rf /tmp/netexec-home \
    && chmod -R a+rX /opt/artex/netexec-home
# Active Directory tooling added for the Red Team engagements. Isolated layer so
# a package-name/version issue here never breaks the pinned packages.txt install.
# Binaries exposed on PATH: ldeep, certipy-ad, bloodyAD, bloodhound-ce-python,
# bloodhound-python. netexec and impacket already ship via packages.txt.
RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get -o Acquire::Retries=5 install -y --no-install-recommends \
      ldeep \
      certipy-ad \
      bloodyad \
      bloodhound-ce-python \
      bloodhound.py \
    && rm -rf /var/lib/apt/lists/* \
    && find / -xdev -type f \( -perm -4000 -o -perm -2000 \) -exec chmod a-s {} +
RUN setcap cap_net_raw+ep /usr/lib/nmap/nmap \
    && setcap cap_net_raw+ep /usr/bin/masscan \
    && setcap cap_net_raw+ep /usr/bin/tcpdump \
    && setcap cap_net_raw+ep /usr/bin/ping
COPY --from=tool-runner-build --chown=root:root /out/artex-tool-runner /opt/artex/tool-runner
RUN ln -s /opt/artex /opt/security-tools
USER 10001:10001
WORKDIR /workspace
ENV ARTEX_TOOL_RUNNER_SOCKET=/run/tool-runner/runner.sock \
    ARTEX_TOOL_RUNNER_WORKSPACE=/workspace \
    WORDLISTS_DIR=/opt/security-tools/wordlists \
    PYTHONPATH=/workspace/python-packages:/opt/security-tools/python \
    PIP_TARGET=/workspace/python-packages \
    PIP_DISABLE_PIP_VERSION_CHECK=1 \
    PIP_NO_CACHE_DIR=1 \
    PIP_NO_INPUT=1 \
    PIP_CONFIG_FILE=/dev/null
HEALTHCHECK --interval=10s --timeout=5s --start-period=20s --retries=12 \
  CMD ["curl", "--fail", "--silent", "--unix-socket", "/run/tool-runner/runner.sock", "http://localhost/healthz"]
ENTRYPOINT ["/usr/bin/tini", "--", "/opt/security-tools/tool-runner"]

FROM ${PYTHON_IMAGE} AS python-runtime-deps
COPY deploy/runtime/python-requirements.txt /tmp/requirements-runtime.txt
RUN sed -i 's/\r$//' /tmp/requirements-runtime.txt \
    && python -m pip install \
      --disable-pip-version-check \
      --root-user-action=ignore \
      --no-cache-dir \
      --no-compile \
      --only-binary=:all: \
      --require-hashes \
      --target /opt/artex/python \
      --requirement /tmp/requirements-runtime.txt

FROM ${RUNTIME_IMAGE} AS runtime
ARG VERSION=dev
LABEL org.opencontainers.image.title="Artex" \
      org.opencontainers.image.description="AI-assisted penetration-testing automation platform" \
      org.opencontainers.image.version="${VERSION}"

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl python3 tini \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 10001 artex \
    && useradd --uid 10001 --gid 10001 --no-create-home --home-dir /var/lib/artex --shell /usr/sbin/nologin artex \
    && install -d -o artex -g artex -m 0750 /workspace/runtime-data /workspace/private \
    && ln -s /opt/artex /opt/security-tools

COPY --from=go-build --chown=root:root /out/artex /opt/artex/runtime-service
COPY --from=python-runtime-deps --chown=root:root /opt/artex/python/ /opt/artex/python/
COPY --chown=root:root skills/ /opt/artex/skills/

USER 10001:10001
WORKDIR /opt/security-tools
EXPOSE 8787 8788
VOLUME ["/workspace/runtime-data", "/workspace/private"]
ENV ARTEX_SKILL_DIR=/opt/security-tools/skills \
    PYTHONPATH=/opt/security-tools/python

HEALTHCHECK --interval=10s --timeout=3s --start-period=20s --retries=6 \
  CMD ["curl", "--fail", "--silent", "--show-error", "http://127.0.0.1:8787/api/health"]

ENTRYPOINT ["/usr/bin/tini", "--", "/opt/security-tools/runtime-service"]
CMD ["-addr", "0.0.0.0:8787", "-proxy", "0.0.0.0:8788", "-data", "/workspace/runtime-data", "-keys", "/workspace/private"]

FROM runtime AS python-runtime-test
COPY --chown=10001:10001 qa/scripts/python-runtime-smoke.py /opt/artex/python-runtime-smoke.py
ENTRYPOINT ["python3", "/opt/artex/python-runtime-smoke.py"]
CMD []

FROM ${NODE_IMAGE} AS smoke-test
WORKDIR /test
COPY qa/scripts/container-smoke.mjs ./container-smoke.mjs
USER node
CMD ["node", "container-smoke.mjs"]

FROM ${NODE_IMAGE} AS tool-runner-e2e-test
WORKDIR /test
COPY qa/scripts/tool-runner-e2e.mjs ./tool-runner-e2e.mjs
USER node
CMD ["node", "tool-runner-e2e.mjs"]

FROM tool-runner AS database-tooling-test
COPY --from=jdbc-test-driver-build --chown=root:root /fixture/jars/fake-solid-driver.jar /opt/artex/operator-drivers/fake-solid-driver.jar
COPY --chown=root:root --chmod=0555 qa/scripts/database-tooling-smoke.sh /opt/artex/database-tooling-smoke.sh
ENTRYPOINT ["/opt/artex/database-tooling-smoke.sh"]
CMD []

FROM ${NODE_IMAGE} AS browser-fixture
WORKDIR /fixture
COPY --chown=node:node qa/scripts/browser-fixture.mjs ./browser-fixture.mjs
USER node
CMD ["node", "browser-fixture.mjs"]

FROM ${NODE_IMAGE} AS browser-runner-e2e-test
WORKDIR /test
COPY --chown=node:node qa/scripts/browser-runner-e2e.mjs ./browser-runner-e2e.mjs
USER node
CMD ["node", "browser-runner-e2e.mjs"]

FROM ${NODE_IMAGE} AS browser-agent-e2e-test
WORKDIR /test
COPY --chown=node:node qa/scripts/browser-agent-e2e.mjs ./browser-agent-e2e.mjs
USER node
CMD ["node", "browser-agent-e2e.mjs"]

FROM ${NODE_IMAGE} AS searxng-agent-e2e-test
WORKDIR /test
COPY qa/scripts/searxng-agent-e2e.mjs ./searxng-agent-e2e.mjs
USER node
CMD ["node", "searxng-agent-e2e.mjs"]

FROM ${NODE_IMAGE} AS searxng-real-llm-e2e-test
WORKDIR /test
COPY qa/scripts/searxng-real-llm-e2e.mjs ./searxng-real-llm-e2e.mjs
USER node
CMD ["node", "searxng-real-llm-e2e.mjs"]

FROM ${NODE_IMAGE} AS llm-mock
WORKDIR /mock
COPY qa/scripts/mock-llm.mjs ./mock-llm.mjs
USER node
EXPOSE 8080
CMD ["node", "mock-llm.mjs"]

FROM ${NODE_IMAGE} AS gateway-key-init
WORKDIR /bootstrap
COPY deploy/litellm/gateway-key-init.mjs ./gateway-key-init.mjs
RUN install -d -o node -g node -m 0755 /var/lib/artex-gateway
USER node
CMD ["node", "gateway-key-init.mjs"]

FROM ${NODE_IMAGE} AS gateway-audit-test
WORKDIR /test
COPY qa/scripts/gateway-audit-test.mjs ./gateway-audit-test.mjs
USER node
CMD ["node", "gateway-audit-test.mjs"]

FROM ${NODE_IMAGE} AS gateway-privacy-test
WORKDIR /test
COPY qa/scripts/gateway-privacy-test.mjs ./gateway-privacy-test.mjs
USER node
CMD ["node", "gateway-privacy-test.mjs"]

FROM ${ALPINE_IMAGE} AS tls-init
RUN apk add --no-cache openssl \
    && addgroup -g 101 nginx \
    && adduser -D -H -u 101 -G nginx nginx
COPY deploy/tls/init.sh /usr/local/bin/tls-init
RUN chmod 0755 /usr/local/bin/tls-init
ENTRYPOINT ["/usr/local/bin/tls-init"]

FROM ${POSTGRES_IMAGE} AS demo-seed
COPY db/schema.sql /seed/schema.sql
COPY deploy/demo/seed.sql /seed/demo-seed.sql
COPY deploy/demo/seed.sh /usr/local/bin/demo-seed
RUN chmod 0755 /usr/local/bin/demo-seed
ENTRYPOINT ["/usr/local/bin/demo-seed"]

FROM ${PLAYWRIGHT_IMAGE} AS frontend-e2e-test
WORKDIR /test
COPY qa/browser/package.json qa/browser/package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund \
    && chown -R pwuser:pwuser /test
COPY --chown=pwuser:pwuser qa/browser/ ./
USER pwuser
CMD ["sh", "-c", "node login-loop.cjs && node frontend-baseline.cjs && node frontend-locale.cjs && node frontend-tabs.cjs && node frontend-crud.cjs && node frontend-chat.cjs && node assets-bulk-selection.cjs && node task-assets-bulk-selection.cjs"]

FROM ${PLAYWRIGHT_IMAGE} AS browser-runner
WORKDIR /opt/browser-runtime
COPY deploy/browser-runner/package.json deploy/browser-runner/package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund \
    && chown -R pwuser:pwuser /opt/browser-runtime
COPY --chown=pwuser:pwuser deploy/browser-runner/server.mjs ./server.mjs
USER pwuser
ENV ARTEX_BROWSER_RUNNER_SOCKET=/run/browser-runner/runner.sock \
    HOME=/home/pwuser
CMD ["node", "server.mjs"]
