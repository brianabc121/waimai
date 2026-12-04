# waimai · 外卖点餐系统

面向海外华人餐厅的点餐系统，覆盖自营外卖、自取和堂食。外卖闭环：顾客点餐下单，商家接单，后厨制作和打包，骑手配送和代收现金，门店核款。堂食闭环：店员开台，顾客扫桌码或用桌上平板点单和加单，后厨按工作台制作，上桌，柜台收款关台。

设计依据是 [docs/DESIGN.md](docs/DESIGN.md)。部署到服务器见 [docs/DEPLOY.md](docs/DEPLOY.md)。 配送地图（商家画配送区、顾客地图定位）的设计见 [docs/MAP_ZONES_DESIGN.md](docs/MAP_ZONES_DESIGN.md)，需要 Google 地图密钥，见部署文档第 13 节。

## 技术栈

- 后端：Go、Gin、PostgreSQL（pgx）、Goose 迁移。`cmd/api` 提供接口和 SSE，`cmd/worker` 跑后台任务。
- 前端：Vue 3、TypeScript、Vite，12 种语言（中文、英文在代码里，其他语言在 `web/src/locales/`，见 docs/I18N_DESIGN.md）。
- 部署：Docker Compose 加 Nginx。

## 本地运行

需要 Go 1.25、Node 22 和一个 PostgreSQL 16。

```bash
cp .env.example .env            # 按需修改
export DATABASE_URL='postgres://USER:PASS@localhost:5432/waimai?sslmode=disable'

make migrate                    # 执行数据库迁移
make seed                       # 载入演示数据，可重复执行
make web                        # 构建前端
make run                        # 单进程启动：接口、后台任务和前端都在 :8080
```

前端开发时可以另开一个终端运行 `cd web && npm run dev`，Vite 会把 `/api` 代理到 `:8080`。

顾客和商家的聊天默认是关的，要另外启动 OpenIM，做法见 `docs/DEPLOY.md` 第 19 节。

用 Docker Compose 启动全部服务：

```bash
# 注意：根目录有 .env 时 Compose 会读取它，里面的 DATABASE_URL 不能是 localhost
docker compose up --build -d
docker compose run --rm seed    # 可选：载入演示数据
# 打开 http://localhost:8000
```

## 入口和登录方式

正式部署用两个域名（见 `docs/DEPLOY.md` 第 20 节）：主域名放企业官网，`order.` 子域名放点餐系统（商城、点餐、商家后台、员工工作台、平台后台和接口）。下表的路径都接在对应域名后面；本地开发时点餐系统是 `http://localhost:8080`（`make run`）或 `http://localhost:8000`（Docker Compose），官网是 `http://localhost:4321`（`cd site && npm run dev`）或 `http://localhost:8001`（Docker Compose）。

