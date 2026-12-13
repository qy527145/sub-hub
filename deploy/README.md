# 部署（GCP / Debian 12）

SubHub 以单文件 + supervisor 运行，只监听 `127.0.0.1:18080`；nginx 对外提供
`https://sub.527145.xyz` 并只接受 Cloudflare 边缘 IP 的连接。域名由 Cloudflare
代理（橙云），源站不直接暴露给公网。

> 端口用 18080 而不是 8080：同机已有 gotty 监听 `*:8080`。

## 服务器布局

```
/opt/sub-hub/sub-hub              静态链接的 Go 二进制（前端已 go:embed 进去）
/opt/sub-hub/data/                SQLite + subhub.key（0700，属主 subhub）
/etc/supervisor/conf.d/sub-hub.conf
/etc/nginx/conf.d/sub-hub.conf
/etc/nginx/snippets/sub-hub-cloudflare-allow.conf
/var/log/sub-hub/                 supervisor 日志
/var/www/certbot/                 ACME webroot
```

前端通过 `//go:embed all:web/dist` 编进二进制，部署时只需要传一个 `sub-hub`
文件。`-web <dir>` 或 `SUBHUB_WEB_DIR` 可以临时覆盖为磁盘目录，便于开发调试。

运行用户为系统用户 `subhub`（`/usr/sbin/nologin`），supervisor 里 `umask=0077`。

## 出站网络（WARP）

这台 GCP 装了 `wg-quick@warp`，默认出站走 Cloudflare WARP。部分上游（例如
OK 云）的 WAF 会直接 403 掉 WARP / 云厂商出口，而且 Go 默认优先连 IPv6，
IPv6 默认路由同样走 WARP，会在 TLS 握手阶段被拒。

`subhub-warp-bypass` 给 uid 999（`subhub`）和 uid 33（`www-data`，nginx
worker）加两条策略路由：

- `ip rule add uidrange <uid>-<uid> lookup main priority 1000`：IPv4 走 GCP 原生出口
- `ip -6 rule add uidrange <uid>-<uid> unreachable priority 1000`：IPv6 直接不可达，
  让 Go 回退到 IPv4

优先级必须用 1000 这种小数字：`wg-quick@warp` 每次启动会把自己的规则
自动分配到 32742–32749 附近，如果绕过规则写在 32750 就会被它抢先匹配，
表现为又走回了 WARP、OK 云继续 TLS handshake failure。

nginx 的响应流量也走原生出口，避免大文件回源 Cloudflare 时绕一圈 WARP。

安装：

```bash
scp deploy/subhub-warp-bypass.sh gcp:/tmp/
scp deploy/subhub-warp-bypass.service deploy/subhub-warp-bypass-check.service \
    deploy/subhub-warp-bypass-check.timer gcp:/tmp/
ssh gcp 'install -m755 /tmp/subhub-warp-bypass.sh /usr/local/sbin/subhub-warp-bypass &&
  install -m644 /tmp/subhub-warp-bypass.service /tmp/subhub-warp-bypass-check.service \
    /tmp/subhub-warp-bypass-check.timer /etc/systemd/system/ &&
  rm -f /tmp/subhub-warp-bypass* &&
  systemctl daemon-reload &&
  systemctl enable --now subhub-warp-bypass.service subhub-warp-bypass-check.timer'
```

自愈机制：

- 主服务 `PartOf=wg-quick@warp.service`，`wg-quick` 重启后会自动重新应用规则
- `subhub-warp-bypass-check.timer` 每 2 分钟检查一次 uid 999 的实际路由；
  发现又走回 `warp` 设备就立即重加规则，并写一条 syslog
- 手动排查：

```bash
/usr/local/sbin/subhub-warp-bypass --check && echo OK
ip route get 1.1.1.1 uid 999          # 不应出现 dev warp
sudo -u subhub curl -4 -s https://api.ipify.org   # 应为 GCP 原生出口
journalctl -t subhub-warp-bypass -n 20 --no-pager
systemctl list-timers subhub-warp-bypass-check.timer
```

OK 云 API 必须用适配器默认的 `https://live.xn--fiqs8s96v5tnx40a.net/ur/ok`。
`okyun1.com` / `okyun2.com` 是官网域名，`/ur/ok` 路径对 curl 和 Go 客户端都返回
`403 Forbidden By WAF`，不要填进上游配置。

## 首次部署 / 更新

本地构建（先把前端打进 `web/dist`，再编译时 embed 进二进制）：

```bash
(cd web && bun run build)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
  -ldflags "-s -w -X main.version=$(git rev-parse --short HEAD)" \
  -o bin/sub-hub-linux .
```

上传并安装（只有一个文件）：

```bash
scp bin/sub-hub-linux gcp:/tmp/
ssh gcp 'install -m755 /tmp/sub-hub-linux /opt/sub-hub/sub-hub.new &&
  mv /opt/sub-hub/sub-hub.new /opt/sub-hub/sub-hub &&
  rm -f /tmp/sub-hub-linux &&
  supervisorctl restart sub-hub'
```

## supervisor

`deploy/sub-hub.supervisor.conf` 中的 `__ADMIN_PASSWORD__` 是首次创建 admin
账号时使用的密码；账号只创建一次，之后改密码请用面板，不需要改这里。

```bash
sed 's/__ADMIN_PASSWORD__/<你的密码>/' deploy/sub-hub.supervisor.conf |
  ssh gcp 'cat > /etc/supervisor/conf.d/sub-hub.conf && chmod 600 /etc/supervisor/conf.d/sub-hub.conf &&
           supervisorctl reread && supervisorctl update'
```

## nginx

```bash
scp deploy/sub-hub.nginx.conf gcp:/etc/nginx/conf.d/sub-hub.conf
scp deploy/cloudflare-allow.conf gcp:/etc/nginx/snippets/sub-hub-cloudflare-allow.conf
ssh gcp 'nginx -t && systemctl reload nginx'
```

要点：

- 白名单基于真实 TCP 对端地址（`allow` + `deny all`），所以**不要**用
  `real_ip_header CF-Connecting-IP` 改写 `$remote_addr`，否则白名单会拿访客 IP
  去比 Cloudflare 网段，直接全拒。真实访客 IP 通过 `X-Real-IP` /
  `X-Forwarded-For` 传给应用。
- 源站同时监听 80 和 443：80 用于 ACME 与 Flexible 模式回源，443 用 Let's
  Encrypt 证书。切到 Full (strict) 后可以把 80 的 `location /` 改成 301 跳转
  （文件里有注释说明）。
- Cloudflare 网段更新后运行 `deploy/update-cloudflare-ips.sh`，重新上传 snippet
  并 reload。

## 证书

```bash
ssh gcp 'certbot certonly --webroot -w /var/www/certbot -d sub.527145.xyz \
  --non-interactive --agree-tos --register-unsafely-without-email'
```

`certbot.timer` 负责续期，webroot 方式不需要停 nginx。

## Cloudflare SSL 模式

该 zone 在 2026-12-06 首次部署时是 **Flexible**，并决定保持该模式（HTTPS 访客
由 Cloudflare 回源到 80 明文）。源站已签好 Let's Encrypt 证书、443 已配置，
之后想切到 **Full (strict)** 时只需在 Cloudflare 控制台 → SSL/TLS → Overview
切换，无需改 nginx。

注意：IP 白名单只能限制“谁能连源站”，不能加密 Cloudflare→源站之间的公网链路。
保持 Flexible 时，这段链路上的订阅 token、登录凭据对路径上的监听者可见。
