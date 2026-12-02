# Agent-SIP 镜像
#
# 构建（在仓库根目录）：
#   docker build -t agentsip:1.0.0 .
#   docker buildx build --platform linux/arm64 -t agentsip:1.0.0-arm64 .
#
# 运行（目前用 host 网络，方便 AudioSocket 与后续 SIP/RTP）：
#   docker run -d --name agentsip --restart unless-stopped --network host \
#     -v agentsip-etc:/etc/agentsip -v agentsip-models:/opt/agentsip/models \
#     agentsip:1.0.0
FROM ubuntu:24.04

# 构建时可用 --build-arg APT_MIRROR=cn.archive.ubuntu.com 加速（国内网络）
ARG APT_MIRROR="archive.ubuntu.com"

# buildx 会自动注入 TARGETARCH；普通 docker build 时默认 amd64
ARG TARGETARCH=amd64
ENV DEBIAN_FRONTEND=noninteractive

# Agent-SIP 自身只需要音频转码与 HTTPS 出网
RUN if [ -f /etc/apt/sources.list.d/ubuntu.sources ]; then \
        sed -i "s|archive.ubuntu.com|${APT_MIRROR}|g; s|security.ubuntu.com|${APT_MIRROR}|g" /etc/apt/sources.list.d/ubuntu.sources; \
    elif [ -f /etc/apt/sources.list ]; then \
        sed -i "s|archive.ubuntu.com|${APT_MIRROR}|g; s|security.ubuntu.com|${APT_MIRROR}|g" /etc/apt/sources.list; \
    fi \
 && apt-get update \
 && apt-get install -y --no-install-recommends \
        ffmpeg curl ca-certificates \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --system --no-create-home --shell /usr/sbin/nologin agentsip

COPY dist/voicebridge-linux-${TARGETARCH} /opt/agentsip/voicebridge
COPY deploy/config.example.json /usr/share/agentsip/config.example.json
COPY docker/entrypoint.sh /usr/local/bin/agentsip-entrypoint

RUN chmod 0755 /opt/agentsip/voicebridge /usr/local/bin/agentsip-entrypoint \
 && mkdir -p /opt/agentsip/models /etc/agentsip/tls /etc/agentsip/backups /var/lib/agentsip \
 && chown -R agentsip:agentsip /opt/agentsip /etc/agentsip /var/lib/agentsip

# 8080 控制台（独立 SIP 落地后再暴露 5060/udp 与 RTP 端口段）
EXPOSE 8080/tcp

VOLUME ["/etc/agentsip", "/opt/agentsip/models", "/var/lib/agentsip"]

HEALTHCHECK --interval=30s --timeout=3s --start-period=20s --retries=3 \
  CMD curl -sk -o /dev/null -w '%{http_code}' https://127.0.0.1:8080/api/status \
      | grep -qE '200|401' || exit 1

ENTRYPOINT ["/usr/local/bin/agentsip-entrypoint"]
