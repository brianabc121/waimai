# 店铺模板接口规范（模板接口 v1）· v1.1

> **状态（2026-12-20）：现行** · 草稿 v0.1 和方案 [STORE_THEME_DESIGN.md](STORE_THEME_DESIGN.md) 同在 PR #553；SDK v1 的代码在第一批中 PR #555；第一批下 PR #556 按代码定稿成 v1.0（第 4–7、9 节照 `web/src/themes/sdk/` 改写，和草稿不一样的地方见方案第 17.3 节）；第二批上加了对比度 `accent` 一行、店主改配色、`?preview=`（方案第 17.4 节）；第二批中①加了 `theme.json` 的 `owner_tokens` 和设置名字的文案键（方案第 17.5 节），第二批中② PR #559 写明 `kinds` 要有店里卖的每一种（方案第 17.6 节）；第二批中③上加了区块（`theme.json` 的 `sections`、`useSections`、`<HmSections>`）、七种新设置、店主写的字自动翻译和 `THEME_DEV`（4.1、4.5、4.6、6.2、6.4、9 节，方案第 17.7 节）；第二批中③下 PR #561 店主在装修页排区块、写字（4.6 节，方案第 17.8 节）；第三批上 PR #563 加了测试店、`make theme-lab` 和渲染测试，`make theme-check` 四关一起跑（第 9 节，方案第 17.10 节）；第三批中上 PR #564 加了版本号检查 MB14（第 10 节，方案第 17.11 节）；第四批下 SDK 升到 1.1：活动加每天时段 `daily`、桌台的购物车卡片放商品旁边（4.1、4.5、5、10 节，方案第 17.17 节）；2026-12-22 `<HmBill>` 在扫码的手机上自带“用余额买单”（[BALANCE_FIRST_DESIGN.md](BALANCE_FIRST_DESIGN.md) 第 4.4 节，模板不用改，SDK 接口不变）。2026-12-25 SDK 1.3：`useTopBar()`（代码审查 d70f746 第 8 批，PR #764）；SDK 1.4：“收藏”改叫“关注”，`useCustomer()` 多 `followers`（[FOLLOW_DESIGN.md](FOLLOW_DESIGN.md) 第 23.2 节，第 4、10 节）。类型以 `web/src/themes/sdk/types.ts`、`index.ts` 为准 · 全部文档见[总目录](README.md)
>
> 还没做：颜色设置 `color`

**这份文档给谁看**：写店铺模板的人和 AI（Claude、codex）。写模板只需要看这一份，加上 SDK 的类型文件和入门模板 `web/src/themes/starter/`。为什么这样分层、审核怎么做，看 [STORE_THEME_DESIGN.md](STORE_THEME_DESIGN.md)。

## 1. 一句话

**模板只认 SDK（`@hm/theme`），不认接口。** SDK 给你店铺、商品、活动、购物车这些现成的数据和动作，算钱、选规格、结算、登录、下单都是平台的事。模板只决定“长什么样”。

```ts
import { useStore, useCatalog, useCart, openItem, t } from '@hm/theme'
import { HmPage, HmStatusBar, HmCartBar, HmLangButton, HmImg, HmMoney, HmAdd } from '@hm/theme'
```

`@hm/theme` 是 `web/src/themes/sdk/index.ts`（Vite 和 TypeScript 都配了这个别名）。模板只能 import 它、`vue` 和自己文件夹里的文件（MB2）。

## 2. 十条规矩

| # | 规矩 | 模板里怎么做 |
|---|---|---|
| R1 | 店铺公开数据在 `/api/v1/stores/{slug}/…`，顾客自己的在 `/api/v1/customer/…`；只用 slug，不给内部 id | 模板不拼地址，SDK 已经知道是哪家店 |
| R2 | 文字有商家原文 `x` 和顾客语言的译文 `x_tr`（可能空）；店家还能让顾客看原文 | SDK 给的文字已经挑好了，直接显示；拿到原始对象时用 `text(o, 'name')` |
| R3 | 金额是最小单位的整数（₱12.50 = `1250`），币种看门店 | 只用 `money()` / `<HmMoney>` 显示；**不对价格做加减乘除、不比大小**；购物车合计只用 `cart.total` |
| R4 | 时间是 ISO 8601 带时区；营业时间 `HH:MM`，按门店时区 | 用 `when()` 显示 |
| R5 | 图片地址是平台给的（`/api/v1/images/…` 或 CDN） | 只用 `<HmImg>`（懒加载、坏图兜底、要写 `alt`） |
| R6 | 列表统一成 `{items, more}`，翻页 `loadMore()` | 第一版要翻页的列表都在平台块里（`HmReviews`、`HmFeed` 自己翻页）；以后 SDK 加的列表也长这样 |
| R7 | 错误是 `{error:{code,message,details,request_id}}` | SDK 抛 `ThemeError{code, text}`，`text` 已是顾客语言，只显示 `text` |
| R8 | 写操作带 `X-Requested-With`；要登录的 SDK 先拉起平台登录；下单类带 `Idempotency-Key` | 模板只调 SDK 的写（关注这家店 `toggleFavorite()`；领券在 `<HmCoupons>` 里），别的都是平台动作 |
| R9 | 模板拿不到顾客手机号、地址、订单、余额 | 顾客只有 `loggedIn` 和 `nickname` |
| R10 | SDK 用 `主.次.修` 版本号；同一主版本只加不删；要删先标“将废弃”留 6 个月 | `theme.json` 写 `"sdk": "^1.0"` |

## 3. 接口分五级

| 级别 | 意思 | 模板要做什么 |
|---|---|---|
| **必用** | 每套模板都必须用、必须显示 | 不用就检查不过（MB5） |
| **推荐** | 应该用，不用不挡上架 | 不用扣“完整度”分（MB15） |
| **可选** | 适合的模板才用 | 随意 |
| **平台保留** | 动钱、要验证码、读顾客个人信息、或者流程复杂的 | 不能直接调；只能调 SDK 的**动作**，打开平台页面或弹层 |
| **不开放** | 后台、总部、开放接口、员工、骑手、厨房 | 模板发不了请求（MB2），SDK 也不给 |

**新接口怎么归级**（以后加顾客端接口的 PR 里同时在第 8 节登记）：

1. 要员工登录或接口密钥 → 不开放。
2. 动钱（报价、下单、付款、充值、退款）、要验证码、读写顾客个人信息（手机号、地址、订单、余额）→ 平台保留。
3. 其余公开可读的：店铺页没有它就不完整 → 必用；大部分店有、对下单有帮助 → 推荐；只有一部分店有 → 可选。

## 4. SDK 参考

所有 `use…()` 都是 Vue 组合函数，只能在组件的 `setup` 里调；返回的是响应式数据（`useStore()` 这类返回 `ComputedRef`：模板里写 `store.name`，脚本里写 `store.value.name`；`useCart()` 这类返回响应式对象，直接 `cart.count`）。店铺页打开时外壳已经把数据读好了，模板拿到就能用，不用等、不用处理“加载中”。

### 4.1 读数据

