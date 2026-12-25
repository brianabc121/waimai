# 点餐页和商城 SEO 方案 v0.1

> **状态（2026-12-17 整理）：已落实** · PR #223、#224、#227、#228、#230、#233 · 全部文档见[总目录](README.md)。正文是当时写的，和这一格不一样的地方以这一格为准。
>
> 后来改过：
> - 代码审查 21f1e0c 第 7 批（2026-12-23，PR #622）：平台自己的账号或商城主站被搜索引擎回 401、403（凭证没配好）算“下次再问”，不再把等着通知的改动全部跳过（店铺自有域名被拒照旧只算那个域名的）；给搜索引擎看的页面和结构化数据里店铺电话带分机；巡检认出来的自有域名被平台保存一次以后照样巡检（原来变成“手工启用”不再看）
> - 活动召集（2026-12-24，PR #681）：活动页 `/events/<码>` 出首屏和 schema.org `Event`，城市页 `/events/<国家>/<城市>`，站点地图 `/sitemap-events.xml`；私人地点、只给链接、要同意的活动 `noindex`；活动帖的帖子页 `/p/<号>` 不再收录，收录的是活动页（[MEETUP_DESIGN.md](MEETUP_DESIGN.md) 第 20.5 节）
> - 黄页（2026-12-25，PR #761）：一条黄页 `/directory/<码>` 出首屏和 schema.org `LocalBusiness` 的子类（个人服务是 `Service`，不放电话），城市页 `/directory/<国家>/<城市>`、城市分类页 `/directory/<国家>/<城市>/<小类>`，站点地图 `/sitemap-directory.xml`；未认领、先审中、挂黄条的 `noindex`；店铺页和门店的黄页互相链接（[YELLOW_PAGES_DESIGN.md](YELLOW_PAGES_DESIGN.md) 第 22.6 节）
> - 关注（2026-12-26，PR #796）：`/plaza/following`、`/plaza/following/list`、`/u/<编号>/follows` 进了第 9.2 节“不给收录”的清单（`privatePage`、robots.txt、`deploy/nginx.conf`）；个人主页的 `ProfilePage` 里 `interactionStatistic` 写粉丝数和获赞、`agentInteractionStatistic` 写发了几条和关注了几个（原来“发了几条”写在前一个里）；店铺自己地址上的页面多粉丝数（[FOLLOW_DESIGN.md](FOLLOW_DESIGN.md) 第 23.8 节）
> - 广场“房屋”（2026-12-25，PR #H3B）：房源页 `/homes/<码>` 出首屏和 schema.org `RealEstateListing`，楼盘页 `/homes/b/<码>`，城市页 `/homes/<rent|sale|biz>/<国家>/<城市>(/<户型>)`（3 套起收录，户型页 2 套起），站点地图 `/sitemap-homes.xml`；租出卖掉过期的、发布人关了搜索的 `noindex`；发布页和求租求购不收录；房产中介门店的店铺页和只招人的一样收录、不进城市的店铺列表（[HOMES_DESIGN.md](HOMES_DESIGN.md) 第 23.9 节）
>
> 还没做：上线后要设 PUBLIC_BASE_URL、填 Search Console 验证码

> 2026-11-30。brian 要求：给商家点餐页面和商城设计一套 SEO（搜索引擎优化）方案，先调研业内做法，再写方案。
> 这份文档只写方案，不改代码。第 19 节是要 brian 定的问题，每个都标了推荐。不涉及金额计算（第 7.3 节说明了价格怎么只读不算）。

## 0. 先说结论

1. **现在 Google 基本收录不到我们的店铺。** 生产环境的 Nginx 把 Googlebot、Bingbot、Applebot 当成“聊天软件读链接”，回给它们一个只有店名和一个链接的空壳页（`deploy/nginx.conf` 里的 `$link_reader`，原本是给 WhatsApp、LINE 做分享卡片的）。其他页面给爬虫的是一个空的 `index.html`，标题都是“外卖点餐”，内容要等 575 KB 的脚本跑完再请求接口才出来。`robots.txt`、`sitemap.xml` 都不存在，访问它们会拿到首页 HTML。
2. **核心改法：每个公开页面由服务器直接出一份带真实内容的 HTML**（标题、描述、店铺信息、菜单和价格、结构化数据都在里面），人和爬虫拿到同一份，脚本加载完后照旧由现在的 Vue 页面接管。不用重写前端，不用按爬虫区别对待。
3. **一家店（一个品牌）只认一个网址**：有自有域名用自有域名，没有就用店铺号网址（`10002.example.com`），商城里的店铺页指向它。这和 ORDER_TYPES_DESIGN 第 5.2 节已定的一致，只是补上自有域名。
4. **语言要有自己的网址**：公开页面加语言前缀（`/en/`、`/th/`），配 `hreflang`。这一条要推翻多语言方案 I18N_DESIGN Q7 当时定的“不带语言”，当时 SEO 不是目标。
5. **商城补上搜索引擎能走通的入口**：按城市（复用广场的城市）和“城市 × 分类”出落地页，满 3 家开放的店才让收录。现在的商城首页要定位才有店，爬虫进来是死路。
6. **二手闲置、附近广场、招聘也让 Google 收录**（brian 2026-11-30 20:49、20:56 补充的要求）：按城市出二手、广场、招聘的频道页（招聘再按岗位分），每件闲置、每条动态、每个职位都有能被抓取的网址和结构化数据，职位进 Google 的招聘搜索。只收录审核通过的内容，只出已经公开的信息（二手只到区名），顾客可以在隐私设置里关掉“让搜索引擎显示我发的内容”（第 8.5–8.9 节）。
7. **本地搜索靠 Google 商家资料**：顾客搜“附近的中餐”主要看地图结果。我们在商家后台引导店主把 Google 商家资料的“在线点餐”按钮指向自己的点餐页（Google 允许商家加自定义点餐链接）。
8. 分五批做（第 16 节）。第一批是急修：把爬虫从空壳页里放出来、补 robots 和 sitemap、补 404，改动小、见效快。

效果图在 [docs/mockups/seo-screens/](mockups/seo-screens/)（原型 [docs/mockups/seo-prototype/index.html](mockups/seo-prototype/index.html)），搜索结果的样子是示意，搜索引擎实际怎么显示由它决定：

| 图 | 内容 |
|---|---|
| [01-search-store.png](mockups/seo-screens/01-search-store.png) | 顾客搜店名：现在和改后的搜索结果 |
| [02-search-community.png](mockups/seo-screens/02-search-community.png) | 二手闲置、附近广场被收录后的搜索结果 |
| [03-crawler-html.png](mockups/seo-screens/03-crawler-html.png) | 爬虫请求店铺页拿到的 HTML：现在和改后 |
| [04-city-page.png](mockups/seo-screens/04-city-page.png) | 新的城市 × 分类页（手机） |
| [05-privacy-switch.png](mockups/seo-screens/05-privacy-switch.png) | 顾客隐私设置里新加的“让搜索引擎显示我发的内容” |
| [06-merchant-seo.png](mockups/seo-screens/06-merchant-seo.png) | 商家后台“店铺链接 → 搜索引擎” |
| [07-admin-seo.png](mockups/seo-screens/07-admin-seo.png) | 平台后台“系统 → 搜索引擎” |
| [08-search-jobs.png](mockups/seo-screens/08-search-jobs.png) | 招聘被收录后：Google 招聘结果和招聘城市页的搜索结果 |

## 1. 范围

| 在范围 | 说明 |
|---|---|
| 店铺专属页面（每个品牌一个） | `10002.example.com/`、商家自有域名；含优惠活动页 `/offers` |
| 商城里的店铺页 | `order.example.com/mall/s/<slug>`，老链接 `/s/<slug>` |
| 商城首页和新的城市页、分类页 | `order.example.com/` 和第 8 节的新网址 |
| 商城的其他公开页 | 二手闲置 `/market`、附近广场 `/plaza` 和动态 `/p/:id`、招聘 `/jobs` 和职位 `/jobs/:id`、个人主页 `/u/:handle` |
| 本地搜索 | Google 商家资料、Apple 商家、Bing 地点的引导 |
| 分享预览 | 已有的 Open Graph（第 11 节），并入新的首屏 HTML |

不在范围：企业官网 `site/`（已经是静态页，SEO 在 WEBSITE_DESIGN 第 7.3 节做过了）；任何金额计算；付费广告。

“app 商城”：顾客端现在没有原生 App，顾客用的是网页（可以加到桌面的 PWA），所以商城的 SEO 就是网页商城的 SEO。原生 App 只有员工工作台。以后如果出顾客 App，再加 App Links / Universal Links，让搜索结果直接在 App 里打开（第 18 节）。

## 2. 现状体检

2026-11-30 对着 main（`b2185b9`）查的。

| # | 问题 | 证据 | 影响 | 严重 |
|---|---|---|---|---|
| A1 | Googlebot、Bingbot、Applebot 被当成聊天软件，只拿到空壳页 | `deploy/nginx.conf` 的 `map $http_user_agent $link_reader` 列了 `googlebot|bingbot|applebot`；命中后 `rewrite ^ /__link_preview`，返回 `LinkPreview.Page()`：一个 `<title>`、几条 meta、一个 `<a>`，没有菜单、地址、营业时间 | 店铺页在 Google 里几乎没有内容，排不上；Google 也看不到页面真正的样子 | 高 |
| A2 | 所有页面的 HTML 都一样、是空的 | `web/index.html` 标题固定“外卖点餐”，`<div id="app"></div>` 是空的；内容要等脚本 | 不跑脚本的爬虫（ChatGPT、Claude、Perplexity 的爬虫，Facebook 等）什么都看不到；Google 要排队渲染，慢而且不稳 | 高 |
| A3 | 店铺页要下载很多脚本才出内容 | 本地 `vite build`：店铺页首屏要 30 个脚本文件、575 KB（gzip 后 232 KB），之后串行请求 `/api/v1/site` → 店铺接口 → 图片 | 手机网络下首屏慢，影响 Core Web Vitals | 中 |
| A4 | 没有 `robots.txt` 和 `sitemap.xml` | `web/public/` 里没有；Nginx `try_files $uri /index.html` 把它们答成首页 HTML（200） | 搜索引擎找不到店铺清单；专属页面和自有域名同样没有 | 高 |
| A5 | 商城首页对爬虫是死路 | 商城要定位或选地址才列店（MALL_DESIGN 第 4 节）；城市、分类是按钮不是链接 | 爬虫从首页走不到任何一家店 | 高 |
| A6 | 不存在、已删除的店返回 200 | 前端路由兜底，服务器一律回 `index.html` | “软 404”，错误页可能被收录 | 中 |
| A7 | 规范网址（canonical）信号互相打架 | `StoreView.vue` 用脚本把商城店铺页的 canonical 指向专属页面；而爬虫拿到的空壳页里 canonical 指向商城网址本身；自有域名没算进去 | 搜索引擎不知道以哪个为准 | 中 |
| A8 | 同一个网址按 cookie 和浏览器语言显示不同语言 | `index.html` 内联脚本：`?lang` → cookie → 浏览器 → 英文；I18N_DESIGN Q7 定了不带语言网址 | 爬虫通常不带语言，只能看到英文版；12 种语言里 11 种搜不到 | 中 |
| A9 | 没有结构化数据 | 全仓库没有 `application/ld+json`（官网 `site/` 除外） | 搜索引擎和 AI 读不出“这是一家餐厅、在哪、几点开、卖什么、多少钱” | 中 |
| A10 | 平台后台能改店铺 slug，改了没有跳转 | `internal/app/admin.go` 更新 `branches.slug` | 老网址变 404，外链作废 | 低 |
| A11 | 老链接 `/s/<slug>` 只在前端跳转 | `router.ts` 的 `oldStoreLink` | 搜索引擎看到的是 200 而不是 301 | 低 |

做得好的、要保留的：店铺卡片是 `<router-link>`（真正的 `<a href>`，爬虫能跟）；分享卡片（Open Graph）已经有，按店铺、商品出图和价格；店铺号网址、自有域名、证书都已经通了；图片走对象存储和 CDN。

## 3. 业内做法调研

来源列在第 20 节。官方文档的说法直接写；来自媒体、厂商或第三方的标出来。

### 3.1 外卖平台怎么做

- **城市页 + 分类页 + 店铺页三层。** 外卖平台和点评网站普遍用模板批量生成“城市”“城市 × 菜系”这类落地页，再链到店铺页。DoorDash 给商家的博客把关键词公式直接写成“菜系或菜品 + 城市或街区”。分析文章提到 DoorDash 的 `/cuisine/chinese-near-me/`、Uber Eats 的 `/near-me/chinese` 这类页面排在前几位（第三方分析）。
- **网址带可读的店名。** foodpanda 店铺页是 `/restaurant/<编号>/<店名>`，城市页 `/city/<城市>`；Zomato 是 `/<城市>/<店名>-<地区>`；Uber Eats 是 `/store/<店名>/<编号>`，老网址会跳到这个标准网址（都来自第三方抓取工具和分析文章，不是官方说明）。
- **风险：批量页面不能只换个城市名。** 第三方指南提醒，只把城市名换掉的模板页会被当作“门页（doorway）”；Google 的垃圾内容政策也把“为了排名批量生成、对用户没帮助的页面”列为违规（scaled content abuse）。所以城市页要有真实的店铺列表，店太少的城市不让收录。

### 3.2 给餐厅建站的 SaaS 怎么做

