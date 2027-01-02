# MailGO 新手部署指南（中文补充）

> 本文是面向新手的非权威中文补充说明。**权威英文文档**为
> [docs/deployment.md](../deployment.md)，项目英文总览为 [README.md](../../README.md)，详细功能、配置与 API 见英文 [docs/features-reference.md](../features-reference.md)。
> 如中英文内容不一致，以英文权威文档为准；本文仅补充部署流程、注意事项和排错入口。

## 1. 先了解支持与不支持的能力

| 功能 | 已支持 | 不支持 / 限制 |
|---|---|---|
| SMTP 25 收信 | 仅投递本地收件人，执行 SPF/DKIM/DMARC 验证与标注，可选启用 DMARC `p=reject` 拒绝与入站 DNSBL 拒绝，不是开放中继 | 未认证客户端中继、自动配置 DNS/PTR |
| SMTP 587 提交 | 仅 STARTTLS 后的 AUTH PLAIN，发件人须与登录账号一致，本地/远程收件人、Sent 副本、每小时发送限制 | 明文认证、OAuth2/XOAUTH2、自动发送远程 DSN |
| IMAP | 143（配置证书后 STARTTLS）与 993（隐式 TLS）：LOGIN/AUTH PLAIN、SELECT/LIST/STATUS/APPEND/FETCH/STORE/SEARCH/EXPUNGE/COPY/MOVE/IDLE | **不支持 IMAP RENAME**；仅 PLAIN 认证；**不提供 POP3** |
| Webmail/管理 HTTP | `HTTP_ADDR` 上的 Webmail、管理 API、PostgreSQL 持久化 Cookie 会话、CSRF、`GET /healthz` | 没有监听 HTTPS 的原生 HTTP TLS 入口，必须由反向代理终止 HTTPS |
| 账号与域名 | 管理员建账号/域名、可选邀请/审核/人数上限/限流自助注册、按域 DKIM、DNS 指引与实时检查 | 不会自动调用 DNS 服务商创建记录 |
| 外发队列 | PostgreSQL 持久化队列、直连 MX STARTTLS 或中继 STARTTLS+PLAIN、退避重试、手动重试/删除 | 没有内建高可用集群 |
| 退信通知 | 最终失败/部分失败任务向本地发件人 INBOX 写至多一封本地 DSN | 不向外部发件人发送远程 DSN；不回填历史任务 |
| 备份/恢复 | 定时/手动归档、默认加密 `.zip.enc`（可明确选择明文）、异地命令钩子、校验/恢复/重新索引、离线加密恢复 | 没有内建 S3 客户端（请用 `BACKUP_UPLOAD_COMMAND`）；不包含队列/spool、外部证书/DKIM 私钥文件、上传脚本 |
| 监控 | 受管理员认证保护的 Prometheus `GET /metrics`（队列、磁盘、已加载叶证书、备份/上传状态）、可选冷却告警 | 不提供公开匿名 metrics；无内建 Grafana/面板；无邮件专用告警通道；告警冷却状态为进程内内存状态 |
| 平台 | Linux x86_64/amd64 与 aarch64/arm64 为支持部署目标，提供预编译 release 二进制（`mail-server-linux-amd64`、`mail-server-linux-arm64`），真实采集磁盘空间（`statfs`）；`update.sh` 自动选择宿主机架构；Windows 使用 `GetDiskFreeSpaceExW` | 其他架构/系统磁盘指标明确显示采集失败；不支持的架构在 `update.sh` 中明确报错；未对全部第三方客户端逐一认证 |

## 2. 最快上手：Docker Compose + 独立 PostgreSQL 17

仓库自带 `deploy/docker-compose.yml` 与 `deploy/Dockerfile.runtime`。默认编排**只有 `mail` 一个服务**：
它通过 `Dockerfile.runtime` 把已下载校验的**预编译 release 二进制**（使用遗留活动文件名
`mail-server-linux-amd64`，其内容与宿主机架构一致）打包成 Alpine 运行镜像（**不会从 Go 源码编译**），读取 `deploy/.env`，映射 25/587/143/993
与宿主机回环 `127.0.0.1:18080:8080`，并挂载 `deploy/data/maildir`、`deploy/data/backups`、
`deploy/data/spool`。**它不包含也不启动 PostgreSQL，也不会把数据库暴露到公网**；请另外准备
PostgreSQL 17（托管/私有实例、你自己加入同一编排的私有 Compose 服务，或服务器面板自带的 PostgreSQL），
确保 `mail` 容器可访问该地址。