| 入口 | 网址 | 谁用 | 怎么登录 | 演示账号（`make seed` 后，密码都是 `demo1234`） |
|---|---|---|---|---|
| 企业官网 | 主域名 `/`（按浏览器语言跳到 `/zh/`、`/zh-Hant/`、`/en/`） | 想了解和开店的餐厅老板 | 不用登录。主按钮“免费开店”链到点餐系统的 `/signup?from=site`；“预约演示”表单进平台后台“顾客服务 → 开店线索”（给想要人帮忙的老板，平台跟进）；页面上的“登录”链接到点餐系统的 `/login` | 无 |
| 外卖商城首页 | `order.` 子域名 `/` | 顾客 | 逛店不用登录 | 任意手机号（可选区号），见下方“短信验证码” |
| 门店点餐页（商城里） | `/mall/s/门店标识`，例如 `/mall/s/makati`；老链接 `/s/门店标识` 自动跳转 | 顾客 | 看商品目录、加购物车不用登录；点“去结算”时没登录会跳到 `/account/login`，用手机短信验证码登录（只有验证码，没有密码），登录后回到原页面。下的单是商城订单 `Hippo-1` | 同上 |
| 预约到店 | `/mall/s/门店标识/book`，例如 `/mall/s/salon/book`；店铺专属页面上是 `/book` | 顾客 | 选服务、服务人员和时间不用登录，点“约好”要短信登录；约好就是一张服务订单 `S-1`，在“订单 → 服务”里看、改约、取消，到店付款（见 `docs/BOOKING_DESIGN.md`、`docs/SERVICE_DESIGN.md`） | 理发店 `salon`、足疗店 `spa` |
| 寄快递比价 | `/ship`（列出有集运商家的国家），`/ship/国家代码`，例如 `/ship/ph`；商城首页的分类格和电脑版左栏有“寄快递”入口 | 想从中国寄东西过来的顾客 | 比价、看店铺集运主页不用登录；在店铺页点“开通”要短信登录 | 同“外卖商城首页”；`owner15` 鹏程集运和 `owner16` 第二家集运店都已平台核对，菲律宾能比出两家 |
| 店铺专属页面 | `https://店铺号.主域名/`（主域名在平台后台“密钥设置 → 店铺专属页面”填），或商家绑定的域名；本地开发 `http://10001.localhost:8080`（10001 是马卡蒂小馆的店铺号）。商家在后台“店铺装修 → 店铺链接”看自己的网址 | 顾客 | 同上。只看得到这家店，进不了商城；下的单是网店订单 `Online-1`。和商城是不同网址，登录要各登一次 | 同上 |
| 顾客“我的”、订单 | `/me`、`/orders`，订单详情 `/o/订单令牌` | 顾客 | 同上，`/account/login` 短信验证码，登录 30 天有效。订单详情链接自带令牌，不登录也能看 | 同上 |
| 堂食扫码点单 | `/t/桌码`（桌台页每张桌的“桌码”里有链接和二维码） | 堂食顾客 | 不用登录，桌子要先开台 | 无 |
| 排队扫码取号 | `/q/门店标识`，例如 `/q/makati`（门口贴的二维码，后台“排队叫号 > 设置”里有）；取号后到 `/q/t/排队令牌` 看进度。卖服务的店（如 `/q/spa`）取号时选服务和等谁，约好的顾客在这里点“我到了” | 排队的顾客 | 不用登录，同一个浏览器在一家店同时只能有一个号。店家要先在设置里打开“饭店排队叫号” | 无 |
| 叫号屏 | `/screen` | 门口电视、取餐台的屏 | 不用账号：后台“点单 > 排队叫号 > 设置 > 叫号屏”添加屏幕得到 6 位配对码，屏上输入，之后长期有效 | 用 `owner1` 添加屏幕 |
| 堂食平板点单 | `/ipad` | 桌上的平板 | 不用账号：店员在桌台页 `/merchant/tables` 生成配对码，平板上输入 | 用 `owner1` 或 `cashier1` 生成配对码 |
| 商家注册开店 | `/signup`（官网“免费开店”、登录页“商家后台”标签下的“免费开店”、顾客“我的 → 免费开店”都到这里） | 新的餐厅老板 | 手机号加短信验证码，设密码，填店名、位置和经营类型，三屏建好店直接进后台的开店引导 `/merchant/start`，不用平台审批（见 `docs/MERCHANT_SIGNUP_DESIGN.md`）。新店是“筹备中”：顾客看得到但不能下单。开店引导列出开业前要做的几步（店铺资料、位置和配送范围、5 件上架商品、头像和封面、收款方式、试一单、开始营业），做完自动打勾，“去设置”打开对应页面并一处处高亮提示；“试一单”有试单链接和二维码：店主用自己的手机像顾客一样下一单，再到订单台接单、取消（试单是正常订单，没收款的取消单不进对账；开始营业后试单链接作废）。必做的都做完，店主在引导里点“开始营业”才接单。筹备中的店主登录也先到开店引导。从“我的”进来时号码已经验证过，不用再收验证码。一个手机号只能开一个商家账号，同一个网络一天最多开 3 家（`OTP_DEV_ECHO=true` 时不限）。新开的店有 30 天新店期：店铺短信每天 50 条、图片识别每天 20 张、员工 10 个、上传 500 MB、不能开充值送，商城卡片带“新店”；平台在后台“商户 → 新店巡检”点“看过没问题”就提前结束。平台还可以在“商户 → 自助开店设置”暂停自助开店、改成“开始营业要平台同意”、限定能注册的国家；90 天没开业也没订单的店自动归档，店主登录后一键恢复 | 任意手机号，见下方“短信验证码” |
| 商家后台 | `/login` 选“商家后台”标签，进入 `/merchant/orders` | 店主、经理、接单员 | 用户名或已验证的手机号，加密码（手机号可以不带区号，只要能对上唯一一个账号）。忘记密码点“忘记密码”（`/login/forgot`），验证码发到账号绑定的手机号，重设后这个账号其他地方的登录全部退出；没绑定手机号的账号找店主或平台重设。侧栏“我的手机号”可以绑定或更换手机号（要收验证码）。账号在多家店或多个身份时，登录后到 `/login/pick` 选身份；侧栏“切换身份”可以换到员工工作台。从工作台切回后台要再输一次密码。只有岗位、没有后台身份的员工登不进后台，会被引到工作台 | 店主 `owner1`（马卡蒂小馆）、`owner2`（BGC 面馆，验证商户隔离）、`owner3` 到 `owner9`（商城里的其他演示店）、`owner10`（只卖服务的理发店 BGC 发型屋，进入 `/merchant/service-orders`）、`owner11`（只卖服务的足疗店马卡蒂足道，有房间和床位）、`owner12`（按用时收钱的台球俱乐部，进入 `/merchant/venues`，1 号台正在计时）、`owner13`（只上门的家政店马卡蒂家政，进入 `/merchant/home-visits` 看上门行程；阿姨 Rosa 的工作台账号 `cleaner1`、Joy 的 `cleaner2`，Rosa 有一单今天或明天的上门保洁）、`owner14`（上课的瑜伽馆马卡蒂瑜伽馆，进入 `/merchant/classes` 看课表；教练 Ana 的工作台账号 `yogi1`、Ben 的 `yogi2`，明天有 Ana 的流瑜伽和 Ben 的普拉提，会员 Grace、Leo 约了流瑜伽）、`owner15`（快递集运店鹏程集运，进入 `/merchant/parcel/desk` 入库台；会员 Lin `+63 917 000 0104` 有一票打包好待付款的集运单）、`owner16`（第二家集运店，只有线路和价格，用来在 `/ship/ph` 比价）；接单员 `cashier1`。演示数据里没有经理账号，用 `owner1` 在 `/merchant/staff` 新建一个角色选“经理”即可 |
| 员工工作台 | `/login` 选“员工工作台”标签，进入 `/work` | 有岗位的员工（后厨工位、打包、骑手）、挂了账号的服务人员（看“我的今天”、上钟下钟），以及有岗位的店主、经理、接单员 | 用户名加密码，和商家后台同一个登录页 | `kitchen1`（后厨各工位和打包）、`zhang1`（炸台、热厨）、`wang1`（打包台加骑手，可切换岗位）、`rider1`、`rider2`（只有骑手）；`stylist1`（理发店发型师 Amy）、`therapist1`（足疗店技师 Lily）的“我的今天”和“我的业绩”、`cleaner1`（家政店阿姨 Rosa，上门单在“我的今天”里点出发、我到了、联系顾客、一键求助）；`warehouse1`（集运店仓库：扫码入库、打包、扫箱进批次）、`point1`（集运店自提点：到货扫描、取件核销） |
| 后厨大屏 | `/kitchen` | 后厨 | 算员工工作台页面，用工作台登录后打开 | `kitchen1` |
| 员工工作台 App（安卓） | App 打开的是这套部署的 `/work` | 员工，主要是骑手（锁屏推送、后台定位） | App 里的登录页只有“员工工作台”，用户名加密码。打包见 `mobile/README.md` 和 `docs/DEPLOY.md` 第 15 节 | 同员工工作台 |
| 平台管理后台 | `/admin/login`，进入 `/admin/dashboard` | 平台管理员 | 单独的登录页和单独的 Cookie，`/login` 登不进平台后台，平台账号也登不进商家后台 | `admin`。生产环境不要跑 seed，用 `cmd/admin` 创建：`docker compose run --rm -e ADMIN_PASSWORD='强密码' admin`（见 `docs/DEPLOY.md` 第 4 节） |