| 函数 | 级别 | 给什么 |
|---|---|---|
| `useStore()` | 必用 | `StoreInfo`（第 5 节）：店名、头像、封面、公告、介绍、地址电话、营业状态和时间、配送/自取/堂食、能不能预订、起送价、评分、销量、业态、卖什么、品牌、连锁、配送区、试单模式 |
| `useCatalog()` | 必用 | `{categories, search(q), byId(id), pick(ids), category(id)}`：分类和商品。外卖渠道只有外卖或自取能买的商品（不含服务，服务在 `<HmBooking>` 里）；扫码和平板只有堂食能买的。`search` 按商品名在店铺所有语言里找；`pick` 把 `items` 设置（商品编号）换成这一页有的商品，按店主排的顺序，下架的、这个渠道不卖的跳过；`category` 把 `category` 设置换成那个分类，`0` 或分类没了是 `null`。SDK 1.2 起：`categories` 只有这个渠道有商品的分类（原来没有商品的分类也在，导航里多一个点了什么都没有的标签）；`byId` 只认这一页有的商品，别的是 `undefined` |
| `useChannel()` | 必用 | `{channel: 'delivery'\|'qr'\|'ipad', service: 'delivery'\|'pickup'\|'dine_in', ownSite, inMall}`：在哪儿打开的（商城、店铺自己的网站、扫码、平板） |
| `useTable()` | 必用（扫码、平板） | `TableInfo`：`{name, guests, sent, view, online}` 桌名、几位、这次坐下送了几件去厨房、现在看“点单”还是“已点”、和店里连着没有；外卖渠道是 `null`。**模板靠它分外卖页和桌台页** |
| `useSettings()` | 推荐 | 店主给这套模板整页的设置（`theme.json` 的 `settings`，没设的是默认值），如 `{layout: 'grid'}`；店主写的字已经换成顾客语言的译文（4.6） |
| `useSections()` | 可选（有区块的模板推荐用 `<HmSections>`） | `PageSection[]`：店主排好的区块里开着的，按店主的顺序，每个带自己的设置（4.6） |
| `useTokens()` | 可选 | 当前配色方案的设计变量（一般直接用 CSS 变量，见 6.3） |
| `useDeals()` | 推荐 | `{all, orderDeals, itemDeal(id), gift(id), limit(id), tags(id)}`：店铺所有活动（`Deal`）、整单活动（满减、打折、免配送）、商品的活动（`ItemDeal`）、买赠文字、限购文字、一件商品的全部标签（`<HmDealTag>` 显示的就是它） |
| `useMedia()` | 推荐 | `Media[]`：宣传物料（图、动图、视频）；`media` 设置存的是这里的 `id` |
| `useCustomer()` | 推荐 | `{loggedIn, menuOpen, favorite, followers, toggleFavorite()}`：登录没有、账号菜单开着没有、关注了这家店没有、这家店有多少粉丝（数字，谁都能看）、关注/取消（没登录先拉起登录）。“关注”就是原来的“收藏”（[FOLLOW_DESIGN](FOLLOW_DESIGN.md) GS3），名字 `favorite`、`toggleFavorite()` 没变；按钮上的字写“关注”。**拿不到手机号、地址、订单、余额，也拿不到粉丝是谁**（R9） |
| `useFeed()` | 推荐 | `{count, latest, unseen}`：店铺动态有几条、最新一条、有没有顾客没看过的 |
| `useEntry()` | 可选 | `{tab: ''\|'feed', side: ''\|'svc'\|'goods'}`：从“动态”链接、“预约服务”链接进来的 |
| `useStoredOffer()` | 可选 | `{on, name, best: {pay, bonus}}`：储值活动（这位顾客还能充、又送钱的档位里最划算的一档；没有送钱的档位时 `best` 是 `null`，写活动名 `name`），**不含顾客余额** |
| `useFacts()` | 可选 | `{facts, load()}`：店铺事实（一句话介绍 + 菜系、人均、设施、付款方式这类），要显示时先调 `load()` |
| `useBooking()` | 服务店推荐 | SDK 1.7。店铺头要说的：`{on, services, word, trade, licensed, genderPick, atStore, atHome, deals, distance, directions, tab, timed, chosenFee, area, homeFee}`：现在能不能约、几个约时间的项目、店里怎么叫服务人员（技师、发型师）、行业、执照核对过没有、能不能选男女、到店还是上门、对预约生效的活动（写好的短句，如“9折”）、离顾客选过的位置多远（不知道是空）、导航链接。SDK 1.9 的五项：第一个标签叫什么（“项目”“课表”“场地”）、有没有按时间收费的场地、指定要加多少（不收是空）、只上门的店服务哪一带和上门费（写好的短句，不是这种店是空）。项目、价钱和预约还是 `<HmBooking>` 的 |
| `useParcel()` | 只给经典 | 集运店的线路、自提点、估价（集运店只用经典模板，方案 Q9） |

**以后加（SDK 1.x 只加不删）**：评价、领券、粉丝群、连锁分店、招聘的数据函数（草稿里的 `useReviews`、`useCoupons`、`useGroup`、`useOutlets`、`useJobs`）。第一版先用平台现成的块（4.5）；要自己画的模板出来时再加。

### 4.2 购物车 `useCart()`（必用）

购物车的数字全是平台算好的（`web/src/cartSums.ts`，和下单时的报价一套规则）；模板只显示，**不自己加减、不比大小**（R3、MB4）。

| 字段 / 方法 | 意思 |
|---|---|
| `count` | 一共几件 |
| `total` | 现在要付的商品金额（已减活动） |
| `original` | 原价合计；`saved > 0` 时可以划线显示它 |
| `saved` | 活动已经省了多少 |
| `nextDeal` | `{label, gap}`：再买 `gap` 能享受 `label`；没有下一档是 `null` |
| `belowMin` | 离起送价还差多少，`0` = 够了 |
| `canCheckout` / `blockReason` | 能不能去结算（购物篮是空的时候是 `false`，桌边也一样）；不能时的原因，已是顾客语言（“还差 ₱120 起送”“请选必选分类 · 饮品”“休息中”） |
| `open` | 购物车弹层开着没有 |
| `qtyOf(itemId)` | 这件商品在购物车里几份 |
| `add(itemId)` | 加一份；有规格、加料、必选口味的打开平台选规格弹层；现在买不了的不加 |
| `dec(itemId)` | 减一份 |
| `show()` | 打开购物车弹层（购物车空时不开） |
| `checkout()` | 去结算（平台结算页）；扫码和平板是打开“这一轮”核对后送厨房 |

### 4.3 动作（平台的事，模板只能“打开”）

| 动作 | 做什么 |
|---|---|
| `openItem(id)` | 打开商品详情（平台的页，带多图、详情、加购） |
| `login()` | 没登录：平台登录；登录了：打开账号菜单（`<HmAccountMenu>` 画在模板的账号按钮下面） |
| `report()` | 举报弹层（`<HmReportLink>` 就是调它） |
| `share()` | 分享（系统分享或复制链接） |
| `pickOutlet()` | 换连锁的另一家分店（`store.chain` 不是空时才有意义，购物车跟过去） |
| `showDeals()` | 全部优惠弹层 |
| `setLang(lang)` | 换语言（一般用 `<HmLangButton>`） |
| `setTableView('menu'\|'bill')` | 桌台页在“点单”和“已点”之间切换（`useTable().view` 跟着变） |
| `onShowCategory(fn)` | 平台要模板滚到某个分类时调 `fn(id)`（购物车提示“请选必选分类”时） |
| `useSight(top, share)` | “滚到哪个分类亮哪个”用的 `rootMargin`（SDK 1.5）：平台提示条下面再让出 `top` 像素，到屏幕最下面 `share`% 开始的地方为止；屏幕矮（手机横过来）时这一段至少留 60 像素。提示条或窗口大小变了它就变，变了就重建 `IntersectionObserver` |
| `useTopBar()` | 页面顶上平台提示条的高度（像素，会变；和 `--hm-top` 是同一个数，平时是 0）。在代码里算位置的地方用它，比如“滚到哪个分类亮哪个”的 `rootMargin`；它变了就重建（SDK 1.3） |

平台的其他页面用 `<HmLink to="…">` 链过去：`mall` 商城、`chat` 和店铺聊天、`offers` 优惠活动和储值、`orders` 我的订单、`me` 我的、`parcels` 我的包裹。草稿里的 `call()`、`openReviews()`、`go()` 等第一版没有：评价、动态直接放平台块；模板自己的多个页面等第二批。

### 4.4 工具

| 工具 | 用法 |
|---|---|
| `money(v)` | `money(1250)` → `₱12.50`；按门店币种。模板里一般用 `<HmMoney>` |
| `text(o, field)` | 原始对象挑顾客语言的文字（先译文 `x_tr`，再按语言挑 `x`/`x_en`；店家开了“看原文”时给原文） |
| `when(iso, style)` | 按门店时区：`time` 14:30、`day` 12月20日、`ago` 3 天前 |
| `t(key, vars?)` | 文案：先找模板自己的 `strings.json`，再找平台的；`{name}` 换成 `vars.name` |
| `remember(key, value?)` | 在顾客这台设备上记一点东西（例如上次选的分类），每个值 2 KB 以内；不给 `value` 是读。每套模板、每家店各记各的（SDK 1.2 起按店分开，原来用同一套模板的店共用一份） |
| `oftenRead(kept)` / `oftenBump(counts, id, most)` / `oftenOrder(counts)` / `oftenText(counts)` | “常买”“常点”这类货架用（SDK 1.2）：`oftenRead(remember('usual') ?? '')` 读出每个商品点过几次，`oftenBump` 给一个商品加一次、最多留 `most` 个（满了去掉点得最少、最久没点的，刚点的不会被挤掉），`oftenOrder` 按点得多少排出商品编号，`oftenText` 变回文字交给 `remember` 存。照 mart 的 `state.ts` 用 |
| `SDK_VERSION` | `'1.10.0'` |
| `ThemeError` | SDK 抛的错：`code` 和顾客语言的 `text`，只显示 `text` |

### 4.5 平台组件

