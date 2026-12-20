# 店铺模板接口规范（模板接口 v1）· 草稿 v0.1

> **状态（2026-12-20）：部分落实（草稿）** · 和 [STORE_THEME_DESIGN.md](STORE_THEME_DESIGN.md) 同一个 PR（#553）；SDK v1 的代码在第一批中 PR #555（`web/src/themes/sdk/`，和本文不一样的地方见方案第 17.2 节：多了平台现成的块 `HmMedia`、`HmCoupons`、`HmReviews` 等，集运店 `kinds: parcel` 只有经典支持）；第一批下按代码定稿，到时以 `web/src/themes/sdk/index.ts` 的类型为准 · 全部文档见[总目录](README.md)

**这份文档给谁看**：写店铺模板的人和 AI（Claude、codex）。写模板只需要看这一份，加上 SDK 的类型文件和测试店数据。为什么这样分层、审核怎么做，看 [STORE_THEME_DESIGN.md](STORE_THEME_DESIGN.md)。

## 1. 一句话

**模板只认 SDK（`@hm/theme`），不认接口。** SDK 给你店铺、商品、活动、购物车这些现成的数据和动作，算钱、选规格、结算、登录、下单都是平台的事。模板只决定“长什么样”。

```ts
import { useStore, useCatalog, useCart, money, t } from '@hm/theme'
import { HmCartBar, HmStatusBar, HmImg, HmMoney, HmAdd } from '@hm/theme'
```

## 2. 十条规矩

| # | 规矩 | 模板里怎么做 |
|---|---|---|
| R1 | 店铺公开数据在 `/api/v1/stores/{slug}/…`，顾客自己的在 `/api/v1/customer/…`；只用 slug，不给内部 id | 模板不拼地址，SDK 已经知道是哪家店 |
| R2 | 文字有商家原文 `x` 和顾客语言的译文 `x_tr`（可能空）；店家还能让顾客看原文 | SDK 给的文字已经挑好了，直接显示；拿到原始对象时用 `text(o, 'name')` |
| R3 | 金额是最小单位的整数（₱12.50 = `1250`），币种看门店 | 只用 `money()` / `<HmMoney>` 显示；**不对价格做加减乘除、不比大小**；购物车合计只用 `cart.total` |
| R4 | 时间是 ISO 8601 带时区；营业时间 `HH:MM`，按门店时区 | 用 `when()` 显示 |
| R5 | 图片地址是平台给的（`/api/v1/images/…` 或 CDN） | 只用 `<HmImg>`（按宽度取图、懒加载、坏图兜底、要写 `alt`） |
| R6 | 列表统一成 `{items, more}`，翻页 `loadMore()` | SDK 的列表都长这样 |
| R7 | 错误是 `{error:{code,message,details,request_id}}` | SDK 抛 `ThemeError{code, text}`，`text` 已是顾客语言，只显示 `text` |
| R8 | 写操作带 `X-Requested-With`；要登录的 SDK 先拉起平台登录；下单类带 `Idempotency-Key` | 模板只调 SDK 的写（领券、收藏），别的都是平台动作 |
| R9 | 模板拿不到顾客手机号、地址、订单、余额 | 顾客只有 `loggedIn` 和 `nickname` |
| R10 | SDK 用 `主.次.修` 版本号；同一主版本只加不删；要删先标“将废弃”留 6 个月 | `theme.json` 写 `"sdk": "^1.0"` |

## 3. 接口分五级

| 级别 | 意思 | 模板要做什么 |
|---|---|---|
| **必用** | 每套模板都必须用、必须显示 | 不用就检查不过（MB5） |
| **推荐** | 应该用，不用不挡上架 | 不用扣“完整度”分（MB15） |
| **可选** | 适合的模板才用 | 随意 |
| **平台保留** | 动钱、要验证码、读顾客个人信息、或者流程复杂的 | 不能直接调；只能调 SDK 的**动作**，打开平台页面或弹层 |
| **不开放** | 后台、总部、开放接口、员工、骑手、厨房 | 代码里出现就检查不过（MB2） |

**新接口怎么归级**（以后加顾客端接口的 PR 里同时在第 8 节登记）：

