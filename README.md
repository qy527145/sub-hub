# SubHub

一个自托管的 **订阅管理中心**：把买到的机场订阅抓取、解析、缓存下来，转换成不同客户端需要的格式，再把转换结果以独立 token 的形式分发给其他人，并提供流量额度、到期时间与套餐流水。

- 场景一：机场订阅下载失败、格式不兼容、客户端不认。SubHub 用缓存、自动识别、多格式转换和自定义适配器兜底。
- 场景二：一个人用不完订阅。SubHub 把同一个订阅组包装成多条独立链接，每条链接可单独限额、限时、停用、轮换。
- 技术栈：**Go + React + SQLite**，Bun 管理前端和常用脚本，单机可跑。

> 这是一个单管理员的订阅枢纽，不是完整的支付/多租户机场系统。它的分发计量依赖节点后端上报，具体边界见 [流量计量与限制](#流量计量与限制)。

## 功能

- **多上游管理**：远程 URL（支持备用地址、独立 UA、请求头、代理）、直接粘贴内容，或**客户端 API 登录**（自动登录、刷新 token、取配置与用量）。
- **API 登录上游**：内置 OK 云客户端预设，账号密码/refresh token 加密保存，自动处理 token 过期与刷新失败后的重新登录。
- **内容自动识别**：Clash YAML、Base64 订阅、URI 列表、sing-box JSON、V2Ray JSON、Surge 配置。
- **多格式输出**：Clash / Clash Meta、Clash Provider、sing-box、Base64、明文 URI、Surge。
- **节点加工**：按名称正则包含/排除、按协议类型过滤、正则重命名、前缀、去重、名称唯一化。
- **个人订阅组**：每个转换组有独立所有者链接，不受额度限制。
- **分发给他人**：每个接收者一条 token、一个上报密钥、独立额度/到期/重置周期，可停用和轮换。
- **流量计量**：HTTP 上报接口，按接收者累计流量并写入日统计；超额或到期后拒绝订阅拉取。
- **套餐与订单**：定义额度/时长/价格，开通时写订单流水；支持续费、退款标记（不接支付网关）。
- **自定义适配器**：服务端 JavaScript 沙箱（goja），把任意文本映射成统一节点，适配非标准机场。
- **可观测性**：仪表盘、流量趋势、额度预警、Top 用户、上游健康、订阅访问日志与流量上报日志。
- **安全性**：管理员 HttpOnly 会话 Cookie、登录限流、同源 + CSRF 头校验、独立 token/上报密钥、密钥轮换。

## 快速开始

### 环境

- Go **1.26+**
- Bun **1.2+**
- 现代浏览器

Windows 下如果 MSVC/Go 环境已经配好，直接：

```bash
bun install
bun run dev
```

打开 <http://localhost:5173>。Vite 会把 `/api`、`/sub`、`/sub-qr` 代理到 API，Go 文件变更会自动重启 API。

端口、数据库路径等本地配置集中在根目录的 **`subhub.config.json`**，改这一处即可：

```json
{
  "addr": "127.0.0.1:8080",   // API 监听地址（改端口就改这里）
  "webPort": 5173,            // Vite 开发服务器端口
  "db": "data/subhub.db"      // SQLite 路径
}
```

`bun run dev` 和 `bun run start` 都会读取它；临时覆盖用环境变量 `SUBHUB_ADDR` / `SUBHUB_DB` / `SUBHUB_WEB_PORT`，命令行 `-addr` / `-db` 优先级最高。

首次启动会创建管理员：

- 用户名：`admin`
- 密码：`admin123`
- 登录后会强制修改密码。

想换初始账号，在第一次启动前设置：

```bash
SUBHUB_ADMIN_USER=you SUBHUB_ADMIN_PASSWORD='a-long-password' bun run dev
```

### 生产构建

```bash
bun run build     # 构建 web/dist 并编译 bin/sub-hub(.exe)，前端 embed 进二进制
bun run start     # 启动二进制，地址/DB 取自 subhub.config.json，直接服务内置前端
```

也可以直接指定参数：

```bash
./bin/sub-hub -addr 0.0.0.0:8080 -db data/subhub.db
```

需要临时替换前端（调试或热更新）时，用 `-web <dir>` 或 `SUBHUB_WEB_DIR` 指向磁盘目录。

### 脚本

| 命令 | 说明 |
| --- | --- |
| `bun run dev` | API + Vite，前后端热更新，Go 变更重启 |
| `bun run build` | 构建前端并编译 Go 二进制到 `bin/` |
| `bun run start` | 运行已构建的二进制（没有则 `go run .`） |
| `bun run test` | `go test ./...` |
| `bun run typecheck` | 前端 TypeScript 检查 |
| `bun run dev:api` | 只启动 Go API |
| `bun run dev:web` | 只启动 Vite |

## 使用流程

### 1. 添加“上游订阅”

进入 **上游订阅 → 添加上游**：

- **远程地址**：机场给你的订阅 URL。可配置备用地址（主地址失败时顺序重试）、抓取代理、自定义 UA/Headers。
- **手动内容**：把下载好的订阅文件内容直接粘贴进来，适合机场地址已失效但文件还在的情况。
- **格式**：默认「自动识别」。如果识别失败，可以显式指定，或选「自定义 JS 适配器」。
- **刷新间隔**：0 表示仅手动刷新。自动刷新失败不会清除上一次成功的节点缓存。

添加后会立即抓取一次；支持 304 条件请求、失败回退缓存。上游卡片可以查看缓存节点、手动刷新、启停和删除。

### 2. 创建“订阅转换组”

进入 **订阅转换 → 新建订阅组**：

- 选择上游；不选表示使用全部已启用上游。
- 设置节点名包含/排除正则、协议类型白名单/黑名单、重命名规则、前缀和去重。
- 选择默认输出格式；`auto` 会根据客户端 UA 自动选择。
- 保存后可「预览输出」，直接查看节点列表和生成的配置文本。
- 每个订阅组有一条 **所有者链接**（例如 `/sub/<token>`），不受流量额度限制。

### 3. 分发给接收者

进入 **分发与计量 → 新增接收者**：

- 绑定一个订阅组。
- 设置流量额度（GB，0 表示不限）、到期时间、重置周期（不重置/每天/每周/每月，按 UTC）。
- 选择套餐时，会覆盖额度/期限并生成一条已支付订单。
- 创建完成后会得到：
  - 订阅链接 `/sub/<recipient-token>`
  - 上报密钥 `report_key`
- 可随时重置已用流量、更换密钥（旧链接立即失效）、停用或删除。

订阅组下如果还有接收者，不能直接删除订阅组。

### 4. 套餐与订单

**套餐与订单** 里定义价格（以“分”存储）、额度、有效天数、重置周期。给接收者「开通/续费套餐」时会：

- 额度重置为套餐值，已用流量清零；
- 到期时间从 `max(now, 当前到期时间)` 顺延；
- 生成一条已支付订单，用于对账；
- 订单可标记退款，但**不会自动收回接收者额度或拉黑订阅**。

没有接支付网关，适合熟人分发、手动收款或内部记账。

### 5. API 登录上游（客户端协议）

有些机场不提供标准订阅地址，只给客户端 API。SubHub 支持把这类接口配置成上游：

1. **上游订阅 → 添加上游 → 订阅来源选择「API 登录」**。
2. 预设选择 **OK 云（OK-Client）**，会自动填入：
   - 登录：`/auth/login`
   - 刷新：`/auth/refresh`
   - 配置：`/configuration`（返回 `data.format = mihomo`，`data.content` 为 Mihomo YAML）
   - 用量：`/me`
3. 填写客户端登录邮箱、密码（推荐；refresh token 会被服务端轮换，可选填），点击「抓取并测试解析」。
4. 保存后看到节点数、套餐用量与 token 状态。
5. 当 `/me` 返回剩余流量时，订阅输出会在最前面插入一个 **“剩余流量：xx GB”** 展示节点。它复用第一个真实节点的连接参数，只改名字（类似 v2board 的信息伪节点）；选中它会连接到该真实节点。OK 预设默认开启，可在 API 配置 JSON 中用 `quota_info_node` 关闭。

凭据与 token 会使用 AES-256-GCM 加密后写入 SQLite。密钥默认在数据目录的 `subhub.key`（与 `subhub.db` 同级），也可以通过 `SUBHUB_SECRET_KEY` 提供 base64 的 32 字节密钥。**备份数据库时请同时备份 `subhub.key`**；密钥丢失后需要重新填写 API 密码。

API 上游的配置是声明式的 JSON（在编辑页可直接改），关键字段：

| 字段 | 说明 |
| --- | --- |
| `login_url` / `refresh_url` / `config_url` / `me_url` | 四个接口地址 |
| `login_body` / `refresh_body` | 请求体模板，支持 `{{email}}`、`{{password}}`、`{{refresh_token}}`、`{{client_id}}`、`{{device_name}}` |
| `login_headers` / `refresh_headers` / `config_headers` / `me_headers` | 请求头 |
| `content_path` | 从配置响应中提取节点文本的 JSON 路径，默认 `data.content` |
| `format_path` | 配置响应里的格式提示，`mihomo` 会映射到 Clash |
| `sha256_path` + `verify_content` | 校验节点文本完整性 |
| `quota_info_node` | 是否插入“剩余流量”展示节点；OK 预设默认开启 |
| `access_token_path` / `refresh_token_path` / `expires_in_path` | token 字段路径 |
| `idempotency` | 登录/刷新时自动发送 `Idempotency-Key` |

当前 OK 云 API 的登录/刷新响应可能是 `data` 包裹，也可能字段直接在上层；代码会先按路径取，找不到时再递归查找 `access_token` / `refresh_token`，对响应包裹变化比较宽容。

当前实现从 `data.content` 中提取节点（`proxies`），分组和规则由 SubHub 按自己的模板重新生成，不会原样保留 OK 客户端配置里的数千条规则。需要完整透传原始 Mihomo 配置时，可以再增加一个「原样输出」模式。

> 这是针对客户端私有 API 的兼容层。若机场升级客户端协议、换域名或改字段名，只需要在上游的 API 配置 JSON 里调整路径/地址，不需要改代码。若需要完全不同的请求流程（多步签名、动态 nonce），建议用「格式适配器」的思路再扩展。

### 6. 自定义适配器

当机场返回自研 JSON、嵌套 Base64、特殊文本时：

1. 进入 **格式适配器 → 新建适配器**。
2. 写一个 `parse(ctx)` 函数，把结果映射为统一节点数组。
3. 用「测试内容」和「运行测试」验证。
4. 在上游编辑中把格式设为「自定义 JS 适配器」，并选中它。
5. 刷新上游，节点会进入正常转换/过滤/分发链路。

### 7. 设置

- **公开访问地址**：生成订阅链接用。反向代理/自定义域名时务必填写，例如 `https://sub.example.com`。
- **默认 UA / 超时 / 全局代理**：控制所有上游抓取；上游可单独覆盖。
- **客户端更新间隔**：写入订阅响应头 `Profile-Update-Interval`。
- **修改管理员密码**：更新后其他设备会话失效。

## 订阅接口

```
GET /sub/<token>                 # 自动选择（所有者或接收者 token）
GET /sub/<token>?target=clash    # 指定输出
GET /sub/<token>?flag=clash      # 按客户端标识覆盖 UA 检测
GET /sub/<token>/sub.yaml        # 路径扩展名也可指定格式
GET /sub/<token>?view=info       # 浏览器信息页
```

### 格式选择优先级

`target` 查询参数 > 路径扩展名 > 订阅组默认 target > UA 自动识别。

UA 自动识别：

| UA 关键字 | 输出 |
| --- | --- |
| `clash` / `stash` / `meta` / `flclash` | Clash YAML |
| `sing-box` / `singbox` / `sfa` / `sfi` / `sft` / `hiddify` | sing-box JSON |
| `surge` / `surfboard` | Surge |
| 其他（v2rayN、Shadowrocket、浏览器等） | Base64 |

### target 取值

`clash`、`clash-provider`、`singbox`、`base64`、`uri`、`surge`。

别名：`clash-meta`/`stash` → `clash`，`sing-box` → `singbox`，`v2ray`/`mixed` → `base64`，`provider` → `clash-provider`。

### 响应头

- `Subscription-Userinfo: upload=0; download=<已用字节>; total=<额度字节>; expire=<Unix 秒>`
  - 接收者链接会带；所有者链接不带。额度 0 表示不限；无到期时间时省略 `expire`。
- `Profile-Update-Interval: <小时>`
- `Profile-Web-Page-Url: <订阅信息页>`
- `Cache-Control: no-store`
- `X-SubHub-Format: <实际输出格式>`

浏览器直接打开链接且没有指定 `target` 时，会看到用量/到期信息页；指定 `?target=clash` 等参数时直接返回配置。

## 支持格式

### 输入

| 格式 | 说明 |
| --- | --- |
| `clash` | Clash / Clash Meta YAML 的 `proxies`（也支持纯节点数组） |
| `base64` | Base64 编码的 URI 列表；也支持 Base64 包裹的 Clash/sing-box/Surge 文档 |
| `uri` | 明文 URI 列表 |
| `singbox` | sing-box JSON `outbounds` |
| `v2ray` | V2Ray JSON `outbounds` |
| `surge` | Surge `[Proxy]` 配置 |
| `ssd` | `ssd://`（shadowsocksd） |
| `sip008` | SIP008 / Shadowsocks Android JSON |
| `custom` | JavaScript 适配器 |
| `auto` | 内容嗅探 + 多解析器回退 |

内置 URI 协议：`ss`、`ssr`、`vmess`、`vless`、`trojan`、`hysteria`、`hysteria2`/`hy2`、`tuic`、`socks5`、`http(s)`。VLESS / TUIC / REALITY 在原始 subconverter 中并不支持，这里是额外实现。

### 输出

| target | 内容 |
| --- | --- |
| `clash` | 带 `proxies`、两个分组和基础规则（内网/CN 直连）的 Clash YAML |
| `clash-provider` | 仅 `proxies:`，可作为 provider 使用 |
| `singbox` | outbounds + selector + direct + route.final |
| `base64` | Base64 编码的 URI 列表 |
| `uri` | 明文 URI 列表 |
| `surge` | `[Proxy]`、`[Proxy Group]`、`[Rule]` |

跨格式转换是有损的：同一格式尽量保留原始节点字段（例如 Clash→Clash 直接沿用原始 YAML 节点），跨格式只映射通用字段。WireGuard 等冷门协议仅尽量保留原格式。

## 自定义适配器契约

适配器在服务端 goja 沙箱中执行，**没有网络、文件或进程访问**，4 秒超时。

```js
function parse(ctx) {
  // ctx.body        string   原始响应正文
  // ctx.contentType string
  // ctx.url         string
  // ctx.headers     object
  //
  // 辅助函数：
  // b64decode(s), b64encode(s), lines(s), console.log(...)

  const data = JSON.parse(ctx.body);

  return (data.proxy_list || []).map((p) => ({
    type: p.kind,          // ss / ssr / vmess / vless / trojan / hysteria2 / tuic / socks5 / http
    name: p.remark,
    server: p.host,
    port: Number(p.port),

    // ss
    cipher: p.method,
    password: p.secret,

    // vmess / vless / tuic
    uuid: p.uuid,
    alter_id: p.alter_id || 0,
    flow: p.flow,
    security: p.security,  // vmess 加密方式，或 vless 的 tls / reality

    // 传输层
    network: p.network,    // ws / grpc / h2
    tls: Boolean(p.tls),
    sni: p.sni,
    host: p.host_header,
    path: p.path,
    service_name: p.service_name,

    // REALITY
    public_key: p.pbk,
    short_id: p.sid,
    fingerprint: p.fp,
    skip_cert_verify: Boolean(p.skip_cert_verify),

    // hysteria2
    obfs: p.obfs,
    obfs_password: p.obfs_password,
  }));
}
```

返回值可以是数组，也可以是 `{ nodes: [...] }` 或 `{ proxies: [...] }`。每个节点至少要有 `type`、`name`、`server`、`port`；协议必填凭据见上。脚本也可以 `return { error: "..." }` 直接报错。

除了运行时 JS 适配器，还可以在 Go 侧实现 `subscription.Parser` 接口并注册到 `NewRegistry()`，用于编译期扩展（见 `internal/subscription/registry.go`）。

## 流量计量与限制

### 为什么需要上报

SubHub 只能看到“订阅文件被谁拉取了”，看不到客户端后续的代理流量。要按接收者计流量，必须由**节点后端**在连接结束时调用上报接口。

- 如果你自己运营节点/中转：在节点侧鉴权后上报该接收者对应的流量。
- 如果只是转发别人的机场账号：SubHub **无法**知道每一个接收者实际用了多少上游流量（机场只认你的账号），此时可以用到期时间、停用、密钥轮换和订阅拉取审计来管理，但无法精确分摊流量。
- 需要精确计量时，可以让每个接收者使用独立的上游账号，或自己搭一层节点/中转让流量经过可控后端。

### 上报接口

```
POST /api/v1/traffic/report
X-Report-Key: <接收者 report_key>
Content-Type: application/json
```

```bash
curl -X POST 'https://sub.example.com/api/v1/traffic/report' \
  -H 'X-Report-Key: YOUR_REPORT_KEY' \
  -H 'Content-Type: application/json' \
  -d '{"upload": 12345, "download": 67890}'
```

- 数值单位是**字节**，每次传**增量**，不是累计值。
- 也可以使用 `Authorization: Bearer <report_key>`。
- 返回 `used_bytes`、`quota_bytes`、`remaining_bytes`、`expired`、`quota_exceeded`。
- 同时支持表单：`upload=...&download=...&report_key=...`。
- 上报会同步写入 `traffic_reports` 明细和 `usage_daily` 日聚合。

### 配额与到期执行

- 接收者订阅拉取时检查：启用状态、到期时间、已用流量。
- 超出额度或到期后返回 **403**，同时带 `Subscription-Userinfo`，方便客户端显示原因。
- 重置周期按 UTC 计算：`daily` 按自然日、`weekly` 按 ISO 周、`monthly` 按自然月；重置只清 `used_bytes`，不改额度/到期。
- **限制边界**：已经被客户端下载到本地的节点配置不会因为 SubHub 拒绝刷新而失效；要真正断开必须控制节点侧（例如按用户下发节点或中转鉴权）。SubHub 能保证“下一次刷新拿不到新配置”，不能保证“已发出的配置不可用”。这是纯订阅分发系统的固有限制，也是与 v2board 这类“节点面板”最大的差异。

## 配置

本地开发用 `subhub.config.json` 集中配置（`addr` / `webPort` / `db`），`bun run dev`、`bun run start` 都会读取。下面的环境变量和命令行参数可在其上覆盖：

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `SUBHUB_ADDR` / `-addr` | `subhub.config.json` 的 `addr`（缺省 `0.0.0.0:8080`） | 监听地址 |
| `SUBHUB_DB` / `-db` | `subhub.config.json` 的 `db`（缺省 `data/subhub.db`） | SQLite 路径 |
| `SUBHUB_WEB_PORT` | `subhub.config.json` 的 `webPort` | 仅开发模式：Vite 端口 |
| `SUBHUB_WEB_DIR` / `-web` | 空（使用内置前端） | 覆盖为磁盘上的前端目录 |
| `SUBHUB_ADMIN_USER` | `admin` | 首次启动创建的管理员用户名 |
| `SUBHUB_ADMIN_PASSWORD` | `admin123` | 首次启动密码；保持默认会强制登录后修改 |
| `SUBHUB_SECRET_KEY` | 空 | API 凭据加密密钥（base64 32 字节）；留空使用数据目录下的 `subhub.key` |

### 面板设置（写入 SQLite）

| key | 说明 |
| --- | --- |
| `site_name` | 站点名称 |
| `public_base_url` | 订阅链接公开根地址；留空按请求推断 |
| `default_user_agent` | 上游默认 UA |
| `upstream_timeout` | 抓取超时秒数 |
| `http_proxy` | 全局抓取代理 `http(s)://` / `socks5://` |
| `auto_refresh` | 是否后台自动刷新 |
| `refresh_on_subscribe` | 客户端每次拉取订阅时是否先回源刷新上游（默认 `1`；设为 `0` 只用缓存） |
| `refresh_interval` | 新建上游的默认刷新间隔（秒） |
| `sub_update_interval` | 客户端更新间隔（小时） |
| `currency` | 默认币种 |

## 部署

### Nginx 反向代理

```nginx
server {
    listen 443 ssl;
    server_name sub.example.com;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

然后在设置里把「公开访问地址」填成 `https://sub.example.com`。

### systemd 示例

```ini
[Unit]
Description=SubHub
After=network.target

[Service]
WorkingDirectory=/opt/sub-hub
ExecStart=/opt/sub-hub/bin/sub-hub -addr 127.0.0.1:8080 -db /opt/sub-hub/data/subhub.db
Restart=on-failure
User=subhub

[Install]
WantedBy=multi-user.target
```

### 备份

SQLite 使用 WAL。最稳妥的是停服复制 `subhub.db`、`subhub.db-wal`、`subhub.db-shm`，或使用：

```bash
sqlite3 data/subhub.db ".backup 'subhub-backup.db'"
```

建议只运行一个实例（后台刷新任务按进程调度，多实例会重复抓取）。

## 安全说明

- 首次登录后立即修改默认密码。
- 管理端使用 HttpOnly + SameSite=Lax 会话 Cookie；非 GET 管理 API 要求 `X-Requested-With: subhub` 且校验同源 Origin。
- 登录有基础失败限流（同 IP 10 分钟 6 次）。
- 订阅链接和上报密钥都是 bearer 凭据：拿到链接的人就能拉取配置。泄露后在接收者详情页轮换。
- 建议始终通过 HTTPS 暴露；订阅 token 不要贴到公开群聊/论坛。
- 自定义适配器由管理员编写并在服务端运行，应当视为可信代码；不要允许不可信的人进入管理端。
- 上游抓取由管理员配置，理论上可以请求内网地址（SSRF）。请只给自己或可信管理员使用。
- 订阅接口本身未做 IP/设备并发限制，需要更高强度控制时请在前面加网关限流，或结合节点侧鉴权。
- 流量上报密钥泄露可以被用来伪造用量；按接收者隔离并定期轮换。
- API 上游的账号密码/token 使用 AES-GCM 加密，但 `subhub.key` 与数据库放在同一目录时，同时拿到两者即可解密；请限制数据目录权限并妥善备份密钥。

## 项目结构

```
main.go                     Go 入口、静态资源、优雅退出
internal/api/                HTTP 路由、管理 API、订阅接口、流量上报
internal/service/            上游刷新调度、订阅组构建、API 登录/token 流程
internal/store/              SQLite schema 与数据访问
internal/subscription/       节点模型、格式解析、转换、渲染、JS 适配器
internal/secretbox/          API 凭据 AES-256-GCM 加密
web/                         React + Vite 管理端
scripts/                     dev / build / start 的 Bun 脚本
```

## 测试与开发

```bash
bun run test        # Go 单元 + API 端到端测试
bun run typecheck   # 前端类型检查
bun run build       # 完整构建
```

测试覆盖：

- URI/Clash/sing-box/V2Ray/Surge/Base64 解析，自动识别；
- 过滤/重命名/去重/唯一名称，Clash/sing-box/Base64 渲染；
- 自定义适配器执行；
- 登录、CSRF、创建上游/订阅组、预览、接收者、额度拦截、流量上报、重置、到期、Dashboard；
- 套餐开通/续费顺序、周期重置、计数。

## 已知限制

- 单管理员，没有注册/找回密码/多用户权限。
- 不接支付网关；套餐订单是手工台账。
- 跨格式转换会丢失厂商私有字段（同格式尽量原样保留）。
- 没有内建的节点/中转能力，无法自动测量真实代理流量，也不能远程吊销已下发的节点配置。
- SQLite + 单进程设计；大规模多租户请使用专门的节点计费系统。
- 没有设备数/IP 并发限制。
- API 登录上游目前只支持扁平的 JSON 登录/刷新请求体；需要多步签名、动态 nonce 或非扁平结构的私有 API，需要扩展现有 JSON 配置或写新的 Go/JS 适配器。
- API 预设（OK 云）依赖对方客户端协议；若对方改域名或字段，需要更新 API 配置里的 URL/路径。
- 上游机场的套餐余量没有展示（只管理 SubHub 自己的接收者额度）。

## License

见 [LICENSE](LICENSE)。