### 步骤

1. 准备一台 Linux 服务器（x86_64/amd64 或 aarch64/arm64），为 `deploy/data/maildir`、`deploy/data/backups` 和 PostgreSQL 数据
   准备持久化磁盘；不要把邮件只保存在容器临时层。
2. 安装脚本和示例命令实际需要的依赖：Docker Engine 及 Compose v2 插件（`docker compose`）、
   `curl`、`python3`（`update.sh` 用它解析 GitHub Release JSON，`smoke-check.sh` 用它做
   SMTP/IMAPS 端口探测）、`openssl`（生成 `ADMIN_TOKEN`/`BACKUP_ENCRYPTION_KEY` 及测试证书）、
   GNU coreutils（`sha256sum`、`od`、`tr`、`sort -V`、`tail`、`mktemp`、`cp`、`mv`、`rm`、
   `mkdir`、`chmod`）、`grep`、`sed`；`update.sh` 另外使用 POSIX `sh` 内置/常见命令（`dirname`、
   `basename`、`cat`、`ls`、`uname`、`sleep`）。若在宿主机初始化数据库还需要 PostgreSQL 客户端
   （`psql`/`createdb`）。
   可选 `GITHUB_TOKEN` 仅用于缓解 GitHub API 限流；原生 systemd 方式还需要 `systemd` 以及用于
   Webmail HTTPS 的反向代理（Nginx/Caddy/OpenResty 等）。然后为 MailGO 创建独立的 PostgreSQL
   数据库与账号，不要把 PostgreSQL 开放到公网。
3. 从 GitHub Releases 下载适用于宿主机架构的 release 二进制（x86_64/amd64 用
   `mail-server-linux-amd64`，aarch64/arm64 用 `mail-server-linux-arm64`）和 `checksums.txt`，
   校验 `checksums.txt` 中对应文件名的 SHA-256 后，保存为 `Dockerfile.runtime` 使用的遗留活动
   文件名 `mail-server-linux-amd64` 并放到 `deploy/` 目录，与 `docker-compose.yml` 同级
   （直接运行 `update.sh` 会自动完成架构选择、校验与放置）。随附 Compose 只使用这个二进制
   打包运行镜像；根目录 `Dockerfile` 是从源码构建的**另一条独立路径**（见下文“用根目录
   Dockerfile 从源码构建”），不能用 `deploy/` 下的 `docker compose up --build` 直接编译源码。
4. 复制 `deploy/.env.example` 为 `deploy/.env`，执行 `chmod 600 deploy/.env`。`.env` 已被
   Git 忽略；`.env.example` 可保留在仓库中，里面只有占位/默认值，没有真实凭据。
5. 修改 `.env`：
   - `MAIL_HOSTNAME`：真实邮件主机名（需与 DNS 和证书一致）；
   - `DATABASE_URL`：PostgreSQL 17 连接串，主机必须填**从 `mail` 容器内部可达**的地址，并替换
     示例中的 `REPLACE_WITH_DATABASE_HOST`。容器里的 `localhost`/`127.0.0.1` 指容器自身而不是
     Docker 宿主机；数据库在宿主机上时用宿主机的私有/内网地址（Linux 可能需在 Compose 服务中加
     `host-gateway` 映射）；外部数据库用容器可达的私有域名/IP；只有当你把 PostgreSQL 服务加入
     **同一 Compose 网络/项目**时才能使用其服务名。`sslmode` 按真实证书配置选择：`require` 或
     带 CA 的 `verify-full`（推荐），仅在可信私有网络才用 `disable`；不要把 PostgreSQL 暴露到公网；
   - `ADMIN_TOKEN`：用 `openssl rand -hex 32` 生成足够长的随机值（支持逗号分隔多令牌轮换）；
   - `ADMIN_ALLOW_IPS`：限制可访问管理接口和 `/metrics` 的 IP/CIDR（建议仅 VPN/管理网）；
   - `TRUSTED_PROXY_CIDRS`：仅填写真正覆盖客户端 IP 请求头的反向代理 IP/CIDR；没有代理时留空。