商家后台常用页面（都用 `/login` 的商家后台身份）：订单台 `/merchant/orders`、代客下单 `/merchant/order/dine` 和 `/merchant/order/delivery`、排队叫号 `/merchant/queue`、桌台 `/merchant/tables`、商品目录 `/merchant/menu`、员工 `/merchant/staff`、角色权限 `/merchant/staff/roles`（只有店主能打开）、骑手状态 `/merchant/riders`、模板 `/merchant/templates`、客户消息 `/merchant/messages`、消息助手设置 `/merchant/assistant`（AI 先接待顾客，见 `docs/MESSAGE_ASSISTANT_DESIGN.md`）；卖服务的店还有服务订单 `/merchant/service-orders`、排钟板 `/merchant/service-desk`（在等的客人、轮钟推荐、房间床位，`owner11` 足疗店）、预约日历 `/merchant/booking`、排班 `/merchant/schedule`（含资料卡问卷、执照登记）、次卡 `/merchant/packs`（市场营销下，建卡、看卖出的卡、退卡；柜台卖卡在“会员充值”的“买次卡”标签）、业绩提成 `/merchant/commission`（财务下，按人看提成，店主设比例）；台球、KTV 这类按用时收钱的店还有场地状态 `/merchant/venues`（开台计时、暂停、换台、按块结账，`owner12` 台球俱乐部；计时价在“排班 → 房间和床位”的类型上设）。上门的店（家政、维修，或开了“上门”的按摩店）还有上门行程 `/merchant/home-visits`（每单的地址、谁去、路上到哪了、顾客和服务人员的一键求助，`owner13` 家政店）；上课的店（健身瑜伽、补习）还有课表 `/merchant/classes`（排课、名额和网上名额、候补、名单里签到和加人、课包结账，`owner14` 瑜伽馆；候补截止、迟取消和“扣一次卡”在“排班 → 预约规则”设），顾客在店铺页“服务”标签最上面看课表约名额；上门费就是配送范围的配送费，在“配送管理 → 配送地图”画范围。平台后台“上门服务” `/admin/home-visits` 处理求助、审核按摩店上门、按国家关掉上门。平台后台“储值” `/admin/stored` 按国家开次卡、设冷静期。快递集运的店（经营方式“集运”，`owner15` 鹏程集运）有“集运”一组：入库台 `/merchant/parcel/desk`、打包台 `/merchant/parcel/pack`、集运单 `/merchant/parcel/orders`、出货批次 `/merchant/parcel/batches`、到货和取件 `/merchant/parcel/arrivals`、集运设置 `/merchant/parcel/setup`（线路和价格、国内仓、自提点、增值服务、仓储和到付、本店加严的禁寄、平台核对），见 `docs/PARCEL_DESIGN.md`；顾客在店铺页点“集运”或“我的 → 我的集运” `/me/parcels` 开通、拿仓库地址、预报、申请打包，集运单在“订单 → 集运”里付款和看轨迹。平台后台“执照审核” `/admin/licences` 按国家设哪类服务店要登记执照、核对店铺交的执照（行业“快递集运”默认所有国家 `*` 都要核对，核对前集运店不进商城和比价页、不能卖储值）；平台后台“禁寄限寄” `/admin/parcel-rules` 按目的国（`*` 是所有国家）设禁寄和限寄，商家只能加严；顾客的资料卡在“我的 → 个人资料和设置 → 我的资料卡” `/me/cards`。接单员能看到哪些页面由店主在“角色权限”里配置，见 `docs/STAFF_ACCESS_DESIGN.md`。