| 组件 | 级别 | 说明 |
|---|---|---|
| `<HmPage look?>` | 必用 | 模板页面的根，模板的排版放在里面。平台的层都在它里面：加单横条、商品详情、选规格、购物车（桌台是“这一轮”）、全部优惠、换分店、地址簿、举报、提示、手机底部导航（桌台没有）；配色变量 `--hm-*` 也挂在它上面。`look="warm"`（默认）平台的弹层用商城的深红米金；`look="brand"` 弹层和按钮用配色方案的主色。**新模板用 `brand`** |
| `<HmStatusBar part?>` | 必用 | 营业状态：试单、筹备中、休息、暂停、打烊但能预订，机器翻译提示；营业中不占地方。`part="state"` / `"note"` 只出其中一块，模板想在中间放东西时分开放。桌台：`state` 是断线和上次送单出错，`note` 是暂停 |
| `<HmCartBar place?>` | 必用 | 购物车条：现价、原价、已省、下一档、起送差额、去结算。`place="bottom"`（默认）屏幕底部的条；`"side"` 电脑和平板商品旁边的购物车卡片（带明细）。桌台是“购物车 · 件数 + 送厨房”，有东西才出现；桌台的 `"side"`（SDK 1.1）是“本次下单”卡片一直开着放在商品旁边（明细、加减、整单备注、小计、“下单送厨”），平板横屏用。自带 `data-hm="cart"` |
| `<HmLangButton label?>` | 必用 | 语言按钮；`label="short"` 只写语言简称、`"icon"` 只有图标 |
| `<HmMoney :value strike?>` | 必用 | 显示金额；`strike` 划线，只能用在平台给的原价上（MB22） |
| `<HmImg :src :alt ratio? eager?>` | 必用 | 图片：懒加载、坏图兜底；`ratio` 宽高比（`"4/3"`、`"1"`）；首屏那张写 `eager`；只做装饰的 `alt=""` |
| `<HmReportLink/>` | 必用（外卖） | 举报入口（放页脚或商家信息里） |
| `<HmSkipLink to/>` | 必用（外卖） | “跳到商品”，键盘第一下到它；`to` 是商品区的 `id` |
| `<HmBill/>` | 必用（扫码、平板） | 这桌已点的：每一轮、厨房做到哪、合计、“到前台结账”；扫码的手机上还有顾客自己的店铺余额和“用余额买单”（没登录写“登录后可以用店铺余额买单”，平板不显示；平台画，模板不用管）。一般放在 `useTable().view === 'bill'` 的地方。自带 `data-hm="bill"` |
| `<HmAdd :item/>` | 推荐 | 加号和加减器（自带 `data-hm="add"`，有规格的是“选规格”）；自己画也行，要调 `cart.add` 并带 `data-hm="add"` |
| `<HmDealTag :item/>` | 推荐 | 商品的活动标签（8 折、第二件半价、买一送一、限购 2 件），没有就不显示 |
| `<HmAccountMenu/>` | 推荐 | 账号菜单（我的、订单、地址、退出）；模板放一个账号按钮调 `login()`，菜单放按钮下面 |
| `<HmSections :blocks/>` | 有区块就必用 | 按店主的顺序画开着的区块：`blocks` 是“区块种类 → 模板自己的组件”，如 `{ hello: Hello, goods: Goods }`；每个组件拿到 `section` 属性（4.6），根上自动带 `data-hm-section`；`theme.json` 写了 `sections` 却不画，检查不过（MB5） |
| `<HmLink :to>` | 可选 | 链到平台的页面（4.3），里面的内容模板自己写 |
| `<HmMedia/>` | 可选 | 宣传物料轮播（16:9） |
| `<HmCoupons/>` | 可选 | 能领的券，领要登录 |
| `<HmReviews/>` | 可选 | 评价和汇总（总分、分项横条、筛选、一条评价一张卡片），自己翻页；登录的顾客在这里删自己的评价，删完店铺分跟着变（`store.rating`）。**颜色用配色方案的变量**（`--hm-surface`、`--hm-ink`、`--hm-muted`、`--hm-line`、`--hm-brand`、`--hm-on-brand`、`--hm-radius`，星星固定金色），不用再垫浅色底；四周不带边距，留白由模板给；够宽（约 900px 起）时分数卡在左、评价两列 |
| `<HmFeed/>` | 可选 | 店铺动态 |
| `<HmGroupEntry/>` | 可选 | 粉丝群入口，没有群不显示 |
| `<HmJobs/>` | 可选 | 本店在招，没有职位不显示 |
| `<HmBooking query?/>` | 服务店必用 | 服务店的课表、计时场地、项目、技师、两条评价和到店须知（按行业排先后），预约本身是平台的；`kinds` 写了 `service` 的模板要放。`query` 是搜索框里的字（SDK 1.7，按项目和技师的名字、说明、擅长找）；点“全部评价”时发 `reviews` 事件，模板切到评价 |
| `<HmBookingBar place?/>` | 服务店必用 | SDK 1.7。选了什么、预计多少钱、“选时间”。`place="bottom"`（默认）是屏幕底部的一条，选了项目才有；`"side"` 是电脑（1,024 像素起）上项目旁边的卡片，一直在，里面直接选谁做、哪天几点，看到价钱后点“去确认”（SDK 1.8）；卡片会随内容变高，吸顶的写法见第 10 节 SDK 1.8 的 `--hm-side`。两个都放，平台按宽度只画一个 |
| `<HmBookingSoon/>` | 服务店推荐 | SDK 1.7。“最早可约”一排日期（手机、平板；电脑上在 `<HmBookingBar place="side">` 里）。没有约时间的项目、有课表的店不画；只上门的店在这个位置画“上门到哪里”：能不能到、上门费、最早哪天（SDK 1.9） |
| `<HmPhotos/>` | 可选 | SDK 1.7。店铺照片和宣传物料不自动轮播：手机能左右滑，平板和电脑并排最多三张，点开看大图；没有就用封面图，也没有就不画 |
| `<HmParcelHome/>` | 只给经典 | 集运店首页 |

`HmMedia` 到 `HmParcelHome` 是平台现成的块：经典模板靠它们做到和改版前一模一样；新模板可以直接用，也可以等 SDK 加了数据函数以后自己画。

### 4.6 区块（店主排的页面）

区块是页面里一段一段的东西（“一句话”“店长推荐”“一张大图”“全部商品”），模板在 `theme.json` 的 `sections` 里写有哪几种、每种的设置（6.2），店主在装修页排顺序、开关、同一种放几个、改设置。不写区块的模板（经典）整页自己画，店主只能改整页的设置。

```vue
<!-- Home.vue：页头、状态条这些固定的照旧，中间交给店主 -->
<HmSections :blocks="{ hello: Hello, picks: Picks, banner: Banner, goods: Goods }" />
```

```vue
<!-- sections/Hello.vue：每种区块一个组件，拿 section 属性 -->
<script setup lang="ts">
import { computed } from 'vue'
import { t, useStore, type PageSection } from '@hm/theme'
const props = defineProps<{ section: PageSection }>()
const store = useStore()
const title = computed(() => String(props.section.settings.title || '') || t('starter.hello.title'))
</script>
<template><section class="hello"><h2>{{ title }}</h2><p>{{ section.settings.body || store.intro }}</p></section></template>
```

- `section` 是 `{id, type, settings}`：`type` 是种类；`id` 分开同一种的几个（`hello`、`hello-2`）；`settings` 是这一个的设置，没设的是默认值。
- **一个组件一个根元素**：平台在根上加 `data-hm-section="<id>"`：装修页开着哪个区块，预览就滚到这里、框住它；店主在预览里点它，左边就展开它的设置。
- 店主写的字（`text`、`textarea`）**空着 = 用模板自己的话**（上面的 `|| t(...)`、`|| store.intro`）；不空的已经是顾客语言的译文（平台自动翻译，店主也能在“多语言”里改；顾客点“看原文”时是原文）。
- `items` 用 `useCatalog().pick(ids)`、`category` 用 `useCatalog().category(id)`、`media` 在 `useMedia()` 里按 `id` 找；拿到的是空（商品下架、分类删了、图删了）时要有退路，例如“店长推荐”换成卖得最多的。
- 一个区块里没东西可显示就整个不画（`v-if`），不留空标题。
- 区块的位置和个数由店主定，**不要假设谁在谁前面**；必须有的（第 7 节，商品、`data-hm` 标记、`<HmSkipLink>` 指向的 `id`）放在 `required: true` 的区块或区块外面，店主关不掉。
- 打开页面时平台已经把区块整理好：少的种类补在后面关着、超过 `max` 的和模板没写的种类存不进去，模板不用处理坏数据。

## 5. 数据长什么样

SDK 给模板的样子（不是接口原样；接口原样见第 8 节），全文在 `web/src/themes/sdk/types.ts`。金额都是最小单位整数，文字都已经是顾客的语言。