6. 配置 TLS：在 `deploy/docker-compose.yml` 旁新增本地 `docker-compose.override.yml`（不要改
   生产环境中由运维维护的 `docker-compose.yml`），把专用 `certificates/` 目录只读挂载到容器
   （例如 `./certificates:/etc/mailgo/tls:ro`，不要单独挂载两个文件，否则容器内看不到原子替换），
   并在 `.env` 设置 `TLS_CERT_PATH` / `TLS_KEY_PATH`（例如 `/etc/mailgo/tls/fullchain.pem` 与
   `/etc/mailgo/tls/privkey.pem`）。留空可在无 TLS 情况下本地试跑，但**不要公开用于生产**。
   MailGO 会在新 TLS 握手以及 `/metrics` 或告警快照读取时检查证书文件（最短间隔 10 秒，无固定
   后台轮询），因此新连接会自动使用更新后的证书，无需重启进程；续期文件缺失、损坏或证书与私钥
   不匹配时继续使用上一份有效证书并记录安全日志，之后可自动恢复。
7. 备份与告警（生产强烈建议）：设置不少于 16 字节的随机 `BACKUP_ENCRYPTION_KEY`，离线单独保管；
   未设置该密钥时 MailGO 会拒绝创建新备份（仅当明确接受明文归档时才设置
   `BACKUP_ALLOW_PLAINTEXT=true`，明文归档内的密码哈希与 DKIM 私钥为明文）；
   如需异地备份，把上传脚本/程序挂载进容器并设置绝对路径 `BACKUP_UPLOAD_COMMAND`。告警默认关闭
   （`OPS_ALERTS_ENABLED=false`），启用前先在管理界面配置并测试已有通知渠道（不支持邮件通道）。
8. 首次启动可选：仅在全新空数据库设置一次 `BOOTSTRAP_ADMIN_EMAIL` 与
   `BOOTSTRAP_ADMIN_PASSWORD`，登录后立即从 `.env` 删除这两项。已有数据或恢复后不要保留。
9. 启动并检查：
   ```bash
   cd deploy
   docker compose up -d --build
   curl -fsS http://127.0.0.1:18080/healthz    # 应返回 ok
   MAILGO_DIR="$PWD" sh ./smoke-check.sh      # 只读检查本目录部署的健康、容器、端口与近期日志
   ```
   `smoke-check.sh` 默认 `MAILGO_DIR` 为脚本所在目录；在其他部署目录运行必须像上面
   一样显式传 `MAILGO_DIR="$PWD"`（`update.sh` 在非自身目录调用同理），这样版本/日志检查才会指向
   你的真实部署目录。
10. 通过 HTTPS 反向代理（或首次使用 SSH 隧道到 `127.0.0.1:18080`）打开 Webmail/管理界面，使用
    初始管理员登录；在管理界面创建域名、邮箱，在“域名与 DNS”中生成 DKIM 密钥并按照页面提示到
    DNS 服务商配置 MX/SPF/DKIM/DMARC。把 Webmail 放在 HTTPS 反向代理后，不要直接暴露明文 HTTP。

### 用根目录 Dockerfile 从源码构建（独立路径）

随附 `deploy/docker-compose.yml` 不引用根目录 `Dockerfile`，`docker compose up --build` 不会从源码
编译。根 `Dockerfile` 是多阶段 Go 源码构建，镜像以非 root 的 `mailgo` 用户（UID/GID
`10001:10001`）运行，元数据只声明 25/587/8080（进程仍监听 `.env` 中的端口）。请从源码仓库目录
手动构建并运行（按实际路径、端口调整；`.env` 中的数据库主机同样必须是容器可达地址）。以下示例
对应 `.env.example` 默认数据路径 `DATA_DIR=/data`、`MAILDIR_ROOT=/data/maildir`、
`BACKUP_DIR=/data/backups`，并按上文 Compose 说明把 `.env` 中 TLS 路径设为
`TLS_CERT_PATH=/etc/mailgo/tls/fullchain.pem`、`TLS_KEY_PATH=/etc/mailgo/tls/privkey.pem`。

数据根 `data/` 及其全部子目录（`maildir`、`backups`、spool `/data/spool`）需归属
`10001:10001`；同时确保 `data/` 与 `certificates/` 的每一层父目录都允许 GID `10001` 遍历（例如
部署目录设为 `root:10001`、权限 `0750`；只授予必要的组遍历权限，切勿把证书/私钥设为全球可读）。
证书链与私钥必须复制为本部署专用 `certificates/` 下的普通文件副本（不要改 CA、系统原件或其权限）；
`:ro` 只读挂载把 `certificates/fullchain.pem`/`certificates/privkey.pem` 对应到 `.env` 中两个 TLS
路径：