1. 要员工登录或接口密钥 → 不开放。
2. 动钱（报价、下单、付款、充值、退款）、要验证码、读写顾客个人信息（手机号、地址、订单、余额）→ 平台保留。
3. 其余公开可读的：店铺页没有它就不完整 → 必用；大部分店有、对下单有帮助 → 推荐；只有一部分店有 → 可选。

## 4. SDK 参考

所有 `use…()` 都是 Vue 组合函数，返回的是响应式数据；店铺页打开时外壳已经把主要数据读好了，模板拿到就能用，不用等。

### 4.1 读数据

| 函数 | 级别 | 给什么 | 背后的接口 |
|---|---|---|---|
| `useStore()` | 必用 | `StoreInfo`：店名、头像、封面、公告、介绍、营业状态、营业时间、配送/自取/堂食、起送价、评分、销量、品牌、连锁、币种 | `GET /stores/{slug}` |
| `useCatalog()` | 必用 | `{categories, items, byId(id), search(q)}`：分类和商品（只含当前渠道、当前服务方式能看到的） | 同上 |
| `useChannel()` | 必用 | `{channel: 'delivery'\|'qr'\|'ipad', service: 'delivery'\|'pickup'\|'dine_in', ownSite: boolean, inMall: boolean}` | 外壳 |
| `useTable()` | 必用（扫码、平板） | `{name, guests, rounds}`：几号桌、几位、下过几轮；外卖渠道是 `null` | `GET /table-sessions/current` |
| `useDeals()` | 推荐 | `{orderDeals, itemDeal(id), limit(id), gift(id)}`：满减/折扣/免配送、商品活动标签和活动价、限购、买赠 | `GET /stores/{slug}` |
| `useMedia()` | 推荐 | `Media[]`：宣传物料（图、动图、视频，带裁剪框） | `GET /stores/{slug}` |
| `useReviews(filter?)` | 推荐 | `{summary, items, more, loadMore()}` | `GET /stores/{slug}/reviews` |
| `useCoupons()` | 推荐 | `{items, claim(id)}`：能领的券；`claim` 没登录先拉起登录 | `GET /stores/{slug}/coupons`、`POST …/coupons/{id}/claim` |
| `useFeed()` | 推荐 | `{count, latest, items, more, loadMore()}`：店铺动态 | `GET /stores/{slug}/posts` |
| `useCustomer()` | 推荐 | `{loggedIn, nickname, favorite, setFavorite(on)}` | `GET /customer/session`、`/customer/me`、`/customer/favorites/{slug}` |
| `useStoredOffer()` | 可选 | 储值活动（充多少送多少），**不含顾客余额** | `GET /stores/{slug}/stored` |
| `useGroup()` | 可选 | 粉丝群入口（群名、人数） | `GET /stores/{slug}/group` |
| `useOutlets()` | 可选 | 连锁品牌的其他分店（名字、距离、营业没有） | `GET /mall/b/{slug}` |
| `useFacts()` | 可选 | 店铺事实（菜系、人均、设施、付款方式） | `GET /stores/{slug}/facts` |
| `useJobs()` | 可选 | 在招的职位（标题、薪资范围） | `GET /stores/{slug}/jobs` |
| `useBooking()` | 可选（服务店必用） | 可预约的项目和最近能约的时间，配 `<HmBooking>` 用 | `GET /stores/{slug}/booking`、`/classes` |

### 4.2 购物车 `useCart()`（必用）

购物车的数字全是平台算好的，和下单时的报价同一套代码；模板只显示。

| 字段 / 方法 | 意思 |
|---|---|
| `count` | 一共几件 |
| `total` | 现在要付的商品金额（已减活动） |
| `original` | 原价合计（`original > total` 时可以划线显示 `original`） |
| `saved` | 已经省了多少 |
| `nextDeal` | `{label, gap}`：再买 `gap` 到下一档活动；没有是 `null` |
| `belowMin` | 离起送价还差多少，`0` = 够了 |
| `canCheckout` / `blockReason` | 能不能去结算；不能时的原因（顾客语言，例如“还差 ₱120 起送”“请选必选分类：饮品”） |
| `qtyOf(itemId)` | 这件商品在购物车里几份 |
| `add(item)` | 加一份；有规格、加料、必选口味的打开平台选规格弹层；售罄、超限购会抛 `ThemeError` |
| `dec(itemId)` | 减一份（同一商品有几种规格时打开购物车明细让顾客选） |
| `open()` | 打开购物车明细（平台弹层） |
| `checkout()` | 去结算（平台结算页）；扫码和平板渠道是“下单到厨房” |