### 短信验证码

顾客登录只用短信验证码，验证码 5 分钟有效，同一个手机号一天最多发 10 次。登录页手机号前的区号可以点开选择或搜索，任何国家的手机号都能登录；默认跟随店铺所在国家（演示数据是菲律宾 `+63`，9 开头 10 位，例如 `917 555 0123`）。`+86` 按中国大陆手机号（1 开头 11 位）检查，其他国家只检查长度。生产环境发国际短信要在短信服务商那边开通对应国家，见 `docs/DEPLOY.md` 第 6 节。

商家注册开店（`/signup`）、忘记密码（`/login/forgot`）和绑定手机号也用同样的短信验证码，规则相同；同一个手机号 60 秒内只能发一次，不管是哪种用途。

- **开发和演示环境**：在 `.env` 里设 `OTP_DEV_ECHO=true`（`.env.example` 默认就是），验证码会直接显示在登录页手机号下面（“演示模式验证码”），并自动填进输入框，点登录即可。任何符合格式的号码都能用。
- **没开 `OTP_DEV_ECHO` 又没配短信通道时**（`SMS_PROVIDER=log`），服务端日志只记一行“message for phone ending xxxx not sent”，不写验证码本身，所以拿不到验证码，开发时一定要开 `OTP_DEV_ECHO`。
- **生产环境**：必须 `OTP_DEV_ECHO=false`，并用 `SMS_PROVIDER` 选短信服务商（`twilio`，或 `webhook` 接本地短信网关，见 `.env.example`；也可以在平台后台 `/admin/settings` 填密钥），验证码发到顾客手机上。