- Owner.com、ChowNow、Toast 这类给餐厅做自有点餐网站的服务，卖点之一就是“顾客搜你的店名能直接找到你自己的点餐页，而不是外卖平台”（厂商自己的说法，没有独立数据）。这和我们“店铺专属页面”的定位一样。
- **Google 商家资料可以挂自己的点餐链接。** Google 官方帮助：餐厅可以在商家资料的“在线点餐”里加自定义链接，还可以设成首选；有的国家显示成“在线点餐”按钮，有的显示成单独的“下单”链接。
- 平台级的做法是申请 Google 的 Ordering Redirect 合作伙伴，每天上传店铺和点餐链接的数据，Google 在“在线点餐”按钮里把合作伙伴都列出来（官方文档）。这要先有一定规模的店铺，适合以后再做。

### 3.3 Google 官方对单页应用（我们这种 Vue 前端）的说法

- **动态渲染（只给爬虫看渲染好的页面）是权宜之计，不推荐长期用**，推荐服务端渲染、静态渲染或水合（hydration）。只要内容一样，动态渲染不算作弊（cloaking）。
- **单页应用的软 404**：前端路由处理错误时常常回 200，错误页会被收录。办法是服务器回真正的 404，或者给错误页加 `noindex`。
- **多语言**：每种语言要有自己的网址，用 `hreflang` 互相标出来；网址参数（`?lang=xx`）这种结构官方列为“不推荐”，子目录（`/en/`）好维护。
- **站点名称**：搜索结果里显示的网站名可以按子域名分别设置（`WebSite` 结构化数据放在子域名首页）。所以店铺号网址可以显示店名，而不是“河马点餐”。
- **自己网站上的自家评价不显示星级**：2019 年起，商家（LocalBusiness、Restaurant 也算）在自己网站上标的评价和评分，Google 不再显示成星星；像 Yelp 这种评别人的点评网站不受影响。不会因此受罚，只是不显示。
- **2025 年 Google 精简了一批富结果**（课程、事实核查、估算薪资等），说明只影响外观、不影响排名；我们要用的 LocalBusiness、Breadcrumb、JobPosting 不在其中。
- **职位（JobPosting）**：结构化数据可以让职位进 Google 的招聘搜索；过期职位要及时下（`validThrough` 写过去的日期、返回 404/410 或去掉标记），不及时可能被人工处罚；官方推荐用 Indexing API 通知上架和下架。
- **机器翻译**：Google 2025 年说明，AI 翻译的内容本身不算垃圾内容；问题在于批量生成、对用户没有价值的页面。所以多语言页要有真实内容，不要为了占位开一堆空语言页。

### 3.4 AI 搜索

- **主流 AI 爬虫不执行脚本。** Vercel 2024 年底的抓取数据：OpenAI（GPTBot、OAI-SearchBot）、Anthropic（ClaudeBot）、Meta、字节的爬虫都不渲染 JavaScript，会下载脚本但不运行；Google 的 Gemini 走 Googlebot 能渲染。Search Engine Land 的测试结论相同（Bingbot、PerplexityBot 也读不到只靠脚本出的内容）。
- **Bing 很重要**：Bing 官方说 sitemap 的 `lastmod` 是它决定重抓哪些页的关键信号，配合 IndexNow 可以几秒内通知更新；Microsoft Copilot 用 Bing 的索引；ChatGPT 搜索和 Bing 的关系是第三方推测，OpenAI 没有官方说明。Google 不支持 IndexNow。

### 3.5 美团、大众点评、Grab

- 没查到美团、大众点评店铺页和城市频道 SEO 的官方或技术博客说明；国内主要是百度和 App/小程序生态。我们的顾客是海外华人和当地人，主要用 Google，所以**不做百度专项**。
- 没查到 Grab 网页版店铺页的结构说明。

### 3.6 对我们最有用的几条

1. 服务器直接出带内容的 HTML，比任何其他优化都重要（Google 收得快，AI 和社交软件也看得到）。
2. 一家店一个网址，其他网址用 canonical 或 301 指过去。
3. 语言放进网址（子目录），`hreflang` 互指。
4. 城市页、城市 × 分类页是商城的主要流量入口，但要有门槛。
5. 结构化数据：Restaurant（含地址、营业时间、菜单和价格）、面包屑、职位。
6. 本地搜索的大头在 Google 商家资料，我们要做的是让店主把点餐按钮指到自己的页面。
7. sitemap 带准确的 `lastmod`，再加 IndexNow，覆盖 Bing 和 AI 搜索。
8. 不搞只给爬虫看的版本。

## 4. 总体思路

```
                         同一个网址，人和爬虫拿到同一份 HTML
浏览器 / Googlebot / AI 爬虫 / WhatsApp
        │
        ▼
  Nginx ── 公开页面（店铺、商城、城市页、职位…）──▶ Go 后端出整页 HTML ──┐
        │                                            （首屏内容 + 标题 + 结构化数据 + 分享卡片）
        │                                                                 │ 后端出错时
        └── 其他页面（结算、我的、后台…）──▶ 现在的 index.html ◀──────────┘ 退回现在的空页面
                                                     │
                                                     ▼
                                    脚本加载完，Vue 页面整块接管（和现在一样）
```

- 首屏 HTML 是给人看的真实内容（店名、地址、营业时间、菜单和价格），只是样式简单；脚本到了以后换成完整的点餐页面。
- 不按 User-Agent 区分人和爬虫。现在 `$link_reader` 那套特殊处理合并进来后删掉（第 6.4 节）。
- 前端组件不用改成服务端渲染（那是 Nuxt 级别的重写，第 6.1 节比较过）。

## 5. 网址和收录规则

### 5.1 每种页面收不收录

| 页面 | 网址 | 收录 | 规范网址（canonical） | 说明 |
|---|---|---|---|---|
| 店铺专属页面（每个品牌） | `https://10002.example.com/` 或自有域名 | **收录（主力）** | 自己（有自有域名时指向自有域名，见 5.2） | 店铺搜索的落地页 |
| 店铺优惠活动页 | `…/offers` | 不收录（`noindex, follow`） | — | 内容随活动变、要登录领，单独收录意义不大 |
| 商城里的店铺页 | `order.example.com/mall/s/<slug>` | 不单独收录 | 指向专属页面 | 和专属页面内容一样，避免抢排名 |
| 商品分享链接 | `…/?item=123`、`/mall/s/<slug>?item=123` | 不单独收录 | 店铺页（不带参数） | 分享卡片照样显示商品图和价格 |
| 老链接 | `order.example.com/s/<slug>` | — | — | 服务器 301 到专属页面（现在是前端跳） |
| 商城首页 | `order.example.com/` | **收录** | 自己 | 首屏给城市入口和频道入口 |
| 城市页（新） | `order.example.com/mall/ph/metro-manila` | 满 3 家开放的店才收录 | 自己 | 第 8 节 |
| 城市 × 分类页（新） | `order.example.com/mall/ph/metro-manila/chinese` | 满 3 家才收录 | 自己 | 第 8 节 |
| 店铺发的动态 | `/p/:id` | **收录** | 自己 | 商家自己写的内容，新鲜，链回店铺 |
| 顾客发的动态 | `/p/:id` | **收录**（审核通过、没被折叠、发的人没关“搜索引擎”开关） | 自己 | 第 8.7 节 |
| 附近广场（按城市） | `/plaza/ph/metro-manila`（新） | **收录**（城市开放才有） | 自己 | 第 8.7 节；现在的 `/plaza` 跳到所在城市 |
| 个人主页 | `/u/:handle` | 主页设成“所有人”、开关开着、至少 3 条公开动态才收录 | 自己 | 第 8.8 节 |
| 招聘频道（按城市、按岗位） | `/jobs`、`/jobs/ph/metro-manila`、`/jobs/ph/metro-manila/cook`（新） | **收录**（满 3 个在招职位才收录） | 自己 | 第 8.9 节 |
| 职位 | `/jobs/:id` | **收录**，带 JobPosting，进 Google 招聘搜索 | 商城的 `/jobs/:id`（在店铺专属网站上打开也指向它） | 第 7.6、8.9 节 |
| 二手频道（按城市、按分类） | `/market`、`/market/ph/metro-manila`、`/market/ph/metro-manila/furniture`（新） | **收录**（满 5 件在卖的才收录） | 自己 | 第 8.6 节 |
| 二手闲置 | `/market/:id` | **收录**（审核通过、在卖或已预订） | 自己 | 第 8.6 节；卖掉、过期按 5.4 处理 |
| 结算、订单、加单、我的、登录、聊天、扫码点餐、排队、叫号屏、商家后台、平台后台、员工工作台 | `/checkout`、`/o/`、`/t/`、`/q/`、`/me`、`/login`、`/chat`、`/merchant`、`/admin`、`/work`… | 不收录，`robots.txt` 禁止抓取 | — | 私密或无意义；订单、桌台、排队链接里带令牌，绝不能被抓 |

### 5.2 一家店以哪个网址为准（Q1）

规则：**自有域名（已生效）> 店铺号网址 > 不收录**。

- 商城店铺页、店铺号网址（有自有域名时）的 `<link rel="canonical">` 都指向这个“为准的网址”，写在服务器出的 HTML 里，不再靠脚本加。
- 有自有域名时，店铺号网址**不做 301 跳转**，只用 canonical。原因：顾客在店铺号网址登录过、下过单，跳到另一个域名要重新登录，订单链接也在原网址下（ORDER_TYPES_DESIGN 第 5.2 节）。
- 平台还没配“店铺网址的主域名”（`STORE_SITE_DOMAIN` 为空）时，没有专属页面，商城店铺页就是为准的网址。
- 一店多品牌：每个品牌是一家独立的“店”，各自一个网址、各自收录（MULTI_BRAND_DESIGN 已经这样分开了）。
- 为什么不选商城页为准：商家分享出去的、贴在店里的二维码、填在 Google 商家资料和 Facebook 上的都是专属网址，外链都指向它；搜索结果里显示的是店名（第 7.5 节站点名称）而不是平台名，顾客更愿意点。代价是商城页本身不进搜索结果，商城靠城市页和分类页拿流量。

### 5.3 语言网址（Q2）和收录哪些语言（Q3）

**网址**：公开页面（5.1 里收录的那些）加语言前缀，和官网 `site/` 一样：

| 语言 | 前缀 | hreflang |
|---|---|---|
| 简体中文 | `/zh/` | `zh-Hans` |
| 繁体中文 | `/zh-Hant/` | `zh-Hant` |
| 英文 | `/en/` | `en` |
| 泰、越、法、阿拉伯、西、俄、日、缅、高棉 | `/th/` `/vi/` `/fr/` `/ar/` `/es/` `/ru/` `/ja/` `/my/` `/km/` | 同前缀 |

- 例：`10002.example.com/th/`、`order.example.com/en/mall/ph/metro-manila/chinese`、`order.example.com/zh/jobs/88`。
- **不带前缀的网址照旧**，按 cookie 和浏览器自动选语言，作为 `x-default`。顾客分享、二维码、老链接都不用改。
- 带前缀的网址固定显示那种语言，并像现在的 `?lang=` 一样记进 cookie。`?lang=xx` 继续能用（301 到带前缀的网址）。
- 只有公开页面有前缀；从带前缀的页面点进结算、我的等页面时不带前缀，语言靠 cookie 保持。前端加一个 `localePath()`，`storePath()` 等改用它。
- 每个公开页面的 `<head>` 和 sitemap 都列出它所有收录语言的网址（`hreflang`），再加一条 `x-default`。

**每家店收录哪些语言**：

- 店名、公告、简介只翻译成简中、繁中、英文三种（I18N_DESIGN 第 3 批），其他语言看到的是英文店名；菜单是 12 种都自动翻译。
- 推荐：每家店收录 **简中、繁中、英文 + 店铺所在国家的官方语言**（泰国店加泰文、越南加越南文、柬埔寨加高棉文、缅甸加缅文、日本加日文、法国加法文……，在我们 12 种里的才加）。其余语言照样能看，但页面带 `noindex`、不进 `hreflang`。
- 商家在“菜单不翻译的语言”（`menu_langs_off`）里关掉的语言，不收录。
- 商城页（首页、城市页、频道）按城市所在国家同样处理。

### 5.4 状态码

| 情况 | 返回 | 页面 |
|---|---|---|
| 店铺正常、暂停营业、今天休息 | 200，收录 | 照常显示，写“暂停营业”；搜索结果里有店才能接回头客 |
| 店铺“筹备中”（还没点开始营业） | 200，`noindex` | 现在的“即将开业”样子 |
| 平台停用了这个商户 | 200，`noindex` | 现在的样子 |
| 店铺或品牌已删除、品牌停用 | 410 | 现在的“找不到”页，加“去商城看看”链接 |
| slug 不存在 | 404 | 同上 |
| slug 被平台改过 | 301 到新 slug | 新增 `slug_history`，记旧 slug（第 16 节第一批） |
| 城市页店铺不够 3 家 | 200，`noindex, follow` | 照常显示 |
| 城市或分类不存在 | 404 | — |
| 职位招满、关闭、过期、被折叠 | 200，`noindex`，结构化数据去掉 | 照常显示“已结束招聘”和同城类似职位，并用 Indexing API 通知 Google（第 9.4 节） |
| 招聘城市页、岗位页不够 3 个在招职位 | 200，`noindex, follow` | 照常显示 |
| 职位删除 | 410 | — |
| 闲置已售出 | 200，`noindex`，30 天后 410 | 显示“已售出”和同城类似闲置的链接 |
| 闲置过期、卖家下架 | 200，`noindex` | 卖家续期或重新上架后恢复收录 |
| 闲置或动态待审核、被折叠 | 200，`noindex`，不进 sitemap | 现在的样子 |
| 闲置或动态被平台删除、作者删除 | 410，马上通知搜索引擎（9.3） | 现在的“找不到”页 |
| 发的人关了“搜索引擎”开关 | 他的动态、闲置和主页 200，`noindex`，马上从 sitemap 去掉 | 照常显示 |
| 二手城市页、分类页不够 5 件在卖的 | 200，`noindex, follow` | 照常显示 |