### 4.3 动作（平台保留的事，模板只能“打开”）

| 动作 | 做什么 |
|---|---|
| `openItem(id)` | 打开商品详情（平台页，跟模板配色） |
| `login()` | 平台登录 |
| `report()` | 举报弹层 |
| `share()` | 分享（系统分享或复制链接） |
| `call()` / `chat()` | 打电话 / 打开和店铺的聊天 |
| `openReviews()` / `openFeed()` / `openOffers()` | 全部评价 / 全部动态 / 优惠活动页 |
| `openGroup()` / `openStored()` / `openBooking(itemId?)` | 粉丝群 / 储值充值 / 预约 |
| `switchOutlet(slug)` | 换连锁的另一家分店（购物车跟过去） |
| `myOrders()` | 我的订单 |
| `setLang(lang)` | 换语言 |
| `go(name, params?)` | 模板自己的页面之间跳（`theme.json` 里声明过的页面） |

### 4.4 工具

| 工具 | 用法 |
|---|---|
| `money(v, {plain?})` | `money(1250)` → `₱12.50`；按门店币种、顾客语言 |
| `text(o, field)` | 原始对象挑顾客语言的文字 |
| `when(iso, style)` | `style`：`time`（14:30）、`day`（12月20日）、`ago`（3 天前） |
| `t(key, vars?)` | 模板自己的文案（`strings.json`） |
| `remember(key, value?)` | 在顾客这台设备上记一点东西（例如上次选的分类），每套模板 2 KB 以内 |
| `tokens` | 当前配色方案的设计变量（一般直接用 CSS 变量） |
| `settings` / `section` | 店主的整体设置 / 当前区块的设置 |

### 4.5 平台组件

| 组件 | 级别 | 说明 |
|---|---|---|
| `<HmStatusBar/>` | 必用 | 营业状态条：休息中、筹备中、暂停接单、试单模式、机器翻译提示；营业中时不占地方 |
| `<HmCartBar place="bottom\|side\|top\|float"/>` | 必用 | 购物车条：件数、合计、已省、下一档、起送差额、去结算；`side` 是电脑和平板的右栏 |
| `<HmLangButton/>` | 必用 | 语言按钮 |
| `<HmMoney :value strike?/>` | 必用 | 显示金额；`strike` 只能用在平台给的原价上 |
| `<HmImg :src :w :ratio :alt/>` | 必用 | 图片 |
| `<HmAdd :item/>` | 推荐 | 加号和加减器（带 `data-hm="add"`）；自己画加号也行，但要调 `cart.add` 并带同样的标记 |
| `<HmDealTag :item/>` | 推荐 | 商品活动标签（第二件半价、8 折、买一送一、限购 2 件） |
| `<HmReportLink/>` | 必用 | 举报入口（放页脚或商家信息里） |
| `<HmSkipLink to="…"/>` | 必用 | “跳到商品”，键盘用户用 |
| `<HmBooking/>` | 服务店必用 | 预约区（选项目、选时间），只给支持服务的模板 |

## 5. 数据长什么样

下面是 SDK 给模板的样子（不是接口原样；接口原样见第 8 节）。金额都是最小单位整数，文字都已经是顾客的语言。