### 登录限制

- 员工和管理员登录每个地址每分钟最多 10 次，超过会提示稍后再试。
- 商家注册：同一个网络地址 24 小时内最多开 3 家店；注册页有隐藏字段和“打开不到 3 秒就提交”的机器人检查。
- 商家后台、员工工作台的登录 14 天有效；顾客登录 30 天有效。
- 经理授权码（接单员没权限取消订单或售后时请经理输入的 6 位码）由店主、经理在后台自己设置，演示数据里没有预设。

## 测试

后端测试需要一个真实的空 PostgreSQL 数据库，不设置时数据库相关测试会跳过。

```bash
export TEST_DATABASE_URL='postgres://USER:PASS@localhost:5432/waimai_test?sslmode=disable'
make test
```

浏览器端到端流程（需要已启动服务、已载入演示数据、开启 `OTP_DEV_ECHO`，并安装 Playwright）：

```bash
BASE_URL=http://localhost:8080 make e2e
```

对着自签名证书的 https 地址跑时加上 `E2E_INSECURE_TLS=1`。

`make e2e` 先跑外卖流程，再跑堂食演示（08 桌：手机点炸物，平板加饮料，炸台和饮品台各自备好，上桌，模拟回应丢失后重试，收款关台，下一桌从空账单开始），最后验证模板的草稿、预览和分入口发布。

`e2e/responsive.cjs` 在电脑（1440）、竖放的平板（820）和手机（390）三种宽度下把顾客端、商家端、平台后台和员工工作台各走一遍：页面不能横向滚动，导航和表格要换成对应的形态。

## 三种屏幕

所有页面都按屏幕宽度自动换布局，不需要单独的地址：

| | 手机（小于 768） | 平板（768 到 1023） | 电脑（1024 以上） |
|---|---|---|---|
| 顾客点餐 | 单列，底部购物车条，选规格从底部弹出 | 商品多列，底部购物车条，选规格是居中的对话框 | 商品多列，购物车常驻在商品列表右边 |
| 结算、订单 | 单列 | 900 以上分两栏 | 表单在左，明细和下单按钮在右 |
| 商家端、平台后台 | 顶栏加抽屉导航，表格变成一行一张卡片 | 顶栏加抽屉导航，表格 | 左侧导航栏（可收起），表格 |
| 员工工作台 | 单列，底部三个标签 | 内容居中，标签浮在底部 | 同平板 |

断点写在 `web/src/styles.css`；导航的收放在 `web/src/shell.ts`；手机上表格卡片的列名由 `web/src/tables.ts` 从表头带过去。画配送区需要平板或电脑，手机上只能查看和改名称、金额。

## 目录

```
cmd/api  cmd/worker  cmd/migrate  cmd/seed  cmd/admin
internal/app        业务用例和规则
internal/httpapi    路由、权限、SSE、限流
internal/db         连接池和迁移 SQL
web/                Vue 前端
deploy/             Nginx 配置和前端镜像
docs/DESIGN.md      设计稿
docs/reference/     Codex 原始资料
e2e/                浏览器端到端脚本
```

## 上线前必须处理

- 把 `APP_SECRET` 换成随机值，`COOKIE_SECURE=true`，`OTP_DEV_ECHO=false`。
- 设置 `SMS_PROVIDER` 和对应凭证，并用真实手机号实测一次。默认的 `log` 只写日志，不会真的发短信。Twilio 和 webhook 两种实现目前只对着模拟服务测试过，没有用真实账号发过短信。
- 设置 `PUBLIC_BASE_URL`，否则状态短信里没有订单链接。
- 在 Nginx 上配置 HTTPS 并启用 HTTP/2。
- 数据库开启自动备份和时间点恢复，并做一次恢复演练。
- 如果数据库地址经过事务级连接池，必须设置 `DIRECT_DATABASE_URL` 为直连地址，见部署教程第 10 节。