```ts
type Channel = 'delivery' | 'qr' | 'ipad'
type Service = 'delivery' | 'pickup' | 'dine_in'

interface StoreInfo {
  slug: string
  name: string                 // 店名（页面唯一的 h1），品牌页是品牌名
  logo: string; cover: string
  notice: string; intro: string; address: string; phone: string
  currency: string             // 'PHP'
  timezone: string             // 'Asia/Manila'
  status: 'open' | 'closed' | 'paused' | 'preparing'   // open：现在能下单或能预订（openNow 区分）
  openNow: boolean
  lookOnly: boolean            // 商家关了“客户端下单”（SDK 1.6）：顾客只能看商品，没有加号和购物车；status 这时按营业时间写 open / closed
  hours: { open: string; close: string }               // '10:00'、'22:00'，按门店时区；关门早于开门是到第二天
  services: { delivery: boolean; pickup: boolean; dineIn: boolean }
  canSchedule: boolean         // 能预订以后的时间
  minOrder: number             // 起送价（某个配送区可能更高，购物车会说）
  rating: { average: number; count: number } | null    // 店铺分（平台的评分规则，新店和评价不够的店是默认分 5.0）和全部评价条数（可能是 0）；null：没有分
  sales: number                // 卖出过多少单
  businessType: string         // quick 快餐、full 正餐、tea 茶饮、bakery 烘焙、mart 超市、hair 理发……
  sells: { goods: boolean; services: boolean; parcels: boolean; parcelsOnly: boolean; servicesFirst: boolean }
  brand: { name: string; code: string; color: string } | null
  chain: { name: string; outlet: string; outlets: number } | null      // 有别的分店可换时才有
  zones: { name: string; fee: number }[]                // 配送区和配送费
  meetSpot: boolean            // 店门口可以当二手交易见面点
  tryMode: boolean             // 店主用试单链接打开的
}

interface ThemeCategory { id: number; name: string; required: boolean; items: ThemeItem[] }

interface ThemeItem {
  id: number; code: string     // code 是店里的编号，如 B1，可能空
  name: string; description: string; details: string
  image: string; photos: string[]
  price: number                // 商品自己的价（不含规格、加料的加价）；有选项时（hasOptions）旁边写“起”，加价在选项弹层和购物车里才加
  soldOut: boolean
  available: boolean           // 现在按购物车的方式能买（没售罄、这种方式卖）
  left: number | null          // 店家给的“还剩几份”
  hasOptions: boolean          // 点“+”会打开选规格
  sold: number                 // 卖了多少份
  kind: 'goods' | 'service'
}

interface ItemDeal { label: string; kind: 'percent' | 'second'; price: number | null }
interface Deal { id: number; name: string; label: string; kind: string; onItems: boolean
  threshold: number; liveNow: boolean; hours: string; daily: { from: string; to: string } | null; endsAt: string | null }
// hours：每天的时段文字，全天是 ''；daily（SDK 1.1）：同一个时段，门店时区的 'HH:MM'，to 比 from 早是第二天的，全天是 null

interface Media { id: number; kind: 'image' | 'gif' | 'video'; url: string; poster: string; title: string }
interface PageSection { id: string; type: string; settings: Record<string, unknown> }   // 店主的一个区块（4.6）
interface ChannelInfo { channel: Channel; service: Service; ownSite: boolean; inMall: boolean }
interface TableInfo { name: string; guests: number; sent: number; view: 'menu' | 'bill'; online: boolean }
interface Entry { tab: '' | 'feed'; side: '' | 'svc' | 'goods' }
interface StoreFacts { glance: string; facts: { label: string; text: string }[] }
interface Tokens { bg?: string; surface?: string; ink?: string; muted?: string; line?: string
  brand?: string; on_brand?: string; accent?: string; radius?: number; font?: string; density?: 'compact' | 'normal' | 'airy' }
```

一家店的样子（演示店“马卡蒂小馆”节选，金额是分；`useStore()`、`useCatalog().categories`、`useDeals().all` 三样）：

```json
{
  "store": { "slug": "makati", "name": "马卡蒂小馆", "currency": "PHP", "timezone": "Asia/Manila", "status": "open", "openNow": true,
    "hours": { "open": "00:00", "close": "00:00" }, "services": { "delivery": true, "pickup": true, "dineIn": true },
    "minOrder": 0, "rating": null, "sales": 0, "businessType": "", "brand": null, "chain": null },
  "categories": [
    { "id": 1, "name": "炸物", "required": false, "items": [
      { "id": 2, "code": "A2", "name": "无盐地瓜条", "price": 9900, "soldOut": false, "available": true, "left": null,
        "hasOptions": false, "sold": 0, "kind": "goods", "image": "/api/v1/images/…", "photos": [] } ] }
  ],
  "deals": [ { "id": 1, "name": "满200减20", "label": "满₱200减₱20", "kind": "amount_off", "onItems": false, "threshold": 20000,
    "liveNow": true, "hours": "", "daily": null, "endsAt": null } ]
}
```

`hours` 两个一样是全天营业；`rating.average` 是平台评分规则算出的店铺分（[RATING_DESIGN.md](RATING_DESIGN.md)：最近几个月的评价够了按平均分，不够——包括新店——是平台设的默认分），`rating.count` 是全部评价条数，0 的时候不要写“0 条评价”。

## 6. 主题包

### 6.1 文件夹

```
web/src/themes/<key>/
  theme.json        清单（必须）
  Home.vue          店铺首页（必须，文件名在 theme.json 的 pages.home.file）
  sections/*.vue    区块、拆出来的部件
  presets/*.json    配色方案（至少 1 个）
  strings.json      模板自己的文案，12 种语言（没有就写 {}）
  screenshot.webp   1200×900 的电脑版截图（WebP，不超过 150 KB），店主选模板时看
  README.md         长什么样、设置、要准备的图、文件
```

`web/src/themes/` 下面还有 `sdk/`（SDK）、`starter/`（入门模板，第 9 节）、`registry.ts`（外壳能用的模板）、`pick.ts`（选模板和退回经典）、`theme.schema.json`（`theme.json` 的格式）。

### 6.2 `theme.json`

格式写在 `web/src/themes/theme.schema.json`（JSON Schema，第一行写 `"$schema": "../theme.schema.json"` 编辑器就能提示）。例子（以后的“大图橱窗”）：

```json
{
  "$schema": "../theme.schema.json",
  "key": "gallery",
  "version": "1.0.0",
  "sdk": "^1.0",
  "name": { "zh": "大图橱窗", "en": "Gallery" },
  "summary": { "zh": "两列大图，适合奶茶、甜品、烘焙", "en": "Big photos in two columns, for tea, desserts and bakeries" },
  "author": "河马官方",
  "builtin": true,
  "fit": ["tea", "bakery", "full"],
  "channels": ["delivery", "qr"],
  "kinds": ["goods"],
  "needs": { "item_photos": 6 },
  "fonts": ["system", "rounded"],
  "presets": ["milk", "mint", "cocoa"],
  "settings": [
    { "id": "columns", "type": "select", "options": ["2", "3"], "default": "2", "channel_default": { "qr": "2" } }
  ],
  "pages": { "home": { "file": "Home.vue", "sections": ["hello", "goods"] } },
  "sections": {
    "hello": { "file": "sections/Hello.vue", "max": 2, "settings": [
      { "id": "title", "type": "text", "default": "", "max": 40 },
      { "id": "boxed", "type": "toggle", "default": true } ] },
    "picks": { "file": "sections/Picks.vue", "settings": [
      { "id": "items", "type": "items", "default": [], "max": 8 },
      { "id": "count", "type": "number", "default": 4, "min": 2, "max": 8 } ] },
    "goods": { "file": "sections/Goods.vue", "required": true, "settings": [] }
  },
  "migrate": {}
}
```

| 字段 | 意思 |
|---|---|
| `key` | 英文小写字母开头，小写字母、数字、`_`，2–31 个；和文件夹同名；全平台唯一，定了不改 |
| `version` | `主.次.修`：只修问题升“修”，加区块或设置升“次”，删改区块或设置升“主” |
| `sdk` | 用的 SDK 版本，`^1.0`；不能高于现在的 SDK |
| `name`、`summary` | 名字和一句话介绍，至少中英；名字 2–4 个字，不带“官方”“河马”“平台”（MB24） |
| `author` | 作者 |
| `builtin` | 平台自带的（要登记，见第 9 节第 7 步）；入门模板和还没登记的写 `false` |
| `fit` | 适合的业态（`business_type`），市场按它推荐 |
| `channels` | 支持的渠道：`delivery` 外卖（商城店铺页、店铺自己的网站、品牌页）、`qr` 扫码点单、`ipad` 平板 |
| `kinds` | 支持的店：`goods` 商品店、`service` 服务店（要放 `<HmBooking>`）、`parcel` 集运店（只有经典能写）。店里卖的每一种都要有，模板才出现在那家店的模板市场里（又卖商品又接预约的店只看得到写了 `goods` 和 `service` 的），存草稿时服务器也查（422 `THEME_KIND`） |
| `needs` | 建议的数据量（不挡使用，市场“适合你吗”用）：`item_photos`、`items`、`media`、`intro` |
| `fonts` | 可选的字体组：`system`、`rounded`、`serif`、`condensed` |
| `owner_tokens` | 每个渠道的页面认店主改的哪几样（`brand`、`accent`、`font`、`radius`、`density`），例如 `{"delivery": [], "qr": ["brand"]}`；不写的渠道五样都认。装修页只给认的那几样，一样都不认时告诉店主“这里用模板自己的颜色和字体”。新模板颜色都用 `--hm-*`，一般不用写 |
| `presets` | 配色方案文件名，第一个是默认 |
| `settings` | 整页的设置，`id` 小写；`select` 至少两个选项、`default` 要在选项里，`channel_default` 给某个渠道另一个默认（经典的平板默认 `grid`）；种类见下面 |
| `pages` | 页面和区块的起始样子：`home.sections` 是新店一打开就开着的区块，按这个顺序；`sections` 里别的种类排在后面、关着，店主自己打开。第一版只有 `home` |
| `sections` | 区块的种类（4.6）：键是种类（小写字母开头，小写字母、数字、`_`），值是 `file` 组件文件、`required` 店主能不能关（`true` 的要写进 `home.sections`）、`max` 一页最多放几个（1–10，不写是 1）、`settings` 这种区块的设置（和整页的一样写法）。不分区块的模板写 `{}`。一页最多 30 个区块 |
| `migrate` | 留空 `{}`：旧设置怎么搬到新名字，平台现在不会搬（第 10 节） |

**设置的种类**（整页和区块一样；存的值不对，存草稿时回 422 `VALIDATION`）：