```ts
interface StoreInfo {
  slug: string; name: string; logo: string; cover: string
  notice: string; intro: string; address: string; phone: string
  currency: string            // 'PHP'
  timezone: string            // 'Asia/Manila'
  status: 'open' | 'closed' | 'paused' | 'preparing'
  hours: { open: string; close: string }      // '10:00'、'22:00'
  services: { delivery: boolean; pickup: boolean; dineIn: boolean }
  minOrder: number            // 起送价
  rating: { average: number; count: number } | null
  sales: number               // 卖出过多少单
  businessType: string        // quick 快餐、full 正餐、tea 茶饮、bakery 烘焙甜品、mart 超市便利……
  brand: { name: string; code: string; color: string } | null
  chain: { name: string; slug: string; outlets: number } | null
}

interface Category { id: number; name: string; required: boolean; items: ThemeItem[] }

interface ThemeItem {
  id: number; code: string                  // code 是店里的编号，如 B1，可能空
  name: string; description: string; details: string
  image: string; photos: string[]
  price: number                             // 起价；有规格的是最低价
  soldOut: boolean
  left: number | null                       // 店家给的“还剩几份”提示
  hasOptions: boolean                       // 点“+”会打开选规格
  sold: number                              // 卖了多少份
  kind: 'goods' | 'service'
}

interface ItemDeal { label: string; kind: 'percent' | 'second' | 'gift' | 'limit'; price: number | null }  // price：活动价，平台算好
interface OrderDeal { id: number; label: string; kind: 'amount_off' | 'percent_off' | 'free_delivery'
  threshold: number; liveNow: boolean; hours: string | null; endsAt: string | null }   // hours：每天的时段，如 '21:00–02:00'

interface Media { kind: 'image' | 'gif' | 'video'; url: string; poster: string; title: string }

interface ReviewSummary { average: number; count: number; taste?: number; packaging?: number; delivery?: number }
interface Review { name: string; rating: number; comment: string; at: string; items: string[] }

interface Coupon { id: number; name: string; kind: string; value: number; threshold: number; validDays: number; claimed: boolean; gone: boolean }

interface FeedPost { id: number; body: string; media: Media[]; at: string; likes: number; comments: number }
```

一家店的数据（测试店 T01 节选）：

```json
{
  "store": { "slug": "makati-bistro", "name": "马卡蒂小馆", "logo": "/api/v1/images/…", "cover": "/api/v1/images/…",
    "notice": "今天起晚上 10 点后下单送冻柠茶", "currency": "PHP", "timezone": "Asia/Manila", "status": "open",
    "hours": { "open": "10:00", "close": "23:00" }, "services": { "delivery": true, "pickup": true, "dineIn": true },
    "minOrder": 20000, "rating": { "average": 4.8, "count": 326 }, "sales": 4210, "businessType": "full" },
  "categories": [
    { "id": 11, "name": "招牌面饭", "required": false, "items": [
      { "id": 101, "code": "A1", "name": "红烧牛肉面", "description": "慢炖 4 小时的牛腱", "image": "/api/v1/images/…",
        "price": 26800, "soldOut": false, "left": null, "hasOptions": true, "sold": 812, "kind": "goods" } ] }
  ],
  "orderDeals": [ { "id": 7, "label": "满 ₱500 减 ₱50", "kind": "amount_off", "threshold": 50000, "liveNow": true, "hours": null, "endsAt": null } ]
}
```

## 6. 主题包

### 6.1 文件夹

```
web/src/themes/<key>/
  theme.json        清单（必须）
  Home.vue          店铺首页（必须）
  sections/*.vue    区块
  presets/*.json    配色方案（至少 1 个）
  strings.json      模板文案，12 种语言
  screenshot.png    1200×900
  README.md         适合什么店、要几张图、各区块说明
```

### 6.2 `theme.json`

```json
{
  "$schema": "../theme.schema.json",
  "key": "gallery",
  "version": "1.0.0",
  "sdk": "^1.0",
  "name": { "zh": "大图橱窗", "en": "Gallery" },
  "summary": { "zh": "两列大图，适合奶茶、甜品、烘焙", "en": "Big photos in two columns, for tea, desserts and bakeries" },
  "author": "河马官方",
  "fit": ["tea", "bakery", "full"],
  "channels": ["delivery", "qr"],
  "kinds": ["goods"],
  "needs": { "item_photos": 6 },
  "fonts": ["system", "rounded"],
  "presets": ["milk", "mint", "cocoa"],
  "settings": [
    { "id": "density", "type": "select", "options": ["compact", "normal", "airy"], "default": "normal" }
  ],
  "pages": {
    "home": { "file": "Home.vue", "sections": ["hero", "deals", "coupons", "category_chips", "item_grid", "review_quote", "store_info"] }
  },
  "sections": {
    "hero": { "file": "sections/Hero.vue", "max": 1, "settings": [
      { "id": "source", "type": "select", "options": ["media", "cover"], "default": "media" },
      { "id": "height", "type": "select", "options": ["short", "tall"], "default": "tall" } ] },
    "deals": { "file": "sections/DealStrip.vue" },
    "coupons": { "file": "sections/Coupons.vue" },
    "category_chips": { "file": "sections/CategoryChips.vue", "required": true },
    "item_grid": { "file": "sections/ItemGrid.vue", "required": true, "settings": [
      { "id": "columns_pc", "type": "select", "options": ["3", "4"], "default": "4" } ] },
    "review_quote": { "file": "sections/ReviewQuote.vue", "settings": [
      { "id": "min_stars", "type": "number", "min": 4, "max": 5, "default": 5 } ] },
    "store_info": { "file": "sections/StoreInfo.vue", "required": true }
  },
  "migrate": {}
}
```

