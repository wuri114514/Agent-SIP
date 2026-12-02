#!/usr/bin/env bash
# 构建 .deb：scripts/build-deb.sh [amd64|arm64]
# 产物：dist/release/agentsip_<版本>_<架构>.deb
set -euo pipefail

ARCH="${1:-amd64}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
VERSION="$(sed -n 's/^var version = "\(.*\)"/\1/p' "$ROOT/cmd/voicebridge/main.go")"
BIN="$ROOT/dist/voicebridge-linux-$ARCH"
OUTDIR="$ROOT/dist/release"

[ -f "$BIN" ] || { echo "缺少二进制：$BIN（先 make linux-$ARCH）" >&2; exit 1; }
mkdir -p "$OUTDIR"

STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT
PKG="$STAGE/agentsip_${VERSION}_${ARCH}"

mkdir -p "$PKG/DEBIAN" \
         "$PKG/opt/agentsip" \
         "$PKG/usr/lib/systemd/system" \
         "$PKG/usr/share/agentsip" \
         "$PKG/usr/share/doc/agentsip"

install -m 0755 "$BIN" "$PKG/opt/agentsip/voicebridge"
install -m 0644 "$ROOT/deploy/agentsip.service" "$PKG/usr/lib/systemd/system/agentsip.service"
install -m 0644 "$ROOT/deploy/config.example.json" "$PKG/usr/share/agentsip/config.example.json"

# 存储脚本、清理定时器与日志轮转（postinst 会部署到系统路径）
install -m 0755 "$ROOT/deploy/agentsip-rec-cleanup.sh" "$PKG/usr/share/agentsip/agentsip-rec-cleanup.sh"
install -m 0755 "$ROOT/deploy/agentsip-storage-apply.sh" "$PKG/usr/share/agentsip/agentsip-storage-apply.sh"
install -m 0644 "$ROOT/deploy/systemd/agentsip-rec-cleanup.service" "$PKG/usr/share/agentsip/agentsip-rec-cleanup.service"
install -m 0644 "$ROOT/deploy/systemd/agentsip-rec-cleanup.timer" "$PKG/usr/share/agentsip/agentsip-rec-cleanup.timer"

install -m 0644 "$ROOT/LICENSE" "$PKG/usr/share/doc/agentsip/LICENSE"
install -m 0644 "$ROOT/THIRD_PARTY_NOTICES.md" "$PKG/usr/share/doc/agentsip/THIRD_PARTY_NOTICES.md"
install -m 0644 "$ROOT/deploy/deb/copyright" "$PKG/usr/share/doc/agentsip/copyright"


sed -e "s/@VERSION@/$VERSION/" -e "s/@ARCH@/$ARCH/" \
    "$ROOT/deploy/deb/control.in" > "$PKG/DEBIAN/control"
chmod 0644 "$PKG/DEBIAN/control"

for s in postinst prerm postrm; do
    install -m 0755 "$ROOT/deploy/deb/$s" "$PKG/DEBIAN/$s"
done

# md5sums（Debian 规范建议）
( cd "$PKG" && find . -path ./DEBIAN -prune -o -type f -print \
    | sed 's|^\./||' | sort | xargs md5sum > DEBIAN/md5sums )
chmod 0644 "$PKG/DEBIAN/md5sums"

OUT="$OUTDIR/agentsip_${VERSION}_${ARCH}.deb"
dpkg-deb --build --root-owner-group -Zxz "$PKG" "$OUT" >/dev/null
( cd "$OUTDIR" && sha256sum "$(basename "$OUT")" > "$(basename "$OUT").sha256" )
echo "已生成：$OUT"
dpkg-deb -I "$OUT" | sed -n '1,12p'
