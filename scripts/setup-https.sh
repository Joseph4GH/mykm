#!/usr/bin/env bash
# 为 RDKM 前端 nginx（方案 A）生成自签 TLS 证书，写入 deploy/certs/。
#
# 用法：
#   scripts/setup-https.sh                # CN=localhost，含 127.0.0.1 / ::1 / 本机名 / 局域网 IP
#   scripts/setup-https.sh kb.example.com # 指定主机名或域名
#   FORCE=1 scripts/setup-https.sh        # 覆盖已有证书
#
# 生成后重启前端容器生效：
#   docker compose up -d --force-recreate frontend
#
# 正式证书无需本脚本：直接把 fullchain.pem 与 privkey.pem 放到 deploy/certs/。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CERT_DIR="$ROOT/deploy/certs"
CN="${1:-${HTTPS_CN:-localhost}}"
DAYS="${DAYS:-825}"

mkdir -p "$CERT_DIR"

if [[ -f "$CERT_DIR/fullchain.pem" && -f "$CERT_DIR/privkey.pem" && "${FORCE:-0}" != "1" ]]; then
  echo "证书已存在：$CERT_DIR"
  echo "如需重新生成：FORCE=1 scripts/setup-https.sh ${CN}"
  exit 0
fi

# SAN 必须覆盖客户端实际访问的地址，否则即使加入信任库也会报名称不匹配。
SAN="DNS:localhost,DNS:$(hostname),IP:127.0.0.1,IP:::1"
LAN_IP="$(ipconfig getifaddr en0 2>/dev/null || true)"
[[ -z "$LAN_IP" ]] && LAN_IP="$(ipconfig getifaddr en1 2>/dev/null || true)"
[[ -n "$LAN_IP" ]] && SAN="$SAN,IP:$LAN_IP"
[[ "$CN" != "localhost" ]] && SAN="DNS:$CN,$SAN"
[[ -n "${EXTRA_SAN:-}" ]] && SAN="$SAN,$EXTRA_SAN"

openssl req -x509 -newkey rsa:2048 -nodes -sha256 -days "$DAYS" \
  -keyout "$CERT_DIR/privkey.pem" \
  -out "$CERT_DIR/fullchain.pem" \
  -subj "/CN=$CN" \
  -addext "subjectAltName=$SAN" \
  -addext "keyUsage=critical,digitalSignature,keyEncipherment" \
  -addext "extendedKeyUsage=serverAuth" \
  -addext "basicConstraints=critical,CA:TRUE" 2>/dev/null

chmod 600 "$CERT_DIR/privkey.pem"
chmod 644 "$CERT_DIR/fullchain.pem"

echo "已生成自签证书"
echo "  证书：$CERT_DIR/fullchain.pem"
echo "  私钥：$CERT_DIR/privkey.pem"
echo "  CN=$CN  有效期 ${DAYS} 天"
echo "  SAN=$SAN"
echo
echo "后续步骤："
echo "  1) 重启前端：docker compose up -d --force-recreate frontend"
echo "  2) 浏览器信任：security add-trusted-cert -d -r trustRoot \\"
echo "       -k ~/Library/Keychains/login.keychain-db $CERT_DIR/fullchain.pem"
echo "  3) Node 系 MCP 客户端需额外指向该证书："
echo "       export NODE_EXTRA_CA_CERTS=$CERT_DIR/fullchain.pem"