| 字段 | 意思 |
|---|---|
| `key` | 英文小写，全平台唯一，定了不改 |
| `version` | `主.次.修`：只修问题升“修”，加区块或设置升“次”，删改区块或设置升“主” |
| `sdk` | 用的 SDK 版本 |
| `fit` | 适合的业态（`business_type`），市场按它推荐 |
| `channels` | 支持的渠道：`delivery` 外卖（含商城店铺页、店铺自己的网站、品牌页）、`qr` 扫码点单、`ipad` 平板 |
| `kinds` | 支持的店：`goods` 商品店、`service` 服务店 |
| `needs` | 建议的数据量（不挡使用，市场“适合你吗”用）：`item_photos` 商品图张数、`items` 商品数、`media` 物料、`intro` 店铺介绍 |
| `fonts` | 可选的字体组（平台字体包里的名字） |
| `presets` | 配色方案文件名，第一个是默认 |
| `settings` | 整页的设置 |
| `pages` | 页面和默认的区块顺序；第一版只有 `home` |
| `sections` | 每个区块的文件、能不能关（`required`）、最多放几个（`max`）、设置 |
| `migrate` | 设置改名时，旧设置怎么搬到新版本（MB14） |

**设置的种类**：`text`、`textarea`（店主写的字，平台翻译）、`select`、`toggle`、`number`（带 `min`/`max`）、`color`（发布前查对比度）、`media`（从宣传物料里选）、`items`（选几件商品）、`category`（选一个分类）。

### 6.3 配色方案 `presets/<key>.json`

```json
{ "key": "milk", "name": { "zh": "奶白", "en": "Milk" },
  "tokens": { "bg": "#fbf7f2", "surface": "#ffffff", "ink": "#2b2420", "muted": "#7a6e66", "line": "#eee4da",
              "brand": "#b4532f", "on_brand": "#ffffff", "accent": "#e3a23b", "radius": 16, "font": "rounded", "density": "normal" } }
```

在页面上是 CSS 变量：`--hm-bg`、`--hm-surface`、`--hm-ink`、`--hm-muted`、`--hm-line`、`--hm-brand`、`--hm-on-brand`、`--hm-accent`、`--hm-radius`、`--hm-font`、`--hm-density`。模板的样式只用这些变量和自己的布局，不写死颜色（模板自带的插画除外）。对比度要求见 MB11。

### 6.4 `strings.json`

```json
{ "story.title": { "zh": "我们的故事", "zh-Hant": "我們的故事", "en": "Our story", "vi": "…", "th": "…", "my": "…", "km": "…", "fr": "…", "es": "…", "ru": "…", "ja": "…", "ar": "…" } }
```

12 种语言都要有（MB7）。中英人工写，其余可以先用平台翻译工具出初稿再看。

## 7. 必须显示的东西和页面结构

**必须显示**（MB5）：店名（页面唯一的 `h1`）、`<HmStatusBar/>`、每件商品的名字和价格、售罄、必选分类的提示（分类名旁边“必选”）、`<HmCartBar/>`、`<HmLangButton/>`、`<HmReportLink/>`、`<HmSkipLink/>`。

**必须的标记**（MB6）：

| 标记 | 放在哪 |
|---|---|
| `data-hm="item" data-id="101"` | 每件商品的外框 |
| `data-hm="add"` | 加号（`<HmAdd>` 自带） |
| `data-hm="cat" data-id="11"` | 分类导航的每一项 |
| `data-hm="cat-items" data-id="11"` | 分类下商品的外框（点分类时滚到这里） |
| `data-hm="cart"` | 购物车条（`<HmCartBar>` 自带） |

