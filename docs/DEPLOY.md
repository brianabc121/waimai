# 部署教程

这份教程把系统部署到一台 Linux 服务器上，用 Docker Compose 运行，前面用 Caddy 提供 HTTPS。适合一家或几家门店的试点。

> 实测情况（2026-11-21）：这份教程在一台装了 Docker 29 和 Compose v5 的 Linux 机器上从头走过一遍。镜像构建、迁移、Compose 启动、创建管理员、Caddy 的 HTTPS 和 HTTP/2、Nginx 转发和实时推送、短信 webhook、重启恢复、备份和恢复、托管数据库的接法（TLS 加事务级连接池，见第 10 节）都验证过，外卖、堂食、模板三条浏览器流程也在这套环境上全部通过。没有验证的部分：真实域名的证书签发（测试用的是 Caddy 给 `localhost` 签的本地证书）、Twilio 真实账号、具体某家云厂商的托管数据库。

## 1. 整体结构

```
浏览器 ──HTTPS──> Caddy（宿主机，自动证书，HTTP/2）
                    └─> web 容器（Nginx：前端静态文件，/api 转发）
                          └─> api 容器（Gin 接口和 SSE）
                    worker 容器（后台任务：接单超时、短信、菜单导入、预约单放行）
                    media 容器（ffmpeg 和 Excel 读取，只有 api、worker 连得到）
                    postgres 容器（或托管 PostgreSQL）
```

`api`、`worker`、`migrate`、`seed`、`admin` 是同一个镜像的不同命令。每次启动时 `migrate` 先执行数据库迁移，成功后 `api` 和 `worker` 才启动。

`media` 是另一个镜像（同一个 Dockerfile 的 `media` 阶段）：语音消息、视频、表情的 ffmpeg 转码和商家上传的 Excel 表格都在里面处理（docs/SECURITY_DESIGN.md Q18）。别人上传的文件可能是故意做坏的，所以这个容器**没有数据库、没有任何密钥、不能上外网**（只在 Docker 内部网络 `media` 上，只读文件系统，内存 1 GB 封顶）；就算有人用坏文件攻破了 ffmpeg 或表格解析，也拿不到数据和密钥，最多让它重启一下。`api` 和 `worker` 通过 `MEDIA_URL`（Compose 默认 `http://media:8090`）把文件交给它、拿回结果。`api`、`worker` 的镜像里不再装 ffmpeg。

## 2. 准备

- 一台 Linux 服务器。试点规模 2 核 CPU、2 GB 内存、20 GB 硬盘够用。
- **构建前端页面要约 4 GB 内存**（`docker compose up -d --build` 里 web 镜像那一步；2026-12-24 量的，页面越多越大）。镜像里只打包页面，不做类型检查（合并前 CI 查过，类型检查要 4 GB 以上）；Node 的内存上限在 `deploy/Dockerfile.web` 设成 4 GB（构建参数 `WEB_BUILD_HEAP_MB`）。2 GB 的服务器先加 4 GB 交换空间再构建，慢一些但能过；不加的话构建会因内存不够失败：
  ```bash
  sudo fallocate -l 4G /swapfile && sudo chmod 600 /swapfile && sudo mkswap /swapfile && sudo swapon /swapfile
  echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab   # 重启后还在
  ```
- 一个域名（下面用 `order.example.com` 举例），A 记录指向服务器。
- 防火墙放行 80 和 443，其他端口不对外。
- 服务器上装好 Git、Docker Engine 和 Compose 插件（`docker compose version` 能输出版本）。
- 顾客下单要验证手机号，所以正式营业前需要一个短信渠道，见第 6 节。

## 3. 获取代码并配置

```bash
git clone https://github.com/brianabc121/waimai.git
cd waimai
cp deploy/env.production.example .env
chmod 600 .env
```

编辑 `.env`，把标了 `CHANGE` 的值都换掉：

| 变量 | 填什么 |
|---|---|
| `POSTGRES_PASSWORD` | `openssl rand -hex 24` 生成。只在数据库第一次创建时生效 |
| `DATABASE_URL` | 把里面的 `CHANGE` 换成同一个数据库密码 |
| `APP_SECRET` | `openssl rand -hex 32` 生成。上线后不要再改，改了会让已发出的订单链接失效。**存进密码管理器，不要和数据库备份放在一起**（见下面“启动检查”和第 8 节） |
| `DATA_KEY` | 数据主密钥：聊天、消息助手日志、收件人证件、后台“密钥设置”页保存的密钥都用它加密（docs/SECURITY_DESIGN.md 第 6.2 节）。另用 `openssl rand -hex 32` 生成一个，**不能和 `APP_SECRET` 一样**。**存进密码管理器，不要和数据库备份放在一起**：备份里的聊天没有它读不出来，丢了它你自己也读不出来。要换的话见下面“换数据主密钥” |
| `PUBLIC_BASE_URL` | 你的地址，例如 `https://order.example.com`，结尾不带斜杠。**不填的话整站不让搜索引擎收录**（当成测试站，第 24 节） |
| `COOKIE_SECURE` | 保持 `true`（`PUBLIC_BASE_URL` 是 https 时不填也自动打开） |
| `OTP_DEV_ECHO` | 保持 `false`。设成 `true` 会把验证码直接显示在页面上，只能用于演示 |
| `OPEN_SANDBOX` | 保持 `false`。只有单独搭的开放接口沙箱站设 `true`，那里的密钥是 `hm_test_` 开头（第 27 节） |
| `OPEN_SANDBOX_URL` | 搭了沙箱站就填它的地址（例如 `https://sandbox.order.example.com`），开发者页 `/developers` 会先请开发者去沙箱试；没搭就空着 |
| `CF_IPCOUNTRY_TRUSTED` | 保持 `false`。只有域名开了 Cloudflare 代理（橙色云朵）、而且服务器只让 Cloudflare 连进来（防火墙只放 Cloudflare 的 IP，或用 Cloudflare Tunnel）时才设 `true`：开放接口这时才把 Cloudflare 给的 `CF-IPCountry` 当成调用国家，用于“密钥 1 小时内从 3 个以上国家调用”告警。源站能被直连时设了 `true`，冒用密钥的人可以自己填国家躲过告警（docs/OPEN_API_DESIGN.md 14.1 审查 a8647ba 第 2 批） |
| `HTTP_PORT` | 保持 `127.0.0.1:8000`，只让本机的 Caddy 访问。**不要把 8000 端口开到公网**：Nginx 信任本机和 Docker 内网转来的顾客地址，直接开到公网的话别人能伪造地址绕过限流 |

**启动检查**（docs/SECURITY_DESIGN.md Q16）：`PUBLIC_BASE_URL` 是 https 的正式地址时，`api` 和 `worker` 启动前会检查下面几条，任何一条不满足就**不启动**，日志里每条写一行 `REFUSED: …`（`docker compose logs api worker` 能看到）：

- `APP_SECRET` 至少 32 个字符，不是开发默认值，也不带模板里的 `CHANGE`；
- `DATA_KEY` 填了、至少 32 个字符、不带 `CHANGE`、和 `APP_SECRET` 不一样；它要能打开数据库里已有的数据钥匙（填错了会写 `REFUSED: DATA_KEY does not open …`）；
- `COOKIE_SECURE` 没有被设成 `false`；
- `MEDIA_URL` 填了（Compose 自己会填 `http://media:8090`，不用管；不用 Docker 时见第 12 节）；
- `OTP_DEV_ECHO`、`NEWS_FETCH_LOCAL` 不是 `true`，`GOOGLE_MAPS_API_KEY`、`GOOGLE_ROUTES_API_KEY`、`MENU_VISION_MODEL`、`TRACK17_KEY`、`ASSISTANT_MODEL`、`TRANSLATE_PROVIDER`、`FX_SOURCE` 不是测试用的 `stub`（开放接口沙箱站 `OPEN_SANDBOX=true` 例外，见第 27 节；沙箱站反过来必须 `SEO_NOINDEX=true`）；
- 数据库不在本机或 Docker 内网时，连接串用 `sslmode=verify-full`（第 10 节）；
- `SMS_WEBHOOK_URL`、`AI_ALERT_WEBHOOK`、`WALLET_ALERT_WEBHOOK`、`FX_ALERT_WEBHOOK`、`FX_SOURCE_URL`、`AI_RELAY_BASE_URL`、`S3_ENDPOINT`、`CDN_BASE_URL` 是 `https://`，`LIVEKIT_URL` 是 `wss://`（只有本机、Docker 内网服务名和内网地址可以用 http/ws）。后台“密钥设置”页和“模型接入”页保存这些地址时也照这条检查。

**换数据主密钥**（怀疑 `DATA_KEY` 泄露了，或者定期轮换）：数据本身不用重新加密，只是把每月的数据钥匙重新包一遍，几秒钟。

1. 生成新的：`openssl rand -hex 32`。
2. `.env` 里把原来的值挪到 `DATA_KEY_OLD`，新的写进 `DATA_KEY`，`docker compose up -d api worker`。启动日志写 `vault: N data keys wrapped again with the new DATA_KEY` 就换好了。
3. 删掉 `DATA_KEY_OLD` 那一行，再 `docker compose up -d api worker` 一次。旧的那个从此打不开任何东西，可以从密码管理器里删掉（之前的备份要用新的 `DATA_KEY` 读：备份里的数据钥匙还是旧的包法，所以恢复旧备份时要把旧的放回 `DATA_KEY_OLD` 启动一次）。

**到期销毁**：每天的清理任务会销毁过了保留期的月份钥匙（聊天是那个月结束后 180 天），销毁以后那个月的聊天在所有备份里都读不出来了，页面显示“已过期”。

地图、推送、短信这些外部服务的密钥不用写在 `.env` 里。系统跑起来以后，用平台管理员登录后台，在“密钥设置”页填写，保存后马上生效，见第 17 节。`.env` 里同名的变量仍然有效，作为后台没填时的兜底。

注意：不要把仓库根目录的 `.env.example` 直接用于 Compose。它是给本机开发用的，里面的数据库地址是 `localhost`，在容器里连不上。

## 4. 启动

```bash
docker compose up -d --build
docker compose ps
```

正常情况下 `postgres`、`api`、`worker`、`web` 是 running，`migrate` 是 exited (0)。确认接口和数据库都通：

```bash
docker compose exec api wget -qO- http://localhost:8080/readyz   # 应返回 {"ok":true}
curl -I http://127.0.0.1:8000/                                    # 应返回 200
```

创建平台管理员（用来创建商户）。密码至少 10 位，再次执行同一条命令可以重置密码：

```bash
docker compose run --rm -e ADMIN_PASSWORD='换成你的强密码' admin
```

默认用户名是 `admin`，要换的话加 `-e ADMIN_USERNAME=名字`。

这条命令还顺手做一件事：站上还没有任何“平台服务费”的欠费上限时，按建议值写好三种货币的上限（菲律宾 ₱2,000、新加坡 S$50、马来西亚 RM150；商家欠平台的服务费到这个数就只能查看，付清自动恢复），输出里有一行写着。已经有上限的站它不会动；以后在平台后台“平台服务费 → 费率和上限”随时改。上线要看的几样见第 28 节。

平台账号必须开两步验证：第一次在 `/admin/login` 登录时，用手机上的验证器 App（Google Authenticator、Microsoft Authenticator、1Password 等）扫码，输入 App 上的 6 位码，再把页面上的 10 个备用码抄下来放好（只显示一次）。以后每次登录密码之后再输 App 上的码。手机丢了用备用码登录，到右上角“两步验证”换新的备用码；有别的平台管理员时请他在后台重置；只有一个管理员又进不去时，在服务器上运行（下次登录重新扫码设置）：

```bash
docker compose run --rm admin admin two-step-off admin
```

想先看演示数据，可以执行 `docker compose run --rm seed`。它会创建密码都是 `demo1234` 的演示店铺账号；平台管理员 `admin` 只在还没有这个账号时才新建（密码 `demo1234`、两步验证密钥是公开的演示值），已经有的 `admin` 密码和两步验证都不动。**正式环境不要执行**：`PUBLIC_BASE_URL` 是公网 https 地址时 seed 直接拒绝运行；只做演示的站点确实要载入，就加上 `-e SEED_REAL_SITE=yes`。如果正式站点以前执行过，请重新运行上面的 `admin` 命令改密码，并在后台停用演示账号。

## 5. 配置 HTTPS

在宿主机安装 Caddy（见 Caddy 官方安装文档），把 `/etc/caddy/Caddyfile` 写成：

```
order.example.com {
    reverse_proxy 127.0.0.1:8000 {
        flush_interval -1
    }
}
```

```bash
sudo systemctl reload caddy
```

Caddy 会自动申请和续期证书，并启用 HTTP/2。HTTP/2 是必要的：每个打开的页面会保持一条实时推送连接，HTTP/1.1 下浏览器对同一域名最多 6 条连接，多开几个页面就会卡住。`flush_interval -1` 让推送不被缓冲。

安全响应头（HSTS、内容安全策略 CSP、不许别的网站套框、`nosniff` 等）由容器里的 Nginx 和接口自己加，Caddy 原样转出，不用在 Caddyfile 里另写（docs/SECURITY_DESIGN.md SEC-5）。上线后检查一次：

```bash
curl -sI https://order.example.com/ | grep -iE 'strict-transport|content-security|x-frame|x-content-type|referrer-policy|permissions-policy'
```

六行都要有。再看网页有没有压缩：

```bash
curl -s -o /dev/null -D - -H 'Accept-Encoding: gzip' https://order.example.com/privacy.html | grep -i content-encoding
```

要显示 `content-encoding: gzip`。没有的话，网页会以原大小下载，慢两三倍（docs/PERFORMANCE_DESIGN.md P1）：Caddy 转给 Nginx 的请求带 `Via` 头，Nginx 默认看到它就不压缩。仓库里的 `deploy/nginx.conf` 已经写了 `gzip_proxied any`；用了自己改过的 `nginx.conf` 的，照着加上 gzip 那几行和 `upstream api` 那一段。

再用 SSL Labs（https://www.ssllabs.com/ssltest/）测一下域名，应该是 A 或 A+。HSTS 生效以后浏览器一年内只走 https，所以域名和子域名（店铺专属页面）都要一直有证书。

容器里的 Nginx 已配置为信任来自本机和内网代理的 `X-Forwarded-For`，所以限流看到的是顾客的真实地址。如果你用的是别的代理或云负载均衡，要确认它会带上这个请求头。

### 5.1 店铺专属页面（每家店自己的网址）

每家店有一个只看得到本店的专属页面，网址是“店铺号.主域名”，例如 `https://10001.example.com`；商家也可以绑定自己的域名（docs/ORDER_TYPES_DESIGN.md 第 5 节）。要开通：

1. 在域名商那里加一条通配记录：`*.example.com` 的 A 记录指向服务器（和 `order.example.com` 同一台）。
2. Caddyfile 再加一段。每个店铺网址、商家自己的域名第一次被打开时，Caddy 才去签证书；签之前先问系统这个网址是不是真有这家店，不是就拒绝，防止被人拿乱七八糟的域名刷证书：

```
{
    on_demand_tls {
        ask http://127.0.0.1:8000/internal/tls-ask
    }
}

https:// {
    tls {
        on_demand
    }
    reverse_proxy 127.0.0.1:8000 {
        flush_interval -1
    }
}
```

   `https://` 这一段接住所有其他网址（店铺号子域名和商家自己的域名），`order.example.com` 那一段保持不变。改完 `sudo systemctl reload caddy`。