```bash
docker build -f Dockerfile -t mailgo:source .
mkdir -p data/maildir data/backups data/spool certificates
sudo chown -R 10001:10001 data
# 仅为本部署创建专用证书副本（示例来源路径，请替换为续签后的文件）。
sudo install -d -o root -g 10001 -m 0750 certificates
sudo install -o root -g 10001 -m 0640 /path/to/fullchain.pem certificates/fullchain.pem
sudo install -o root -g 10001 -m 0640 /path/to/privkey.pem certificates/privkey.pem
docker run -d --name mailgo --restart unless-stopped \
  --env-file deploy/.env \
  -p 25:25 -p 587:587 -p 143:143 -p 993:993 -p 127.0.0.1:18080:8080 \
  -v "$PWD/data:/data" \
  -v "$PWD/certificates:/etc/mailgo/tls:ro" \
  mailgo:source
```

`certificates/` 目录为 `root:10001`、`0750`，仅 `fullchain.pem`/`privkey.pem` 为 `root:10001`、
`0640`；容器内 UID/GID `10001` 可凭主组权限遍历并读取，无需放宽为全球可读。若在 `.env` 修改了
`DATA_DIR`/`MAILDIR_ROOT`/`BACKUP_DIR`，请同步调整宿主机子目录与挂载。证书续签后，把更新后的
证书链和私钥原子替换到这两个专用副本（保持相同属主与权限，例如在同目录写入临时文件后用 `mv`
覆盖）；目录只读挂载使运行中的容器能看到新文件，MailGO 会在后续新 TLS 握手或指标/告警读取时
检查文件（最短间隔 10 秒）并自动使用新证书，无需重启容器。

这一独立 `docker run` 路径不使用 Compose/`update.sh` 的版本切换，**不适用** `smoke-check.sh`：
该脚本依赖 `docker compose logs` 与 `current-release`。请改用真实健康检查命令和容器日志核实：

```bash
curl -fsS http://127.0.0.1:18080/healthz   # 期望返回 ok
docker logs --since=5m mailgo
docker ps --filter name=mailgo
```

带版本切换的 `update.sh` + `deploy/docker-compose.yml` 流程仍使用上文的预编译 release 二进制与
`MAILGO_DIR="$PWD" sh ./smoke-check.sh`。

## 3. 不用 Docker 时：原生二进制 + systemd

1. 创建专用非 root 用户及目录 `/data/maildir`、`/data/backups`、`/data/spool`、
   `/etc/mailgo`，目录归属该用户。若要以非 root 直接绑定 25/587/143/993（及可选 8080）低位端口，
   在 systemd unit 中只授予 `AmbientCapabilities=CAP_NET_BIND_SERVICE`（并用
   `CapabilityBoundingSet=CAP_NET_BIND_SERVICE` 限制）；若改用高端口（例如
   2525/2587/10143/10993 及 `127.0.0.1:8080`）或由前置代理转发，可省略该 capability，并将
   `HTTP_ADDR` 设为非特权内网地址。
2. 把 `.env.example` 中需要的运行变量写入 `/etc/mailgo/mailgo.env`，权限 `0600`。原生模式路径为
   宿主机真实路径（如 `/data`、`/run/mailgo/cert.pem`）。`ExecStart=/usr/local/bin/mail-server`，
   使用 `EnvironmentFile=/etc/mailgo/mailgo.env`；确认该二进制对 `mailgo` 可执行、`/data`（及自定义
   路径）可写，若数据目录不在 `/data` 请同步调整 `ReadWritePaths`。可将 `HTTP_ADDR` 设为
   `127.0.0.1:8080`，由 Nginx/Caddy/OpenResty 反向代理提供 HTTPS。
3. 重启策略建议 `Restart=on-failure`，并确保 `/data` 可写、PostgreSQL 已启动。可复制的完整 unit
   示例（含 `AmbientCapabilities`/`CapabilityBoundingSet`、`ReadWritePaths`）见英文权威指南
   [docs/deployment.md](../deployment.md)。

## 4. 反向代理、管理员与监控要点