### 5.5 网址参数

`?item=`、`?tab=`、`?try=`、`?lang=`、`utm_*`、`fbclid`、`gclid` 这些参数不改变“这是哪一页”，canonical 一律去掉参数。`?try=`（筹备中试单链接）的页面加 `noindex`。

## 6. 首屏 HTML（服务器直接出）

### 6.1 方案比较（Q4）

| 方案 | 怎么做 | 好处 | 坏处 |
|---|---|---|---|
| **A. Go 后端出整页 HTML，Vue 接管（推荐）** | Nginx 把公开页面转给 Go；Go 拿构建好的 `index.html`，在 `<head>` 里放标题、描述、canonical、hreflang、结构化数据、分享卡片，在 `<div id="app">` 里放首屏内容；脚本到了以后 Vue 整块替换 | 人和爬虫同一份，所有爬虫都能读；不改前端组件；首屏更快；Go 已经有现成的数据函数（`StorefrontOf`、`CardViews`、`LinkPreview`）；后端出错退回现在的页面 | 首屏内容的模板要和页面保持同步（店铺、商城、城市、职位、二手、广场、动态、个人主页几种）；首屏样式是简化版，脚本到了会换一次样子 |
| B. 换成 Nuxt / Vue SSR | 前端组件在 Node 上渲染再水合 | 最“正统”，首屏和页面完全一样 | 前端几百个组件大量用 `window`、`localStorage`、定位，要大改；多一个 Node 服务；风险和工期都大 |
| C. 预渲染服务 | 用无头浏览器（自建或 prerender.io 这类付费服务）把页面渲染好，只给爬虫 | 前端不改 | Google 官方说是权宜之计；要按 User-Agent 区分，和现在的空壳问题同一类；多一套浏览器服务或月费；菜单一改缓存就过期 |
| D. 维持单页应用，只修 meta | 脚本里改标题、canonical | 工作量最小 | 不解决 A2：AI 爬虫、Bing、社交软件仍然看不到内容；Google 收得慢 |

### 6.2 推荐做法的细节

- **路由**：Nginx 里一条 `location` 匹配公开页面的路径（店铺、商城首页、城市页、职位、二手、广场、动态、个人主页，带或不带语言前缀；所有专属页面和自有域名的 `/`），`proxy_pass` 到 Go 的 `/__page`，带上原地址（和现在 `/__link_preview` 一样用 `X-Original-URI`）。`proxy_intercept_errors on` 加 `error_page 500 502 503 504 = @spa`：后端出错或超时（超时设 2 秒）时退回现在的静态 `index.html`，顾客照样能点餐。
- **index.html 从哪来**：生产环境 Go 容器里没有前端文件。Go 从 Nginx 内部取 `http://web/index.html`（Docker 内网），按 ETag 缓存 10 秒。这样永远和 Nginx 正在发的那一版一致，前端单独发版也不会对不上。单机演示模式（`STATIC_DIR`）直接读磁盘，就是现在 `indexWithPreview` 的做法。
- **Go 生成两段**：`<head>` 里的标签（第 7 节），`<div id="app">` 里的首屏内容（下表）。首屏内容用 `html/template` 写，所有文字都转义；内联一小段 CSS（几 KB，用顾客端的深红米金配色）让它看起来像个简化的点餐页。
- **Vue 接管**：`main.ts` 现在是等语言包和 `/api/v1/site` 回来才 `mount('#app')`，Vue 挂载时会清空 `#app` 再画，所以首屏内容会被整块换掉，不需要改挂载逻辑。被整块替换的元素不算布局偏移（CLS），但上线前要用 Lighthouse 实测一次。
- **可选优化**：首屏 HTML 里放一段 `<script type="application/json" id="boot">`，带上 `/api/v1/site` 和店铺接口的结果，前端拿到就不用再请求，省两次往返（第五批）。
- **缓存**：Nginx `proxy_cache` 对公开页面缓存 60 秒，缓存键是 host + 网址 + 语言（cookie 里的语言和浏览器语言换算后的值）；带登录 cookie 的请求也只用公开数据出首屏，所以可以共用缓存。店铺改了菜单最多 1 分钟后生效。爬虫一次抓很多页时，数据库压力被缓存挡住。
- **HTTP 头**：`Cache-Control: no-cache`（和现在一样，避免 PR #66 那种旧页面拿旧文件名的问题）；`Content-Language`；`Link: <…>; rel=canonical`（不出 HTML 的页面也能带上规范网址）。

**每种页面的首屏内容**：

| 页面 | 首屏 HTML 里有什么 |
|---|---|
| 店铺页 | `<h1>` 店名（当前语言），所在区和城市，分类，营业时间，外卖/自取，地址和电话，评分（满 5 条），公告，简介；菜单：分类做 `<h2>`，每个商品写名字、价格、一行描述，前 6 张商品图用真 `<img>`（带宽高），其余只写文字；最新 3 条店铺动态的标题和链接；“本店在招”有的话列职位链接；商城里的店铺页多一行面包屑“商城 › 城市 › 店名” |
| 商城首页 | `<h1>`，国家 → 城市的链接（只列开放的城市），每个城市下 6 家店的链接，频道入口（招聘、二手、附近广场） |
| 城市页 | `<h1>`“大马尼拉 外卖和自取”，一段自动生成的介绍（几家店、哪些分类、哪些区），分类链接，店铺列表（店名、区、分类、评分、起送价、营业时间、链接），附近城市链接 |
| 城市 × 分类页 | 同上，只列这个分类的店，再链到同城其他分类 |
| 招聘频道（城市、岗位） | `<h1>`“大马尼拉餐厅招聘 · 厨师”，岗位链接，在招职位列表（职位名、店名、全职/兼职/小时工、工资范围、区名、包吃包住、发布时间、链接），分页链接，同国家其他城市 |
| 职位 | 职位名、店名（链到店铺）、全职/兼职/小时工、工资、工作地点（门店地址）、每周工时、包吃包住、要求的语言、职责和要求、发布日期、截止日期；同城同岗位职位 6 个 |
| 动态（店铺或顾客发的） | 发的人（店名，或顾客昵称和头像）、发布时间、正文、图片、标的店和商品（晒单）、点赞数和评论数；店铺的回复。**顾客评论不放进首屏**，脚本加载后照常显示 |
| 附近广场（城市） | `<h1>`“大马尼拉附近动态”，最新 20 条动态的摘要和链接，热门话题，动态里提到的店的链接 |
| 二手频道（城市、分类） | `<h1>`，分类链接，最新 30 件在卖闲置（标题、价格、成色、区名、第一张图、链接），分页链接 |
| 闲置 | 标题、价格、成色、分类、区名（不出地图和坐标）、前 3 张照片、描述、发布和更新时间、卖家昵称和“好评 n”、交易方式；同城同类闲置 6 件 |
| 个人主页（可收录时） | 昵称、头像、简介、公开的动态列表 |

首屏 HTML 只放已经公开的信息：店铺资料；顾客自己公开发出的动态、昵称、头像；闲置的区名。不放会员、订单、手机号、准确坐标，不放配送范围（MALL_DESIGN 的硬性要求：顾客页面不能出现配送范围）。

### 6.3 和单页应用跳转的关系

在页面里点来点去还是前端路由，不经过服务器，和现在一样。前端路由切换时用脚本更新 `document.title`、canonical、`hreflang`（现在 StoreView 已经在改标题和 canonical，统一成一个 `useHead()` 小工具）。搜索引擎从每个网址进来都会拿到服务器出的版本，所以前端这部分只是给顾客看标题用。

### 6.4 合并现在的分享卡片

- 现在：Nginx 按 User-Agent 把聊天软件和搜索爬虫送到 `/__link_preview`，返回空壳页；单机模式在 `index.html` 里塞分享标签。
- 改后：所有公开页面都由 `/__page` 出完整 HTML，分享标签本来就在里面，**删掉 `$link_reader` 那段 map 和 rewrite**。WhatsApp、LINE、Telegram 读的还是那几个 `og:` 标签，内容不变（第 11 节补几处）。
- 第一批急修时先只把 `googlebot|bingbot|applebot` 从 `$link_reader` 里拿掉（一行），让 Google 至少能自己渲染真页面。

## 7. 标题、描述、结构化数据

### 7.1 标题和描述

规则：标题 60 个字符（中文 30 字）以内，描述 150 字符（中文 75 字）以内；按页面语言出；店名用商家写的名字（`name_tr` 有翻译用翻译）；不堆关键词。

| 页面 | 标题（中文例 / 英文例） | 描述 |
|---|---|---|
| 店铺专属页面 | `好吃党（马卡蒂）- 外卖、自取，在线点餐` / `Hao Chi Dang, Makati – Order Delivery & Pickup Online` | `好吃党在马卡蒂 Legaspi Village，中餐、便当。在线看菜单和价格，外卖和到店自取，每天 10:00–21:00。招牌：红烧牛肉面、卤肉饭、珍珠奶茶。` |
| 商城首页 | `河马点餐 - 附近华人餐厅外卖和自取` / `Hippo Order – Delivery & Pickup from Restaurants Near You` | `在线点附近餐厅的外卖和自取：中餐、快餐、便当、奶茶……` |
| 城市页 | `大马尼拉外卖 - 28 家餐厅在线点餐` / `Food Delivery in Metro Manila – 28 Restaurants` | `大马尼拉 28 家餐厅可以在线点外卖或自取，分布在马卡蒂、帕赛、BGC……中餐 12 家、奶茶 6 家。` |
| 城市 × 分类 | `大马尼拉中餐外卖 - 12 家` / `Chinese Food Delivery in Metro Manila – 12 Restaurants` | 同上，按分类 |
| 职位 | `招聘：服务员 - 好吃党（马卡蒂）` / `Hiring: Waiter – Hao Chi Dang, Makati` | 工资、时间、地点 |
| 招聘频道 | `大马尼拉餐厅招聘厨师 - 12 个职位 · 河马点餐` / `Restaurant Cook Jobs in Metro Manila – 12 Openings` | 工资范围、区、全职兼职 |
| 动态 | 正文前 30 字 + 店名或昵称 + 城市 | 正文前 75 字 |
| 附近广场 | `大马尼拉附近动态 - 美食和店铺新鲜事 · 河马点餐` / `What's New in Metro Manila – Food & Local Stores · Hippo Order` | 最近的动态数、热门话题 |
| 二手频道 | `大马尼拉二手家具 - 46 件在卖 · 河马点餐` / `Used Furniture in Metro Manila – 46 Listings` | 分类、区、价格区间 |
| 闲置 | `九成新宜家三人沙发 ₱1,500 - 马卡蒂 · 河马点餐二手` / `IKEA 3-Seat Sofa, Like New ₱1,500 – Makati` | 成色、描述前 60 字 |

- 专属页面的标题**不带**平台名（是店铺自己的网站）；商城的页面带“河马点餐”。
- “招牌”取最近 30 天卖得最多的 3 个商品（没有销量取菜单前 3 个）。
- 平台后台的“语言适配”页能改这些模板的措辞（12 种语言，模板放进 `systexts`）。
- 商家第一版不能自己改标题和描述（Q13），自动生成的已经包含店名、地区、分类和招牌。

### 7.2 店铺页的结构化数据（JSON-LD）

放在专属页面（为准的网址）上。商城店铺页因为 canonical 指走，不重复放。

```json
{
  "@context": "https://schema.org",
  "@graph": [
    {
      "@type": "WebSite",
      "@id": "https://10002.example.com/#website",
      "url": "https://10002.example.com/",
      "name": "好吃党",
      "alternateName": "Hao Chi Dang",
      "inLanguage": "zh-Hans"
    },
    {
      "@type": ["Restaurant"],
      "@id": "https://10002.example.com/#store",
      "name": "好吃党",
      "alternateName": "Hao Chi Dang",
      "url": "https://10002.example.com/",
      "image": ["https://cdn.example.com/…/cover.jpg", "https://cdn.example.com/…/logo.png"],
      "telephone": "+63 917 000 0000",
      "address": {
        "@type": "PostalAddress",
        "streetAddress": "123 Legaspi St, Legaspi Village",
        "addressLocality": "Makati",
        "addressRegion": "Metro Manila",
        "postalCode": "1229",
        "addressCountry": "PH"
      },
      "geo": { "@type": "GeoCoordinates", "latitude": 14.5547, "longitude": 121.0244 },
      "openingHoursSpecification": [{
        "@type": "OpeningHoursSpecification",
        "dayOfWeek": ["Monday","Tuesday","Wednesday","Thursday","Friday","Saturday","Sunday"],
        "opens": "10:00", "closes": "21:00"
      }],
      "servesCuisine": ["Chinese", "Rice meals"],
      "currenciesAccepted": "PHP",
      "hasMenu": {
        "@type": "Menu",
        "inLanguage": "zh-Hans",
        "hasMenuSection": [{
          "@type": "MenuSection",
          "name": "招牌面",
          "hasMenuItem": [{
            "@type": "MenuItem",
            "name": "红烧牛肉面",
            "description": "慢炖 4 小时牛腱",
            "image": "https://cdn.example.com/…/beef-noodle.jpg",
            "offers": { "@type": "Offer", "price": "280.00", "priceCurrency": "PHP" }
          }]
        }]
      },
      "potentialAction": {
        "@type": "OrderAction",
        "target": {
          "@type": "EntryPoint",
          "urlTemplate": "https://10002.example.com/",
          "actionPlatform": ["https://schema.org/DesktopWebPlatform", "https://schema.org/MobileWebPlatform"]
        },
        "deliveryMethod": ["http://purl.org/goodrelations/v1#DeliveryModeOwnFleet", "http://purl.org/goodrelations/v1#DeliveryModePickUp"]
      },
      "sameAs": ["https://www.facebook.com/…", "https://maps.google.com/?cid=…"]
    }
  ]
}
```