3. 平台后台“密钥设置”页的“店铺专属页面”一栏，“店铺网址的主域名”填 `example.com`（不带 `order.`），保存后马上生效。也可以在 `.env` 里设 `STORE_SITE_DOMAIN=example.com`。

商家在后台“店铺装修 → 店铺链接”看到自己的专属网址和二维码。商家绑定自己的域名时，按页面提示到域名商那里加一条 CNAME 指向 `店铺号.example.com`；系统每几分钟检查一次，指对了就自动生效，Caddy 随后自动签证书。商家申请代买的域名在平台后台“域名申请”里处理：买好后把它的 CNAME 指向表里的“指向”，再把状态改成“已生效”。

没设主域名时，商家的店铺链接还是老的 `/s/店铺` 链接，打开后进入商城里的本店。本机开发不用配：`http://10001.localhost:8080` 就是店铺号 10001 的专属页面。

打开 `https://order.example.com/admin/login`（平台管理员有自己单独的登录页，商家和员工的 `/login` 登不进平台后台），用平台管理员登录。

## 6. 短信

在平台后台“密钥设置”页的“短信”一栏选短信通道并填写密钥，保存后马上生效（见第 17 节）。通道有三个选项，括号里是对应的变量名：

- `twilio`：填 `TWILIO_ACCOUNT_SID`、`TWILIO_AUTH_TOKEN`，再填 `TWILIO_FROM`（发信号码）或 `TWILIO_MESSAGING_SERVICE_SID`。
- `webhook`：系统把 `{"to":"号码","message":"内容"}` 以 JSON POST 到 `SMS_WEBHOOK_URL`，可以接本地短信服务商的网关。`SMS_WEBHOOK_AUTH` 会放进 `Authorization` 请求头。
- `log`：只写日志，不发短信。这时顾客收不到验证码，无法下单。

顾客现在只能用短信验证码登录，所以短信通道是必须的。为了防止被人刷短信，系统有三道限制：同一个手机号 60 秒只能发一条、一天最多 10 条；同一个网络地址一天最多 30 条。“密钥设置”页的短信一栏会显示最近 24 小时发了多少条，数字突然变大就要留意。顾客登录页可以选国家或地区区号，任何国家的手机号都能登录（号码按 E.164 存成 `+区号号码`）。所以短信通道要能发国际短信：用 Twilio 时，要在 Twilio 控制台 Messaging → Settings → Geo permissions 里勾上要发的国家，没勾的国家会发送失败（顾客看到“暂时发不了验证码”）；用 webhook 接本地网关时，先确认网关支持哪些国家。国际短信比本地贵，“密钥设置”页的发送数量要多留意。

顾客登录页下方的《用户服务协议》在 `web/public/terms.html`，黄色标出的地方（公司名、联系方式）需要你填好再上线。

webhook 方式在容器环境里对着模拟网关实测过，Twilio 只做过模拟测试。配置好后请用真实手机号完整下一单，并查看 `docker compose logs worker` 里有没有发送失败。

**邮件**：平台发的邮件（现在只有一种：新闻投诉的处理结果发给投诉人）走后台“密钥设置”页的“邮件”一栏：`MAIL_SMTP_URL` 填发信服务器（`smtp://用户名:密码@主机:587`，服务器必须支持 STARTTLS，不支持就不发并在 worker 日志里报错，只有本机的转发服务 `localhost` / `127.0.0.1` 例外；或 `smtps://用户名:密码@主机:465`），`MAIL_FROM` 填发件人邮箱。两项都填好才发；没填时只在 worker 日志里写“not sent (no mail server configured)”。邮件只做过本地代码测试，没有对真实邮件服务商发过。

## 7. 开通门店

1. 平台管理员登录后进入平台后台的“商户”页，点“新建商户”：填商户名、门店名、门店链接标识（例如 `makati`，顾客地址就是 `/s/makati`）、时区、币种和店长账号。
2. 店长登录，在“设置”里填营业时间、税率、服务费、包装费、起送金额、配送区和后厨工作台，再到“员工”页添加员工账号并分配岗位（工作台、打包台、骑手）和后台权限（收银、店长）。想让顾客收到接单和配送的状态短信，在这里打开短信通知，新门店默认是关的。
3. 在“菜单”里建分类和菜品，或用 Excel 导入，给菜品选工作台，然后发布。
4. 堂食：在“桌台”里新增桌台，点每张桌的“桌码”打印二维码贴在桌上。平板在浏览器打开 `/ipad`，输入桌台页生成的配对码。
5. 在“模板”里给外卖、扫码、平板各选一个布局并发布。
6. 把顾客链接 `https://order.example.com/s/门店标识` 发给顾客或做成二维码。

设备建议：后厨屏和平板用较新的 Chrome 或 Safari，关闭自动休眠，把页面添加到主屏幕。

## 8. 日常运维

**看日志**

```bash
docker compose logs -f --tail=100 api worker
```