| 种类 | 店主怎么填 | 值 | 写法 |
|---|---|---|---|
| `select` | 从几个里选一个 | 选项字符串 | `options` 至少两个，`default` 在里面 |
| `text` | 一行字（标题、口号） | 字符串，去掉头尾空格 | `default` 一般写 `""`（= 用模板自己的话）；`max` 字数，不写 60，最多 200 |
| `textarea` | 几行字（介绍、说明） | 字符串，换行是 `\n` | 同上，不写 300，最多 1000 |
| `toggle` | 开关 | `true` / `false` | |
| `number` | 整数 | 整数 | `min`、`max` 必须写，`default` 在中间 |
| `items` | 挑几件商品 | 商品编号的数组，按店主排的顺序，不重复 | `default` 写 `[]`；`max` 件数，不写 8，最多 24；用 `useCatalog().pick()` |
| `category` | 挑一个分类 | 分类编号，`0` 是没挑 | `default` 写 `0`；用 `useCatalog().category()` |
| `media` | 挑一张宣传物料 | 物料编号，`0` 是没挑 | `default` 写 `0`；在 `useMedia()` 里按 `id` 找 |
| `color` | 挑颜色（发布前查对比度） | — | **还不能用**，检查会挡（MB1） |

`text`、`textarea` 是店主写的字：发布以后平台自动翻成顾客的语言（和商品名一样排进翻译，店主在装修页“多语言”里看、改），模板拿到的已经是译文（4.6）。

`items`、`category`、`media` 是每家店自己的东西：连锁总部统一下发样子时这三种一律是空的（`[]`、`0`），由各家店自己挑（[STORE_THEME_DESIGN.md](STORE_THEME_DESIGN.md) 第 17.9 节）。所以区块没挑的时候也要好看：没挑商品就按分类或招牌商品顶上，没挑物料图就不显示那一块。

### 6.3 配色方案 `presets/<key>.json`

```json
{ "key": "default", "name": { "zh": "默认", "en": "Default" },
  "tokens": { "bg": "#f7f5f2", "surface": "#ffffff", "ink": "#22201d", "muted": "#615b55", "line": "#e8e2da",
              "brand": "#b4432a", "on_brand": "#ffffff", "accent": "#a35f12", "radius": 12, "font": "system", "density": "normal" } }
```

11 个变量都要有：颜色写 `#rrggbb`，`radius` 是 0–32 的数字，`font` 是字体组，`density` 是 `compact`、`normal`、`airy`。

在 `<HmPage>` 里面是 CSS 变量：`--hm-bg`、`--hm-surface`、`--hm-ink`、`--hm-muted`、`--hm-line`、`--hm-brand`、`--hm-on-brand`、`--hm-accent`、`--hm-radius`（带 `px`）、`--hm-font`（字体组换成设备上有的字体，不下载字体；`system` 就是平台的字体，带缅文、高棉文）、`--hm-density`（`compact` 0.85、`normal` 1、`airy` 1.2，乘间距用：`gap: calc(12px * var(--hm-density))`）。模板的样式只用这些变量和自己的布局，不写死颜色（模板自带的插画除外）。

**页面多宽**也是一个变量，`--hm-page-w`（SDK 1.10）：电脑上内容的宽度，和平台别的页面一样（1600 以上是窗口宽减 96、最多 1680，更窄时 1192，[PAGE_WIDTH.md](PAGE_WIDTH.md)）。模板不写自己的页面宽度：一块内容写 `max-width: calc(var(--hm-page-w) + 32px); margin: 0 auto; padding: 0 16px`；底色铺满窗口的一条写 `padding-inline: max(16px, calc((100% - var(--hm-page-w)) / 2))`。1600 以上一行多放一列，不要把卡片拉大。手机和平板上它比屏幕宽，不起作用，照自己的排。

**对比度**（MB11，`make theme-check` 算每个配色方案）：

| 前景 / 背景 | 至少 | 为什么 |
|---|---|---|
| `ink` / `bg`、`ink` / `surface` | 4.5 : 1 | 正文 |
| `muted` / `bg`、`muted` / `surface` | 4.5 : 1 | 辅助文字也要读得清 |
| `on_brand` / `brand` | 3 : 1 | 主色按钮上的字（粗字、大字） |
| `brand` / `surface` | 3 : 1 | 卡片上的价格、图标、描边按钮 |
| `accent` / `surface` | 4.5 : 1 | 点缀色写活动的小标签（`<HmDealTag>`，11px） |

店主在装修页可以在配色方案上改主色（`brand`）和点缀色（`accent`）、字体组（`theme.json` 的 `fonts` 里选）、圆角（0–32）、疏密，平台发布前按同一张表查（`internal/app/store_themes_owner.go` 的 `themePairs`），不够不让发布、给最近的合格颜色。所以模板只用变量，不要假设主色是深色还是浅色。

平台还能在后台给模板**加配色方案**（[STORE_THEME_DESIGN.md](STORE_THEME_DESIGN.md) 第 17.15 节）：照模板第一个配色方案的 11 个变量换颜色、过同一张对比度表，不进模板文件夹、不用发版；它的键是 `p` 加数字（模板自己的配色方案别用这种键，撞了以模板的为准）。所以模板**不要按配色方案的键写分支**（`theme.preset` 只给外壳和装修页看），样子只跟变量走。

### 6.4 `strings.json`

```json
{ "gallery.title": { "zh": "招牌推荐", "zh-Hant": "招牌推薦", "en": "Our favourites", "vi": "…", "th": "…", "my": "…", "km": "…", "fr": "…", "es": "…", "ru": "…", "ja": "…", "ar": "…" } }
```

键以模板的 `key.` 开头；**每个设置要有名字 `key.set.<id>`，`select` 的每个选项要有 `key.set.<id>.<option>`；每种区块要有名字 `key.sec.<种类>`，区块的设置要有 `key.sec.<种类>.<id>`、选项 `key.sec.<种类>.<id>.<option>`**（装修页按它显示，MB7 查）；12 种语言（`zh`、`zh-Hant`、`en`、`vi`、`th`、`my`、`km`、`fr`、`es`、`ru`、`ja`、`ar`）都要有（MB7）。中英人工写，其余可以先用平台翻译出初稿再看。平台已有的文案（“必选”“售罄”“去结算”等）直接 `t('required')`，不用抄进来。

## 7. 必须显示的东西和页面结构

**必须有**（MB5，`make theme-check` 查）：

| 渠道 | 必须有 |
|---|---|
| 全部 | `<HmPage>`、`<HmStatusBar>`、`<HmCartBar>`、`<HmLangButton>`；`useStore()` 的店名做页面唯一的 `h1` |
| 外卖（`delivery`） | 再加 `<HmReportLink>`、`<HmSkipLink>` |
| 扫码、平板（`qr`、`ipad`） | 再加 `<HmBill>`；用 `useTable()` 显示桌名，`setTableView()` 切“点单 / 已点” |

还要显示：每件商品的名字和价格、售罄（`soldOut`，或 `available` 为假时变灰）、必选分类的提示（分类名旁边 `t('required')`）。

**必须的标记**（MB6）：

| 标记 | 放在哪 | 查不查 |
|---|---|---|
| `data-hm="item" :data-id="it.id"` | 每件商品的外框 | 必须 |
| `data-hm="cat" :data-id="c.id"` | 分类导航的每一项 | 必须 |
| `data-hm="add"` | 加号（`<HmAdd>` 自带） | 必须 |
| `data-hm="cat-items" :data-id="c.id"` | 分类下商品的外框（点分类时滚到这里） | 推荐，第三批渲染测试用 |
| `data-hm="cart"`、`"bill"`、`"round"` | 购物车条、已点、这一轮（平台组件自带） | — |

**页面结构**：`<main>` 里放商品；导航用 `<nav>`；不要盖住 `<HmStatusBar>` 和 `<HmCartBar>`；手机底部有平台导航，底部留白写 `calc(96px + var(--tabs, 0px))`（SDK 1.2 起 `--tabs` 在每种外观下都有值，原来 `look="brand"` 下是 0，轻提示和购物篮弹层被底部导航压住）；自己吸顶的栏写 `top: var(--hm-top, 0px)`（SDK 1.2）：顾客给订单加单时页面顶上有一条平台的提示条，`--hm-top` 是它的高度，平时是 0；服务店旁边的“预约”卡片可能比屏幕高，用 `--hm-side`（SDK 1.8，第 10 节写法）让它的按钮停在看得见的地方；手机 360–430、平板 768–1024、电脑 1280 以上都要好看；阿拉伯文时整页从右到左（用 `margin-inline-start` 这类写法，不写死 left/right）。

**分类导航跟着当前分类走**：只改导航自己的 `scrollLeft` / `scrollTop`，别对导航里的按钮用 `scrollIntoView`：Chrome 153 会把键盘 Tab 的起点挪到那个按钮，第一下 Tab 跳过“跳到商品”（MB10 会挡）。点了分类滚到那一段商品，用 `scrollIntoView` 没问题。

**不能做的**（MB2–MB4，`make theme-check` 会挡）：

- import `@hm/theme`、`vue` 和自己文件夹以外的东西，或 `import()` 别处的文件；
- `fetch`、`XMLHttpRequest`、`WebSocket`、`EventSource`、`sendBeacon`；`document.cookie`、`localStorage`（用 `remember`）、`sessionStorage`、`indexedDB`；`eval`、`new Function`；`v-html`、`innerHTML`；`window.location`、`window.open`、`postMessage`、Worker；
- 外部网址、CSS `@import`、`@font-face`、字体文件；单张图超过 200 KB、所有图加起来超过 1 MB（`screenshot.webp` 不算）；
- 对价格做运算或比大小：`price`、`total`、`original`、`saved`、`gap`、`belowMin`、`threshold`、`fee` 这些字段后面跟 `+ - * / %` 或 `< >`（和 0 比、看有没有价格可以）；
- 代码里直接写中文或成句的英文（放进 `strings.json`）；
- 代码超过约 60 KB、样式超过约 30 KB（MB12，去掉空白和注释算）。