- **类型**：按店主开店时选的经营类型（`business_type`）：快餐 → `FastFoodRestaurant`，正餐 → `Restaurant`，奶茶饮品 → `CafeOrCoffeeShop`，烘焙 → `Bakery`，超市便利店 → `GroceryStore`，其他 → `FoodEstablishment`。
- **菜系**：商城分类（中餐、快餐、便当简餐、饮品、小吃、甜点、轻食）用英文名写进 `servesCuisine`。
- **营业时间**：现在每天只有一段 `open_time`–`close_time`；跨午夜（如 18:00–02:00）按 Google 的说明写成一条，`closes` 小于 `opens`。以后有按星期的营业时间再细分。
- **地址**：用店铺保存位置时存下的国家、省、市、区、邮编（`branches.country_code/province/city/district/postal_code`）和地址文字；没保存位置的店不写 `geo`。
- **菜单**：只写上架、在当前服务方式（外卖或自取）可售的商品；超过 300 个商品只写前 300 个（HTML 太大）。售罄的照写，`offers` 加 `"availability": "https://schema.org/OutOfStock"`。
- **sameAs**：商家在“店铺链接”页填的 Facebook、Instagram、Google 地图链接（第 13.1 节，新加的可选项）。
- **站点名称**：`WebSite` 的 `name` 用店名，搜索结果就显示店名而不是网址。商城（`order.example.com`）的 `WebSite.name` 是“河马点餐”。

### 7.3 价格怎么写（铁规则）

- 结构化数据和首屏 HTML 里的商品价格**只读** `StorefrontOf` 给店铺页的同一份数据（品牌价；有规格的写最低价，前面加“起”，`Offer` 用 `lowPrice` 的 `AggregateOffer`）。
- **不写活动价**：指定商品打折、第二件半价这些活动价现在由前端 `dishPromo.ts` 和后端计价引擎算；SEO 不在服务端另算一份（AGENTS.md：所有算钱的地方只走 `money.go` 和 `pricing.Price`）。首屏 HTML 里活动只写成文字标签（“8 折”“第二件半价”），由 Storefront 数据里已有的活动信息直接显示。
- 平台价（Grab、foodpanda 的价）不出现在任何公开页面。
- 实现这部分的 PR 里写“金额验算”一节，说明只读不算；`make pricing-check` 照常全过。

### 7.4 评价星级

专属页面是店铺自己的网站，按 Google 的规则（3.3）评分不会显示成星星；但 `aggregateRating` 对 Bing 和 AI 搜索理解“这家店口碑如何”有用，且不会受罚。推荐：**满 5 条评价才写 `aggregateRating`**（和商城卡片满 5 条才显示评分的规则一致），不写单条评价原文。

### 7.5 商城页面的结构化数据

- 商城首页：`WebSite`（name “河马点餐”、站内搜索 `SearchAction` 不加，Google 2024 年已停止显示站内搜索框）+ `Organization`（logo、官网主域名作为 `sameAs`）。
- 城市页、分类页：`CollectionPage` + `ItemList`（店铺列表，每项是店铺为准的网址）+ `BreadcrumbList`（商城 › 菲律宾 › 大马尼拉 › 中餐）。
- 商城店铺页：只有 `BreadcrumbList`（它 canonical 指走了，不放 Restaurant）。

### 7.6 职位（JobPosting）

只放在职位详情 `/jobs/:id` 上（Google 规定列表页不放 JobPosting），字段对应现有的 `hire_posts`：

```json
{
  "@context": "https://schema.org",
  "@type": "JobPosting",
  "title": "中餐炒锅师傅",
  "description": "<p>负责炒锅，会做川菜优先……</p><p>要求：会说中文或英文。</p>",
  "datePosted": "2026-11-28",
  "validThrough": "2026-12-28T23:59:59+08:00",
  "employmentType": "FULL_TIME",
  "hiringOrganization": { "@type": "Organization", "name": "好吃党", "sameAs": "https://10002.example.com/", "logo": "https://cdn.example.com/…/logo.png" },
  "jobLocation": { "@type": "Place", "address": { "@type": "PostalAddress", "streetAddress": "123 Legaspi St, Legaspi Village", "addressLocality": "Makati", "addressRegion": "Metro Manila", "postalCode": "1229", "addressCountry": "PH" } },
  "baseSalary": { "@type": "MonetaryAmount", "currency": "PHP", "value": { "@type": "QuantitativeValue", "minValue": 18000, "maxValue": 22000, "unitText": "MONTH" } },
  "workHours": "每周 48 小时",
  "jobBenefits": "包吃、包住",
  "directApply": true
}
```

- `employmentType`：全职 `full` → `FULL_TIME`，兼职 `part` → `PART_TIME`，小时工 `hourly` → `PART_TIME`（工资单位写 `HOUR`）。
- `validThrough` 用职位的到期时间 `expires_at`（每个职位都有）。招满、关闭、过期时去掉结构化数据并 `noindex`（5.4），同时调 Indexing API。不写任何“远期”日期：Google 明确说不知道截止日期就不写，乱写被人工处罚过。
- `baseSalary` 用 `pay_min`–`pay_max` 和 `pay_unit`（时/天/月）。这是店铺写的工资，原样显示，不涉及订单金额。
- 要求的语言（`langs`）、每周工时、包吃包住写进 `description` 和 `workHours`、`jobBenefits`。
- 职位按店铺写的那种语言（`hire_posts.lang`）收录一种，不开多语言网址。
- 规范网址：职位只认商城的 `order.example.com/jobs/:id`。店铺专属网站上“本店在招”点开的职位页 canonical 也指向它，避免同一个职位在 Google 招聘里出现两次。

### 7.7 分享卡片（Open Graph）

每个公开页面都有 `og:title`、`og:description`、`og:image`、`og:url`（为准的网址）、`og:locale`（和备用语言 `og:locale:alternate`）、`og:site_name`、`twitter:card`。内容沿用 `LinkPreview`：店铺用封面图、商品用商品图和价格。补两处：图片走 CDN 的 1200×630 裁剪版本（现在直接用原图，可能太大或比例不对）；`og:locale` 跟页面语言。

## 8. 商城的城市页、分类页，二手闲置、附近广场和招聘（新）

### 8.1 网址

| 页面 | 网址 | 例 |
|---|---|---|
| 国家 | `/mall/<国家码>` | `/mall/ph` |
| 城市 | `/mall/<国家码>/<城市 slug>` | `/mall/ph/metro-manila` |
| 城市 × 分类 | `/mall/<国家码>/<城市 slug>/<分类代码>` | `/mall/ph/metro-manila/chinese` |

- 都可以带语言前缀：`/en/mall/ph/metro-manila/chinese`。
- 国家码是小写 ISO 两个字母；`s` 不是国家码，所以不会和现在的 `/mall/s/<slug>` 撞。
- **城市直接用广场的城市**（FEED_PLAZA_DESIGN 第 10 节：门店位置自动生成城市、平台可以合并成“大马尼拉”、12 种语言起名、满 3 家开放）。给 `plazas` 加一个 `slug` 列（默认用英文名转小写加连字符，平台后台可改，改了旧 slug 301 到新的）。这样“城市”在广场、商城、SEO 三处是一个东西。
- 分类就是商城现有的 7 个分类代码（`chinese`、`fastfood`、`bento`、`drinks`、`snacks`、`dessert`、`light`）。

### 8.2 页面长什么样（效果图 04）

和商城“按城市逛”（MALL_DESIGN 第 4.4 节）一样：列开在这个城市的店，店铺卡显示起送价和所在区，不显示配送费和送达时间；顶部一句“这里列的是开在这个城市的店，能不能送到你家要选了收货地址才知道”。另外：

- 顶部加一段自动生成的介绍（几家店、几个分类、分布在哪些区），按页面语言出。
- 分类横条是真链接（`<a href>`），点了去“城市 × 分类”页，不再只是按钮。
- 页底列同国家其他开放城市的链接。
- 排序：营业中优先，再按评分和月售；分页用真链接 `?page=2`（每页 30 家），第 2 页起 canonical 指向自己、标题加“第 2 页”。
- 顾客选了位置的话，顶部一条提示“按你的位置看能送到的店”，点了回到商城首页。

### 8.3 什么时候收录

- 城市开放（广场规则：满 3 家开放的店，或平台手工开）才出现、才收录；“城市 × 分类”这个分类下满 3 家开放的店才收录，不够的照样能看但 `noindex`，sitemap 里不列。
- “开放的店”= 已开始营业、商城展示没关、平台没下架、没停用。
- 门槛是平台设置，默认 3（Q5）。

### 8.4 商城首页给爬虫的入口

商城首页的首屏 HTML（也是顾客没定位时看到的）列出所有开放城市的链接，每个城市下 6 家店；Vue 接管后照旧按定位显示。商城底部加一行“按城市看”，列开放城市的链接（顾客也用得上）。首屏同样链到每个开放城市的二手频道和附近广场。

### 8.5 二手闲置和附近广场：要守住的几条

brian 2026-11-30 20:49 补充：“二手闲置、附近动态等页面也需要可以让谷歌搜索抓取到”。这两块是顾客发的内容（UGC），收录能带来大量“同城二手沙发”“马尼拉美食”这类搜索流量，但也最容易出隐私和垃圾内容问题。做法：

1. **只收录审核通过的**：闲置和动态的 `status` 是 `published` 才收录；`pending`、`folded`、`removed` 一律 `noindex`、不进 sitemap；被删马上 410 并通知搜索引擎（9.3）。现有的审核、举报、自动折叠（FEED_PLAZA_DESIGN 第 12 节、SECONDHAND_JOBS_DESIGN 的审核）照旧是第一道关。
2. **只出已经公开的信息**：昵称、头像、动态正文和图片本来就公开；闲置只到区名和大约位置（SECONDHAND_JOBS_DESIGN 已定：准确坐标不出服务器），首屏 HTML 和结构化数据里不写坐标、不画地图；卖家手机号、聊天、成交记录都不出现；照片上传时已经去掉了拍摄位置。
3. **顾客能关**：“我的 → 隐私设置”加一个开关“让搜索引擎（如 Google）显示我发的内容”，默认开（Q11，效果图 05）。关掉后他的动态、闲置、个人主页马上 `noindex`、从 sitemap 去掉，并通知搜索引擎重新抓取。设置页写清楚：已经被收录的要等搜索引擎重新抓取才会消失，通常几天到几周。隐私政策同步加一句。
4. **内容太少的不收录**：动态正文不到 10 个字又没有图片的、闲置没有照片的，`noindex`，避免一堆“好吃”“出”这种空页面拖累整个网站。
5. **顾客内容里的链接**加 `rel="ugc nofollow"`（现在内容里的链接本来就会被导流识别拦下，这是第二道）。
6. **未成年人**：发言门槛 16 岁（已有）。

### 8.6 二手闲置

**网址**：

| 页面 | 网址 | 收录条件 |
|---|---|---|
| 二手首页 | `/market` | 收录；首屏列开放城市的二手频道链接 |
| 城市 | `/market/ph/metro-manila` | 城市开放，且满 5 件在卖 |
| 城市 × 分类 | `/market/ph/metro-manila/furniture` | 满 5 件在卖；分类就是现有的 10 个（`furniture`、`appliances`、`phones`、`computers`、`baby`、`clothes`、`books`、`kitchen`、`sports`、`home`） |
| 闲置 | `/market/123` | 8.5 的条件，且在卖（`selling`）或已预订（`reserved`） |

- 城市用 8.1 同一个 `plazas.slug`；闲置本来就记着所在城市（`market_listings.plaza_id`）。
- 闲置只收录卖家写的那种语言（`market_listings` 有语言字段），带那个语言的前缀；别的语言看的是同一份原文，不另开网址，也就不需要 `hreflang`。
- 城市页分页同 8.2（`?page=2`，每页 30 件）。现在 `/market` 的筛选（价格、免费送、可小刀）不进网址收录，只有城市和分类有自己的网址。

**结构化数据**（`/market/:id`）：