- 只把 Webmail HTTP 监听在回环或内网，由反向代理终止 HTTPS。代理必须**覆盖**而不是透传客户端
  自带的 `X-Real-IP`、`X-Forwarded-For`、`X-Forwarded-Proto`；MailGO 根据
  `X-Forwarded-Proto=https` 设置 `Secure` 会话 Cookie。
- `TRUSTED_PROXY_CIDRS` 只填真正覆盖这些请求头的代理地址/CIDR；为空时不信任任何转发 IP 头。
  `ADMIN_ALLOW_IPS` 同时保护管理 API 和 `/metrics`，生产应限制来源。
- `GET /healthz` 无需认证，用于存活探测；`GET /metrics` 需要管理员 Bearer 令牌或管理员会话
  （并按 `ADMIN_ALLOW_IPS`/代理规则校验），返回 Prometheus 文本格式。指标包括队列未完成数/最老
  等待/失败数、data/maildir/backup 磁盘可用字节/百分比、进程加载的叶证书 `NotAfter`（未配置与
  过期区分）、最近手动/计划备份结果与成功时间、上传成功/失败/超时/禁用/未知状态。
- 告警默认关闭。启用后默认阈值：队列待处理 >=100、最早等待 >=30 分钟、磁盘剩余 <=10%、已加载
  证书 <=14 天、备份失败、上传失败/超时；同类持续异常默认每小时最多一次提醒，恢复只通知一次。
  配置语义：`OPS_ALERTS_ENABLED` 和 `OPS_ALERT_BACKUP_FAILURE` 是布尔值（`true`/`false`，默认
  `false`/`true`，不是数值开关）；数值阈值 `OPS_ALERT_QUEUE_PENDING`、`OPS_ALERT_QUEUE_OLDEST`、
  `OPS_ALERT_DISK_FREE_PERCENT`、`OPS_ALERT_CERT_DAYS` 可分别设置 `<=0` 禁用对应检查（磁盘百分比
  `>100` 无效；队列最早等待为 `30m`/`2h` 等时长）；`OPS_ALERT_COOLDOWN` 必须是**严格正的时长**
  （默认 `1h`），`0s`/负数/格式错误会作为无效配置被拒绝，不能当作禁用开关。告警只复用已启用的
  通知渠道，不使用
  邮箱，不输出用户名、密码、绝对路径、原始错误或 Webhook URL。备份状态保存在
  `$BACKUP_DIR/.mailgo-backup-status.json` 小文件中，跨重启保留，不会被当作归档/恢复文件。