**页面结构**：`<main>` 里放商品；导航用 `<nav>`；不要盖住 `<HmStatusBar>` 和 `<HmCartBar>`；手机宽度 360–430、平板 768–1024、电脑 1280 以上三种都要好看；阿拉伯文时整页从右到左（用 `margin-inline-start` 这类写法，不写死 left/right）。

**不能做的**（MB2–MB4，代码检查会挡）：`fetch` / `XMLHttpRequest` / `WebSocket` / `EventSource`；`document.cookie`、`localStorage`、`sessionStorage`、`indexedDB`；`eval`、`new Function`；`v-html`、`innerHTML`；改 `window.location`；`import` SDK 和自己文件夹以外的东西；外部网址；对价格做运算或比大小。

## 8. 接口总表

### 8.1 店铺页用到的（全部）

| 接口 | 级别 | SDK | 说明 |
|---|---|---|---|
| `GET /stores/{slug}` | 必用 | `useStore` `useCatalog` `useDeals` `useMedia` | 参数 `?lang` `?brand` `?service=dine_in` `?try` `?channel=delivery\|qr\|ipad`；`branch` 只给顾客字段，带 `logo`、`cover`、`theme`（第一批上已改，见 [STORE_THEME_DESIGN.md](STORE_THEME_DESIGN.md) 第 17.1 节） |
| `GET /images/{token}`、`/media/{token}`、`/media/{token}/poster` | 必用 | `<HmImg>` | 图片、视频、视频封面 |
| `GET /table-sessions/current` | 必用（扫码、平板） | `useTable` | |
| `GET /stores/{slug}/reviews?filter&offset` | 推荐 | `useReviews` | 返回 `{summary, reviews, more}` |
| `GET /stores/{slug}/coupons` | 推荐 | `useCoupons` | 返回 `{coupons}` |
| `POST /stores/{slug}/coupons/{id}/claim` | 推荐 | `useCoupons().claim` | 要登录 |
| `GET /stores/{slug}/posts?brand&offset` | 推荐 | `useFeed` | |
| `GET /customer/session` | 推荐 | `useCustomer` | 接口会给手机号，SDK 只给 `loggedIn` |
| `GET /customer/me` | 推荐 | `useCustomer` | 只取昵称 |
| `GET/PUT/DELETE /customer/favorites/{slug}` | 推荐 | `useCustomer().setFavorite` | 要登录 |
| `GET /stores/{slug}/stored` | 可选 | `useStoredOffer` | 接口带顾客余额，SDK 只给活动 |
| `GET /stores/{slug}/group?brand` | 可选 | `useGroup` | 返回 `{group}` |
| `GET /mall/b/{slug}` | 可选 | `useOutlets` | 连锁品牌页 |
| `GET /stores/{slug}/facts` | 可选 | `useFacts` | 店铺事实（GEO） |
| `GET /stores/{slug}/jobs` | 可选 | `useJobs` | 返回 `{jobs, merchant}` |
| `GET /stores/{slug}/booking`、`/classes` | 可选（服务店必用） | `useBooking` | 返回 `{days}` |
| `GET /queue/{slug}` | 可选 | `go('queue')` | 排队取号，只放链接 |
| `POST /stores/{slug}/quotes` | 平台保留 | `cart.total`（SDK 内部） | 报价，下单前算钱 |
| `POST /stores/{slug}/orders`、`GET …/orders/placed` | 平台保留 | `cart.checkout()` | 下单 |
| `POST /stores/{slug}/locate` | 平台保留 | — | 送不送得到、配送费 |
| `GET /cash-rules` | 平台保留 | — | 货到付款找零 |
| `POST /stores/{slug}/topups` | 平台保留 | `openStored()` | 储值充值 |
| `POST /stores/{slug}/booking/slots`、`/booking/estimate`、`/service-orders`、`/classes/{cid}/seats…` | 平台保留 | `<HmBooking>` `openBooking()` | 预约下单 |
| `GET/POST /stores/{slug}/arrive…`、`/my-cards…` | 平台保留 | — | 服务店到店签到、次卡 |
| `POST /stores/{slug}/reports` | 平台保留 | `report()` | 举报 |
| `POST /mall/b/{slug}/carry` | 平台保留 | `switchOutlet()` | 换分店带购物车 |
| `POST /otp/request`、`/otp/verify`、`/customer/logout` | 平台保留 | `login()` | 登录 |
| `/customer/addresses…`、`/address-suggest`、`/address-parse`、`/address-book/…` | 平台保留 | — | 地址 |
| `/customer/orders…` | 平台保留 | `myOrders()` | 订单、加单、改资料、售后、评价 |
| `POST /table-sessions/exchange`、`/table-devices/pair`、`POST /table-sessions/current/batches`、`GET …/events` | 平台保留 | `cart.checkout()` | 桌台和下单到厨房 |
| `/stores/{slug}/parcel/…` | 不开放给模板 | — | 集运店不换模板 |
| `GET /config`、`/i18n/{lang}`、`/site`、`/manifest` | 平台保留 | — | 外壳自己用 |