```json
{
  "@context": "https://schema.org",
  "@type": "Product",
  "name": "九成新宜家三人沙发",
  "description": "搬家出，用了一年……",
  "image": ["https://cdn.example.com/…/1.jpg"],
  "category": "Furniture",
  "offers": {
    "@type": "Offer",
    "price": "1500.00",
    "priceCurrency": "PHP",
    "itemCondition": "https://schema.org/UsedCondition",
    "availability": "https://schema.org/InStock",
    "areaServed": { "@type": "Place", "name": "Makati, Metro Manila" },
    "seller": { "@type": "Person", "name": "阿明" }
  }
}
```

- 价格就是卖家填的标价，原样显示，不涉及订单金额；“免费送”写 `"price": "0"`。
- 已预订写 `LimitedAvailability`，已售出写 `SoldOut`（同时 `noindex`，见 5.4）。
- 这类页面不能在网上直接付款，所以不追求 Google 购物的“商家商品”展示，只要普通结果里能显示价格和成色。
- 城市页、分类页：`CollectionPage` + `ItemList` + `BreadcrumbList`（二手 › 大马尼拉 › 家具）。

**卖掉和过期**（Q10）：卖掉后页面留 30 天，显示“已售出”和同城类似闲置，`noindex`，30 天后 410；过期或下架的 `noindex`，卖家续期、重新上架后恢复收录。“回国清仓”到了截止日自动按过期处理。

### 8.7 附近广场和动态

**网址**：

| 页面 | 网址 | 收录条件 |
|---|---|---|
| 广场（城市） | `/plaza/ph/metro-manila`（新） | 城市开放 |
| 动态 | `/p/:id`（现有） | 店铺发的：发布了就收录；顾客发的：8.5 的条件 |
| 话题 | `/plaza/ph/metro-manila?topic=…` | 第一版不收录（`noindex, follow`），话题多了以后再看 |

- 现在的 `/plaza` 没有城市网址，城市是页面里选的。加上按城市的网址：`/plaza` 按顾客位置跳到所在城市（和现在一样的判断，FEED_PLAZA_DESIGN 第 10.3 节），切换城市就是换网址。推荐、最新、关注三个标签不进网址收录，首屏 HTML 用“最新”。
- 动态的首屏 HTML：发的人、正文、图片、标的店和商品（晒单时链到那家店为准的网址，这也是给店铺页带来站内链接的主要来源）、点赞和评论数、店铺的回复。顾客之间的评论不进首屏（第 6.2 节），也不进结构化数据，减少别人的内容被动出现在搜索结果里。
- 动态按发的人写的语言收录一种（动态有语言字段），不开 `hreflang`；“查看翻译”是页面里的按钮，不是新网址。

**结构化数据**：动态用 Google 支持的讨论区格式 `DiscussionForumPosting`：

```json
{
  "@context": "https://schema.org",
  "@type": "DiscussionForumPosting",
  "url": "https://order.example.com/p/9876",
  "headline": "好吃党的红烧牛肉面真的绝了",
  "text": "下班路过点了一碗……",
  "image": ["https://cdn.example.com/…/a.jpg"],
  "datePublished": "2026-11-30T19:20:00+08:00",
  "author": { "@type": "Person", "name": "阿明", "url": "https://order.example.com/u/aming" },
  "about": { "@type": "Restaurant", "name": "好吃党", "url": "https://10002.example.com/" },
  "interactionStatistic": [
    { "@type": "InteractionCounter", "interactionType": "https://schema.org/LikeAction", "userInteractionCount": 32 },
    { "@type": "InteractionCounter", "interactionType": "https://schema.org/CommentAction", "userInteractionCount": 5 }
  ]
}
```

- 店铺发的动态，`author` 是 `Organization`（店名、店铺为准的网址）。
- 作者主页不收录时，`author` 不写 `url`。

### 8.8 个人主页

- 收录条件：主页设成“所有人”（FEED_PLAZA_DESIGN 第 9.2 节的三档之一），“搜索引擎”开关开着，至少 3 条可收录的动态。设成“只看最近 30 天”“仅自己”的都 `noindex`。
- 结构化数据：`ProfilePage`（Google 2023 年起支持，用于讨论区和社交内容的作者页），里面是 `Person`（昵称、头像、简介）。
- “吃过的店”默认不公开（已有），公开了也不进首屏 HTML。

### 8.9 招聘

brian 2026-11-30 20:56 补充：招聘页面也要能被 Google 抓到。招聘是最适合 SEO 的一块：Google 搜索里有专门的招聘结果，海外华人找餐厅工作也习惯直接搜“马尼拉 厨师 招聘”。

**网址**：

| 页面 | 网址 | 收录条件 |
|---|---|---|
| 招聘首页 | `/jobs` | 收录；首屏列开放城市的招聘页链接 |
| 城市 | `/jobs/ph/metro-manila` | 城市开放，且满 3 个在招职位 |
| 城市 × 岗位 | `/jobs/ph/metro-manila/cook` | 满 3 个在招职位；岗位就是现有的 10 个（`waiter`、`cashier`、`cook`、`kitchen_help`、`dishwasher`、`packer`、`rider`、`drinks`、`manager`、`other`） |
| 职位 | `/jobs/88` | 审核通过（`published`）且在招（`open`） |

- 城市用 8.1 同一个 `plazas.slug`；现在 `/jobs` 的筛选（全职兼职、最低工资、包吃包住、语言、距离）不进网址收录，只有城市和岗位有自己的网址。
- 城市页、岗位页：`CollectionPage` + `ItemList` + `BreadcrumbList`（招聘 › 大马尼拉 › 厨师），不放 JobPosting。
- 职位页的结构化数据见 7.6；职位上架、改动、招满、关闭、过期、删除都调 Indexing API（9.4），Google 官方推荐招聘用它而不是只靠 sitemap。
- 店铺页“本店在招”是真链接，指向商城的 `/jobs/:id`；职位页的店名链回店铺为准的网址。招聘和店铺互相带站内链接。
- 防假职位：只有审核通过的才收录（SECONDHAND_JOBS_DESIGN 的审核和“门店有真实地址、真实订单”这层认证照旧）；被举报折叠的马上 `noindex` 并通知 Google。
- 求职者的求职名片、投递记录都不公开，不收录（`/me/jobs` 在 robots 里禁止）。

## 9. sitemap、robots、通知搜索引擎

### 9.1 sitemap

每个网址（host）各自一套，由 Go 按 Host 动态生成：

| 网址 | sitemap 内容 |
|---|---|
| `order.example.com/sitemap.xml`（索引） | 指向 `sitemap-mall.xml`（首页、国家、城市、城市 × 分类）、`sitemap-stores.xml`（每家店为准的网址，可以跨域列出，见下）、`sitemap-jobs.xml`（招聘城市页、岗位页和在招职位）、`sitemap-market.xml`（二手城市页、分类页和可收录的闲置）、`sitemap-plaza.xml`（广场城市页、可收录的动态，按月分片）、`sitemap-people.xml`（可收录的个人主页） |
| `10002.example.com/sitemap.xml` | 这家店为准的网址，各收录语言一条，带 `hreflang` |
| 自有域名 `/sitemap.xml` | 同上 |

- 每条带 `lastmod`：店铺页取店铺资料、菜单、价格、营业时间最后一次修改的时间（菜单改动已经在触发翻译任务，同一处记时间）；城市页取城市里店铺的最新变化；闲置取最后一次编辑或改状态的时间；动态取最后一次编辑的时间（评论和点赞不算）；不随便写“今天”（Bing 说准确的 `lastmod` 很关键）。
- 闲置和动态的图片用 sitemap 的 `image:image` 一起列出，方便进图片搜索。
- 每个文件最多 5 万条，超过分片。
- 商城的 `sitemap-stores.xml` 跨域列出店铺号网址：Google 允许在一个已验证网站的 sitemap 里列另一个已验证网站的网址，平台用 Search Console 的“网域资源”（DNS 验证 `example.com`）就同时验证了 `order.` 和所有店铺号子域名。自有域名不在其中，靠它自己 `robots.txt` 里的 sitemap 被发现。

### 9.2 robots.txt

也按 Host 生成：

```
User-agent: *
Disallow: /api/
Disallow: /merchant
Disallow: /admin
Disallow: /kitchen
Disallow: /work
Disallow: /login
Disallow: /signup
Disallow: /account/
Disallow: /me
Disallow: /checkout
Disallow: /mall/s/*/checkout
Disallow: /o/
Disallow: /t/
Disallow: /q/
Disallow: /screen
Disallow: /ipad
Disallow: /chat/
Disallow: /g/
Disallow: /groups/
Disallow: /ticket/
Disallow: /market/new
Disallow: /market/*/edit
Disallow: /plaza/write
Allow: /

Sitemap: https://order.example.com/sitemap.xml
```

- 订单（`/o/`）、扫码点餐（`/t/`）、排队（`/q/`）的网址带令牌，必须禁止抓取；这些页面同时加 `<meta name="robots" content="noindex">`，HTTP 头加 `X-Robots-Tag: noindex` 和 `Referrer-Policy: same-origin`，防止令牌通过外链泄露。
- 不收录但允许抓取的页面（优惠活动页、话题页、待审核或折叠的动态和闲置、不满足条件的个人主页）用 `noindex` 而不是 `Disallow`，这样搜索引擎能看到 `noindex` 并把已有的收录删掉。
- `/assets/` 不能禁（Google 渲染要用）。
- AI 爬虫的规则见 9.5。

### 9.3 Search Console、Bing、IndexNow

- **Google Search Console**：平台在 DNS 加一条 TXT，验证“网域资源” `example.com`，覆盖商城和所有店铺号网址；提交 `order.example.com/sitemap.xml`。平台后台“搜索引擎”页填验证码和查看 sitemap 状态（第 13.2 节）。
- **Bing Webmaster Tools**：从 Search Console 一键导入。
- **IndexNow**：店铺资料、菜单、营业时间改动后（翻译任务已有的“菜单改了”信号），闲置和动态发布、改动、删除、被折叠，顾客关掉“搜索引擎”开关时，worker 合并 5 分钟内的改动，把变了的网址推给 IndexNow（Bing、Yandex、Naver、Seznam 等共用）。密钥文件由 Go 在每个网址下提供（`/<key>.txt`），自有域名也能用。Google 不接 IndexNow，删掉的页面靠 410 和 sitemap 让它重新抓。
- 商家自有域名：商家想看自己网站的搜索数据，可以自己在 Search Console 验证自己的域名；我们不代管。

### 9.4 职位的 Indexing API

职位上架、改动时调 `URL_UPDATED`；招满、关闭、过期、被折叠、删除时调 `URL_DELETED`（worker 做，失败重试）。Indexing API 官方只给职位和直播用，所以只用在职位上。要在平台后台“密钥设置”里填一个 Google 服务账号的 JSON 密钥（和其他外部密钥一样），并在 Search Console 里把这个服务账号加为所有者。没填就只靠 sitemap 和 `lastmod`。

### 9.5 AI 爬虫（Q12）

| 类别 | 例 | 推荐 |
|---|---|---|
| AI 搜索（实时回答时来读页面） | OAI-SearchBot、ChatGPT-User、PerplexityBot、Perplexity-User、Claude-SearchBot、Claude-User | **允许**：顾客问 AI“马卡蒂有什么好吃的中餐外卖”时能推荐到我们的店 |
| AI 训练 | GPTBot、ClaudeBot、Google-Extended、CCBot、Applebot-Extended | **允许**：店铺信息和菜单本来就是公开想让人知道的；平台后台可以一键改成禁止 |
| 其他高频抓取 | — | Nginx 对所有爬虫做限速（每个 IP 每秒几次），不点名封 |

`llms.txt` 不做：没有证据显示主流搜索或 AI 产品在用它（第 18 节）。

## 10. 本地搜索：Google 商家资料等

顾客搜“附近 中餐”“near me”时，Google 先显示地图结果（商家资料），网页结果在下面。这部分排名主要看商家资料本身（类别、距离、评价、照片），我们改不了，但能帮店主做三件事：

1. **把点餐按钮指到自己的页面**：Google 商家资料 → 编辑资料 → 在线点餐 → 添加链接，填店铺为准的网址（我们自动加 `?utm_source=google&utm_medium=gbp` 方便统计），设为首选；“菜单”链接也填同一个网址。
2. **资料一致**：商家资料里的店名、地址、电话、营业时间和我们店铺设置里的一样（NAP 一致）。商家后台的“搜索引擎”卡（第 13.1 节）把我们这边的资料列出来，方便对照着填。
3. **其他平台**：Apple Business Connect（苹果地图）、Bing 地点、Facebook 主页的“开始订单”按钮，都填同一个网址。卡片里给每个平台一个“怎么填”的说明和直达链接。

注意：

- 一店多品牌里的纯外卖品牌，Google 商家资料对同一地址的多个品牌、没有独立门面和招牌的店有限制，开之前先看 Google 的规定；品牌的网页照常能被网页搜索收录，不受影响。
- **平台级合作（以后）**：店铺多了以后，平台可以申请 Google 的 Ordering Redirect 合作伙伴，把所有开放的店和点餐链接每天推给 Google，店主不用自己填，Google 的“在线点餐”按钮里直接出现河马点餐。要求每天上传全量数据、菜单不能有个人信息和用户内容等（第 3.2 节），第一版不做（Q14）。

## 11. 分享预览

已有的分享卡片（CARD_MESSAGE_DESIGN 第 13.5 节）保持，变化都在 6.4 和 7.7：不再靠 User-Agent 判断；补 `og:locale`、`og:site_name`；图片用 1200×630 的 CDN 版本。WhatsApp、LINE、Telegram、Messenger、Zalo、Facebook 分享店铺和商品链接的效果和现在一样或更好。

