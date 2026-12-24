# Obscura engine image for Skixx stateless browser work.
#
# Runtime invariants are applied by internal/browser/ContainerLauncher:
#   --read-only --pids-limit 512 --cap-drop ALL
#   --security-opt no-new-privileges --security-opt seccomp=<embedded profile>
#   --tmpfs /tmp:rw,size=64m --tmpfs /dev/shm:rw,size=1g
#   --network <skixx-internal>
#   CDP is reached by the egress sidecar over the internal network
#
# The stealth archive includes render and stealth features. OBSCURA_CDP_TOKEN
# is required at runtime and is never placed in container arguments or labels.
#
# Do not add --privileged, --network host, runtime socket mounts, or --no-sandbox.
FROM debian:bookworm-slim

ARG OBSCURA_VERSION=v0.2.9
ARG OBSCURA_SHA256=4404ed0ca6f96152a1f57aae2dc3dd41e138da16ac5182d03cdec97a2de28d2f
RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        ca-certificates \
        curl \
        libc6 \
    && rm -rf /var/lib/apt/lists/* \
    && test -n "$OBSCURA_VERSION" \
    && test -n "$OBSCURA_SHA256" \
    && curl -fsSL "https://github.com/h4ckf0r0day/obscura/releases/download/${OBSCURA_VERSION}/obscura-x86_64-linux-stealth.tar.gz" -o /tmp/obscura.tar.gz \
    && echo "${OBSCURA_SHA256}  /tmp/obscura.tar.gz" | sha256sum -c - \
    && tar -xzf /tmp/obscura.tar.gz -C /usr/local/bin obscura obscura-worker \
    && chmod 0755 /usr/local/bin/obscura /usr/local/bin/obscura-worker \
    && rm -f /tmp/obscura.tar.gz

RUN groupadd --gid 1000 skixx \
    && useradd --uid 1000 --gid 1000 --create-home --home-dir /home/skixx skixx \
    && mkdir -p /home/skixx/obscura-storage \
    && chown -R 1000:1000 /home/skixx \
    && chmod 0700 /home/skixx/obscura-storage

COPY docker/obscura-entrypoint.sh /usr/local/bin/skixx-obscura
COPY docker/THIRD_PARTY_NOTICES.md /usr/share/doc/skixx/THIRD_PARTY_NOTICES.md
RUN chmod 0755 /usr/local/bin/skixx-obscura

USER 1000:1000
WORKDIR /home/skixx

ENTRYPOINT ["/usr/local/bin/skixx-obscura"]
CMD ["serve", "--host", "0.0.0.0", "--port", "9222", "--stealth", "--storage-dir", "/home/skixx/obscura-storage"]