- 入站连接限流：SMTP（25/587）与 IMAP（143/993）在建立 TCP 连接时按来源地址限流，默认每来源最多 20 个并发连接、每分钟 60 个新连接（SMTP 与 IMAP 分开计数，25/587 共享一个桶、143/993 共享另一个桶；IPv4 按地址、IPv4-mapped IPv6 归一为 IPv4、IPv6 聚合为 /64，不读取转发头）。超限时通常返回 SMTP `421` 或 IMAP `* BYE`（993 在 TLS 握手后发送），拒绝处理并发池耗尽时直接关闭连接；限流状态空闲一分钟后清理并硬性上限 10,000 个前缀，表满时未过期的空闲条目仍占位、新前缀在清理腾出空间前会被暂时拒绝。可用 `SMTP_MAX_CONNECTIONS_PER_IP`、`SMTP_CONNECTIONS_PER_MINUTE`、`IMAP_MAX_CONNECTIONS_PER_IP`、`IMAP_CONNECTIONS_PER_MINUTE` 调整或设为 `0` 禁用。NAT 后的多个客户端共享同一来源桶，繁忙办公网或中继请按需上调；详见英文 [docs/features-reference.md](../features-reference.md#configuration)。
- DMARC 执行策略默认关闭（`DMARC_ENFORCE=false`），入站 SMTP 仍只写入 `Authentication-Results`。仅当显式设为 `true`，对非空 envelope sender、DMARC 对齐失败且发送域发布 `p=reject` 的入站 25 端口邮件返回 SMTP `550` 拒绝；`p=quarantine`、`p=none` 以及空 envelope sender（退信/DSN）继续标注并接收，587 认证提交不受影响。建议先核对 MX/SPF/DKIM/DMARC 并观察真实入站邮件的 `Authentication-Results`，再开启开关并监控日志。
- 入站 DNSBL 默认关闭（`SMTP_DNSBL_ZONES` 为空）。配置逗号分隔区名后，仅对入站 25 端口在 `MAIL FROM` 阶段按直连客户端 IP 每事务查询一次：IPv4 反向八位组、IPv6 反向全部 32 个 nibble，IPv4-mapped IPv6 归一，跳过 loopback/private/无效/非单播地址；查询名为带尾点的绝对域名，仅信任 `127.0.0.0/8` 且排除 `127.255.255.0/24` 的应答，命中返回带匹配区名的永久 SMTP `550`，NXDOMAIN 视为未列出，查询错误或总超时放行并记录日志，5 秒总时限内继续尝试后续区。开启前先确认出站 DNS、公共 DNSBL 使用条款/查询配额与隐私政策；区名会出现在日志和 SMTP 响应中，不要在区名中包含密钥。详见英文 [docs/deployment.md](../deployment.md#inbound-smtp-dnsbl) 与 [docs/features-reference.md](../features-reference.md#configuration)。
- 当前不支持原生 Webmail HTTPS 监听、IMAP RENAME、POP3、SMTP/IMAP OAuth2、内建 S3 上传客户端、
  远程 DSN、自动 DNS 写入。详见英文能力矩阵。

## 5. 备份、升级与回滚

- 管理后台“备份与恢复”可设置自动备份间隔/保留数量并手动创建、校验、恢复归档；生产必须设置
  `BACKUP_ENCRYPTION_KEY` 并离线保存密钥，否则新备份会被拒绝（管理界面会显示当前模式：
  已加密 / 明文 / 禁止创建）。定期做一次“备份 → 校验 → 恢复到干净目标”演练；
  旧版本未加密 ZIP 归档仍可恢复，加密归档用创建时的那把密钥读取。
- DKIM 私钥保存在 PostgreSQL 中，必须静态保护：数据库账号仅授予实际所需权限、数据库与备份卷
  仅允许 MailGO 进程及其管理员访问、对数据库卷与备份卷启用磁盘加密，并在怀疑泄露后轮换私钥。
- 归档不包含外部 TLS 证书/私钥、`.env`、上传脚本本身以及发件队列/spool，请另行备份这些外部文件；
  恢复后重新配置 `.env` 并检查队列/备份/监控。加密归档的离线裸机恢复步骤见英文 [docs/features-reference.md](../features-reference.md#bare-metal-recovery-from-an-encrypted-archive-linux-binary)。
- 版本化 Docker 部署使用 `deploy/update.sh`：通过 `uname -m` 检测宿主机架构
  （`x86_64`/`amd64` -> `amd64`，`aarch64`/`arm64` -> `arm64`，不支持的架构会明确报错），
  从 GitHub Release 下载匹配的 `mail-server-linux-$ARCH` 与 `checksums.txt`，按精确文件名校验
  SHA-256 与 ELF 头，并缓存到 `releases/<tag>/mail-server-linux-$ARCH`。活动路径继续使用遗留
  文件名 `mail-server-linux-amd64` 以兼容 `deploy/Dockerfile.runtime`，但其内容与宿主机架构一致
  （amd64 或 arm64）；`releases/pre-tags/mail-server-linux-amd64` 也在所有架构上保留遗留快照
  文件名。`./update.sh vX.Y.Z` 指定版本，`./update.sh status` 查看本地版本及活动二进制 SHA-256，
  `./update.sh pre-tags` 恢复升级前快照；`MAILGO_AUTO_ROLLBACK=1` 健康检查失败时按当前架构缓存
  的对应版本（或遗留 `pre-tags` 路径）自动回滚；已有 amd64 缓存和 `pre-tags` 快照继续兼容。
  请在部署目录执行脚本，部署/回滚后用只读 `MAILGO_DIR="$PWD" sh ./smoke-check.sh` 检查（不在部署
  目录调用时需显式设 `MAILGO_DIR`）。脚本与示例命令依赖 `docker` + Compose v2、`curl`、
  `python3`、`openssl`、GNU coreutils（`sha256sum`、`od`、`tr`、`sort -V`、`tail`、`mktemp`、
  `cp`、`mv`、`rm`、`mkdir`、`chmod`）、`grep`、`sed` 及 POSIX `sh` 常用命令（`dirname`、
  `basename`、`cat`、`ls`、`uname`、`sleep`）；可选 `GITHUB_TOKEN`；初始化数据库另需
  `psql`/`createdb`。升级/回滚前确认数据库变更为向后兼容的扩展式变更并先做备份。
  脚本不会覆盖生产环境定制的 `docker-compose.yml`。
  密码哈希已改为 Argon2id PHC 格式：新建、注册、改密、重置密码以及活跃用户成功登录后的透明升级
  都会写入 PHC。旧版 v0.0.11 只能读取旧三段格式，因此一旦有账户写入 PHC，回滚到 v0.0.11
  （包括 `MAILGO_AUTO_ROLLBACK=1` 自动回滚或 `pre-tags` 快照）会导致这些账户无法登录；请先确认
  回滚目标支持 PHC，优先使用兼容版本或向前修复。恢复升级前备份也会丢失备份之后的所有变更。
  Webmail 会话现已持久化到 PostgreSQL（仅保存令牌的 SHA-256 摘要），有效期 7 天，跨进程重启
  和实例有效；升级前已有的内存会话需要重新登录一次，过期、已撤销或非活跃账号的会话会在启动时
  及每 6 小时清理，数据库不可用时拒绝认证而不回退内存。回滚到不支持持久化会话的旧二进制仍兼容
  数据库结构，但会回到内存会话，用户需要重新登录。

完整发布链、服务器布局与回滚维护说明见英文 [docs/release.md](../release.md)。

## 6. CI 与真实生产/客户端边界

GitHub Actions 的 `build` 与 tag `release` 任务会交叉编译 `linux/amd64` 与 `linux/arm64` 静态
二进制并生成包含两者校验和的 `checksums.txt`；Gitea Actions 也会编译这两种架构。

GitHub Actions 的 `test` 任务在串行 PostgreSQL 测试后运行真实服务回环 E2E：在 CI 内编译原生 Go
程序、只创建随机隔离的 `mailgo_e2e_*` 数据库、只在 `127.0.0.1` 高端口启动服务、使用临时测试
CA/SAN 证书，仅向明确创建的 `.example` 本地临时用户发信，验证 bootstrap、管理 API 建用户、
Webmail 登录、SMTP submission STARTTLS 认证多收件人中文主题/正文与 >=2 MiB 大附件 SHA-256、
IMAPS 证书/主机名校验与查收/移动/删除 EXPUNGE、Webmail API 附件下载、队列排空零失败以及
Maildir 与数据库索引一致。CI 不使用真实外发、生产凭据、真实通知渠道，也不启动本地开发预览。

CI **不能替代**真实生产验证：公网 DNS（MX/SPF/DKIM/DMARC/PTR）、公网 CA 证书签发、防火墙与
出站 25 端口、生产反向代理、外部通知服务、常见桌面/手机邮件客户端兼容性及负载压力测试都需要在
你自己的域名和测试服务器上验证。

## 7. 上线前检查清单（新手版）

- [ ] 公网 DNS 与 PTR、防火墙 25/587/993 已配置并实际收发测试。
- [ ] 如启用 `DMARC_ENFORCE=true`，已用真实域名验证 `p=reject` 拒绝、`p=quarantine`/`p=none` 及空发件人退信行为。
- [ ] 如启用 `SMTP_DNSBL_ZONES`，已确认出站 DNS、公共 DNSBL 条款/配额、已知列名测试 IP 与查询失败时放行。
- [ ] TLS 证书挂载正确、主机名匹配；续期后由新握手或指标/告警读取触发检查（最短间隔 10 秒，原子替换并挂载目录），无需重启；反向代理 HTTPS 正常。
- [ ] PostgreSQL 17 持久化、独立账号强密码、网络隔离/TLS、已有备份策略。
- [ ] `.env` 权限 `0600`、未提交 Git、强随机 `ADMIN_TOKEN`，首次 bootstrap 变量已删除。
- [ ] `ADMIN_ALLOW_IPS`/`TRUSTED_PROXY_CIDRS` 配置正确，Webmail 管理端不暴露明文公网。
- [ ] 邮件/备份/spool 持久卷权限与剩余空间正常，`/metrics` 可抓取并监控。
- [ ] 已生成并测试加密备份与一次恢复演练；如启用异地上传/告警，已确认状态与通知可达。
- [ ] 已用真实客户端测试 Webmail、IMAP（993 证书校验）与 SMTP 587 提交（含中文和大附件）。