## 8. 接口总表

模板不直接调接口（第 1 节）。这张表是给平台的：每个顾客端接口归哪一级、SDK 里是哪个函数或组件。以后加顾客端接口，在同一个 PR 里登记到这里（归级方法见第 3 节）。路径都在 `/api/v1` 下。

### 8.1 店铺页用到的（全部）

| 接口 | 级别 | SDK | 说明 |
|---|---|---|---|
| `GET /stores/{slug}` | 必用 | `useStore` `useCatalog` `useDeals` `useMedia` `useFeed` `useStoredOffer` `useSettings` `useTokens` | 参数 `?lang` `?brand` `?service=dine_in` `?try` `?channel=delivery\|qr\|ipad` `?preview`；`branch` 只给顾客字段，带 `logo`、`cover`、`theme`（[STORE_THEME_DESIGN.md](STORE_THEME_DESIGN.md) 第 17.1 节）；`theme.tokens` 是配色方案加店主改的；带店主的预览链接 `?preview=` 时 `theme` 换成预览的样子、`preview` 是 `on`（链接过期或不是这家店这个渠道的是 `expired`，`theme` 照旧），外壳负责标“预览”；`theme.sections` 是店主的区块（`{id, type, off, settings}`），`theme.texts_tr` 是店主写的字在顾客语言里的译文（键是整页设置 `<id>` 或区块的 `<区块 id>.<设置 id>`，没有译文就没有这个键） |
| `GET /images/{token}`、`/media/{token}`、`/media/{token}/poster` | 必用 | `<HmImg>` `<HmMedia>` | 图片、视频、视频封面 |
| `GET /table-sessions/current`、`…/events` | 必用（扫码、平板） | `useTable` `<HmBill>` | 桌台、已点、厨房进度（外壳 `TableShell` 读，实时推送）；扫码的手机还有 `credit`（顾客自己的店铺余额） |
| `POST /table-sessions/current/credit` | 必用（扫码） | `<HmBill>` | 用余额买单：要顾客登录和这桌的扫码凭证、带 `Idempotency-Key` 和看到的金额 `expected`，返回 `{bill, credit}`（外壳 `TableShell` 调） |
| `GET /stores/{slug}/reviews?filter&offset` | 推荐 | `<HmReviews>` | 返回 `{summary, reviews, more}` |
| `GET /stores/{slug}/coupons` | 推荐 | `<HmCoupons>` | 返回 `{coupons}` |
| `POST /stores/{slug}/coupons/{id}/claim` | 推荐 | `<HmCoupons>` | 要登录 |
| `GET /stores/{slug}/posts?brand&offset` | 推荐 | `useFeed` `<HmFeed>` | |
| `GET /customer/session` | 推荐 | `useCustomer` | 接口会给手机号，SDK 只给 `loggedIn` |
| `GET/PUT/DELETE /customer/favorites/{slug}` | 推荐 | `useCustomer().favorite`、`followers`、`toggleFavorite` | 读不用登录（没登录只有粉丝数），关注/取消要登录 |
| `GET /stores/{slug}/stored` | 可选 | `useStoredOffer` | 接口带顾客余额，SDK 只给活动 |
| `GET /stores/{slug}/group?brand` | 可选 | `<HmGroupEntry>` | 返回 `{group}` |
| `GET /mall/b/{slug}` | 可选 | `pickOutlet()` | 连锁品牌的分店 |
| `GET /stores/{slug}/facts` | 可选 | `useFacts` | 店铺事实（GEO） |
| `GET /stores/{slug}/jobs` | 可选 | `<HmJobs>` | 返回 `{jobs, merchant}` |
| `GET /stores/{slug}/booking`、`/booking/soon`、`/classes` | 可选（服务店必用） | `<HmBooking>`、`<HmBookingSoon>`、`useBooking` | 店里怎么约、有哪些人、计时场地的价钱和现在空几张、上门费的范围；接下来 7 天每天最早几点、每个人最早几点（60 秒内是同一份）；课表 |
| `GET /queue/{slug}` | 可选 | — | 排队取号，第一版模板不放 |
| `POST /stores/{slug}/quotes` | 平台保留 | `useCart` 的数字（同一套规则） | 报价，结算页下单前算钱 |
| `POST /stores/{slug}/orders`、`GET …/orders/placed` | 平台保留 | `useCart().checkout()` | 下单 |
| `POST /stores/{slug}/locate` | 平台保留 | — | 送不送得到、配送费 |
| `GET /cash-rules` | 平台保留 | — | 货到付款找零 |
| `POST /stores/{slug}/topups` | 平台保留 | `<HmLink to="offers">` | 储值充值 |
| `POST /stores/{slug}/booking/slots`、`/booking/estimate`、`/service-orders`、`/classes/{cid}/seats…` | 平台保留 | `<HmBooking>` | 预约下单 |
| `GET/POST /stores/{slug}/arrive…`、`/my-cards…` | 平台保留 | — | 服务店到店签到、次卡 |
| `POST /stores/{slug}/reports` | 平台保留 | `report()` `<HmReportLink>` | 举报 |
| `POST /mall/b/{slug}/carry` | 平台保留 | `pickOutlet()` | 换分店带购物车 |
| `POST /otp/request`、`/otp/verify`、`/customer/logout`、`GET /customer/me` | 平台保留 | `login()` `<HmAccountMenu>` | 登录、账号 |
| `/customer/addresses…`、`/address-suggest`、`/address-parse`、`/address-book/…` | 平台保留 | — | 地址 |
| `/customer/orders…` | 平台保留 | `<HmLink to="orders">` | 订单、加单、改资料、售后、评价 |
| `POST /table-sessions/exchange`、`/table-devices/pair`、`POST /table-sessions/current/batches` | 平台保留 | `useCart().checkout()` | 桌台配对、开台、下单到厨房（外壳 `TableShell`） |
| `/stores/{slug}/parcel/…` | 只给经典 | `useParcel` `<HmParcelHome>` | 集运店不换模板 |
| `GET /config`、`/i18n/{lang}`、`/site`、`/manifest` | 平台保留 | — | 外壳自己用 |

### 8.2 其他顾客端接口（不在模板范围）

“我的”（`/customer/me…`、`/customer/wallet…`、`/customer/store-credits…` 等 `/customer/…` 其余的）、消息和聊天（`/customer/chats…`、`/customer/im…`、`/customer/inbox…`、`/customer/groups…`、`/customer/support…`、`/customer/rider-chat…`）、商城（`/mall/…` 其余的）、广场和社区（`/plaza…`、`/posts…`、`/people…`、`/customer/community…`）、新闻（`/news…`）、二手和招聘（`/market…`、`/jobs…`、`/customer/market…`、`/customer/job-applications…`）、开店（`/signup…`）、集运（`/ship…`）：这些页面不换模板，模板也不能调。

### 8.3 不开放

`/merchant/…`、`/admin/…`、`/hq/…`、`/work/…`（员工工作台）、`/kitchen/…`、`/rider…`、`/branches/…`、`/staff-actions…`、`/training…`、`/auth/…`、开放接口 `/open/v1/…`、外卖平台 `/platform/v1/…`。

## 9. 写一套新模板（人和 AI 都照这个）

