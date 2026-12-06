#!/usr/bin/env bash
# Regenerate deploy/cloudflare-allow.conf from Cloudflare's published ranges.
# Run after Cloudflare changes its edge ranges; then reinstall the snippet and
# reload nginx:
#   ./deploy/update-cloudflare-ips.sh
#   scp deploy/cloudflare-allow.conf gcp:/etc/nginx/snippets/sub-hub-cloudflare-allow.conf
#   ssh gcp 'nginx -t && systemctl reload nginx'
set -euo pipefail
cd "$(dirname "$0")"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
curl -fsS https://www.cloudflare.com/ips-v4 -o "$tmp/v4"
curl -fsS https://www.cloudflare.com/ips-v6 -o "$tmp/v6"

{
  echo "# Generated from https://www.cloudflare.com/ips-v4 and /ips-v6"
  echo "# Included inside SubHub server blocks: origin only accepts Cloudflare edge IPs."
  echo "# Refresh with deploy/update-cloudflare-ips.sh when Cloudflare publishes changes."
  awk 'NF { print "allow " $0 ";" }' "$tmp/v4"
  awk 'NF { print "allow " $0 ";" }' "$tmp/v6"
  echo "deny all;"
} > cloudflare-allow.conf

echo "wrote $(pwd)/cloudflare-allow.conf"
