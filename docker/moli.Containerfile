# Moli engine image for Skixx profile containers.
#
# Runtime invariants are applied by internal/browser/ContainerLauncher:
#   --read-only --pids-limit 512 --cap-drop ALL
#   --security-opt no-new-privileges --security-opt seccomp=<embedded profile>
#   --tmpfs /tmp:rw,size=64m --tmpfs /dev/shm:rw,size=1g
#   --network <skixx-internal>
#   CDP is reached by the egress sidecar over the internal network
#
# The profile directory is a writable bind mount. Moli writes its profile lock
# at /home/skixx/moli-profile/moli-profile.lock inside that mount.
#
# Do not add --privileged, --network host, runtime socket mounts, or --no-sandbox.
FROM debian:bookworm-slim

ARG MOLI_VERSION=v1.1.35
ARG MOLI_SHA256=e159031746519639418e8f608d7fd5eb87000832e8298bdd3ba1896f106b7df0
RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        ca-certificates \
        curl \
        fontconfig \
        fonts-liberation \
        libc6 \
        libstdc++6 \
        socat \
    && rm -rf /var/lib/apt/lists/* \
    && test -n "$MOLI_VERSION" \
    && test -n "$MOLI_SHA256" \
    && curl -fsSL "https://github.com/lexmount/moli/releases/download/${MOLI_VERSION}/moli-x86_64-unknown-linux-gnu.tar.gz" -o /tmp/moli.tar.gz \
    && echo "${MOLI_SHA256}  /tmp/moli.tar.gz" | sha256sum -c - \
    && tar -xzf /tmp/moli.tar.gz -C /tmp \
    && install -m 0755 "/tmp/moli-v${MOLI_VERSION#v}-x86_64-unknown-linux-gnu/moli" /usr/local/bin/moli \
    && mkdir -p /usr/share/doc/moli \
    && cp -R "/tmp/moli-v${MOLI_VERSION#v}-x86_64-unknown-linux-gnu/licenses" /usr/share/doc/moli/ \
    && cp "/tmp/moli-v${MOLI_VERSION#v}-x86_64-unknown-linux-gnu/LICENSE-APACHE" /usr/share/doc/moli/ \
    && cp "/tmp/moli-v${MOLI_VERSION#v}-x86_64-unknown-linux-gnu/LICENSE-MIT" /usr/share/doc/moli/ \
    && rm -rf /tmp/moli.tar.gz "/tmp/moli-v${MOLI_VERSION#v}-x86_64-unknown-linux-gnu"

RUN groupadd --gid 1000 skixx \
    && useradd --uid 1000 --gid 1000 --create-home --home-dir /home/skixx skixx \
    && mkdir -p /home/skixx/moli-profile /home/skixx/downloads \
    && chown -R 1000:1000 /home/skixx \
    && chmod 0700 /home/skixx/moli-profile /home/skixx/downloads

COPY docker/moli-entrypoint.sh /usr/local/bin/skixx-moli
COPY docker/THIRD_PARTY_NOTICES.md /usr/share/doc/skixx/THIRD_PARTY_NOTICES.md
RUN chmod 0755 /usr/local/bin/skixx-moli

USER 1000:1000
WORKDIR /home/skixx

ENTRYPOINT ["/usr/local/bin/skixx-moli"]
CMD ["serve", "--host", "127.0.0.1", "--port", "9222", "--lazy", "--resource", "--profile-dir", "/home/skixx/moli-profile"]