1. **抄入门模板**：`make theme-new KEY=night NAME=夜宵 NAME_EN=Night`，把 `web/src/themes/starter/` 抄成 `web/src/themes/night/`，改好 `key`、名字、版本 `0.1.0`，文案键换成 `night.` 开头。抄完就能过检查。
2. **改 `theme.json`**：一句话介绍、适合的业态（`fit`）、渠道（`channels`）、店的种类（`kinds`）、字体组、设置、区块（6.2）。
3. **写 `Home.vue`（和 `sections/`）**：只用第 4 节的 SDK 和组件；颜色、圆角、字体、间距只用 `--hm-*` 变量；第 7 节的必须有和标记都要有。有区块的，`Home.vue` 放页头和 `<HmSections>`，每种区块一个 `sections/*.vue`（4.6）。同时支持外卖和桌台的，在 `Home.vue` 里按 `useTable()` 分两页（照经典的 `Home.vue` → `StorePage.vue` / `TablePage.vue`）。
4. **写配色方案和文案**：`presets/` 2–3 个（对比度够，6.3）；`strings.json` 12 种语言。
5. **在本机看**：还没做好的模板登记在 `internal/app/store_themes_sections.go` 的 `DevThemes`（和 `web/src/themes/registry.ts`），服务器设 `THEME_DEV=true` 时所有店的模板市场都多出这几套（正式环境设了起不来），在后台“店铺装修 → 模板”选上、装修页里看；入门模板 `starter` 就这样登记着。手机、平板、电脑、阿拉伯文（`?lang=ar`）、长译文（`?pseudo=1`）都看一遍。不想起服务器和数据库时用 `make theme-lab`：它先构建前端，再起一个只有假数据的小服务器（默认 http://localhost:4319），列出 16 家测试店 × 每套模板 × 每种配色的网址（网址写法 `/s/t01~night~dark`，加 `~blocks` 把区块全打开，桌台页 `/t/t15~night~dark`，平板 `/t/preview/t01~tablet?channel=ipad`）。测试店的数据在 `web/src/themes/fixtures/stores.mjs`，模板只能靠 SDK 拿到它们。
6. **跑检查**：`make theme-check THEME=night`，有不过的改到全过。一个命令跑四关：
   1. 只看文件：`theme.json`、配色对比度、文案、只用 SDK、金额不自己算、体积；
   2. 渲染测试：16 家测试店 × 手机/平板/电脑（第一家店再 × 每种配色、区块全开；做平板渠道的模板，第一家店再在平板和电脑上按平板预览画一遍，报告写 `T01·iPad`）都打开一遍，看有没有报错、横向撑破、商品和价格对不对、加购物车金额、去结算、必选没选、售罄、关店/暂停/筹备中、阿拉伯文从右往左、键盘能走到“加入”；
   3. 质量分：Lighthouse 在模拟 4G 手机和电脑上（实验室用 HTTP/2，和正式环境一样）量性能、无障碍、最佳做法、LCP、CLS，性能平均 ≥ 60、无障碍和最佳做法 ≥ 90、手机最大内容出来 ≤ 2.5 秒、布局跳动 ≤ 0.1，也不能比经典外卖低 10 分以上（方案 MB9）；
   4. 截图对比：给了 `BASE=上次的报告文件夹` 就逐张比，变了多少、差异图在哪。
   结果在 `web/theme-report/report.html`（能按模板、设备、配色、测试店筛，只看有问题的）。先看个大概用 `make theme-check THEME=night QUICK=1`（只跑两家店的手机，不量分）。
7. **平台自带的模板要登记两处**：`internal/app/store_themes.go` 的 `Themes`（从 `DevThemes` 挪过来，定义写在 `store_themes_builtin.go`，照大图橱窗、速点、品牌故事那几个写；中文名、版本、渠道、配色方案的设计变量、设置、区块，`go test -run TestThemesMatchTheirFiles ./internal/app/` 逐项对照 `theme.json`），和 `web/src/themes/registry.ts` 的 `THEMES`（按需加载）：

   ```ts
   export const THEMES: Record<string, () => Promise<ThemeEntry>> = {
     night: () => both('night', import('./night/Home.vue'), import('./night/strings.json')),
   }
   ```

   `theme.json` 写 `"builtin": true`，再截一张 1200×900 的电脑版效果图，存成 WebP（质量 80，不超过 150 KB）换掉 `screenshot.webp`。
8. **开 PR**：描述里写“模板检查”一节（贴 `make theme-check` 的输出）。CI 的 e2e 第 3 组会对改到的模板跑同样的检查，报告在这次运行的 `theme-report` 附件里。合并以后模板只是进了仓库，没有店能用：平台在后台“店铺模板”上传这次的报告（CI 附件 `theme-report` 的 zip）、看完六项人工检查点“通过”，挑几家店试用，再“上架”所有店才看得到（方案第 8.5、8.6、17.11 节）。已上架模板的新版本合并就生效，平台事后复核。

模板加载不出来（3 秒）、加载失败、运行时出错，外壳都会换成经典，购物车不丢（方案第 9 节）；但这不是写错的借口，检查和审核会挡。

**给 AI 的提示词（可以直接用）**：

> 你要给河马点餐系统写一套店铺模板，key 是 `{key}`，名字叫“{名字}”，适合 {什么店}，风格是 {一句话}。先读 `docs/STORE_THEME_API.md`、`web/src/themes/sdk/index.ts` 和 `types.ts`，再看入门模板 `web/src/themes/starter/` 和经典模板 `web/src/themes/classic/`。先跑 `make theme-new KEY={key} NAME={名字}`。规矩：只 import `@hm/theme`、`vue` 和自己文件夹；不发请求、不读写存储、不用 `v-html`；金额只用 `<HmMoney>`，不做运算、不比大小；文字只用 `t()`，`strings.json` 12 种语言写全；颜色只用 `--hm-*`；第 7 节的必须有和标记都要有；新模板用 `<HmPage look="brand">`；手机、平板、电脑都要好看，阿拉伯文从右到左。写完跑 `make theme-check THEME={key}`，有不过的就改到全过，再开 PR。

## 10. 版本和废弃