### 8.2 其他顾客端接口（不在模板范围）

“我的”（`/customer/me…`、`/customer/wallet…`、`/customer/store-credits…` 等 `/customer/…` 其余的）、消息和聊天（`/customer/chats…`、`/customer/im…`、`/customer/inbox…`、`/customer/groups…`、`/customer/support…`、`/customer/rider-chat…`）、商城（`/mall/…` 其余的）、广场和社区（`/plaza…`、`/posts…`、`/people…`、`/customer/community…`）、新闻（`/news…`）、二手和招聘（`/market…`、`/jobs…`、`/customer/market…`、`/customer/job-applications…`）、开店（`/signup…`）、集运（`/ship…`）：这些页面不换模板，模板也不能调。

### 8.3 不开放

`/merchant/…`、`/admin/…`、`/hq/…`、`/work/…`（员工工作台）、`/kitchen/…`、`/rider…`、`/branches/…`、`/staff-actions…`、`/training…`、`/auth/…`、开放接口 `/open/v1/…`、外卖平台 `/platform/v1/…`。

## 9. 写一套新模板（人和 AI 都照这个）

1. `make theme-new NAME=night` 从入门模板复制一套。
2. 改 `theme.json`：名字、适合的店、渠道、页面由哪些区块拼。
3. 写 `Home.vue` 和 `sections/`：只用第 4 节的 SDK 和组件；颜色只用 `--hm-*` 变量。
4. 写 `presets/`（2–3 个，对比度够）和 `strings.json`（12 种语言）。
5. `make theme-dev THEME=night STORE=T01` 用测试店数据在本机看（换 `STORE=T09` 看阿拉伯文、`T04` 看大店）。
6. `make theme-check THEME=night`：静态检查、16 家测试店渲染、质量分、截图墙，全过。
7. 开 PR，描述里写“模板检查”一节（贴 `theme-report.json` 的结论）；合并后在平台后台等审核、试用、上架。

**给 AI 的提示词（可以直接用）**：

> 你要给河马点餐系统写一套店铺模板，名字叫“{名字}”，适合 {什么店}，风格是 {一句话}。先读 `docs/STORE_THEME_API.md` 和 `web/src/themes/sdk/index.ts`，再看入门模板 `web/src/themes/_starter/` 和测试店 `web/src/themes/fixtures/T01.json`。规矩：只用 `@hm/theme`；不发请求、不读写存储、不用 `v-html`；金额只用 `<HmMoney>`，不做运算；文字只用 `t()`，12 种语言写全；颜色只用 `--hm-*`；第 7 节的必须显示和标记都要有；手机、平板、电脑都要好看，阿拉伯文从右到左。写完跑 `make theme-check THEME={key}`，有不过的就改到全过，再开 PR。

## 10. 版本和废弃

- SDK 同一个主版本（1.x）里只加不删、不改意思。
- 要删或改意思：先在 SDK 里标“将废弃”（检查时出黄色提示），这份文档写清楚换成什么，**留 6 个月**，再在下一个主版本删。
- 模板升主版本时，用它的店不自动换，店主在“正在用”里看到提示自己换（[STORE_THEME_DESIGN.md](STORE_THEME_DESIGN.md) 第 7.4 节）。
