# Moli engine image for Skixx profile containers.
#
# Runtime invariants are applied by internal/browser/ContainerLauncher:
#   --read-only --pids-limit 512 --cap-drop ALL
#   --security-opt no-new-privileges --security-opt seccomp=<embedded profile>
#   --tmpfs /tmp:rw,size=64m --tmpfs /dev/shm:rw,size=1g
#   --network <skixx-internal>
#   CDP is reached by the egress sidecar over the internal network
#
# Do not add --privileged, --network host, runtime socket mounts, or --no-sandbox.
FROM debian:bookworm-slim

ARG MOLI_VERSION
RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        ca-certificates \
        curl \
        libc6 \
        socat \
    && rm -rf /var/lib/apt/lists/* \
    && test -n "$MOLI_VERSION" \
    && curl -fsSL "https://github.com/lexmount/moli/releases/download/${MOLI_VERSION}/moli-x86_64-unknown-linux-gnu.tar.gz" -o /tmp/moli.tar.gz \
    && tar -xzf /tmp/moli.tar.gz -C /usr/local/bin moli \
    && chmod 0755 /usr/local/bin/moli \
    && rm -f /tmp/moli.tar.gz

RUN groupadd --gid 1000 skixx \
    && useradd --uid 1000 --gid 1000 --create-home --home-dir /home/skixx skixx \
    && mkdir -p /home/skixx/moli-profile /home/skixx/downloads \
    && chown -R 1000:1000 /home/skixx

COPY docker/moli-entrypoint.sh /usr/local/bin/skixx-moli
RUN chmod 0755 /usr/local/bin/skixx-moli

USER 1000:1000
WORKDIR /home/skixx

ENTRYPOINT ["/usr/local/bin/skixx-moli"]
CMD ["serve", "--host", "127.0.0.1", "--port", "9222", "--lazy", "--resource", "--profile-dir", "/home/skixx/moli-profile"]