- SDK 同一个主版本（1.x）里只加不删、不改意思。用到新加的东西，`theme.json` 的 `sdk` 写那个次版本（例如 `^1.1`）。
- SDK 1.1（第四批下）：`Deal` 加了 `daily`（活动每天的时段，夜宵模板的“今晚特价”倒计时用）；桌台的 `<HmCartBar place="side">` 是一直开着的“本次下单”卡片（平板点单模板用；1.0 时桌台不认 `place`）。
- SDK 1.1.1（修问题，代码审查 21f1e0c 第 1 批）：`useDeals().limit(item)` 在桌边（扫码、平板）给的是堂食的限购（原来总是外卖和自取的，桌台账单真正用的那条从不显示）；`ThemeItem.price` 的说明改对了：是商品自己的价，选项的加价另算（原来写“有规格时是最低价”）。夜宵模板跟着出 1.0.1：“今晚特价”的倒计时只在活动正在进行时走，最多数到活动结束。
- SDK 1.1.2（修问题，代码审查 21f1e0c 第 2 批）：`useStoredOffer().best` 只在有送钱的档位时才给（原来档位只送券，或者送钱的档位这位顾客已经充过时，给的是送 0 的那一档，储值条写成“充 ₱500 送 ₱0”）；这时是 `null`，模板照旧写活动名。
- SDK 1.1.3（商家评分规则，[RATING_DESIGN.md](RATING_DESIGN.md)）：`store.rating.average` 改成平台评分规则算出的店铺分——最近几个月（平台设，默认 2 个月）的评价够了是它们的平均分，不够（包括还没有评价的新店）是平台设的默认分（默认 5.0），所以新店也有分，`rating` 不再因为没有评价而是 `null`；`count` 还是全部评价条数，可能是 0。经典、大图橱窗、品牌故事三套模板跟着出 1.0.1：没有评价时不写“(0)”“0 条评价”。
- SDK 1.2（代码审查 21f1e0c 第 5 批，8 套模板都跟着出了修订版）。**新加的**：`oftenRead` / `oftenBump` / `oftenOrder` / `oftenText`（“常买”“常点”的计数，第 4.4 节）；CSS 变量 `--hm-top`（加单提示条的高度，吸顶的栏让开它）。**修的**：`<HmPage look="brand">` 下购物篮栏、结算按钮和优惠弹层的字用 `--hm-on-brand`（原来写死白色，浅色主色上看不清），`--tabs` 在每种外观下都有值；`useCatalog().categories` 不再带这个渠道没有商品的分类，`byId` 只认这一页的商品；`useCart().canCheckout` 在购物篮空的时候是 `false`；`when(…, 'ago')` 先取整再选单位（原来会写“60 分钟前”“24 小时前”）；`remember` 按店分开记；平台自己的组件（购物篮、选项、商品详情这些）出错不再算成模板坏了、也不把模板换成经典（`HmPlatformParts`）；桌边点商品能打开商品详情（`openItem` 原来在桌台外壳里什么都不做）。
- SDK 1.2.1（顾客评价页改版，[STORE_REVIEW_DESIGN.md](STORE_REVIEW_DESIGN.md)）：`<HmReviews>` 换了样子（汇总卡带分项横条、每条评价一张卡片带分项和完整的五颗星、自己的评价带“我的评价”和“删除”），**颜色改用配色方案的变量**、不再是白底，四周不带边距；顾客删了自己的评价，`store.rating` 跟着更新。模板要做的：以前给它垫了浅色底的去掉（夜宵 1.0.3 去掉了 `nt-paper`）；页面不是照配色方案画的（经典用商城的深红米金），在外面包一层把上面几个 `--hm-*` 变量设成自己的颜色（经典 1.0.3 的 `.shop-reviews`）。大图橱窗、品牌故事不用改。
- SDK 1.2.2（自建群拼单，[USER_GROUP_DESIGN.md](USER_GROUP_DESIGN.md) 第 11.2 节）：顾客从拼单页点“加我的”进店铺页（网址带 `?gorder=`）时，`<HmPage>` 顶上多一条“正在给「群名」的拼单加商品”的提示条（和加单提示条同一个位置，高度同样算进 `--hm-top`），`<HmCartBar>` 的结算按钮写“加进拼单”，点了把选好的商品放进拼单、回拼单页；这时不算起送价、必选分类和优惠（那些是整张单的，发起人结算时算）。模板不用改，也没有新的导出。
- SDK 1.2.3（用户等级，[USER_LEVEL_DESIGN.md](USER_LEVEL_DESIGN.md) 第 9.4 节）：`<HmReviews>` 每条评价的名字后面多一个平台的 Lv 徽章（“Lv5”，颜色按等级，是平台定的，不跟配色方案走）；平台的等级总开关没打开、或者写评价的顾客在隐私设置里关了“别人能看到我的等级”时不显示，版面和以前一样。模板不用改；`GET /stores/{slug}/reviews` 的每条评价多一个可选的 `lv`（没有或 0 就是不显示）。
- SDK 1.2.4（商家拼单，[MERCHANT_GROUP_ORDER_DESIGN.md](MERCHANT_GROUP_ORDER_DESIGN.md) SJ17、SJ18）：顾客从拼单页点“我也要”进店铺页（网址带 `?run=拼单码`）时，`<HmPage>` 顶上多一条“拼单 · 时间地点 · 几点截单（还剩多久）”的提示条（同一个位置，高度算进 `--hm-top`），右边“拼单页”回去；页面只列这个拼单卖的商品，卖完份数的点不了；`<HmCartBar>` 空的时候写“每人配送费 · 起送”，截单后按钮写“已截单”，结算去这个拼单的结算页。不在拼单里时，店铺有在店铺页显示的拼单，`<HmPage>` 顶上列一行一个（最多 3 个，不吸顶），点了进拼单页。模板不用改，也没有新的导出。
- SDK 1.2.5（活动召集，[MEETUP_DESIGN.md](MEETUP_DESIGN.md) 第 9 节；1.2.3 是用户等级，1.2.4 是商家拼单）：`<HmFeed>` 第一页顶上多一栏“近期活动”：这个品牌自己办的、公开的、还没结束的活动（最多 6 个，按开始时间），横着滑，点了进活动页；没有就不出这一栏。接口 `GET /api/stores/:slug/posts` 第一页（`offset=0`）多一个 `meetups`。模板不用改，也没有新的导出。
- SDK 1.2.6（提速，[PERFORMANCE_DESIGN.md](PERFORMANCE_DESIGN.md) P11）：`<HmImg>` 放到页面上以后自己量一下显示多宽，小图够清楚时浏览器就下载宽 320 的那份（省约三分之二流量），不够清楚照旧下载原图；写了 `eager` 的那张不等量，马上下载原图。`<HmMedia>` 轮播只先下载第一张，后面的快轮到或者手指碰到时才下载。模板不用改，也没有新的导出。经典模板跟着出 1.0.4（商品列表用小图）。
- SDK 1.3（代码审查 d70f746 第 8 批，经典、大图橱窗、超市货架、夜宵、速点、品牌故事都跟着出了修订版）。**新加的**：`useTopBar()`，顶上那条平台提示条的高度（像素，和 `--hm-top` 是同一个数，会变），给在代码里算位置的地方用，比如“滚到哪个分类亮哪个”的 `rootMargin` 要加上它、它变了就重建。**修的**：平台自己的弹层（商品详情、选规格、购物篮、活动、举报、轻提示）放进一个真正的子组件，画的时候出错不再算成模板坏了（1.2 时只挡住了一部分）；`<HmCartBar place="side">` 在 `look="brand"` 下是白底（原来跟着配色方案的 `surface`，深色方案上看不清），最大高度减去 `--hm-top`；活动弹层的提示行、关闭按钮和活动标签跟配色方案走；在商家拼单里点东西，拼单还没读到时按钮写“加载中”，不再写“已截单”，没读到会自己再读；在群里的拼单点东西，按钮只看这张拼单收不收，店铺暂停接单也写“加进拼单”；`useCart()` 在群里的拼单里，自己的商品全去掉时 `canCheckout` 是 `true`（点了就把自己的取出来），拼单截止时 `blockReason` 有原因。
- SDK 1.4（关注功能，[FOLLOW_DESIGN.md](FOLLOW_DESIGN.md) GS3、GS50、GS53）。**新加的**：`useCustomer().followers`（这家店有多少粉丝，连锁品牌是各分店加起来；没登录也有）。**改的叫法**：“收藏”改叫“关注”，`favorite`、`toggleFavorite()` 名字和用法不变，关注以后这家店的新动态出现在顾客广场的“关注”里；经典模板那颗星的说明跟着平台文案改了，大图橱窗出 1.0.3 改自己的那一句。`<HmFeed>` 第一页顶上多一行数字“粉丝 · 动态 · 获赞”（接口 `GET /api/stores/:slug/posts` 第一页多一个 `numbers`）。模板不用改；想写“1,280 粉丝”的用 `followers`，`theme.json` 的 `sdk` 写 `^1.3`。
- SDK 1.5（代码审查 bea0966 第 10 批，大图橱窗、超市货架、夜宵、速点、品牌故事都跟着出了修订版）。**新加的**：`useSight(top, share)`，算“滚到哪个分类亮哪个”的 `rootMargin`，屏幕矮时至少留 60 像素；这几套模板原来自己拿 `useTopBar()` 拼的那一句换成它。`useTopBar()` 照旧。
- SDK 1.5.1（修问题，代码审查 1184f67 第 8 批）：`useSight()` 在比顶上的栏加 60 像素还矮的窗口里（手机横过来、键盘弹着），顶上让出位置，那条带子还是 60 像素高；原来高度变成 0，滚动时哪个分类都不亮。模板不用改。
- SDK 1.6（客户端下单的开关，[MERCHANT_FEATURES_DESIGN.md](MERCHANT_FEATURES_DESIGN.md) 第 22.4 节）。**新加的**：`useStore().lookOnly`，商家关了“客户端下单”，顾客只能看商品。这时 `<HmAdd>` 什么都不画，`<HmCartBar>` 底部不画、旁边（`place="side"`）改成“本店不接网上下单”和店铺电话，`<HmStatusBar>` 写提示，`useCart().add()` 只弹一句提示。用 `<HmAdd>` 的模板不用改；自己画加号或直接调 `useCart().add()` 的看 `lookOnly` 藏起来：经典的商品行（1.0.7）、速点的“常点”（1.0.6）。
- SDK 1.7（服务店的店铺页改版，[SERVICE_STORE_STYLE_DESIGN.md](SERVICE_STORE_STYLE_DESIGN.md)）。**新加的**：`useBooking()`、`<HmBookingBar>`、`<HmBookingSoon>`、`<HmPhotos>`，`<HmBooking>` 多了 `query` 和 `reviews`。**变的**：`<HmBooking>` 里面换成项目卡片（同一个项目的几个时长合成一张）、项目详情和技师详情，选了的东西改由 `<HmBookingBar>` 显示，所以写了 `service` 的模板两个都要放；它的各段之间留了空，模板给页面底色就行。只卖商品的模板不用改。经典 1.1.0。
- SDK 1.8（服务店电脑上的“预约”卡片，[SERVICE_STORE_STYLE_DESIGN.md](SERVICE_STORE_STYLE_DESIGN.md) FD18）。**变的**：`<HmBookingBar place="side">` 里面能选技师、日期和时间，显示后端算好的总价，按钮从“选时间”改成“去确认”；没选够也能按，会说还差什么。**新加的**：CSS 变量 `--hm-side`，这张卡片现在多高（像素，没有卡片时没有这个变量）。卡片可能比屏幕高，所以旁边这一栏不要写死 `max-height` 再自己滚动，照经典写 `top: min(12px + var(--hm-top, 0px), 100vh - 12px - var(--hm-side, 0px))`：先跟着页面往上走，底部的按钮露出来就停住。没用 `place="side"` 的模板不用改。经典 1.1.1。
- SDK 1.9（各行业先看什么，[SERVICE_STORE_STYLE_DESIGN.md](SERVICE_STORE_STYLE_DESIGN.md) FD20–FD23）。**新加的**：`useBooking()` 的 `tab`、`timed`、`chosenFee`、`area`、`homeFee`。**变的**：`<HmBooking>` 里课表按天切，按时间收费的场地写出价钱和现在空几张，理发、美甲的人卡上写他做主要项目多少钱；只上门的店，`<HmBookingSoon>` 画“上门到哪里”。店铺头自己写地址的模板，只上门的店地址是空的，用 `area` 和 `homeFee` 补上；标签写死“项目”的改用 `tab`。不改也能用。经典 1.1.2。
- SDK 1.10（电脑端页面宽度统一，[PAGE_WIDTH.md](PAGE_WIDTH.md)，7 套外卖模板都跟着出了修订版）。**新加的**：CSS 变量 `--hm-page-w`，电脑上内容的宽度，见第 6.3 节。**跟着变的**：加单横条、“去结算”提示条里的字和页面对齐。点单平板的模板是整屏的，不用它。
- 要删或改意思：先在 SDK 里标“将废弃”（检查时出黄色提示），这份文档写清楚换成什么，**留 6 个月**，再在下一个主版本删。
- **模板的版本号（MB14，`make theme-check` 查）**：文件夹里改了什么都要升版本号：修问题升修订号（1.0.0 → 1.0.1），加设置、加区块（新区块默认关）升次版本号（1.0 → 1.1）；删设置、删下拉选项、删区块、删配色方案（店主可能存过）是主版本。只改 `README.md` 不用升；它第一行写的版本号要和 `theme.json` 一样（MB1 查，#900）。
- **平台自带的模板不在原文件夹里出主版本**：部署包里每套模板只有一份代码，已经在用的店会马上换成新代码、存的设置对不上。要出主版本就另起一套新的 key（比如 `night2`），旧的留着，店主在市场里自己换（[STORE_THEME_DESIGN.md](STORE_THEME_DESIGN.md) 第 17.11 节）。`theme.json` 的 `migrate`（旧设置怎么搬）现在平台不会搬，留空 `{}`。