## 12. 速度（Core Web Vitals）

目标（Google 的“良好”线，按手机 75 分位）：LCP ≤ 2.5 秒、INP ≤ 200 毫秒、CLS ≤ 0.1。

| 做法 | 说明 | 批次 |
|---|---|---|
| 首屏 HTML 先出内容 | 现在要 3 轮往返才有字，改后第一轮就有店名、菜单文字和封面图 | 二 |
| 预加载封面图 | `<link rel="preload" as="image">` 首屏最大那张图，带 `fetchpriority="high"` | 二 |
| 图片尺寸和格式 | 商品图、封面图走 CDN 时按显示尺寸取（宽 400/800），WebP；首屏外的 `loading="lazy"`；都写宽高防止跳动 | 五 |
| 省掉首屏接口请求 | 6.2 的 `boot` 数据 | 五 |
| 拆小入口脚本 | 入口脚本 277 KB（gzip 106 KB），后台用的代码（`office.css`、员工端模块）从顾客页面的入口拆出去 | 五 |
| 实测 | 第二批上线后用 Search Console 的“核心网页指标”报告和 PageSpeed Insights 看真实数据 | 二起 |

## 13. 商家端和平台端

### 13.1 商家后台：“店铺装修 → 店铺链接”页加“搜索引擎”标签（效果图 06）

- **资料完整度**（自动打勾，和开店引导一样的样式）：封面图和店铺头像、店铺位置（地图上的点）、营业时间和电话、英文店名、菜单至少 10 个商品、店铺简介 30 字以上、商品图片比例 ≥ 60%、其他主页（至少填一个）、开始营业。每项没做到时一句话说明为什么影响搜索，点了直接去那个设置。
- **搜索结果预览**：按当前资料显示这家店在搜索结果里大概的样子（标题、网址、描述），可以切语言。
- **Google 商家资料引导**：要填的点餐链接（一键复制，已带 utm）、店名地址电话营业时间（一键复制，方便对照），每一步的说明，按钮“打开 Google 商家资料”。Apple、Bing、Facebook 折叠在下面。
- **其他主页（可选）**：Facebook、Instagram、TikTok、Google 地图链接，写进结构化数据的 `sameAs`。
- 只有店主和有“店铺装修”权限的人能看和改（沿用现在 `site-link` 页的权限）。

开店引导（MERCHANT_SIGNUP_DESIGN 的 8 步清单）不加步骤，避免拉长；“开始营业”后在引导页底部加一张“让顾客在 Google 上找到你”的卡片，链到这里。

### 13.2 平台后台：“系统 → 搜索引擎”页（效果图 07）

- **验证和提交**：Google Search Console 验证码（`<meta name="google-site-verification">`，也支持 DNS 方式说明）、Bing 验证码、IndexNow 密钥（自动生成）、Indexing API 服务账号（在“密钥设置”）。
- **收录开关**：城市页门槛（默认 3 家店）、二手城市页门槛（默认 5 件）、招聘城市页门槛（默认 3 个职位）、收录哪些语言的规则（默认 5.3 的推荐）、二手和广场是否收录（默认收录，出问题时可以一键整块 `noindex`）、动态最少字数（默认 10）、AI 爬虫两类开关、整站紧急 `noindex`（测试环境用：没配主域名的测试站默认整站 `noindex`，避免测试数据被收录）。
- **状态**：sitemap 里有多少网址（按类型）、最近一次 IndexNow 推送结果、Indexing API 最近的调用和错误。
- **按城市暂停收录**：每个城市的店铺、二手、广场各有多少可收录、够不够门槛；某个城市出现广告或诈骗时，把它的二手或广场整块设为 `noindex`。
- **看首屏**：输入任意网址，显示服务器给出的 HTML、标题、canonical、hreflang、结构化数据（并提供“用 Google 富媒体搜索结果测试打开”的链接），方便排查。

## 14. 怎么看效果

- **Search Console**：收录数（按 sitemap 分组）、展示和点击（按页面类型：店铺、城市、招聘、二手、广场）、招聘富结果报告、核心网页指标。
- **订单来源**：顾客从搜索引擎进来（`document.referrer` 是 Google、Bing 等，或带 `utm_source=google&utm_medium=gbp`）时，前端在本次访问里记下来源，下单时带上，订单记一个“来源渠道”（search / gbp / social / direct）。商家对账页不用动，在“经营数据”里多一个按来源统计（第五批，非金额字段）。
- **目标（上线后 3 个月看）**：开放的店铺 90% 以上被 Google 收录；店名搜索时专属页面排第一页；城市页、二手和广场开始有展示和点击；来自搜索的订单占比；从搜索进二手和广场的新顾客数。

## 15. 隐私和安全

- 首屏 HTML、结构化数据、sitemap 只用已经公开的信息：店铺资料；顾客自己公开发出的动态、昵称、头像；闲置的区名。不出现会员、骑手、订单、手机号、准确坐标、配送范围。
- 顾客发的内容收录有 8.5 的六条把关；顾客关掉“搜索引擎”开关后马上 `noindex` 并通知搜索引擎；个人主页的首屏缓存带着这个人的隐私设置（可见范围、搜索引擎、显示城市和店、注销、昵称、头像），设置一变缓存就不用，下一次请求按新设置重新生成（复查 2e50bcc M06）；隐私政策和隐私设置页写清楚“公开发出的内容可能出现在搜索引擎里”。
- 发现有人利用收录发广告或诈骗（例如闲置里留外部联系方式），平台后台可以把某个城市的二手或广场整块 `noindex`（13.2）。
- 带令牌的网址禁止抓取（9.2），日志脱敏已经有。
- 测试站、演示站整站 `noindex`（13.2），演示数据不能进搜索引擎。
- `/__page` 只接受白名单路径，`X-Original-URI` 只信 Nginx 给的（和现在 `/__link_preview` 一样设成 `internal`）。

## 16. 分批

每批一个 PR，检查过了合并（沿用项目授权）。

| 批 | 内容 | 大概改动 |
|---|---|---|
| **第一批：急修** | Nginx `$link_reader` 去掉 googlebot/bingbot/applebot；按 Host 生成 `robots.txt` 和 `sitemap.xml`（商城、店铺号网址、自有域名）；店铺页和商城店铺页的 canonical 先放进服务器给的 HTML（复用 `indexWithPreview` 的做法）并加上自有域名；不存在的店 404、删除 410、`/s/<slug>` 服务端 301；`slug_history` 和改 slug 301；私密页 `noindex` 和 `X-Robots-Tag`；测试站整站 `noindex` 开关 | Nginx、Go 少量；1 个迁移 |
| **第二批：首屏 HTML 和结构化数据** | `/__page`（Nginx 转发、退回机制、取 index.html、缓存）；店铺页、商城首页、职位、店铺动态的首屏 HTML 和 `<head>`；Restaurant/Menu/Breadcrumb/JobPosting/WebSite；标题描述模板进 `systexts`（12 种语言）；删掉 `$link_reader`；语言前缀网址、`hreflang`、`localePath()`、每店收录语言规则 | Go 新模块、Nginx、前端路由小改 |
| **第三批：商城城市页和招聘** | `plazas.slug`；国家、城市、城市 × 分类页（Vue 页面 + 首屏 HTML）；商城首页和页底的城市链接；分类横条改链接；招聘城市页和城市 × 岗位页、职位 canonical 统一到商城；sitemap 加城市和招聘；IndexNow；Indexing API；平台后台“搜索引擎”页 | Go、前端新页面、1 个迁移 |
| **第四批：二手闲置和附近广场** | 二手城市页、分类页（`/market/<国家>/<城市>/<分类>`）和闲置的首屏 HTML、Product 结构化数据；广场按城市的网址（`/plaza/<国家>/<城市>`）、动态的首屏 HTML、DiscussionForumPosting；个人主页 ProfilePage 和收录条件；隐私设置“搜索引擎”开关（`community_profiles` 加一列）和隐私政策文字；卖掉、过期、折叠、删除时的 `noindex` / 410 和通知；sitemap 加二手、广场、个人主页；平台后台整块 `noindex` 开关 | Go、前端路由、1 个迁移 |
| **第五批：商家端和速度** | 商家“搜索引擎”卡（体检、预览、Google 商家资料引导、其他主页）；订单来源渠道；首屏 `boot` 数据；图片尺寸和 WebP；入口脚本拆分；1200×630 分享图 | 前端为主、1 个迁移 |

第二批里涉及商品价格的显示，按 7.3 处理，PR 写“金额验算”一节并跑 `make pricing-check`。迁移号和样例编号合并前对最新 main 再查一次。

**第一批实现情况（2026-11-30）**：

- 店铺页（含 `…/offers`、`?item=`、老链接 `/s/<slug>`）和商城首页已经走后端：Nginx 把它们转给 Go 的 `/__page`（`internal/httpapi/seo.go`），Go 从 `web` 容器取 `index.html`（`PAGE_TEMPLATE_URL`，缓存 10 秒，取不到时用 10 分钟内的旧副本），放进预览标签、canonical、robots，带上状态码；Go 出错或 3 秒没回，Nginx 退回静态 `index.html`。所有人拿同一个页面，所以 `$link_reader` 这一批就删掉了（原计划第二批）。第二批在同一个 `/__page` 上加首屏内容、结构化数据和其他页面。
- 规则在 `internal/app/seo.go`：canonical 按 5.2（自有域名 > 店铺号网址 > 商城店铺页），noindex 和状态码按 5.4（筹备中、商户被停用、试单链接 noindex；优惠活动页 `noindex, follow`；不存在 404；删除、品牌停用、店铺号网址的店已删 410；老链接、旧 slug 301）。店铺接口返回 `canonical`，前端 `StoreView` 用它，和服务器给的一致（A7）。
- `slug_history`（迁移 00136）：品牌 slug 改了自动记旧 slug（触发器），旧网址 301 到新 slug；新店不会再分到别人的旧 slug。
- `robots.txt`、`sitemap.xml`（商城是索引，下面 `sitemap-mall.xml`、`sitemap-stores.xml`；店铺号网址和自有域名各列自己）。`lastmod` 这一批先不写（还没有可靠的“店铺最后修改时间”），第三批做 IndexNow 时一起加。
- 私密页：Nginx 和 Go 都加 `X-Robots-Tag: noindex, nofollow`，前端路由切换时加 `<meta name="robots" content="noindex">`。`robots.txt` 把 `/me` 写成 `/me$` 和 `/me/`，免得误伤以 `/me` 开头的其他网址。
- `Referrer-Policy` 用 `strict-origin-when-cross-origin`（所有页面），没用 9.2 写的 `same-origin`：前者已经不会把带令牌的路径发给别的网站，而 `same-origin` 会让按来源网址限制的谷歌地图密钥在订单页失效。
- 整站 noindex：`SEO_NOINDEX=true`，或者没设 `PUBLIC_BASE_URL`（测试站）时 `robots.txt` 全部禁止、页面带 noindex。第三批的平台后台“搜索引擎”页再加开关。
- 测试：`internal/httpapi/seo_test.go`（各种状态码、canonical、自有域名、改 slug、筹备中、停用、私密页、sitemap、robots、测试站、取 `index.html` 的缓存和退回），`e2e/seo.cjs`（浏览器、Googlebot、WhatsApp、curl 拿到同一个页面，Vue 接管后 canonical 不变，切到私密页带 noindex）。

**第二批实现情况（2026-11-30）**：