**备份**（建议每天定时执行，并把文件传到另一台机器或对象存储）。备份里有全部订单、手机号、地址和聊天，**一定要加密以后再传走**（docs/SECURITY_DESIGN.md SEC-10）。用 [age](https://github.com/FiloSottile/age)（`apt install age`）：在你自己的电脑上执行一次 `age-keygen -o backup-key.txt`，把私钥文件存进密码管理器，**不要放到服务器上**；把它打印的公钥（`age1…` 开头）写在服务器的备份命令里：

```bash
docker compose exec -T postgres pg_dump -U waimai -Fc waimai | age -r age1你的公钥 > backup-$(date +%F).dump.age
```

服务器上只有公钥，只能加密、解不开；备份文件泄露了也读不出来。`.env`（里面有 `APP_SECRET`、`DATA_KEY` 和数据库密码）同样不要跟备份放在一起。恢复到别的服务器时，`DATA_KEY` 要和备份时的一样，否则聊天、证件和后台保存的密钥都读不出来（api 也会拒绝启动）。

**恢复**（会覆盖现有数据，先停掉接口和后台任务）。把私钥临时拷到服务器上解密，用完删掉：

```bash
docker compose stop api worker
age -d -i backup-key.txt backup-2026-11-21.dump.age | docker compose exec -T postgres pg_restore -U waimai -d waimai --clean --if-exists
docker compose start api worker
shred -u backup-key.txt
```

上线前请实际做一次恢复演练，确认备份文件可用。

**升级**

```bash
docker compose exec -T postgres pg_dump -U waimai -Fc waimai > before-upgrade.dump
git pull
docker compose up -d --build
docker compose ps
```

迁移会自动执行。升级时接口会重启几秒钟，打开的页面会自动重连并刷新。旧接口收到停止信号后不再接新请求，但会等正在处理的请求（比如正在结账的）做完再退出，最多等 25 秒（`docker-compose.yml` 给 api 设了 `stop_grace_period: 30s`；自己写编排文件的话也要留够 30 秒）。尽量在非营业时间升级。

**用了自己的 `deploy/nginx.conf` 的**（用仓库里的不用管，构建时一起换）：2026-12-31 起网页的公用程序固定叫 `/assets/core.js`，名字不随版本变，要单独一条 `location = /assets/core.js`，回 `Cache-Control: no-cache`，照仓库的 `deploy/nginx.conf` 加上。漏了它，这个文件会跟着别的文件一起被浏览器存一年，发版以后顾客和员工的旧文件配新页面，页面打不开；`deploy/security-headers.conf` 里内联脚本的哈希也要一起换。**放在多台服务器上的**，先把新的静态文件发到每一台，再切网页；前面挂了 CDN 的，`/assets/core.js` 设成不缓存，或发版后清掉这一个地址。

**回滚**：数据库迁移只向前，不自动回退。如果新版本有问题，先 `git checkout` 回上一个版本并重新 `docker compose up -d --build`。如果新版本的迁移和旧代码不兼容，用升级前的备份恢复。

**余额账本**（docs/BALANCE_CHECK.md）：顾客的退款余额、储值、平台余额都是钱，账本只能追加，只能通过数据库函数 `wallet_post_journal` 记账。不要用 SQL 直接改 `wallet_accounts`、`wallet_journals`、`wallet_postings`；要调整走商家后台的退款、撤回、退储值，或平台后台的调整。`APP_SECRET` 也用来给短信验证码做签名，换了以后没用完的余额验证码会失效（5 分钟内重发即可）。

*1）应用用受限的数据库角色连接*。迁移会建一个角色 `waimai_app`：能读写业务表，但账本只能读、只能调记账函数，连改都改不了。正式服务器在 `.env` 里这样设（`APP_DB_PASSWORD` 用 `openssl rand -hex 24` 生成）：

```bash
MIGRATE_DATABASE_URL=postgres://waimai:数据库密码@postgres:5432/waimai?sslmode=disable
APP_DB_PASSWORD=应用角色密码
DATABASE_URL=postgres://waimai_app:应用角色密码@postgres:5432/waimai?sslmode=disable
```

`migrate` 用 `MIGRATE_DATABASE_URL`（表的所有者）跑迁移，并给 `waimai_app` 设上密码、允许登录；`api`、`worker` 用 `DATABASE_URL`。用了托管数据库并且有 `DIRECT_DATABASE_URL` 时，它也换成 `waimai_app`，`MIGRATE_DATABASE_URL` 填所有者的直连地址。托管数据库不允许建角色时迁移会跳过这一步：请在数据库控制台手动建一个叫 `waimai_app` 的用户（密码和 `APP_DB_PASSWORD` 一样），再重跑 `docker compose up -d migrate`。`migrate` 每次跑完都会把这个角色该有的权限重新授一遍，所以后补的角色也能用；日志里看到 `waimai_app: rights granted` 就是授好了。如果控制台不让程序改密码，日志会提示，照提示在控制台把密码设成一样的即可。没改的话系统照样能用（触发器也会拦），但平台后台“余额账本”页会一直显示安全警告。

*2）自动检查和告警*。后台任务每小时检查新记的账、每天检查全部账本，每家店过了当地午夜关一次账（日终试算）。结果在平台后台左侧“余额账本”，有问题显示红色数字。想在手机上收到提醒，在 `.env` 设 `WALLET_ALERT_WEBHOOK` 为企业微信/钉钉/飞书/Slack/Telegram 机器人的地址，出问题会推一条（6 小时内不重复）。告警地址怎么填（这里、`FX_ALERT_WEBHOOK`、`AI_ALERT_WEBHOOK` 和“分流规则”都一样）：地址是企业微信、钉钉、飞书机器人的，系统自己认出来、按它们的格式发，对方没收下就不算发过；钉钉、飞书建机器人时安全设置选“关键词”，填“河马点餐”（每条都带这四个字；不支持“加签”）；Telegram 填 `https://api.telegram.org/bot<令牌>/sendMessage?chat_id=<群号>`；Slack、Discord 或自己的程序收到 `text` 和 `content` 两个字段。收到后照 docs/BALANCE_CHECK.md 第 7 节处理。

每天凌晨 3 点（马尼拉时间）还会复核订单金额（最近两天动过的单，加历史的三十分之一）、验算存下来的合计数、看数据量有没有长到该优化的地步，结果都在平台后台“Worker 和任务”页顶上，也推到同一个地址；复核只读，不改订单。

*3）指纹*。“余额账本”页显示账本的指纹（一串字母数字）。建议每天把它抄到账本之外（例如截图发到群里）；以后有人改过历史数据，指纹就对不上。

*4）升级到 00085 迁移*（余额账本加固）：迁移会把老的平台钱包流水搬进复式账本、给历史数据补哈希链和重分类凭证，**不能回退**。升级前务必备份；升级后跑一次 `docker compose exec api pricecheck -days 0` 或在平台后台“余额账本”页确认 0 个问题。

**磁盘**：旧镜像会占空间，可以定期执行 `docker image prune -f`。

## 9. 上线前检查

- [ ] `https://你的域名/` 能打开，证书有效，浏览器开发者工具里协议显示为 h2。
- [ ] `.env` 里 `OTP_DEV_ECHO=false`、`COOKIE_SECURE=true`，`APP_SECRET`、`DATA_KEY` 和数据库密码是随机值，`DATA_KEY` 和 `APP_SECRET` 不一样；`docker compose logs api worker` 里没有 `REFUSED`（第 3 节“启动检查”）。
- [ ] `curl -sI https://你的域名/` 有 `Strict-Transport-Security`、`Content-Security-Policy` 等六个安全响应头，SSL Labs 测出 A 或 A+（第 5 节）。
- [ ] 云服务器的系统盘和数据盘开了云厂商的磁盘加密；托管数据库开了存储加密。
- [ ] 备份用 age 加密后再传走，私钥不在服务器上；`APP_SECRET`、`DATA_KEY` 存在密码管理器里，不和备份放在一起（第 8 节）。
- [ ] 没有执行过 `seed`，或者演示账号已停用、`admin` 密码已重置。
- [ ] 用真实手机号收到验证码，完成一单外卖：下单、接单、后厨备好、打包、骑手送达、核款。
- [ ] 订单工作台和后厨屏在新订单进来时会自动刷新（说明实时推送穿过了代理）。
- [ ] 堂食走一遍：开台、扫码点菜、平板加菜、上桌、收款关台。
- [ ] 重启一次 `docker compose restart api worker`，页面能自动恢复，订单都在。
- [ ] 做过一次备份和恢复演练，并设置了每天自动备份。
- [ ] 平台后台“余额账本”页显示账本检查没有问题，并且没有安全警告（应用用的是 `waimai_app`）。
- [ ] 设置了 `WALLET_ALERT_WEBHOOK`，或者每天有人看“余额账本”页。
- [ ] 平台后台“平台服务费 → 费率和上限”里的费率和各货币的欠费上限是你要的数，顶上没有“还没设欠费上限”的红条；“收款账户”里加了商家转服务费用的账户（第 28 节）。
- [ ] 防火墙只开放 80 和 443，8000 端口从外网访问不到。
- [ ] `docker compose ps` 里 media 是 healthy；`docker compose exec media env` 里没有 `DATABASE_URL`、`APP_SECRET`、`DATA_KEY` 等任何密钥（第 1 节；有的话 media 自己会拒绝启动，日志里写是哪一个变量）。
- [ ] “模型接入”里只给官方直连或书面承诺不留数据的中转站勾了“可处理顾客聊天”（第 17 节）。

## 10. 使用托管数据库

正式营业建议用云厂商的托管 PostgreSQL 16，自带备份和时间点恢复。下面的做法在模拟环境里实测过：一个只接受 TLS 连接的独立 PostgreSQL，前面加一层事务模式的 PgBouncer，应用通过连接池访问。

### 10.1 两种地址

云厂商通常给两个地址：

- **直连地址**：直接连到数据库，一般是 5432 端口。
- **连接池地址**：经过事务级连接池（PgBouncer 的 transaction 模式，或标着 pooled 的地址），一般是 6432 或 6543 端口。

只有直连地址时，把它填进 `DATABASE_URL` 就行，其他不用设。

用连接池地址时，**必须同时提供直连地址**：

```
DATABASE_URL=postgres://用户:密码@连接池地址:6432/waimai?sslmode=verify-full
DIRECT_DATABASE_URL=postgres://用户:密码@直连地址:5432/waimai?sslmode=verify-full
```

原因有三个，系统在设置了 `DIRECT_DATABASE_URL` 后会自动处理：

1. 实时推送靠数据库的 LISTEN，它需要一条固定的连接，经过事务级连接池收不到通知。接口进程会用直连地址监听。
2. 数据库迁移要持有会话级的锁，也走直连地址。
3. 经过事务级连接池时不能用缓存的预编译语句。系统会自动把普通查询切换到对连接池安全的模式，不需要手工改连接串。

如果只填了连接池地址而没填 `DIRECT_DATABASE_URL`，现象是接口大量返回 500，日志里有 `prepared statement ... already exists` 或 `does not exist`，并且页面不会自动刷新。

**连接串要用 `sslmode=verify-full`**：`require` 只加密、不校验对方是不是真的数据库，DNS 被劫持或云内网被渗透时可能连到冒充的服务器（docs/SECURITY_DESIGN.md SEC-10）。正式环境里数据库不在本机或 Docker 内网时，连接串不是 `verify-full` 的话 `api` 和 `worker` 不启动（第 3 节“启动检查”）。

- 云厂商用公共 CA（Let's Encrypt 等）签发数据库证书时，直接写 `sslmode=verify-full` 就行，系统自带的根证书能校验。
- 云厂商用自己的 CA（AWS RDS、阿里云 RDS、Google Cloud SQL 等）时，从控制台下载 CA 证书，放到 `deploy/db-ca.pem`，在 `docker-compose.override.yml` 里给 `api`、`worker`、`migrate` 挂进去，连接串加上 `sslrootcert`：

```yaml
services:
  api:     { volumes: ["./deploy/db-ca.pem:/etc/db-ca.pem:ro"] }
  worker:  { volumes: ["./deploy/db-ca.pem:/etc/db-ca.pem:ro"] }
  migrate: { volumes: ["./deploy/db-ca.pem:/etc/db-ca.pem:ro"] }
```

```
DATABASE_URL=postgres://用户:密码@连接池地址:6432/waimai?sslmode=verify-full&sslrootcert=/etc/db-ca.pem
```

连接地址要写证书上的域名，不能写 IP。

迁移会装两个 PostgreSQL 自带的扩展：`pg_trgm`（地址库的模糊搜索）和 `btree_gist`（预约到店：同一位服务人员、同一个房间的时间不能重叠，由数据库挡住）。自己的 postgres 容器不用管；托管数据库要用有建扩展权限的账号跑迁移（`MIGRATE_DATABASE_URL` 或 `DIRECT_DATABASE_URL` 里的账号），主流云厂商的 PostgreSQL 16 都支持这两个扩展。迁移报 `permission denied to create extension` 时，先用管理员账号在库里执行一次 `CREATE EXTENSION IF NOT EXISTS btree_gist;`，再重新跑迁移。

### 10.2 停用本地数据库容器

新建 `docker-compose.override.yml`，内容如下，然后 `docker compose up -d`：

```yaml
services:
  postgres:
    profiles: ["local-db"]
  migrate:
    depends_on: !reset []
```

`!reset` 需要较新的 Compose（2.24 及以上）。启动后 `docker compose ps -a` 里应该只有 `api`、`worker`、`web` 在运行，`migrate` 是 exited (0)。

### 10.3 备份和恢复

托管数据库优先用云厂商自带的备份和时间点恢复。需要手工导出时，用直连地址：

```bash
docker run --rm postgres:16-alpine pg_dump '直连地址' -Fc | age -r age1你的公钥 > backup-$(date +%F).dump.age

docker compose stop api worker
age -d -i backup-key.txt backup-2026-11-21.dump.age | docker run --rm -i postgres:16-alpine pg_restore -d '直连地址' --clean --if-exists --no-owner
docker compose start api worker
```

### 10.4 实测结果（2026-11-21）

- 迁移、启动、演示数据都能通过 TLS 和连接池完成。
- 数据库端看到的连接全部是加密的。只有接口进程的监听连接是直连，其余都经过连接池。
- 业务测试（包括并发下单、名额、关台和加菜并发）经过连接池全部通过。外卖、堂食、模板三条浏览器流程也全部通过。
- 备份后删掉数据再恢复，数据回来了。
- 重启数据库模拟故障切换：接口几秒内恢复，实时推送自动重连。

没有验证的是具体某家云厂商的产品，各家连接池的行为可能有细微差别。

### 10.5 数据库连接数（`DB_MAX_CONNS`）

接口进程（api）和后台任务进程（worker）各自最多开 `DB_MAX_CONNS` 个数据库连接，**不填是 20**。连接是用到才开、闲了会关，平时远用不到这个数；这是上限。

为什么是 20：商家后台一个页面打开要发二十多个请求，浏览器一次并发 6 个。原来的默认值只有 max(4, CPU 核数)，一个店员开页面就能把 4 个连接占满，别的请求都得排队（2026-12-24 查出来的，见 docs/OPEN_API_DESIGN.md 第 14.1 节）。

**所有进程加起来不能超过数据库允许的连接数**，否则忙的时候会报 `too many clients already`、接口回 500：

```
api 台数 × (DB_MAX_CONNS + 1) + worker 台数 × DB_MAX_CONNS + 5  ≤  max_connections − 3
```

（每台 api 另有 1 条实时推送用的监听连接；5 是留给迁移、`admin` 命令、备份和你自己连上去查东西的；3 是 PostgreSQL 留给超级用户的 `superuser_reserved_connections`。）

| 情况 | 算下来 | 要不要动 |
|---|---|---|
| 这份教程的默认部署：自带的 postgres 容器（`max_connections` 默认 100），1 台 api + 1 台 worker | 21 + 20 + 5 = 46 ≤ 97 | 不用动 |
| api 开到 3 台 | 63 + 20 + 5 = 88 ≤ 97 | 不用动 |
| api 开到 4 台以上 | 84 + 20 + 5 = 109 > 97 | 调小 `DB_MAX_CONNS`（比如 15），或者调大数据库的 `max_connections`，或者前面加连接池（10.1） |
| 托管数据库的小规格（常见只给 25 到 50 个连接） | 先在数据库里查 `SHOW max_connections;` | 按上面的式子反过来算：`max_connections` 是 25 时，1 台 api + 1 台 worker 每个进程最多 8 |

怎么设：在 `.env` 里写 `DB_MAX_CONNS=数字`，然后 `docker compose up -d api worker`。也可以直接在 `DATABASE_URL` 后面加 `pool_max_conns=数字`，写了就以它为准（两个进程用同一个地址，所以是同一个数）。最多 1,000：填得更大按 1,000 算，启动日志里会写一句。

进程启动时会查一次数据库的 `max_connections`：如果单这一个进程的上限就比数据库允许的还多，日志里会有一行 `database: this process may open …`，照上面调。它只查自己这一个进程，几个进程加起来有没有超，要你按式子算。

`DATABASE_URL` 经过事务级连接池（10.1）时，`DB_MAX_CONNS` 是每个进程到**连接池**的连接数，要对的是连接池自己的上限（PgBouncer 的 `max_client_conn`），连接池到数据库那一段由连接池的 `default_pool_size` 管。

### 10.6 数据库设置（JIT、内存、慢查询）

**JIT 要开着。** 这是 PostgreSQL 先把估计很费时的查询编译一遍再执行的功能，大报表用得上。`migrate` 每次运行都会看一眼，关着就对本数据库执行 `ALTER DATABASE … SET jit = on`，自带的和托管的都管用，备份恢复到新库以后再跑一次 `migrate` 也会补上（2026-12-24 的版本曾经把它关掉，升级后跑一次 `migrate` 就改回来；PostgreSQL 19 起默认是关的，也由它打开）。检查：

```bash
docker compose exec postgres psql -U waimai -c 'SHOW jit'    # 要显示 on
```

托管数据库不许改的话，`docker compose logs migrate` 里会有一行 `database: jit is off and could not be turned on`，照它给的那条语句，用数据库所有者在控制台执行。写的是 `jit is still off` 就是数据库用户或连接串里另有设置、排在前面，把那一处去掉（`ALTER ROLE … RESET jit`）。

编译一次要 0.1 到 1 秒，所以天天打开的页面不该用到它。平台后台“系统 → 慢查询 → 编译用时最多”会列出用到的查询，常用页面出现在那里，就把那条 SQL 发给开发改（docs/PERFORMANCE_DESIGN.md P18）。

**内存。** 自带的 postgres 容器按 2 GB 内存的服务器设。服务器更大就在 `.env` 里调，然后 `docker compose up -d`（数据库会重启，停几秒）：

| 服务器内存 | `PG_SHARED_BUFFERS`（约四分之一） | `PG_CACHE_SIZE`（约一半，只是告诉数据库系统缓存有多大，不占内存） |
|---|---|---|
| 2 GB（默认） | `256MB` | `1GB` |
| 4 GB | `1GB` | `2GB` |
| 8 GB | `2GB` | `4GB` |
| 16 GB | `4GB` | `8GB` |

托管数据库自己会按规格设好，不用管。

**慢查询。** 平台后台“系统 → 慢查询”列出数据库花时间最多的 20 条查询，用来决定下一步优化哪里。它靠 PostgreSQL 自带的 `pg_stat_statements`：自带的容器已经打开；托管数据库要在控制台把 `pg_stat_statements` 加进 `shared_preload_libraries`（多数云厂商默认就有），重启数据库，再跑一次 `docker compose up -d migrate`。统计里只有查询的写法，具体的值都换成 `$1`、`$2`，不含顾客资料；没打开也不影响其他功能。同一页下面列出最大的 12 张数据表和一个月来长了多少；某张表比 `PG_CACHE_SIZE` 还大，或者单店、连锁、订单总数到了 docs/RECOMPUTE_DESIGN.md 写的条件，“Worker 和任务”页会提示。

**查询时限。** 网站接口（api）的一条查询最多跑 30 秒，到点由数据库停下，免得一条跑飞的查询占住连接，拖得谁都打不开；导出文件和平台管理员手动点的操作放宽到 2 分钟。后台任务（worker）、升级和备份不受影响，也不用在数据库里另外设。被停下的在平台后台首页“数据库”那张卡上看得到次数，“API 监控 → 错误”里编号是 `DB_TIMEOUT`，日志里搜 `a query was stopped` 能看到是哪条查询，把它发给开发改（docs/IM_PERF_DESIGN.md LT4）。`DATABASE_URL` 经过事务级连接池时，进程自己不设时限，请在连接池里设（PgBouncer 的 `query_timeout`，注意它对 worker 也有效，别小于 600 秒）。

## 11. 常见问题

| 现象 | 排查 |
|---|---|
| `migrate` 退出码不是 0 | `docker compose logs migrate`。多半是 `DATABASE_URL` 里的密码和 `POSTGRES_PASSWORD` 不一致。数据库卷已创建后再改 `POSTGRES_PASSWORD` 不会生效 |
| 登录后马上又掉回登录页 | 用 http 访问但 `COOKIE_SECURE=true`。请用 https 地址 |
| 顾客收不到验证码 | `SMS_PROVIDER` 是不是还是 `log`，再看 `docker compose logs worker api` |
| 接口偶尔 500，日志有 `too many clients already` | 所有进程的数据库连接加起来超过了数据库的 `max_connections`，见第 10.5 节 |
| 页面不自动刷新，要等半分钟 | 实时推送被代理缓冲或被连接池挡住。检查 Caddy 的 `flush_interval -1` 和第 10 节的 `DIRECT_DATABASE_URL` |
| 升级或改配置后短暂出现 502 | 接口容器重启需要几秒，页面会自动重连。如果持续超过半分钟，看 `docker compose logs api` |
| 接口大量 500，日志有 `prepared statement ... already exists` | `DATABASE_URL` 经过了事务级连接池，但没设置 `DIRECT_DATABASE_URL`，见第 10 节 |
| 很多顾客同时被提示请求太频繁 | 代理没有传真实地址，所有人被当成同一个来源。检查代理是否带 `X-Forwarded-For` |
| 开很多页面后卡住 | 没有走 HTTP/2。确认是通过 Caddy 的 https 地址访问 |
| 短信里没有订单链接 | 没设置 `PUBLIC_BASE_URL` |

## 12. 不用 Docker 的单机运行

只想在一台机器上快速跑起来（例如内部演示），可以直接用二进制，需要 Go 1.27.5 以上、Node 22 和 PostgreSQL 16：

```bash
export DATABASE_URL='postgres://USER:PASS@localhost:5432/waimai?sslmode=disable'
export APP_SECRET=$(openssl rand -hex 32)
export DATA_KEY=$(openssl rand -hex 32)   # 和 APP_SECRET 一样记下来：聊天等数据用它加密
make web build
./bin/migrate
ADMIN_PASSWORD='换成你的强密码' ./bin/admin
STATIC_DIR=web/dist EMBED_WORKER=true ./bin/api      # 接口、后台任务和前端都在 :8080
```

对外提供服务时同样要在前面放一个 HTTPS 代理，并设置 `COOKIE_SECURE=true` 和 `PUBLIC_BASE_URL`。这时还要单独起 media（装好 ffmpeg，用一个**没有任何密钥环境变量**的普通用户跑，它发现本系统任何一个带密钥的变量（数据库地址、`APP_SECRET`、`DATA_KEY`、短信、通话、推送、对象存储、谷歌、模型接入等的密钥），或者名字里带 SECRET、PASSWORD、TOKEN、API_KEY 之类的其他变量，都会拒绝启动，所以要像下面这样用 `env -i` 给它一个干净的环境），再给 api 设 `MEDIA_URL`：

```bash
sudo -u nobody env -i ADDR=127.0.0.1:8090 PATH=/usr/bin:/bin ./bin/media &
export MEDIA_URL=http://127.0.0.1:8090
```

不设 `MEDIA_URL` 时 ffmpeg 和表格在 api 进程里处理，只适合本机演示。

## 13. Google 地图（配送地图）

商家端的“配送地图”页面和顾客端的“送到哪里”要用 Google 地图。整个平台共用一个密钥，商户不用自己申请。

不配密钥时系统照常运行：配送地图页退回成文字表格，顾客从列表里选配送区，和以前一样。已经切到“地图定位”的门店也会自动按列表方式接单，等密钥配好后恢复。

### 13.1 申请密钥

1. 打开 [Google Cloud Console](https://console.cloud.google.com/)，新建一个项目，并给项目绑定结算账号。Google 地图必须绑定付款方式才能用，有免费额度，超出后按用量收费，单价以 Google 当时的价目表为准。
2. 在“API 和服务”里启用三项：**Maps JavaScript API**（显示地图）、**Geocoding API**（搜索地址）和 **Places API (New)**（顾客选收货地址时的搜索建议和图钉附近的地点，见 13.6）。
3. 在“凭据”里创建一个 API 密钥。
4. 给密钥加限制，这一步不要省。密钥会出现在浏览器里，不限制的话别人可以拿去用，费用算在你头上：
   - 应用限制选“网站”，填你的地址，例如 `https://order.example.com/*`。
   - API 限制选“限制密钥”，只勾上面三项。
5. 建议在结算里设一个预算提醒。

### 13.2 配置

用平台管理员登录后台，打开“密钥设置”，把密钥粘贴到“Google 地图 > 地图浏览器密钥”，点保存。不用重启，已经打开的页面刷新一下就有地图了。（也可以像以前一样在 `.env` 里写 `GOOGLE_MAPS_API_KEY=你的密钥` 再 `docker compose up -d`，后台填了的话以后台为准。）

### 13.3 检查

1. 用店主账号登录，打开“配送地图”，应当看到真实的地图。
2. 如果页面提示“Google 地图拒绝了密钥”，依次检查：密钥有没有抄错，网站限制里的地址和你实际访问的地址是否一致（包括 `https`），三项 API 是否都启用了，项目是否绑定了结算账号。改完限制后要等几分钟才生效。
3. 设好店铺位置，画好至少一个配送区，再把“顾客怎么选配送区”切到“地图定位”，然后用手机打开门店链接试下一单。

### 13.4 测试底图

`GOOGLE_MAPS_API_KEY=stub` 会显示一张不联网的格子底图，功能和真地图一样，只是没有街道。它只用于自动化测试和演示（`e2e/mapzones.cjs` 需要它），正式环境不要用。

Google 地图在中国大陆不能正常访问，在大陆打开时地图会加载失败。

### 13.5 Google 推荐路线（骑手工作汇总）

“员工 > 骑手工作汇总”里每一趟的“系统推荐路线”，配了路线密钥后由 Google 按真实道路计算；不配时是“店到各送餐点再回店”的直线估算，页面其他部分照常可用。

**这是另一个密钥，不能用上面那个。** 上面的地图密钥会出现在浏览器里，限制的是网站地址；路线密钥只放在服务器上，不能让浏览器看到。

1. 在同一个 Google Cloud 项目的“API 和服务”里启用 **Routes API**。
2. 在“凭据”里再创建一个 API 密钥。API 限制选“限制密钥”，只勾 **Routes API**。应用限制选“IP 地址”，填你服务器的出口 IP；出口 IP 不固定的话应用限制留空，但 API 限制一定要设。
3. 在平台后台“密钥设置”的“Google 地图 > 路线服务器密钥”里粘贴并保存。不用重启，最多等 15 秒后新出发的趟就按 Google 路线算。（也可以写在 `.env` 的 `GOOGLE_ROUTES_API_KEY` 里。）

**怎么收费**（以 Google 当时的价目表为准，下面是 2026 年 11 月核对的全球价）：每一趟只在骑手出发时调用一次，之后看多少次页面都不再调用。我们的请求用了摩托车路线，按 Google 的 “Compute Routes Enterprise” 计费：每月前 1,000 次免费，之后每 1,000 次 15 美元（用量很大时单价递减）。一家店一天 50 趟，一个月约 1,500 趟，超出 500 次，约 7.5 美元。建议在结算里设预算提醒。

**几点说明**

- 路线优先按摩托车算（Google 的摩托车路线覆盖菲律宾，目前标为测试版）。某个请求 Google 不给摩托车路线时，自动改按汽车算，页面上会写明“按汽车算”。
- 送餐顺序由 Google 排。预计用时按出发那一刻的路况。
- Google 调用失败时每分钟重试，一趟最多 3 次，之后这一趟退回直线估算。一趟超过 25 个送餐点时直接用直线估算。有订单没有在地图上定点时，这一趟没有推荐路线。
- 配密钥之前已经出发的趟不会补算，仍然是直线估算。
- 发给 Google 的只有店铺和送餐点的经纬度，没有姓名、电话和地址文字。隐私政策里已写明。
- 检查：配好后让骑手送一趟，出发一两分钟后在路线页应当看到“（Google 路线，摩托车）”和沿着街道走的蓝色虚线。如果仍是“（直线估算）”，看 worker 的日志里 `planned route` 开头的那一行，常见原因是 Routes API 没启用、密钥的 IP 限制不对、项目没绑定结算账号。
- `GOOGLE_ROUTES_API_KEY=stub` 是不联网的替身，只用于自动化测试和演示。

### 13.6 顾客选收货地址（Places API）

顾客新增收货地址时在地图上选位置：输入大楼或街道名会出现搜索建议，拖动地图会列出图钉附近的地点。这两样用的是 **Places API (New)**，和地图用同一个密钥，不用另外填。

- 在 Google Cloud Console 的“API 和服务”里启用 **Places API (New)**（注意不是旧的 “Places API”），并在密钥的 API 限制里把它勾上。
- 开好以后到平台后台“密钥设置”页，点 Google 地图卡片里的“**检测谷歌服务**”：Maps JavaScript API、Geocoding API、Places API (New) 三项都打勾才算配好。Places 没开时，店员代客下单输入大楼名（比如 trump tower）只会得到一条街道名，页面上也会有黄色提示。
- 没启用时不会报错，功能自动退回简化版：搜索变成按整句地址查找（Geocoding），图钉附近只给一个街道地址。顾客仍然可以拖动地图选位置、保存地址、下单。
- 顾客的搜索只在店铺所在国家里找、优先店铺附近。店铺所在国家是商家保存店铺位置时由 **Geocoding API** 解析出来的，所以 Geocoding API 必须启用。
- 这项按用量收费，单价以 Google 当时的价目表为准。为了少花钱，搜索是顾客停止输入 0.3 秒后才查一次，至少输入 2 个字才查。店员代客下单时，自己的地址不到 5 条就自动查，满 5 条要看到列表底才查（docs/ADDRESS_BOOK_DESIGN.md 第 12 节）。
- 这部分是按 Google 官方文档写的，还没有用真实密钥实测。启用后请用手机实际加一个地址试一下：搜索一个大楼名，看有没有建议；拖动地图，看下面的列表有没有变。如果建议不出来，先看浏览器控制台里 Google 的报错，多半是没启用这项 API 或密钥限制里没勾。

顾客看到的地图上不画配送区，也不显示区名，只告诉顾客这个位置能不能送和配送费。

### 13.7 聊天里的位置卡（Maps Static API）

骑手和顾客在“联系骑手”会话里能互相发位置，顾客在店铺聊天里能发“我的位置”（docs/CARD_MESSAGE_DESIGN.md 第 9 节）。聊天里那张小地图用的是谷歌**静态地图**（一张图一个请求），点开后的大地图用现在的动态地图。

- 在 Google Cloud Console 的“API 和服务”里给同一个密钥**多启用一项 Maps Static API**，并在密钥的 API 限制里勾上。
- 没启用或没配密钥也能用：小地图换成一张米色示意图加地址文字，点开的地图照样有钉子和距离，“导航过去”是普通的谷歌地图链接，不需要密钥、不收费。
- 发位置页的“附近地点”和顾客选收货地址用同一个地点搜索（13.6），只在打开发位置页时查一次。
- 位置只能发在订单收货地址（店铺聊天是店铺）20 公里以内；会话关闭 30 天后，坐标、地点名、地址和说明都会被每天的清理任务清掉，只留“发过一个位置”。
- 这部分没有用真实密钥实测。启用后请用手机在一张配送中的订单里发一次位置：聊天里应该出现带红钉子的小地图，点开能看到“距你 X 米”。

## 14. 员工工作台（上下班、定位、推送）

员工用手机浏览器打开 `https://你的地址/work` 登录即可，不需要安装任何东西。在浏览器菜单里选“添加到主屏幕”后，可以像 App 一样从桌面打开，没有信号时也能打开并继续点取餐、送达，联网后自动补交。

### 14.1 必须是 HTTPS

定位、添加到主屏幕、推送这三样，浏览器只在 HTTPS 地址下才允许。按第 5 节配好 HTTPS 就可以，用 `http://IP:端口` 直接访问时这些功能不会出现。

### 14.2 定位

骑手在工作台点“上班”后，浏览器会问是否允许定位，选允许。之后只在“上班中、当前是骑手身份、这个页面开着”时上报位置。点“下班”、退出登录、连续 12 小时没下班，都会停止并清掉最新位置。原始位置点保留 7 天后自动删除；每一趟配送的路线图（压缩后的）保留 90 天，里程和单数长期保留。

网页版在手机锁屏或切到别的 App 后不能继续上报，这是浏览器的限制，要等安卓和 iPhone 的 App 做好才能解决。

### 14.3 浏览器推送

推送用来在骑手锁屏时提醒“有新配送单、被改派、被取消、可以取餐了”。不配置也不影响使用，页面开着时任务照样实时出现。

1. 用平台管理员登录后台，打开“密钥设置”，在“浏览器推送”一栏点“生成一对新密钥”（只做一次）。公钥和私钥会自动填好并生效。

2. 在同一栏的“联系方式”里填 `mailto:你的邮箱`（浏览器厂商的推送服务出问题时用来联系你），点保存。

3. 不用重启。（以前写在 `.env` 里的 `VAPID_PUBLIC_KEY`、`VAPID_PRIVATE_KEY`、`VAPID_SUBJECT` 继续有效；命令 `docker compose run --rm --no-deps admin admin vapid` 也还能用来生成密钥。）

4. 骑手在工作台“我的”里点“新任务推送”的“开启”，浏览器询问时选允许。每台手机各开一次。

注意：

- 密钥上线后不要更换。换了以后所有骑手都要重新点一次“开启”。
- 私钥和数据库密码一样要保密，不要提交到代码仓库。
- 安卓的 Chrome 直接支持。iPhone 要求 iOS 16.4 以上，并且必须先“添加到主屏幕”，从桌面图标打开后才能开启推送。
- 推送只是提醒，内容只有单号和地址。推送丢了不会丢单，打开工作台就能看到任务。
- 发送情况可以在平台后台的 Worker 页面看到，推送失败会自动重试。

## 15. 安卓 App（员工工作台）

安卓 App 是给骑手用的：锁屏也能收到新配送单，上班时切到别的应用也继续上报位置。店内员工用浏览器版就够了。

App 只是一个外壳，打开的还是你服务器上的 `/work` 页面，所以以后页面更新不用重新装 App。因为每家的服务器地址和推送密钥都不一样，安装包要你自己打一次，全程在 GitHub 网页上点，不需要装开发工具。

你需要准备：系统已经按前面的步骤上线，有一个 HTTPS 地址；一个 Google 账号（建 Firebase 项目用，免费）。

### 15.1 建 Firebase 项目（推送用）

1. 打开 <https://console.firebase.google.com>，用 Google 账号登录，点“创建项目”，名字随意，Google Analytics 可以关掉。
2. 在项目首页点安卓图标“添加应用”。“Android 软件包名称”必须填 `app.waimai.workbench`，其余不用填。
3. 下载它给你的 `google-services.json`，后面的“下一步”一路点完即可。这个文件给 App 用。
4. 点左上角齿轮进“项目设置”，打开“服务账号”标签，点“生成新的私钥”，会下载一个 `.json` 文件。这个文件给服务器用，等同于密码，不要发给别人，也不要提交到代码仓库。

暂时不想弄推送可以跳过这一小节，App 照样能用，之后补上再重新打包一次。

### 15.2 服务器这边

用记事本打开第 4 步下载的私钥文件，全选复制。用平台管理员登录后台，打开“密钥设置”，粘贴到“App 推送（Firebase）> Firebase 服务账号”，点保存。不用重启，页面上会显示项目名和服务账号邮箱，私钥本身不再显示。

（也可以像以前一样把文件内容压成一行写进 `.env` 的 `FCM_SERVICE_ACCOUNT`，后台填了的话以后台为准。）

### 15.3 做一个签名密钥（只做一次）

安卓要求安装包带签名，而且以后的新版本必须用同一个密钥签名才能覆盖安装。在任何一台装了 Java 的电脑上执行（服务器上没有 Java 的话，用 Docker 也行）：

```bash
docker run --rm -v "$PWD":/out eclipse-temurin:21 keytool -genkeypair \
  -keystore /out/workbench.jks -alias workbench -keyalg RSA -keysize 2048 -validity 10000 \
  -storepass '换成你的密码' -keypass '换成你的密码' -dname "CN=Workbench"
base64 -w0 workbench.jks > workbench.jks.txt
```

把 `workbench.jks` 和密码存到安全的地方。**丢了以后就没法给已经装了 App 的手机发更新，只能让大家卸载重装。**

### 15.4 在 GitHub 上填三样东西

打开代码仓库的 Settings，左边选 Secrets and variables 下的 Actions。

在 **Variables** 标签里新建：

| 名字 | 值 |
|---|---|
| `WORKBENCH_URL` | 你的地址，例如 `https://order.example.com`，只写域名，不带路径（App 自己加 `/work`）；带了路径构建前的检查会报错 |

在 **Secrets** 标签里新建：

| 名字 | 值 |
|---|---|
| `GOOGLE_SERVICES_JSON` | 15.1 第 3 步下载的 `google-services.json` 的全部内容 |
| `ANDROID_KEYSTORE_BASE64` | `workbench.jks.txt` 的全部内容 |
| `ANDROID_KEYSTORE_PASSWORD` | 15.3 里你设的密码 |

### 15.5 打包和下载

1. 打开仓库的 Actions 标签，左边选 “Android app”，点 “Run workflow”。
2. 大约五分钟后这次运行变成绿色。点进去，页面上会写明这次打包用的服务器地址、有没有推送、是不是正式签名。
3. 在页面底部的 Artifacts 里下载 `workbench-android-数字`，解压得到 `app-release.apk`。

没有填签名密钥时打出来的是 `app-debug.apk`，可以先装上看看，但以后换成正式签名的版本时要先卸载。

### 15.6 发给骑手

1. 把 `app-release.apk` 发给骑手（聊天软件、网盘都行）。
2. 骑手点开安装。手机会提示“不允许安装未知来源的应用”，按提示给发文件的那个软件开一次权限即可。
3. 打开 App，用自己的账号登录，切到骑手身份，点“上班”。手机会依次问通知权限和定位权限，都选允许。定位那一步请选“使用应用时允许”，上班期间状态栏会一直有一条“正在上报位置”的提示，这是正常的，下班后消失。
4. 国产手机（小米、华为、OPPO、vivo 等）省电管得很严，可能锁屏几分钟后就把 App 停掉。在 App 的“我的”里点“打开应用设置”，把电池改成“无限制”，并允许自启动。

### 15.7 更新

页面和功能的更新都在服务器上，骑手不用做任何事。只有外壳本身变了（比如加了新的手机权限）才需要重新打包，届时再点一次 “Run workflow”，把新的安装包发给骑手覆盖安装。

### 15.8 目前的限制

- 这个 App 还没有在真手机上验证过。云端只能确认安装包能打出来、签名和权限正确；锁屏推送和后台定位在各品牌手机上的实际表现，要请你或骑手装上跑一两天，把遇到的问题告诉我。
- 国内不能访问 Google 服务的手机收不到 Firebase 推送。在这类手机上，App 开着时任务仍然实时出现，只是锁屏时没有提醒。
- iPhone 版在后面的批次做。

## 16. 隐私政策和上架材料

- 隐私政策草稿在 `web/public/privacy.html`，部署后网址是 `https://你的域名/privacy.html`（中英文在同一页）。
- 上线前把页面里所有黄色标出的地方（`class="todo"`）换成你的公司名称、联系方式、短信服务商和托管商，
  并请熟悉当地法律的人看一遍。改完重新构建前端即可。
- 应用商店要填的名称、介绍、权限说明、数据安全表、审核账号和截图清单见 `docs/APP_STORE_LISTING.md`。

## 17. 密钥设置页（平台后台）

地图、推送、短信这些外部服务的密钥，都在平台后台左侧菜单“系统 > 密钥设置”里填。只有平台管理员能打开这个页面。

| 栏目 | 填什么 | 申请方法 |
|---|---|---|
| Google 地图 | 地图浏览器密钥、路线服务器密钥 | 第 13 节 |
| 浏览器推送 | 点“生成一对新密钥”，再填联系方式 | 14.3 节 |
| App 推送（Firebase） | Firebase 服务账号 JSON 文件的全部内容 | 15.1 节 |
| 短信 | 短信通道，以及 Twilio 或自建网关的密钥 | 第 6 节 |
| 模型接入（token 中转站） | 中转站在单独的“系统 > 模型接入”页添加（可以加多个中转站、每个多把密钥）；这一栏只在池子里还没有中转站时，作为临时的单个中转站或 Anthropic 官方密钥直连 | 中转站后台的“令牌”页；见下面“模型接入” |
| 图片识别导入 | 识别用的模型（不选时用 Claude Opus 5.5，也可以手填中转站上的模型名）、每店每天最多识别几张（默认 60）、Google Cloud Vision 密钥（价格二次核对，可不填） | 模型走上面“模型接入”；见下面“图片识别导入” |
| 人机验证（Cloudflare Turnstile） | 站点密钥（Site Key）和密钥（Secret Key），可不填 | Cloudflare 控制台 → Turnstile → 添加站点（域名填点餐系统的域名）；见下面“商家自助开店” |

**怎么用**

- 粘贴密钥，点这一栏的“保存”，马上生效，不用重启服务器。API 进程立即换用新密钥，单独运行的 worker 和其他 API 进程最多 15 秒后换用。
- 保存前系统会检查这一栏能不能用，例如选了 Twilio 却没填 Token、Firebase 内容不是服务账号文件，会提示并且不保存，原来的设置不受影响。它不会联网验证密钥本身对不对，填完请按各节的“检查”实际试一次。
- 保存后页面只显示密钥末尾 4 位，完整密钥不会再显示，也不会发回浏览器。要换密钥就直接粘贴新的；点“清除”则删掉后台保存的值。
- 每次修改都记在“操作记录”里，只记改了哪一项和谁改的，不记密钥内容。

**模型接入（token 中转站池）**

- 图片识别导入、商品翻译和消息助手都从这里调用大模型（docs/AI_USAGE_DESIGN.md、docs/AI_RELAY_POOL_DESIGN.md）。平台后台左侧“系统 > **模型接入**”（`/admin/ai-relays`）是中转站池：可以加多个中转站，每个中转站贴多把密钥（一行一把），分成“主力 / 备用 / 兜底”三层。一把密钥加一个中转站就是一条“线路”，系统按层级和权重自动分流：先用主力，主力都不能用才用备用，再不行用兜底。
- **出错马上换线路**：一条线路限流（429）、密钥不对、额度用完、出错或超时，这次调用马上换下一条，顾客感觉不到。限流的线路冷却一会儿（中转站说多久就多久，没说就 30 秒起），密钥不对和额度用完的自动停用；额度用完的每 10 分钟自动试一次，好了自动恢复。被停用的密钥在页面和左侧菜单标红，可以点“重新启用”。
- 店铺消息助手和平台客服助手默认“同店固定线路”（每家店固定走一条，缓存命中高），那条不能用时才换。忙的时候先保顾客消息：池子用到 80% 时，商品翻译这类后台任务先等等；单个商户最多占 30%。这些都在“分流规则”标签里改，保存后马上生效。
- 添加中转站时选接口格式，**优先选 Anthropic 兼容**（请求发到 `地址/v1/messages`）：能读 PDF，用量统计更全。选 OpenAI 兼容（`地址/v1/chat/completions`）的中转站不能读 PDF，商家上传 PDF 价目表时系统会绕开它，只走能读 PDF 的线路。地址带不带 `/v1` 都行，编辑框会显示“请求发到：……”，核对一下。中转站价格比官方便宜的，填“倍率”（例如 0.5），用量页的费用按官方价乘倍率估算。
- 保存后点“**测试**”：每把密钥各问一次，读出中转站有哪些模型、能不能读 PDF、每分钟限额多少。“分流规则”底下的“模型和线路对照表”标出只有一个中转站能用、或者一个都没有的模型。
- 平台后台“系统 > Token 用量”可以按中转站和密钥查，每一条调用都能看到走了哪条线路、换过几次、每次为什么换。
- 想在出问题时收到通知，在“分流规则”填告警 Webhook（企业微信、钉钉、飞书、Slack 的机器人地址，怎么填见第 8 节“自动检查和告警”）：密钥被自动停用、某个模型没有线路时发一条，同一件事 6 小时最多一次，只发中转站名字和密钥后四位。
- 老的单个中转站设置：以前在“密钥设置 > 模型接入”里填过的，升级后第一次启动会自动搬进池子，变成一个“主力”中转站（只搬一次）。环境变量 `AI_RELAY_PROTOCOL`、`AI_RELAY_BASE_URL`、`AI_RELAY_API_KEY`、`ANTHROPIC_API_KEY` 不搬，只在池子里一个中转站都没有时临时使用；加了中转站以后就不再用它们。分流规则也可以用变量给默认值：`AI_ROUTE_STRATEGY`（`smart` 默认 / `weighted` / `round_robin` / `least_used` / `fastest`）、`AI_ROUTE_STICKY`、`AI_ROUTE_MAX_SWITCH`、`AI_ROUTE_RATE_COOL`、`AI_ROUTE_ERROR_COOL`、`AI_ROUTE_RESERVE_REALTIME`、`AI_ROUTE_BUSY_AT`、`AI_ROUTE_MERCHANT_SHARE`、`AI_RELAY_CHECK_MINUTES`、`AI_MODEL_MISMATCH_ALERT`、`AI_ALERT_WEBHOOK`；页面上改过的以页面为准。
- 每个 API 和 worker 进程最多 5 秒就同步一次线路状态（冷却、停用），所以一条线路在一个进程里限流，别的进程也会很快绕开它。
- **商家上传的价目表图片和顾客发的文字会经过中转站再到模型服务商**，选中转站时请看它的数据保留政策。
- **“可处理顾客聊天”勾**（docs/SECURITY_DESIGN.md Q13）：每个中转站有这个勾，只有官方接口或**书面承诺不保留、不再利用数据**的中转站才勾（“Anthropic 官方”这种线路自动算勾上）。消息助手、助手调试、聊天翻译、读面单、粉丝群审核这些带顾客内容的调用只走勾了的线路；商品翻译、价目表识别等其他任务照旧用所有线路。一条勾了的线路都没有时，消息助手不接待、直接交给店员，“消息助手”页顶上会提示。环境变量那个临时中转站用 `AI_RELAY_CHAT_OK=true` 表示勾上（地址是 `https://api.anthropic.com` 或 `https://api.openai.com` 时不用设）。
- 发给模型之前，顾客的手机号、邮箱、证件号、收货地址、联系人名字换成 `[PHONE_1]`、`[ADDR_1]` 这样的占位符，模型回答里的占位符再换回原文，所以中转站和模型服务商看不到这些（Q12）。消息助手每次调用模型的原文记录（调试用）加密保存 7 天，30 天后整行删除。

**图片识别导入**

- 商家在“商品 > 批量导入”上传价目表照片，系统用 Claude 认出商品、编号和价格（docs/MENU_IMAGE_IMPORT_DESIGN.md）。要用这个功能，先在上面“模型接入”填好中转站或 Anthropic 密钥；没填时商家页面会显示“平台还没有开通图片识别”。对应的变量是 `MENU_VISION_MODEL`（`claude-opus-5-5`、`claude-sonnet-5-5`、`claude-haiku-5-5`、`off`，或中转站上的任意模型名）、`MENU_VISION_DAILY_LIMIT`、`GOOGLE_VISION_API_KEY`。
- **商家上传的图片会发给中转站（没填中转站时发给 Anthropic）识别**；填了 Google Vision 密钥时也会发给 Google 做价格核对。图片存在数据库里，导入结束 30 天后自动删除。费用由平台出，按 Opus 5.5 估算每张图大约 0.11 美元，这一栏会显示近 30 天识别了多少张、估算花了多少、哪些店用得最多。
- 填好密钥后先点这一栏的“**用示例图片试一次**”：系统拿一张内置的三件商品的小图去识别，显示认出了什么、用了几秒、花了多少，用来确认密钥和模型可用。
- 识别要有 worker 在跑（`EMBED_WORKER=true` 或单独的 worker 进程），每张图大约半分钟。

**商家自助开店**

- 商家在 `/signup` 用手机号自己注册开店，不用平台审批（docs/MERCHANT_SIGNUP_DESIGN.md）。总开关、开通方式（“开始营业要平台同意”是遇到集中刷假店时的应急开关）、能注册的国家、新店期限额、知名品牌名单都在平台后台“商户 → 自助开店设置”，改了马上生效；新开的店在“商户 → 新店巡检”看。
- 限定了能注册的国家时，短信服务商那边也要开通同样的国家（第 6 节）；用 Twilio 时建议同时打开 Fraud Guard。
- 人机验证默认关。要用就在上面“人机验证”一栏填 Cloudflare Turnstile 的两个密钥（对应变量 `TURNSTILE_SITE_KEY`、`TURNSTILE_SECRET_KEY`），两个都填了才启用，而且只在同一网络当天已经开过店、短时间要了很多验证码、或全平台验证码超过告警线时才出现。Turnstile 的域名要包含点餐系统的域名。
- 新店期限额、不开张归档由 worker 处理，要有 worker 在跑（`EMBED_WORKER=true` 或单独的 worker 进程）。

**消息助手**

- 功能助手（页面上悬浮的“问一问”，docs/HELPER_DESIGN.md）默认在顾客端、商家后台和总部、员工工作台都打开，按钮默认是小河马。要关掉某一端，把 `HELPER_CUSTOMER_ON`、`HELPER_MERCHANT_ON`（总部跟着它）、`HELPER_WORK_ON` 填 `false`；`HELPER_LOOK` 填 `plain` 换成简洁按钮（每个人自己还能改）。`HELPER_ADMIN_ON` 管平台后台（第四批才有）。小河马在人停下来时说的提示（第 12 节）默认打开，`HELPER_TIPS_ON` 填 `false` 关掉；`HELPER_TIP_LIMITS` 改停多少秒才说、两句隔几分钟、一天最多几句，三个数依次是顾客端、商家后台和总部、员工工作台，空着就是 `idle:20,30,45 gap:3,5,10 day:3,5,2`。本地搜不准的问题会问模型（第 10 节）：模型在“消息助手 → 模型分工”的“功能助手”那一行选（默认 Haiku 5.5），问句只走标了可以收聊天的线路，没有这种线路就只用本地搜索；`HELPER_MODEL_ON` 填 `false` 关掉问模型，`HELPER_LIMITS` 改每天能问几次（空着就是 `visitor:5 customer:20 staff:50 store:300`，依次是访客每台设备、顾客、员工、每家门店合计），`HELPER_DAY_BUDGET` 是平台每天最多花多少美元（空着是 10，到八成给 `AI_ALERT_WEBHOOK` 发提醒，用完只用本地搜索）。平台后台的“功能助手”页做好以前，先在 `.env` 里改（也能在“密钥设置”的接口里改）。功能助手自己会成长（docs/HELPER_GROW_DESIGN.md）第一批只记不学：没找到以后 10 分钟内自己找到了，小河马问一句“刚才问的是这个吗？”（一人一天最多一次），`HELPER_ASK_TEACH` 填 `false` 不问（平台后台“功能助手 → 设置”里也能关）；记下的点击和带路 30 天清掉问句和账号，一年后整行删掉。第二批起每天马尼拉时间 03:00 自己学叫法和先后（worker 的 `helper_learn` 任务；要有能用的模型核一遍，没有就先扣下），学到的过了检查当晚就用上，用上以后观察，不好自动撤回；`HELPER_LEARN_ON` 填 `false` 只记不学（已经学到的照用），`HELPER_LEARN_KINDS` 填学哪几样（`word order exp`，空着全学，`none` 都不学），`HELPER_LEARN_LIMITS` 改几个数（空着就是 `people:3 stores:2 order_people:5 order_share:60 words:50 orders:50 week:3 watch_days:14 watch_uses:30`），`HELPER_LEARN_AT` 改每天几点学（`HH:MM`，马尼拉时间）。这些在平台后台“功能助手 → 设置 → 自动学”里也能改，学到的东西在“成长”标签里看、撤回、锁住。第三批起夜里还给大家常问又找不到的问题写答案卡（`HELPER_LEARN_KINDS` 里叫 `card`），写那句话的模型在“消息助手 → 模型分工”的“功能助手写答案”那一行选（默认 Sonnet 5.6，批量；没有能用的模型就先扣下），写好的先给一半提问的人试 14 天，比过了才给所有人；`HELPER_LEARN_LIMITS` 多了 `card_people:5 card_stores:2 cards:5 trial_days:14 trial_uses:20`（答案要几个人、几个商户，每晚最多几张，试用几天、几次）。`HELPER_LEARN_REVIEW` 填 `true` 就是“自动学到的先给我看再用”：过了检查的先等平台在“成长 → 学到的”点“用上”，14 天没人点作废（默认空着，不用等）。大家在找、系统里没有的功能在“成长 → 想要的功能”里看。第三批下：夜里还给大家多半在同一个页面找的做法在那页加一条发呆提示（`HELPER_LEARN_KINDS` 里叫 `tip`，`HELPER_LEARN_LIMITS` 多了 `tips:3` 每晚最多几条），话是目录原字拼的，不花模型的钱；每周一马尼拉 04:00 以后自动体检一次（也挂在 `helper_learn` 任务里，`HELPER_LEARN_ON` 填 `false` 就不跑）：本地搜索和模型评测（自动跑一次，花的钱记在评测里，不占每天预算；没有能用的模型就只跑本地搜索）和上次比，差了就先停一停自动学（学会的照常用），给 `AI_ALERT_WEBHOOK` 发一条提醒，要平台在“功能助手 → 成长”看过以后点“看过了，继续学”；给开发的改进单也在那里，点“复制成一段话”贴给写代码的人。
- 顾客给店铺或平台客服发消息时，AI 先接待、问清需求、整理好交给店员（docs/MESSAGE_ASSISTANT_DESIGN.md）。在平台后台“消息助手” `/admin/assistant` 打开：“店铺助手”和“平台客服助手”两个总开关默认关，打开后每家店默认开，商家可以在“消息 > 消息助手”自己关。也要先在上面“模型接入”填好中转站或 Anthropic 密钥，还要开着 worker（`EMBED_WORKER=true` 或单独的 worker 进程）。
- 对应的变量是 `ASSISTANT_ON`、`SUPPORT_ASSISTANT_ON`（`true` 打开）、`ASSISTANT_MODEL`（默认 `claude-opus-5-5`，也可以填中转站上的模型名；`stub` 是测试用的假模型，不调模型）、`ASSISTANT_DAILY_CASES`（每店每天最多接待几次，默认 50）、`ASSISTANT_DAILY_TOKENS`（每店每天 token 上限，默认 50 万）、`ASSISTANT_MONTHLY_TOKENS`（全平台每月上限，0 = 不限）、`ASSISTANT_MAX_TURNS`（一次咨询助手最多回几次，默认 8）。超了上限就退回原来的做法（打烊自动回复、店员自己回）。
- 助手会从店员的回复里自己学（docs/MESSAGE_ASSISTANT_V2_DESIGN.md 第 7 节），默认开；平台后台“消息助手”里的“自动学习”开关（变量 `ASSISTANT_LEARN_ON`，填 `false` 关）关掉后只用已经学到的。每家店的知识库上限在“消息助手 → 知识库上限”设，夜里的整理（压缩）和过期检查、每周一的周报都由 worker 跑，要有 worker 在跑。
- 助手会记住顾客自己说过的口味、过敏、习惯（docs/MESSAGE_ASSISTANT_V2_DESIGN.md 第 6 节），按门店加品牌分开存，店员和顾客都能看、能删，180 天没再提就删。默认开；平台后台“消息助手”里的“顾客记忆”开关（变量 `ASSISTANT_MEMORY_ON`，填 `false` 关）关掉后不记新的、回复也不读。每家门店最多记住多少位顾客（默认 500）和每位顾客最多几条（默认 20）在“消息助手 → 知识库上限”设；平台客服助手最多记住多少位顾客是 `SUPPORT_MEMORY_MAX_PEOPLE`（默认 500）。读顾客的话和清理也由 worker 跑。
- 平台后台“消息助手 → 学习”（docs/MESSAGE_ASSISTANT_V2_DESIGN.md 第 7.5 节）：看各店学了什么、拦下什么；平台难例库每天夜里由 worker 从各店收集（打码后只用来测试）。“主动提活动（门店默认）”开关（变量 `ASSISTANT_PROMOTE_DEFAULT`，默认开，填 `false` 关）只管没自己选过的门店。改固定提示或学习规则前后都要在这里“跑评测”比一次；第一次手动跑以后，worker 每周一用同一家店自动重跑（`ASSISTANT_EVAL_WEEKLY`，默认开，填 `false` 关），比上次差就发到 `AI_ALERT_WEBHOOK`。模型分工标签里可以先给几家店试用新配置，试好了再全平台采用。
- **顾客发的文字会经过中转站到模型服务商**，发给模型的原文保留 30 天后自动删除；模型看不到订单金额。用量记在“Token 用量”，用途是“消息助手”和“平台客服助手”，每一条都能跳回会话里的那条消息。

**和 `.env` 的关系**

- 后台填了的以后台为准；后台没填的，用 `.env` 里同名变量的值；两边都没有就是未启用。页面上每一项都标着“后台设置”“来自服务器 .env”或“未设置”。
- 已经写在 `.env` 里的密钥不用动，照常有效。想搬到后台，就在页面上重新粘贴一次，然后可以把 `.env` 里那一行删掉。
- `DATABASE_URL`、`APP_SECRET`、`DATA_KEY`、`PUBLIC_BASE_URL` 这些是服务器启动时就要用的，仍然只在 `.env` 里设置。

**安全**

- 密钥用数据主密钥 `DATA_KEY` 包住的数据钥匙加密（AES-256-GCM）后存进数据库的 `platform_settings` 表，数据库备份里没有明文。以前用 `APP_SECRET` 加密保存的，升级后第一次启动会自动换成 `DATA_KEY`，不用重填。
- 把数据库恢复到另一台服务器时，`DATA_KEY` 要照抄（第 3 节）；**但不要把 `.env` 和数据库备份放在一起**：钥匙和锁着的东西放在一个包里，备份一旦泄露，加密就白做了（第 8 节）。
- 地图浏览器密钥本来就会出现在顾客的浏览器里，靠 Google 那边的网站限制保护（13.1 节）；其余密钥只在服务器上使用。
- 平台管理员账号能改所有密钥，请用强密码，不要多人共用。

## 18. 外卖商城（网站首页）

网站的首页（`https://你的域名/`）现在是外卖商城：顾客打开后按自己的位置看到能送到的店，点进去就是那家店的点餐页。商家和员工的登录入口还是 `/login`，商城页脚也有“商家登录”。

**上线前检查这几样**

- 要有地图密钥（第 13 节）。没有的话顾客仍然可以自动定位、用已保存的地址、按城市逛，但不能搜索地址和在地图上选位置，左上角也只显示地区名，不显示街道名。
- 自动定位只在 HTTPS 下可用（和 14.1 节一样）。
- 每家店要在“配送地图”里设好店铺位置、画好配送范围，才会出现在商城里。只开自取的店出现在“附近可自取”。
- 商城不需要新的环境变量，升级后数据库会自动加表（`00031_mall.sql`）。

**谁管什么**

- 商家：商家后台“设置”里的“商城展示”，可以关掉展示、选最多 2 个分类、写一句话介绍。头像和封面图在“店铺装修”里传。
- 平台：平台后台“商城”，管顶部活动图（最多 5 张，图片不超过 1 MB）、分类的名字和顺序，可以把某家店下架。下架只影响商城，店铺自己的链接照常能下单。

**顾客看不到配送范围**

商城和它的接口只告诉顾客某个位置能不能送、配送费、起送价和大概多久，不会给出配送范围的形状或名字。

## 19. 聊天（顾客和商家发消息）

聊天不用另外开通，也不用另外装聊天服务器：服务器更新后店铺聊天、平台客服、粉丝群、骑手会话就都有了。方案见 `docs/archive/CHAT_DESIGN.md`、`docs/IM_UX_DESIGN.md`。

消息存在 PostgreSQL 里，通过页面已经在用的实时通道（SSE）告诉对方，不多占内存，也不多容器。原来的聊天服务器 OpenIM 在安全方案第 3 批里删掉了（`docs/SECURITY_DESIGN.md`），`.env` 里的 `OPENIM_*`、`IM_STORE_PASSWORD`、`CHAT_ENGINE` 都不再读，可以删掉；以前用 `--profile im` 起过的话，`docker compose down` 之后 `im-mongo` 等数据卷可以 `docker volume rm` 删掉。

**要知道的几件事**

- 如果前面有 Caddy 之类的 TLS 代理，不用加配置：实时通道就是普通的 HTTPS 请求。代理不要缓存 `text/event-stream`（Caddy 默认不缓存）。
- 聊天内容随 PostgreSQL 一起备份。
- 聊天里的图片、语音、视频只有聊天双方和平台能打开（平台打开要先选原因，留在平台后台“查看记录”里），链接转给别人打不开。
- **提醒**：对方没在看页面时用浏览器推送提醒，用的是平台后台“密钥设置”里的浏览器推送密钥（和员工工作台同一套）。没配密钥就没有“开启提醒”的入口，聊天本身不受影响。顾客有进行中订单又没开推送时会发一条短信，要门店设置里开着“短信通知顾客”，并且配了短信服务。短信里的链接用 `PUBLIC_BASE_URL`。
- **保留时间**：消息 180 天，图片 90 天，由每天的清理任务删除；被举报的会话保留到平台处理完再加 90 天。

**测试**

```
BASE_URL=http://localhost:8000 node e2e/chat.cjs
```

## 20. 企业官网（主域名）

企业官网（`site/`，方案见 `docs/WEBSITE_DESIGN.md`）是纯静态页面，用单独的 `site` 容器提供，放在主域名上；点餐系统（商城、商家后台、员工工作台、接口）照旧在 `order.` 子域名上。

1. 两个域名的 A 记录都指向这台服务器，例如 `example.com`、`www.example.com` 和 `order.example.com`。
2. `.env` 里填好：
   - `PUBLIC_BASE_URL=https://order.example.com`（点餐系统，官网的“登录”和“我是顾客，去点餐”链接到这里）
   - `SITE_URL=https://example.com`（官网自己的地址，用于规范链接、多语言链接和站点地图。**一定要填**：没填或还是 example.com 时官网照样能构建出来给人试，但每一页都带 `noindex`、不写规范链接，网站地图是空的（`robots.txt` 不拦：拦了搜索引擎就看不到 `noindex`），构建结束有一段提醒（审查 21f1e0c X1-6，PR #624）；`api` 也读它：商城首页和新闻的结构化数据把平台写成官网上的同一个机构 `https://example.com/#org`，见 docs/GEO_DESIGN.md §11.2）
   - `SITE_PORT=127.0.0.1:8001`
   - 可选 `SAME_AS=https://www.youtube.com/@...,https://www.facebook.com/...`：平台自己在其他网站的主页，逗号隔开，只收 https。官网构建时写进结构化数据；平台后台“搜索引擎 → 平台的其他主页”填一样的（商城首页用后台的）。
3. `/etc/caddy/Caddyfile` 再加两段，然后 `sudo systemctl reload caddy`：

   ```
   example.com {
       reverse_proxy 127.0.0.1:8001
   }
   www.example.com {
       redir https://example.com{uri} permanent
   }
   ```

4. `docker compose up -d --build site`。改了官网文案或 `.env` 里的这两个地址后，也要重新执行这一条（地址是构建时写进页面的）。

说明：

- 打开主域名会按浏览器语言跳到 `/zh/`、`/zh-Hant/` 或 `/en/`，用户切换过语言就按他选的（和点餐系统共用 `lang` cookie）。
- 官网上的“预约演示”表单提交到官网自己的 `/api/v1/public/leads`，由 `site` 容器转给 `api`，不需要跨域设置。提交的申请出现在平台后台“顾客服务 → 入驻申请”，来源标为“官网”，侧栏“顾客服务”上的数字是还没联系的申请数。同一个手机号一天内重复提交只更新原来那条；每个 IP 连续提交 5 次后每分钟只能再提交 1 次；全站每小时最多收 60 条新申请。
- 访问统计可选：自建 Umami 后在 `.env` 填 `UMAMI_SRC`、`UMAMI_ID` 再重新构建 `site`。不填就不加载任何统计脚本。
- 上线后到 Google Search Console 添加主域名，提交 `https://example.com/sitemap.xml`。
- 官网有“一页说明”（`/zh/facts/`）、“开店指南”（`/zh/guides/`）、“更新日志”（`/zh/changelog/`）和 `/llms.txt`（docs/GEO_DESIGN.md §11.3）。文案都在 `site/src/copy/zh.ts`、`en.ts`，改完 `cd site && npm run hant` 生成繁体，再重新构建 `site`。每月整理一次更新日志，一页说明里的价格、国家、“现在还做不到的”变了要同步改。
- 本地预览：`cd site && npm ci && npm run dev`（表单需要本机 `make run` 起着接口，或设 `API_URL`）。

## 21. 对象存储和 CDN（图片直传）

不设置也能用：图片继续存在数据库里。要把图片放到对象存储（Cloudflare R2、Amazon S3、阿里云 OSS、自建 MinIO），在平台后台“系统 → 对象存储和 CDN”（`/admin/storage`）里填，方案见 `docs/OBJECT_STORAGE_DESIGN.md`。

以 Cloudflare R2 为例：

1. Cloudflare 后台 → R2 → 新建两个桶，一个公开用（如 `hippo-public`），一个私有用（如 `hippo-private`）。私有桶不要开任何公开访问。
2. R2 → 管理 API 令牌 → 新建，权限选“对象读写”，范围只选这两个桶。记下 Access Key ID 和 Secret Access Key，以及页面上的 Account ID。
3. 公开桶 → 设置 → 自定义域名，填 `img.你的域名`（域名要托管在 Cloudflare）。不要用 `r2.dev` 地址，它有限速。
4. 回到平台后台的“对象存储和 CDN”页面，把这几项填好：服务商选 Cloudflare R2，Account ID、两个密钥、两个桶名、访问域名 `https://img.你的域名`。
5. 点“测试连接”，右边逐项列出结果，不会保存任何东西。
6. “文件存放位置”选“对象存储”，点“保存”。连不上时不会保存，避免全站传不了图。
7. 点“一键配置桶”：给私有桶设置允许直传的网站（CORS）和两条自动删除规则（临时文件 1 天、回收站 30 天）。如果提示密钥没有权限，就在 Cloudflare 后台手动设这两项，或者临时换一个有管理权限的令牌点一次。

说明：

- 允许直传的网站取自 `PUBLIC_BASE_URL`、店铺专属页面域名（`STORE_SITE_DOMAIN` 及其子域名）和打开后台页面时所在的网址。换了域名后要再点一次“一键配置桶”。商家自己绑定的域名不在其中，从那里上传会自动改走服务器。
- 这些值也可以写在 `.env` 里：`STORAGE_DRIVER=s3`、`S3_PROVIDER`、`S3_ENDPOINT`、`S3_ACCESS_KEY_ID`、`S3_SECRET_ACCESS_KEY`、`S3_BUCKET_PUBLIC`、`S3_BUCKET_PRIVATE`、`CDN_BASE_URL`、`UPLOAD_DIRECT`。后台保存的值优先。
- 切换只影响以后上传的文件。以前存在数据库里的图片照常能看；改回“数据库”后，已经在对象存储里的图片也照常能看，只要这一页的密钥还填着。
- 文件搬到对象存储后，数据库备份不再包含这些文件。不再使用的文件先进回收站（私有桶的 `trash/`），30 天后才彻底删除。
- 自建 MinIO：在 `.env` 里填好上面的变量后运行 `./bin/admin buckets` 建两个桶，公开桶允许匿名读取，访问域名可以填 `http(s)://<MinIO 地址>/<公开桶名>`。MinIO 没有按桶的 CORS 规则，测试结果里这一项会一直是黄色，不影响使用。
- 切到对象存储后，平台上所有上传的图片、视频、语音和文件都存进对象存储：商品图、店铺和品牌图、宣传物料、商城横幅、广场和新闻图片、表情、聊天和客服的图片/语音/视频、顾客联系骑手会话的图片/语音/视频、送达和门口照片、顾客头像、服务前后照片、证照、集运包裹照片、培训手册文件、每日清单照片、员工申请和奖惩附图、库存照片和供应商票据。聊天、客服、骑手会话的文件和门口照片先加密再存进私有桶，读取都经过服务器。
- 只有三样始终留在数据库：价目表识别导入的原图（30 天删）、菜品 Excel 导入的表格（解析完就清）、媒体转码时的临时目录（用完就删，在硬盘上）。
- 商品图、品牌和店铺模板的 logo/封面、服务人员照片填外部图片链接（包括 Excel 的“主图链接”）时，服务器会把图片下载下来、统一转成 JPEG（最长边 1600、1 MB 以内）存进来，以后不再依赖对方网站。链接打不开或不是图片时，单个保存会提示换链接或直接上传；Excel 导入时那一行标“图片链接打不开或不是图片”。下载在 api 进程里做（只连公网 https 地址，最多跟 3 次跳转），解码和转码在 media 容器里做（没设 `MEDIA_URL` 的测试环境在本进程）。外卖平台 logo 和付款方式图标是平台自己填的，只校验必须是 https 链接或本站上传的地址，不下载。

### 文件和清理

后台“对象存储和 CDN”的第二个标签。能看到对象存储里有多少文件、各种用途各占多少、最近 7 天自动清理了什么、回收站里有什么（可以恢复）。

系统每周自动把桶里的文件和自己的记录核对一次，对不上的只列出来，不会自动删。也可以点“立即核对”。

回收站保留时间：公开文件 30 天，聊天图片、照片这类私有文件 7 天。

### 把以前的文件搬到对象存储

切换到对象存储后，新文件直接进对象存储，以前的文件还在数据库里，照常能看。想把它们也搬过去，在第三个标签“搬迁旧文件”里操作：

1. 点“开始搬迁”。后台慢慢复制，每个文件复制完会读回来比对，不影响营业，可以随时暂停。这一步要求 worker 在运行（`docker compose` 默认会起）。
2. 复制完以后，这些文件改为从对象存储读，数据库里的原件还留着。建议这样观察 14 天。发现问题点“改回从数据库读”，马上恢复原样。
3. 确认没问题后点“清空数据库里的原件”，输入“清空”确认。**这一步不能撤回。**

清空之后数据库文件不会自己变小，找一个空闲的时间执行一次（会锁表，几分钟）：

```bash
docker compose exec postgres psql -U waimai -d waimai -c 'VACUUM FULL store_images, store_media, chat_images, chat_group_images, support_images, chat_media, rider_media, delivery_proofs, customer_address_photos, customer_avatars, mall_banners, post_photos, sticker_files, sticker_originals, news_images, news_licenses, service_record_photos, branch_licences, parcel_photos, training_files, checklist_refs, checklist_photos, staff_request_files, staff_receipts, staff_action_files, stock_photos, image_smalls;'
```

注意：文件搬到对象存储以后，数据库备份里就没有图片和视频了。

### 图片在 Nginx 里的缓存

没有配对象存储时，web 容器里的 Nginx 给公开图片（商品、店标、封面、动态、宣传图）留一份，不用每次读数据库。最多占 2 GB 硬盘，7 天没人看的自动删；重建 web 容器后从空的开始，不用备份。下架的图片最晚一天后从这里消失，想马上清掉：

```bash
docker compose exec web sh -c 'rm -rf /var/cache/nginx/pictures/*'
```

列表里显示的小图（宽 320）在图片上传时顺手做好，以前的图片由 worker 慢慢补，平台后台“Worker 和任务”页里叫“给图片做小图”。

### 下架图片时清 CDN 缓存（可选）

图片被删除后，CDN 上的缓存可能还会让它显示一段时间。想让它马上消失，在设置页填两项：

- Zone ID：Cloudflare 后台，域名的“概述”页右下角。
- 清缓存令牌：Cloudflare 后台 → 我的个人资料 → API 令牌 → 创建令牌，权限选“区域 → 缓存清除 → 清除”，范围只选这个域名。

不填也不影响使用。

## 22. 顾客联系骑手（聊天、语音和视频消息、语音通话）

方案见 `docs/RIDER_CHAT_DESIGN.md`。顾客和骑手按订单聊天这部分**不用另外开通**：消息和文件都存在 PostgreSQL 里，服务器更新后就有。

- 语音消息和视频要用 ffmpeg 转码，在 media 容器里做（第 1 节），镜像已经带了；不用 Docker 的单机运行（第 12 节）要自己装：`sudo apt install ffmpeg`。media 容器没起来或者没有 ffmpeg 的话，聊天页不显示麦克风和视频按钮，其他照常。
- 送达后还能联系几小时，在平台后台“密钥设置 → 顾客联系骑手”里改，默认 3 小时。

### 22.1 语音通话（可选）

通话的声音走自己服务器上的 LiveKit（开源，一个容器，空载约 100 MB 内存）。不开的话聊天页没有“语音通话”按钮，顾客和骑手仍然可以发消息、拨打普通电话。

1. 服务器防火墙（云厂商的安全组也要）放行两个端口：**UDP 7882** 和 **TCP 7881**。声音直接走这两个端口，不经过 Caddy。

   ```
   sudo ufw allow 7882/udp
   sudo ufw allow 7881/tcp
   ```

2. 在 `.env` 里加三行（也可以不写 `.env`，到平台后台“密钥设置 → 顾客和骑手语音通话”里填，但 `LIVEKIT_API_KEY` 和 `LIVEKIT_API_SECRET` 两边要一样，因为 LiveKit 容器只读 `.env`）：

   ```
   LIVEKIT_URL=wss://order.example.com
   LIVEKIT_API_KEY=hippo
   LIVEKIT_API_SECRET=……（openssl rand -hex 24 生成）
   ```

   `LIVEKIT_URL` 就是点餐系统自己的地址，把 `https` 换成 `wss`。不用给 LiveKit 单独配域名和证书：浏览器连的是 `wss://order.example.com/rtc`，由 `web` 容器转给 LiveKit。

3. 启动时带上 `call` 这一组：

   ```
   docker compose --profile call up -d --build
   ```

4. 检查：平台后台“密钥设置”里“顾客和骑手语音通话”显示“已启用”；用两部手机，一部顾客下单、一部骑手接单，在聊天页右上角点电话图标互相打一次，确认两边都能听到。听不到、页面提示“声音没有连上”，多半是第 1 步的端口没放行。

说明：

- 通话必须在 HTTPS 下（浏览器只在 HTTPS 页面给麦克风）。
- 一通电话最长 30 分钟，响铃 30 秒没人接算未接。通话不录音；谁打给谁、接没接、打了多久记在聊天记录里。
- 骑手用安卓 App 的，要**重新打包并安装新版 App**（第 15.5 节）：新版才有麦克风权限，以及通话时切到导航也不断的“正在通话”通知。旧版 App 里发不了语音消息、打不了语音通话。
- 顾客没有 App：顾客没开着网页时，来电只能靠浏览器推送提醒（第 14.3 节的 VAPID 密钥），点开通知后进入聊天页再回拨。iPhone 上把网页切到后台，通话会断。这些是网页本身的限制，真机测试清单见 `docs/RIDER_CHAT_DESIGN.md` 第 17 节。


## 23. 链接预览（在 WhatsApp、LINE、Telegram 里粘贴店铺链接）

方案见 `docs/CARD_MESSAGE_DESIGN.md` 第 7.3、13.5 节。店铺页（`/mall/s/店铺`、`/s/店铺`、店铺专属页面的 `/`）、优惠活动页（`…/offers`）和商品链接（`?item=商品号`）粘贴到聊天软件里时，显示店名、封面图、配送/自取和评分；商品链接显示商品名、价格和商品图。**不用另外开通**，更新后就有：

- 店铺页由后端出页面头（第 24 节）：顾客、聊天软件、搜索引擎拿到的是同一个页面，标签就在里面，不再按 User-Agent 区分。后端出错或超过 3 秒时 nginx 退回普通页面，顾客照样能点餐，只是这次没有预览标签。
- 不用 Docker、由 Go 直接出页面时（第 12 节），效果一样。
- 检查：`curl -A WhatsApp https://order.example.com/mall/s/店铺` 能看到 `og:title` 和 `og:image`。
- 聊天软件会缓存预览：改了店名或封面后，已经发过的链接可能还显示旧的，新发的链接会更新（WhatsApp、Telegram 大约几小时到一天）。


## 24. 搜索引擎（让 Google 收录店铺）

方案见 `docs/SEO_DESIGN.md`。第一批（急修）更新后就生效，**不用另外开通**：

- 店铺页（`/mall/s/店铺`、店铺专属页面的 `/`）、商城首页由后端出页面头：规范网址（canonical，指向店铺自有域名 > 店铺号网址 > 商城店铺页）、`noindex`（筹备中、被平台停用、优惠活动页、试单链接），以及 WhatsApp 等用的预览标签。Googlebot 不再被当成聊天软件，拿到的是和顾客一样的页面。
- 状态码：不存在的店 404，删掉的店或停用的品牌 410，老链接 `/s/店铺` 和平台改过的旧 slug 301 到现在的网址。
- `robots.txt` 和 `sitemap.xml` 按网址各一份：商城的 `sitemap.xml` 列出商城首页和所有店铺（有自有域名的店除外，它们在自己域名的 `sitemap.xml` 里）；店铺号网址、自有域名各列自己。
- 结算、订单、登录、我的、后台、员工工作台等页面带 `X-Robots-Tag: noindex`，`robots.txt` 也禁止抓取。
- Docker 部署时，`api` 容器从 `web` 容器取 `index.html`（`PAGE_TEMPLATE_URL`，默认 `http://web/index.html`），所以前端单独更新也对得上，不用改设置。

第二批（首屏 HTML、结构化数据、语言网址）更新后也直接生效：

- 店铺页、商城首页、招聘频道 `/jobs`、职位 `/jobs/编号`、店铺动态 `/p/编号` 由后端直接给出页面内容（店名、营业时间、地址、商品和价格、职位、动态正文），不跑脚本的爬虫和 AI 也能读到；脚本加载后换成完整页面。页面头里有按语言的标题和描述、`hreflang`、结构化数据（店铺 `Restaurant` + 商品目录、职位 `JobPosting`）。
- 每个公开页面都有带语言的网址：`/zh/`、`/zh-Hant/`、`/en/`、`/th/`……（例如 `https://10001.example.com/th/`），打开就是那种语言，并且在站内继续保持。不带语言的网址照旧按顾客的选择和浏览器语言显示。每家店只把简中、繁中、英文和所在国家的语言交给搜索引擎。
- 标题和描述的模板在平台后台“语言适配”里能改（`sys.seo.*`）。
- 后端把每个公开页面读到的内容缓存 60 秒（`PAGE_CACHE_SECONDS`，0 表示不缓存），爬虫一次抓很多页时数据库压力不大；店铺改了资料最多 1 分钟后出现在服务器给出的页面里（顾客看到的完整页面一直是最新的）。后台几个算得多的页面（总部首页 1 分钟，平台的服务费、送餐地址、社区总览等 5 分钟）也放在内存里，页面上写着“更新于 10:32”，点“刷新”就现算；广场每次打开都要读的规则、兴趣标签和城市放 30 秒，黄页首页的分类数字和两排店 5 分钟，房屋的套数 1 分钟，新闻首页 30 秒，平台后台改了马上生效。设成 0 时这些也一律现算。

第三批（城市页、通知搜索引擎、平台“搜索引擎”页）更新后也直接生效：

- 商城有了国家页和城市页（`/mall/ph`、`/mall/ph/makati`、`/mall/ph/makati/小吃分类`）和招聘城市页（`/jobs/ph/makati`）。城市就是“社区 → 广场城市”里的城市，网址（例如 `makati`）在那里的“起名”里改，改了旧网址自动跳到新网址。开着的店满 3 家的城市才交给搜索引擎，门槛在平台后台“系统 → 搜索引擎”里改。
- 店铺、商品、城市页有变化时，worker 每 5 分钟自动通知 Bing、Yandex 等（IndexNow，不用申请）。用了自己的 `deploy/nginx.conf` 的，要像新版一样加上把 `/<32 位密钥>.txt` 转给 `api` 的那条 `location`，否则 Bing 验证不了密钥。
- 职位想马上进 Google：在 [Google Cloud](https://console.cloud.google.com/) 建一个项目，启用 “Web Search Indexing API”，建服务账号、下载 JSON 密钥；在 Search Console 的“设置 → 用户和权限”里把服务账号的邮箱加成**所有者**；然后在平台后台“密钥设置 → 搜索引擎”把 JSON 整段粘贴进去（也可以写进 `.env` 的 `GOOGLE_INDEXING_ACCOUNT`）。不填也行，Google 会按 sitemap 慢一点收录。

**测试站、演示站**：没填 `PUBLIC_BASE_URL` 时整站不收录（`robots.txt` 全部禁止，页面带 `noindex`）。已经填了地址但不想被收录的测试站，在 `.env` 设 `SEO_NOINDEX=true`；正式站留空即可（想强制收录设 `false`）。

**上线后做一次**：

1. 打开 [Google Search Console](https://search.google.com/search-console)，添加“网域”资源，填主域名（例如 `example.com`，不带 `order.`），按提示在域名的 DNS 里加一条 TXT 记录验证。这样商城和所有店铺号网址（`10001.example.com` 等）都在同一个资源下。不方便改 DNS 时，也可以添加“网址前缀”资源 `https://order.example.com/`，选“HTML 标记”，把 `content="…"` 里那串填进平台后台“系统 → 搜索引擎”的 Google 验证码，保存后回 Search Console 点“验证”（这样只覆盖商城，店铺号网址要另外加）。
2. 在“站点地图”里提交 `https://order.example.com/sitemap.xml`。
3. 可选：[Bing 网站管理员工具](https://www.bing.com/webmasters) 里选“从 Google Search Console 导入”，或者把 Bing 的验证码填进“系统 → 搜索引擎”。
4. 在平台后台“系统 → 搜索引擎”的“看首屏”里贴一个店铺网址和一个城市页网址，确认状态码是 200、robots 是 `index, follow`。

检查：

- `curl -s https://order.example.com/robots.txt` 最后一行是 `Sitemap: https://order.example.com/sitemap.xml`。
- `curl -s https://order.example.com/sitemap-stores.xml` 能看到店铺网址。
- `curl -s -A Googlebot https://order.example.com/mall/s/店铺 | grep canonical` 和不带 `-A` 的结果一样，都指向店铺专属页面。
- `curl -sI https://order.example.com/mall/s/不存在的店` 是 404。
- `curl -s https://order.example.com/sitemap-mall.xml | grep /mall/` 能看到城市页；“系统 → 搜索引擎”里 IndexNow 一行有最近通知的时间、没有报错。
- `curl -s https://10001.example.com/th/ | grep hreflang` 能看到各语言的网址；把店铺网址贴进 [富媒体搜索结果测试](https://search.google.com/test/rich-results) 能看到“餐馆”和“菜单”（职位页能看到“职位发布”）。


## 25. AI 搜索（让 ChatGPT、Perplexity、Google AI 模式等引用和推荐店铺）

方案见 [GEO_DESIGN.md](GEO_DESIGN.md)。AI 搜索读的就是第 24 节的页面，不用另外配置；更新后会自动：

- 认出从 ChatGPT、Perplexity、Gemini、Copilot、Claude、DeepSeek、豆包、元宝、Kimi 点进来的顾客：订单“顾客从哪里来”多一类“AI 助手”，并记下是哪个 AI。
- 按 User-Agent 统计 AI 爬虫（OAI-SearchBot、ChatGPT-User、PerplexityBot、Claude-SearchBot 等）读了哪些页面。只存每天的次数，不存 IP 和网址。
- `robots.txt` 的 `User-agent: *` 一组多一行 `Content-Signal: search=yes, ai-input=yes, ai-train=yes`，`ai-input` 跟“允许 AI 搜索引用”、`ai-train` 跟“允许 AI 训练抓取”两个开关走。

看数据：平台后台“系统 → 搜索引擎 → AI 搜索”；商家在“店铺链接 → 搜索和 AI”的“AI 助手来过”。

**AI 抽查（默认关，要用时再开）**：每周日 03:00（马尼拉时间）用能联网的大模型问一组问题，看回答有没有引用我们的网页、提到我们的店。

1. 平台后台“系统 → 模型接入”：给一条线路填“联网模型”。Anthropic 格式填支持网页搜索的模型（如 `claude-sonnet-5-5`，账号要开网页搜索）；OpenAI 格式填 OpenAI 的搜索模型（如 `gpt-4o-search-preview`）或 Perplexity 的 `sonar`/`sonar-pro`（地址填 `https://api.perplexity.ai`）。只打算给抽查用的密钥（比如 Perplexity）勾“只用于 AI 抽查”，别的功能就不会走它。点“测试”，结果里“联网：能联网，回答里引用了网页”才行。
2. 平台后台“系统 → 搜索引擎 → AI 抽查”：设每月上限（默认 20 美元），看一眼问题集，打开开关，点“现在跑一次”看看结果。
3. 跑完看“这一轮”：品牌问题（问河马点餐的）点开核对，说错了点“说错了”写原因，再去官网一页说明里写清楚。
4. 商家在“店铺链接 → 搜索和 AI”会看到“在 AI 回答里被提到”（平台开了才显示）。

花费按模型价格估算，Token 用量页的“AI 抽查”可以逐条看。接口里的回答和顾客在 ChatGPT、Gemini App 里看到的不完全一样，只看几周的趋势。

**上线时检查 CDN 和防火墙**（域名开了 Cloudflare 代理、橙色云朵时一定要看）：

1. Cloudflare → 安全 → 机器人（Security → Bots）：AI 爬虫分“搜索”“代理（替人读）”“训练”几类。**搜索和代理两类设为允许**；训练类和平台后台“允许 AI 训练抓取”保持一致。2025 年 7 月以后加入 Cloudflare 的域名，默认可能是全部拦截，要特别看一下。
2. **不要开“托管 robots.txt”（Managed robots.txt）**：它会把 Cloudflare 的规则加在我们的 `robots.txt` 前面。
3. Bot Fight Mode、自定义防火墙规则可能误拦 AI 爬虫：在“安全事件”里按 User-Agent 搜 `OAI-SearchBot`、`PerplexityBot`、`Claude-SearchBot`、`ChatGPT-User`，看有没有被拦。
4. 上线一周后看平台后台“AI 搜索”页：`OAI-SearchBot`、`PerplexityBot`、`Claude-SearchBot`、`Bingbot` 都来过就对了。哪个 7 天没来、或者被拒绝（403、429、5xx）超过 10%，页面顶上会标黄并列出检查步骤。

**上线后看外部报告（不用写代码，手动看）**：

- Google Search Console → 设置 → “Search generative AI”：保持默认的“包含”。“生成式 AI 效果”报告里看 AI 概览、AI 模式里的展示和点击。Google AI 概览和 AI 模式的点击来自 `google.com`，和普通搜索分不开，所以在我们后台算“搜索引擎”。
- Bing Webmaster Tools → “AI Performance”：看 Copilot 和 Bing AI 引用了我们多少次、哪些问题、哪些页面。

检查：

- `curl -s https://order.example.com/robots.txt | grep Content-Signal` 有一行。
- `curl -s -A 'ChatGPT-User/1.0' https://order.example.com/mall/s/店铺 | grep canonical` 和不带 `-A` 的结果一样（给 AI 的页面和给人的一样）。过一分钟，平台后台“AI 搜索”页 `ChatGPT-User` 一行 7 天的次数加一。

## 26. 培训手册（视频和 PDF）

商家后台“员工 → 培训手册”可以上传图片、视频和 PDF（docs/TRAINING_DESIGN.md）。视频转 720p、PDF 每页转成图片，都在 media 容器里做（第 1 节）：

- 镜像已经带了 ffmpeg 和 poppler（`pdftoppm`、`pdfinfo`）。不用 Docker 的单机运行（第 12 节）要自己装：`sudo apt install ffmpeg poppler-utils`。
- 一个视频最大 500 MB、20 分钟，转码时原文件和结果都要写盘，tmpfs 放不下：Compose 给 media 挂了一个卷 `media-work` 到 `/work`，并设 `TMPDIR=/work`（容器其他地方仍是只读）。服务器磁盘至少留 2 GB 给它。
- 转码由 worker 的“媒体”队列做，一次一个，不挡翻译、推送这些快任务；5 分钟的手机视频一般 1–3 分钟转完。
- **没配对象存储时**（第 21 节），视频、PDF 存在 PostgreSQL 里：每个视频最大 50 MB，每个商户一共 1 GB；配了对象存储后每个商户 10 GB，视频走私有桶，员工看的时候拿 2 小时有效的签名地址。某个商户要加空间：`docker compose exec postgres psql -U waimai -d waimai -c "UPDATE merchants SET training_quota_bytes = 21474836480 WHERE id = 商户编号"`（20 GB）。
- 删除的手册在回收站留 30 天，之后和没人用的文件一起由每天的清理任务删掉；对象存储里的文件按第 21 节的规则回收。

检查：店主建一份手册上传一段手机视频，几分钟内编辑页的“视频转码中”变成可播放；上传一个两页的 PDF，变成两步。media 日志（`docker compose logs media`）里没有 `pdftoppm: not found`。

### 广场长视频（最长 30 分钟）

动态里的视频（docs/PLAZA_VIDEO_DESIGN.md），商家的和顾客的一样，先在手机或电脑上统一格式，一分钟一段传到对象存储，由 media 容器接起来：

- **要先配好对象存储**（第 21 节），并在那一页点“一键配置桶”，浏览器才能直接传。没配时商家只能发 1 分钟以内的，存在数据库里。
- `media-work` 这个卷所在的磁盘**至少留 10 GB**：处理不了视频的手机会传原片，最大 4 GB，转码时原片和结果都要写盘。处理完就删。每个媒体进程在 `TMPDIR` 指的文件夹里建一个自己的 `waimai-media-…`，文件都写在里面；处理到一半停了的，它留下的文件夹 10 分钟没有动静就由别的（或重新启动的）媒体进程清掉，正在用的和别的程序的文件夹不碰，所以两个 media 副本可以共用一个卷。
  2026-12-29 以前的版本用的是别的名字（`long-`、`media-`、`training-`、`pdf-`、`sticker-` 开头），那时处理到一半停下的不会被自动清掉。升级以后看一次：`docker compose exec media sh -c 'find /work -mindepth 1 -maxdepth 1 -type d -mtime +1 ! -name "waimai-media-*" -exec ls -ld {} +'`，没有列出来就不用管；列出来的都是一天以上没动过的，确认是上面那几种名字，再把命令最后的 `-exec ls -ld {} +` 换成 `-exec rm -rf {} +` 跑一次。
- 规则在平台后台“社区 → 视频”：最长几分钟、清晰度、每个顾客和每家店每天几条、顾客的哪些先给平台看、全平台每天最多传多少；哪个国家不让发，在“社区 → 广场城市”关。**AI 检查没开时，顾客的每条视频都要平台自己看过才公开**，在“社区设置”打开（先配好模型接入）。出问题时勾“暂停收新视频”，已经发出去的不受影响。
- 动态公开以后，media 容器空闲时会再做一份 480p 给网慢的人看，4 核的机器 30 分钟的视频大约做 3 分钟。机器吃紧可以在“社区 → 视频”去掉“另外做一份 480p”。
- “社区 → 视频”的“用了多少”看条数、成功率、占的空间和费用。24 小时里传的到了全平台上限的 80%，那一页会提醒；在“模型接入”填了告警 Webhook 的，还会往那里发一条。
- 从零检查一遍：用手机登录商家后台，打开 `/merchant/video-test`，选一段手机拍的视频，会显示这台手机处理 30 分钟要多久；再到“店铺动态”发一条 1 分多钟的视频，几十秒后状态从“视频准备中”变成“已发布”。一直不变，看“社区 → 视频”里那一条停在哪一步。

## 27. 开放接口沙箱站（给开发者试接口）

开放接口（docs/OPEN_API_DESIGN.md）有一个单独的沙箱站，例如 `https://sandbox.order.example.com`：同一套代码、单独的数据库，开发者在那里自己注册商家、建测试密钥（`hm_test_` 开头）、随便下单退款，外卖平台用测试接入方推单、收回调，都不碰正式站的店和钱。**每周日清空重建一次**（每个页面顶上都写着）。不搭也可以，正式站照常用。

### 27.1 和正式站有什么不一样

| | 沙箱站 |
|---|---|
| 密钥 | 只认 `hm_test_` 密钥和测试接入方；正式站的在这里不认，反过来也一样；额度是正式站的一半 |
| 注册 | 开店注册的验证码直接显示在页面上（`OTP_DEV_ECHO=true`，不发短信）；重设密码、顾客登录、绑手机号的验证码和登录第二步的码**不显示**（只知道手机号的人不能接管别人的沙箱账号），忘了密码就重新注册一个；新注册的店自带 7 个演示商品（带辣度、加料选项）、两张桌、门店周围 3 公里的配送区，马上就能调接口 |
| 外卖平台 | 平台管理员在沙箱后台另建接入方；接入方可以替门店接单、拒单、出餐、取消（`POST /platform/v1/sandbox/orders/{no}/accept`、`/reject`、`/ready`、`/cancel`），把整个流程和回调走一遍。这几个接口正式站没有 |
| 地图 | 默认用测试的假地图（`GOOGLE_MAPS_API_KEY=stub`），不用申请谷歌密钥；想显示真地图就填真密钥 |
| 平台管理员 | 每次重建由脚本按 `.env` 的 `ADMIN_PASSWORD` 重新建；**登录仍要验证器上的码**（页面不会显示验证码）。填了 `ADMIN_TWO_STEP_KEY` 的话每次重建后还是同一个验证器条目，不用重新扫码 |
| 演示店 | 重建时载入演示数据（第 4 节的 `seed`），演示店铺账号密码都是 `demo1234`，谁都能登录看；不想要就 `SANDBOX_DEMO=no` |
| 搜索引擎 | 必须 `SEO_NOINDEX=true`，不让收录 |

启动检查（第 3 节）在沙箱站放过 `OTP_DEV_ECHO=true` 和测试用的 `stub`，但要求 `SEO_NOINDEX=true`，少了就不启动。`APP_SECRET`、`DATA_KEY` 照样要填，**和正式站用不一样的**。不要给沙箱配对象存储（第 21 节），文件留在它自己的数据库里，重建时一起清掉。

### 27.2 搭起来

一台小服务器就够（2 核 2 GB，和第 2 节一样；构建前端要约 4 GB 内存，照第 2 节先加交换空间）。也可以和正式站放在同一台，但要用另一个目录、另一个项目名和端口（下面的 `.env` 已经写好）。

```bash
git clone https://github.com/brianabc121/waimai.git /srv/waimai-sandbox
cd /srv/waimai-sandbox
cp deploy/env.sandbox.example .env
nano .env    # 填每个 CHANGE：数据库密码、两个密钥、ADMIN_PASSWORD；PUBLIC_BASE_URL 改成沙箱的地址
./deploy/sandbox-rebuild.sh   # 第一次就是建站
```

域名：在 DNS 加 `sandbox.order` 指向这台服务器，Caddy 加一段（端口按 `.env` 的 `HTTP_PORT`，默认 8010）：

```
sandbox.order.example.com {
    reverse_proxy 127.0.0.1:8010 {
        flush_interval -1
    }
}
```

打开 `https://sandbox.order.example.com/admin/login`，用 `admin` 和 `ADMIN_PASSWORD` 登录（第一次要用验证器扫码；填了 `ADMIN_TWO_STEP_KEY` 的话先在验证器里手动加这个密钥）。

最后回到**正式站**的 `.env` 填 `OPEN_SANDBOX_URL=https://sandbox.order.example.com`，`docker compose up -d` 重启。正式站的开发者页 `/developers` 会在“快速开始”最上面请开发者先去沙箱试。

### 27.3 每周重建

`deploy/sandbox-rebuild.sh` 会删掉沙箱的数据库和文件（所有店、订单、密钥、接入方、Webhook 地址），重新构建、建库、建平台管理员、载入演示数据，最后看 `/readyz` 通了才算完。它只在沙箱自己的目录里跑：`.env` 不是 `OPEN_SANDBOX=true`、`COMPOSE_PROJECT_NAME` 不带 `sandbox`、或者正在跑的 api 不是沙箱，都直接拒绝，什么都不删，免得在正式站的目录里误跑。

用跑 docker 的那个用户加定时任务（每周日凌晨 3:30，服务器时间）：

```bash
crontab -e
# 加一行：
30 3 * * 0  cd /srv/waimai-sandbox && SANDBOX_PULL=yes ./deploy/sandbox-rebuild.sh >> "$HOME/sandbox-rebuild.log" 2>&1
```

`SANDBOX_PULL=yes` 是先 `git pull` 拿最新代码，让沙箱和正式站跟着同一版走；不加就一直用目录里现在的代码。

测试接入方、开发者的密钥和 Webhook 地址每周都会清掉，开发者页和每个页面顶上都写明了；外卖平台要长期联调的，请平台管理员重建后再给他们开一次接入方。

## 28. 平台服务费（按订单收，欠到上限只能查看）

方案 docs/PLATFORM_FEE_DESIGN.md。商城订单和店铺链接订单完成后按费率记平台服务费，商家先欠着，线下转账给平台；欠到上限整个商户只能查看，付清自动恢复。上线时看这几样，都在平台后台“平台服务费”页：

- **费率**（“费率和上限”标签）：默认商城订单 5%、店铺链接订单 0.5%、店里自己下的单不收，不用动就生效。涨价最早 7 天后生效，降价马上生效。改了默认费率要同时改官网价格页（`site/src/copy/zh.ts`、`en.ts`，再 `npm run hant`）。
- **欠费上限**（同一个标签）：第 4 节的 `admin` 命令在站上一个上限都没有时，按建议值写好菲律宾 ₱2,000、新加坡 S$50、马来西亚 RM150（欠到 70%、90% 各提醒一次，最早一笔最多拖 60 天）。想用别的数直接在页面上改。别的货币有了店铺以后，页面会列出“还没设上限的货币”，没设上限的货币服务费照记、不停用任何商家，要自己设。载入过演示数据（`seed`）的站只有在之后运行 `admin` 命令时才写；沙箱站（第 27 节）不写，演示店没人付服务费。
- **收款账户**（“收款账户”标签）：加上商家转服务费用的银行账户或收款码。不加的话，商家的“去付款”页没有可以转账的地方。
- **确认到账**（“付款”标签）：商家提交付款后要平台确认，欠费清零的那一刻自动恢复。设了 `WALLET_ALERT_WEBHOOK` 的话，新的停用和待确认的付款会推过去。
- 提醒、拖欠到期、临时放行到期由 worker 的“平台服务费欠费巡查”任务（`fee_watch`）跑，要有 worker 在跑。

## 29. 汇率页（数据源和告警）

汇率页（docs/EXCHANGE_RATE_DESIGN.md）的数由 worker 每小时 5 分取一次（任务 `fx_fetch`），第一次取到以后再一年一年补 5 年历史（任务 `fx_backfill`，几分钟补完），要有 worker 在跑。**不用配置就能用**：默认读 Frankfurter 公共接口（`https://api.frankfurter.dev/v2`，免费、不要密钥，汇总各国央行公布的参考价），服务器要能访问外网。

- 想换数据源，在平台后台“密钥设置 → 汇率页数据源”填（或 `.env`）：`FX_SOURCE=url` 加 `FX_SOURCE_URL=https://你部署的 Frankfurter/v2`（Frankfurter 是开源的，可以自己部署）；`FX_SOURCE=oxr` 加 `FX_OXR_APP_ID`（付费的 Open Exchange Rates，只用它的当天价，历史和央行价仍从 Frankfurter 取）。`FX_SOURCE=stub` 只给测试用，正式站不启动。
- 想在手机上收到提醒，设 `FX_ALERT_WEBHOOK`（企业微信、钉钉、飞书、Slack 机器人地址，怎么填见第 8 节“自动检查和告警”）：连续 6 小时取不到、有数跳得太多被扣下（主流货币 3%、其他 8%）、主流货币 4 个交易日没新数时推一条，同一种 6 小时内不重复。
- 平台后台“系统 → 汇率”：看来源、上次和下次取数、扣下待确认的数（确认或丢弃）、取数记录，改币种的简称、说明、常用金额和开关，按国家改入口、常看的货币、用哪家央行的官方价、领保电话。**领保电话一个都没预填**，上线前按国家填上使馆领保电话和核对日期（没填的国家页面只写外交部 12308）。
- 搜索引擎：`/rates`、`/rates/cny-php` 这类一对一页、`/rates/about` 由服务器出首屏（和别的公开页面一样走 `/__page`），**更新时换新的 `deploy/nginx.conf`**（公开页面那一条加了 `rates`），否则这几页只有空白的 index.html。站点地图多了 `/sitemap-rates.xml`（总索引里自动有）。
- 汇率表只给汇率页看，不进任何算钱的地方（订单、余额、服务费、集运）。


## 30. 平台运营接口（冷启动补数据）

平台自己的脚本用运营密钥（`hm_ops_…`）调 `https://order.<域名>/ops/v1/…`，批量建运营号、看动态、以运营号评论和关注（docs/OPS_API_DESIGN.md）。

- **更新时换新的 `deploy/nginx.conf`**：加了 `location /ops/`（和 `/platform/` 一样转给 api），旧的 nginx.conf 会把 `/ops/v1` 当成网页，脚本拿到的是 index.html。
- 运营密钥在平台后台建（接口 `/api/v1/admin/ops/keys`，页面在第一批下）：只有开了两步验证的平台管理员能建，要再输一次密码，必须填脚本所在服务器的 IP，最长 90 天，最多 10 把。密钥只在建好时显示一次，丢了就换新（新旧并存 24 小时）。沙箱站建的是测试密钥（`hm_ops_test_…`），只能在沙箱站用。
- 想马上停掉所有运营号的写操作，在后台“冷启动”的额度里打开“总开关”（`/api/v1/admin/ops/rules` 的 `off`），读照常。