- 后端出页面：`internal/app/seo_page.go`（`PageHead`：店铺页、商城首页、招聘频道 `/jobs`、职位 `/jobs/<id>`、店铺动态 `/p/<id>`，都可以带语言前缀）、`seo_render.go`（首屏 HTML 模板，`html/template` 转义，内联一小段深红米金样式）、`seo_lang.go`（语言前缀、`hreflang`、每店收录语言）。Nginx 的公开页面正则和 Go 的 `publicPagePath` 是同一份清单。
- 标题和描述模板、首屏用到的词都在 `systexts`（`sys.seo.*`，12 种语言，后台语言页能改）。首屏的词从前端语言包里同一个键取过来（`sys.seo.<前端键>`），和完整页面说法一致。
- 价格只读：首屏和 `Menu` 结构化数据里的价格就是 `StorefrontOf` 给店铺页的品牌价，金额格式和前端 `money()` 一样（`offerMoney`）；必选规格里有加价的写“起”、`AggregateOffer` 的 `lowPrice`。不算活动价；活动的文字标签这一批没写（避免和店铺页的活动显示不一致，以后需要再加）。
- 语言网址：`/zh/` `/zh-Hant/` `/en/` `/th/` …… 打开就是那种语言并记进 cookie；前端把前缀交给路由当 `base`，所以在站内点到哪都保持（包括结算、我的：`/th/checkout`，这些照样 `noindex`，`robots.txt` 也按语言列出）。在带前缀的页面里换语言，会跳到新语言的网址。不带前缀的网址按 `?lang=` → cookie → 浏览器语言显示，带 `Vary: Accept-Language, Cookie` 和 `Content-Language`。`?lang=` **没有** 301 到带前缀的网址（和 5.3 写的不同）：后台语言页的预览靠它，老链接也照常能用；它的 canonical 指向不带参数的网址，不会重复收录。
- 每家店收录的语言：简中、繁中、英文 + 店铺所在国家的语言，去掉“商品目录不翻译”的语言；其他语言照样能看，但带 `noindex`、不列进 `hreflang`。`hreflang` 只出现在规范网址那一页（商城里的店铺页、带 `?item=` 的页面不列）。
- 结构化数据：店铺页（规范网址那一页）`WebSite` + 按经营类型的 `Restaurant` / `FastFoodRestaurant` / `CafeOrCoffeeShop` / `Bakery` / `GroceryStore` / `FoodEstablishment`，带地址、坐标、营业时间、评分（满 5 条）、`hasMenu`（最多 300 个商品，售罄写 `OutOfStock`）、`OrderAction`；商城里的店铺页只出 `BreadcrumbList`；商城首页 `WebSite` + `Organization`；职位在招时出 `JobPosting`（`validThrough` 就是到期时间），招满、关闭、过期 `noindex` 且不出 `JobPosting`，删除 410。招聘频道在招不到 3 个时 `noindex, follow`。
- 店铺动态：店铺发的出首屏（发的人链到店铺、正文、图片、赞和评论数），canonical 是商城的 `/p/<id>`，带上写的语言；顾客发的等第四批的隐私开关，先给普通页面；平台下架或店铺删除 410。
- 缓存：没有用 Nginx `proxy_cache`（6.2 原写法），改成后端按“网址 + 语言”缓存读到的页面内容 60 秒（`PAGE_CACHE_SECONDS`），`index.html` 每秒向 `web` 容器确认一次（ETag）再拼起来。这样前端更新后，页面最多 1 秒还指向旧的脚本文件名（PR #66 那种问题），而不是缓存的 60 秒。
- 速度：店铺页顶部那张图（第一张宣传图，没有就用封面）加 `<link rel="preload" fetchpriority="high">`，首屏里前 6 张商品图写宽高。
- 前端：`seo.ts` 的 `pageTitle()` 让第一页保留服务器给的标题（Vue 接管后不改成只有店名）；`canonical()` 带上地址里的语言。
- 职位页不算浏览量（`jobOf(..., count=false)`），爬虫不会把浏览数刷高。
- 这一批没做、挪到第三批：商城首页和店铺页面包屑里的城市（城市页是第三批）、职位页的“同城同岗位职位”。
- 测试：`internal/app/seo_page_test.go`（价格和 `StorefrontOf` 一致，含品牌价和“起”；标题、`hreflang`、收录语言、转义、配送范围不出现；职位的 `JobPosting`、招满、删除、浏览量），`internal/httpapi/seo_test.go` 加语言网址、访客语言和 `Vary`、语言下的私密页和 `robots.txt`、店铺动态、缓存；`e2e/seo.cjs` 加首屏内容和结构化数据、Vue 接管后首屏消失且标题不变、`/th/` 和 `/zh/` 页面。

**第三批实现情况（2026-11-30）**：

- 城市就是广场的城市（`plazas` + `plaza_cities`）。迁移 00137 给 `plazas` 加 `slug`（同一个国家里唯一，按城市的英文名自动生成，平台在“广场城市 → 起名”里能改），改名、合并城市时旧 slug 记进 `plaza_slug_history`，旧网址 301 到新网址。
- 网址：国家页 `/mall/<国家>`（原方案没有，加上是为了让城市页有上一级、面包屑完整），城市页 `/mall/<国家>/<城市>`，城市 × 分类 `/mall/<国家>/<城市>/<分类>`，招聘城市页 `/jobs/<国家>/<城市>` 和城市 × 岗位 `/jobs/<国家>/<城市>/<岗位>`；都可以带语言前缀；翻页用 `?page=N`（每页 30 个），第 2 页起 canonical 是带 `?page=N` 的自己、标题加“第 N 页”。后端 `internal/app/seo_city.go`，首屏模板在 `seo_render.go`，前端 `MallCity.vue`、`JobsCity.vue`。
- 什么时候收录（规则在平台后台“搜索引擎”能改）：城市的广场设为“开”且有店，或者“自动”且开着的店 ≥ 3（`city_stores`）；“关”的城市永远不收录。分类页要城市收录、这个分类的店也 ≥ 3。招聘城市页要商城城市页收录、在招职位 ≥ 3（`jobs_city`）。不收录的页面照样能看，带 `noindex, follow`。
- 和原方案不同的地方：已知分类但这个城市一家都没有时给 200 + `noindex, follow`（页面写“这里暂时还没有店”），不是 404；不存在的城市、分类、超出最后一页才是 404。城市页列的是开在这个城市的店（开着的在前），页面上写明“能不能送到要选了收货地址才知道”，不显示配送范围。店铺专属网站上打开城市页会 301 到商城。
- 商城首页的首屏按城市分组、链到城市页和国家页；店铺页和职位页的面包屑加上城市；职位页下面列同城同岗位的其他职位；商城首页和招聘频道页底加“按城市看”（只列已收录的城市）。分类横条在城市页上是链接。
- sitemap：`sitemap-mall.xml` 加国家页、城市页、城市 × 分类页；新的 `sitemap-jobs.xml`（在招职位和招聘城市页）；每个网址带 `lastmod`（店铺按 `seo_page_changes` 里记的最后变化时间，职位按新加的 `hire_posts.seo_at`，由触发器在职位内容、状态、到期时间变化时更新）和各语言的 `xhtml:link hreflang`，每种语言的网址各占一条 `<url>`。
- IndexNow：worker 每 5 分钟跑一次 `seo_notify`，把上次以来变过的网址（只取 1 分钟以前的变化，免得漏掉还没提交完的修改）按域名分组发给 `api.indexnow.org`；进度用 `seo_notify_state` 的游标比较后再改，两个 worker 不会重复发。密钥自动生成，`/<密钥>.txt` 在每个域名上都能取到（Nginx 加了一条转给 Go 的 location）。
- Google Indexing API 只用于职位（Google 只允许职位和直播）：平台在“密钥设置 → 搜索引擎”贴服务账号 JSON，职位发布、修改时发 `URL_UPDATED`，招满、关闭、过期、删除时发 `URL_DELETED`，每次最多 50 个（Google 默认每天 200 个配额），失败的下次接着发。
- 平台后台“系统 → 搜索引擎”（`/admin/seo`）：Google、Bing 验证码（放进商城首页的 `<meta>`）、IndexNow 和 Google 职位通知开关、收录门槛、两类 AI 爬虫开关、整站不收录开关；站点地图里各有多少网址、通知记录、每个城市的店铺数和职位数及是否收录；“看首屏”：填任意网址，看服务器给搜索引擎的状态码、标题、描述、canonical、robots、hreflang、结构化数据和首屏正文，并能一键打开 Google 富媒体搜索结果测试。
- 测试：`internal/app/seo_city_test.go`（门槛、分类、404、国家页、语言、店铺页和商城首页的城市链接、改 slug 和合并城市的 301、关掉的城市 noindex、改门槛；招聘城市页；IndexNow 和 Google Indexing 用本地假服务器），`worker_test.go` 加 `seo_notify`；`e2e/seo.cjs` 加城市页首屏和结构化数据、1 家店不收录、404、sitemap、Vue 接管后在分类之间切换、商城页底的城市链接、平台“看首屏”。

**第四批实现情况（2026-11-30）**：

- 迁移 00138：`community_profiles.search_ok`（默认开）和 `seo_at`，`market_listings.seo_at`、`posts.seo_at`。触发器在页面上看得到的内容或状态变了时更新 `seo_at`，浏览量、想要、点赞、评论数变了不算。顾客改“搜索引擎”开关、主页可见范围、被关社区或换了主页号时，他的主页、已发布的动态和闲置一起标成变了，下一轮通知搜索引擎重新抓取。后端在 `internal/app/seo_community.go`。
- **二手**：
  - 频道页 `/market`：列已收录的城市和最新的可收录闲置。
  - 城市页 `/market/<国家>/<城市>` 和城市 × 分类页 `/market/<国家>/<城市>/<分类>`，前端 `MarketCity.vue`。
  - 闲置页 `/market/<id>`：Product + Offer + BreadcrumbList。canonical 带卖家写的语言，不出 `hreflang`。
- **二手的收录条件**：
  - 城市页：商城城市页收录，且可收录的在卖闲置 ≥ 5（`market_city`）。
  - 闲置：审核通过、没被隐藏、有照片、卖家没关开关、平台开着二手收录、这个国家没关二手；在卖或已预订。
- **二手不能收录时的状态码**：
  - 卖掉后 30 天内：200 + `noindex`，写“这件已经卖出了”，列同城同类的。30 天后 410。
  - 下架、删除、卖家注销：410。
  - 审核中、被隐藏：200 + `noindex`，不出首屏。
  - 过期：200 + `noindex`。
- 首屏和结构化数据都不写坐标，只到区名。
- **和原方案不同**：城市二手页只列能收录的闲置（有照片、卖家没关开关），人和搜索引擎看到的是同一份；App 里的二手频道照旧列全部。
- **广场**：`/plaza` 列城市和最新的可收录动态；`/plaza/<国家>/<城市>` 出 CollectionPage + ItemList。城市页的收录条件：平台开着广场收录，且这个城市在顾客端是显示的（同 FEED_PLAZA_DESIGN 第 10.2 节）。
- 前端打开 `/plaza/<国家>/<城市>` 就是那个城市的广场，在这个网址下换城市会换网址。**和原方案不同**：`/plaza` 不自动跳到城市网址，保留“记住上次看的城市”。
- **动态页 `/p/<id>`**：
  - 顾客发的：审核通过、正文 ≥ 10 字或有图、写的人没关开关、平台开着广场收录时收录。出 DiscussionForumPosting；作者主页能收录时带作者链接，晒单带店铺。
  - 太短或关了开关的：200 + `noindex`。审核中、被隐藏：200 + `noindex`，不出首屏。下架、删除、注销：410。
  - 店铺发的不受“收录广场动态”开关影响，一直收录。
- **个人主页 `/u/<主页号>`**：同时满足这几条才收录，出 ProfilePage：
  - 可见范围是“所有人”，开关开着，社区没被关；
  - 可收录的动态 ≥ 3 条；
  - 平台开着广场收录和个人主页收录。
  - 首屏只列能收录的动态。canonical 不带语言，因为一个人写的内容可能是任何语言。
- 隐私设置加“让搜索引擎（如 Google）显示我发的内容”（12 种语言）。点餐系统的隐私政策（`web/public/privacy.html`）中英文各加一段。
- sitemap：`sitemap-market.xml` 放二手频道、城市页、分类页和闲置；`sitemap-plaza.xml` 放广场、城市页、动态和个人主页。IndexNow 也会通知变了的闲置、动态（定时发布的在发出时通知）和个人主页。
- 平台后台“搜索引擎”：
  - 加城市二手页门槛。
  - 加“收录二手闲置”“收录顾客的广场动态”“收录个人主页”三个开关，出现垃圾内容时可以先关。原计划的“平台后台整块 noindex 开关”就是这三个。
  - 显示两个新站点地图的网址数，城市表加“二手”一列。
- 广场城市接口（`/plaza/cities`）带上城市的 `slug`，二手城市页的接口是 `/market/city`。
- 测试：
  - `internal/app/seo_community_test.go`：
    - 二手：城市二手页 4 件不收录、5 件收录，分类页，404；闲置首屏和 Product，页面里没有坐标；卖家关开关后闲置 `noindex`、移出 sitemap、城市不再收录；没照片、被隐藏、卖掉 30 天内和之后、下架；平台关二手收录。
    - 广场：城市页、动态、太短的动态、个人主页；可见范围改成 30 天、关开关、被隐藏、下架；平台关广场收录时店铺动态照常收录。
    - IndexNow 通知闲置、动态和个人主页。
  - `internal/httpapi/seo_test.go`：加“不存在的闲置 404”。
  - `e2e/seo.cjs`：加二手和广场的城市页、404、sitemap，App 从网址打开城市的广场和二手，隐私设置里的开关。

**第五批实现情况（2026-11-30）**：

- 迁移 00139：
  - `brands.same_as`：品牌的其他主页。
  - `orders.came_from`：订单来源，只能是空、search、gbp、social、direct，不是金额字段。
  - `plazas.seo_market_off`、`plazas.seo_plaza_off`：平台按城市暂停收录二手、广场。
  - 后端在 `internal/app/seo_merchant.go`。
- **商家后台“店铺链接”页分成两个标签**：“网址和域名”（原来的内容）和“搜索引擎”（`?tab=seo`，`SiteSEO.vue`），权限沿用这一页的（店铺设置）。一店多品牌时可以切换品牌。“搜索引擎”标签里有：
  - **资料完整度**：9 项自动打勾，没做到的写一句为什么、点“去填写”去对应设置。商品数和有图比例按点餐页上能点的商品算，和顾客看到的一致。
  - **搜索结果预览**：直接用首屏 HTML 的标题、网址和描述（`PageHead`），按这家店收录的语言逐个显示，店铺自己的语言排第一。筹备中或停用的店会提示“现在不会被收录”。
  - **Google 商家资料**：
    - 点餐链接是专属网址加 `?utm_source=google&utm_medium=gbp`，一键复制。
    - 店名 · 地址 · 电话 · 营业时间一行，一键复制，方便对照。
    - 四步说明和“打开 Google 商家资料”按钮。Apple、Bing、Facebook 折叠在下面。
  - **其他主页**：Facebook、Instagram、TikTok、Google 地图链接。
    - 只认这几个网站的网址，没写 https 的自动补上，`http://` 改成 `https://`，留空就是删掉。
    - 填了的按这个顺序写进店铺结构化数据的 `sameAs`。
  - **顾客从哪里来**：近 30 天这个品牌的订单按来源计数。
- **订单来源**：
  - 前端打开网站的第一刻判断一次（`web/src/cameFrom.ts`），记在这次访问里（sessionStorage），下单时带上。判断顺序：
    1. 带 `utm_medium=gbp`，或从 Google 地图来：gbp。
    2. 带 `utm_medium=organic`，或从搜索引擎来：search。
    3. 从社交和聊天软件来，或 utm 写的是它们：social。
    4. 其余：direct。
  - 后端只收这四种，别的值当没写。下单后单独写进订单，不碰金额。
  - 平台后台“搜索引擎”页加“订单来源（近 30 天）”，是所有门店的合计。
- **开店引导**：开始营业后，引导页加“让顾客在 Google 上找到你”卡片，链到“搜索引擎”标签。没加步骤，所以进度不变。
- **平台按城市暂停收录**：平台后台“搜索引擎”页的城市表加“广场”一列，二手和广场各有“暂停收录 / 恢复收录”按钮。暂停前要确认，并记进后台操作日志。暂停后：
  - 那个城市的二手（城市页、分类页、每件闲置）或广场（城市页、顾客发的动态）都是 200 + `noindex`，从 sitemap 里拿掉。顾客照常能看。
  - 店铺发的动态不受影响。
  - 改动时把受影响的闲置或动态标成变了，下一轮 IndexNow 就通知搜索引擎。恢复也一样。
- **速度**：
  - 入口脚本从 285 KB（gzip 108 KB）降到 214 KB（gzip 81 KB）。语音通话层和“复制卡片”提示改成和页面并行加载的分包，聊天、表情、卡片、骑手通话的代码都不在入口脚本里了。
  - 服务器给出的页面里带 `<script type="application/json" id="boot">`（站点信息），前端拿到就不再请求 `/site`，第一屏少等一次往返。
  - 点餐页、商城、二手、招聘、广场列表里的图片：首屏外的加 `loading="lazy"` 和 `decoding="async"`；封面图加 `fetchpriority="high"`。商品图和闲置图的 `alt` 写商品名、闲置标题，方便图片搜索。CSS 本来就固定了图片尺寸，不会跳动。
- **和原方案不同**（我定的，可以再改）：
  - **WebP 和按显示尺寸取图没做**：Go 标准库不能编码 WebP，R2 本身也不会转图（要另开收费的图片服务）。现在上传的图片已经在浏览器里按显示比例裁好、压成 JPEG（质量 0.85），和要的尺寸差得不多。以后开了 Cloudflare Images 之类再加。
  - **1200×630 分享图没另做**：分享卡片继续用封面图（上传时已裁成 16:9，比例接近）。
  - **`office.css` 留在入口里**：只有 13 KB（gzip 约 3 KB），而且有一百多个页面用到，有的不在后台框架下，拆出去容易漏样式，划不来。
  - **`boot` 只带站点信息，没带店铺数据**：店铺接口的结果跟语言、CDN 网址改写有关，放进页面要多处配合，先省最确定的一次请求。
  - **商家的订单来源统计放在“搜索引擎”标签里**：系统里没有“经营数据”页。
- 测试：
  - `internal/app/seo_merchant_test.go`：
    - 搜索引擎标签：9 项打勾和数字、按语言的预览、Google 链接、店名地址电话营业时间、别家店的品牌 404。
    - 其他主页：错的网站、`javascript:`、`ftp:`、不认识的网站都拒绝；补 https；写进结构化数据。
    - 订单来源：记下、乱写的不记、30 天前的不算、平台合计。
    - 按城市暂停二手和广场：页面 `noindex`、移出 sitemap、城市表状态、只标变了的那一类、操作日志、恢复后照常。
  - `internal/httpapi/seo_test.go`：页面带 `boot`。
  - `web/tests/camefrom.test.mjs`：来源判断。
  - `e2e/seo.cjs`：
    - 从 Google 商家资料链接进来下单，请求里带 `came_from=gbp`。
    - 开店引导卡片进“搜索引擎”标签，检查资料完整度、Google 链接、预览标题、来源计数。
    - 填错的 Instagram 提示错误；填对的补上 https，打勾并进结构化数据。
    - 平台暂停、恢复 Makati 的广场收录。

## 17. 测试和验收

- **Go 测试**：每种页面的状态码（200/301/404/410）、`<head>` 内容（标题、canonical、hreflang、robots）、JSON-LD 能解析且字段齐全、首屏 HTML 转义、私密页 `noindex`、价格和 `StorefrontOf` 一致、配送范围不出现在任何公开 HTML；待审核、折叠、已删除、关了“搜索引擎”开关的动态和闲置不进 sitemap 且带 `noindex`；闲置的首屏 HTML 和结构化数据里没有坐标；顾客评论不在动态的首屏 HTML 里；招满、关闭、过期的职位没有 JobPosting 且带 `noindex`，`validThrough` 等于 `expires_at`；职位在店铺专属网站上的 canonical 指向商城。
- **e2e**：`e2e/seo.cjs`：用不同 User-Agent（普通浏览器、Googlebot、WhatsApp、不跑脚本的 curl）请求同一个店铺页，拿到的 HTML 一样；浏览器里首屏内容被 Vue 接管、没有报错；带语言前缀的页面语言正确。
- **手工**：Google 富媒体搜索结果测试、Schema 校验器、PageSpeed Insights、Search Console 的“网址检查”看 Google 渲染出来的样子；上线后两周看收录和错误报告。

## 18. 不做的

| 不做 | 原因 |
|---|---|
| 百度、Naver、Yandex 专项优化 | 目标是海外，Google 为主；Bing 和 IndexNow 已经覆盖 Yandex、Naver |
| 每个商品单独一个网页 | 内容太薄，会被当成批量页面；商品都在店铺页和菜单结构化数据里 |
| 自动生成软文、博客 | 风险大（批量内容政策），对外卖店价值小；官网 `site/` 以后要写内容再说 |
| 买外链、换链接 | 违反搜索引擎规则 |
| AMP | Google 早已不要求 |
| `llms.txt` | 没有证据显示主流搜索或 AI 产品在读 |
| 商家自己改标题和描述 | 第一版自动生成（Q13） |
| 原生顾客 App 的深链 | 现在没有顾客 App |

## 19. 要 brian 定的问题

| # | 问题 | 推荐 | 其他选项 |
|---|---|---|---|
| Q1 | 一家店以哪个网址为准 | **自有域名 > 店铺号网址**，商城店铺页指过去（延续已定的做法，补上自有域名） | 一律以商城店铺页为准（商城权重集中，但店主分享的链接、Google 商家资料里的链接都不是它） |
| Q2 | 网址带不带语言（推翻 I18N Q7） | **公开页面带语言前缀** `/en/`、`/th/`，不带前缀的照旧自动选语言 | 继续只用 `?lang=`（Google 列为不推荐）；不做多语言收录（只收英文） |
| Q3 | 每家店收录哪些语言 | **简中、繁中、英文 + 所在国家的官方语言** | 12 种全收录（机器翻译页面多，店名只有三种语言）；只收录菜单语言 + 英文 |
| Q4 | 首屏 HTML 怎么出 | **Go 后端出整页 HTML，Vue 接管**（方案 A） | Nuxt / Vue SSR 重写；预渲染服务只给爬虫；不出首屏只修 meta |
| Q5 | 商城做不做城市页、分类页，门槛多少 | **做**，城市用广场的城市，**满 3 家开放的店才收录** | 只做城市页不做分类页；门槛 5 家；不做 |
| Q6 | 店铺“筹备中”、平台停用、删除的页面怎么处理 | **筹备中和停用 `noindex`，删除 410，暂停营业照常收录** | 暂停营业也 `noindex` |
| Q7 | 结构化数据里写不写评分 | **满 5 条才写**（Google 不显示星星，但 Bing 和 AI 能用） | 不写 |
| Q8 | 结构化数据里的价格 | **只写原价（品牌价），活动价只写文字标签** | 写活动价（要在服务端另算一份，违反铁规则，不推荐） |
| Q9 | 招聘（收录已按 brian 要求做）：要不要接 Google Indexing API，让职位上下架几分钟内同步到 Google 招聘 | **接**（要一个 Google 服务账号，平台后台填密钥） | 不接，只靠 sitemap（职位下架后 Google 可能还显示几天） |
| Q10 | 二手闲置卖掉、过期后怎么处理（收录已按 brian 要求做） | **卖掉后页面留 30 天显示“已售出”、不收录，之后 410；过期或下架的不收录，续期后恢复** | 卖掉马上 410（外链和分享出去的链接会直接打不开） |
| Q11 | 顾客发的内容（收录已按 brian 要求做）：隐私设置里“让搜索引擎显示我发的内容”开关默认开还是关；个人主页收不收录 | **开关默认开**（发到广场、二手本来就是公开的，多数社交平台的公开内容默认也能被搜到）；**个人主页只有设成“所有人”、开关开着、至少 3 条动态才收录** | 开关默认关（顾客要自己打开，收录量会少很多）；个人主页一律不收录 |
| Q12 | AI 爬虫 | **AI 搜索和 AI 训练都允许**，后台可以一键禁止训练类 | 只允许 AI 搜索，禁止训练 |
| Q13 | 商家能不能自己改搜索标题和描述 | **第一版不能**，自动生成 | 能改（要防堆关键词和夸大） |
| Q14 | 申请 Google 点餐合作伙伴（Ordering Redirect） | **以后再说**，第一版只引导店主自己在商家资料里填链接 | 现在就申请 |
| Q15 | 订单记“来源渠道”（搜索、Google 商家资料、社交、直接） | **记**（第五批，非金额字段） | 不记，只看 Search Console |

## 20. 资料来源

Google 官方：

- 动态渲染是权宜之计：https://developers.google.com/search/docs/crawling-indexing/javascript/dynamic-rendering
- JavaScript SEO 基础（软 404、noindex）：https://developers.google.com/search/docs/crawling-indexing/javascript/javascript-seo-basics
- 多语言和多地区网站（网址参数不推荐、子目录）：https://developers.google.com/search/docs/specialty/international/managing-multi-regional-sites
- 告诉 Google 页面的本地化版本（hreflang）：https://developers.google.com/search/docs/specialty/international/localized-versions
- 本地商家结构化数据（Restaurant、营业时间、跨午夜）：https://developers.google.com/search/docs/appearance/structured-data/local-business
- 评价摘要和自我评价规则（2019）：https://developers.google.com/search/blog/2019/09/making-review-rich-results-more-helpful
- 站点名称（支持子域名）：https://developers.google.com/search/docs/appearance/site-names
- 2025 年精简搜索结果：https://developers.google.com/search/blog/2025/06/simplifying-search-results 、https://developers.google.com/search/blog/2025/11/update-on-our-efforts
- 职位结构化数据：https://developers.google.com/search/docs/appearance/structured-data/job-posting
- 讨论区和个人主页结构化数据（2023）：https://developers.google.com/search/blog/2023/11/discussion-and-profile-markup 、https://developers.google.com/search/docs/appearance/structured-data/discussion-forum
- 商品结构化数据（Product、Offer、itemCondition）：https://developers.google.com/search/docs/appearance/structured-data/merchant-listing
- 垃圾内容政策（批量内容滥用）：https://developers.google.com/search/docs/essentials/spam-policies
- Google 商家资料的在线点餐链接：https://support.google.com/business/answer/10842217
- Ordering Redirect 合作伙伴政策：https://developers.google.com/actions-center/verticals/ordering/redirect/policies/platform-policies

Bing：

- sitemap 和 lastmod 在 AI 搜索时代：https://blogs.bing.com/webmaster/July-2025/Keeping-Content-Discoverable-with-Sitemaps-in-AI-Powered-Search

第三方（媒体、厂商、分析）：

- Vercel，AI 爬虫不执行 JavaScript：https://vercel.com/blog/the-rise-of-the-ai-crawler
- Search Engine Land，JavaScript 内容对 AI 搜索不可见：https://searchengineland.com/javascript-links-pages-invisible-ai-search-485228
- Search Engine Roundtable，Google 对 AI 翻译的说明（2025）：https://www.seroundtable.com/google-softens-automated-translation-stance-39579.html
- Search Engine Roundtable，动态渲染只是权宜：https://seroundtable.com/google-dynamic-rendering-workaround-33897.html
- Kevin Indig，Uber Eats 的聚合 SEO：https://www.kevin-indig.com/ubereats-scaling-seo-with/
- DoorDash 商家博客，餐厅关键词公式：https://merchants.doordash.com/en-us/blog/seo-keywords-restaurants
- Zomato 和 Swiggy 的网址结构分析：https://www.buildd.co/marketing/zomato-vs-swiggy-seo-strategy
- foodpanda 网址结构（抓取工具说明）：https://apify.com/crawlerbros/foodpanda-scraper
- Owner.com（厂商自述）：https://owner.com/restaurant-seo
- Search Engine Land，ChatGPT 搜索和 Bing：https://searchengineland.com/chatgpt-search-microsoft-bing-seo-448019

没查到的：美团、大众点评店铺页和城市频道的 SEO 官方说明；Grab 网页版的网址结构；OpenAI 官方关于 ChatGPT 搜索用不用 Bing 索引的说明。
