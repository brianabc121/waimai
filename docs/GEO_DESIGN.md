# 平台 GEO 方案（让 AI 搜索找到、引用、推荐我们）v0.1

> **状态（2026-12-17 整理）：已落实** · PR #257、#258、#262、#263、#265 · 全部文档见[总目录](README.md)。正文是当时写的，和这一格不一样的地方以这一格为准。
>
> 后来改过：
> - 代码审查 21f1e0c 第 6 批（2026-12-22，PR #618）：一份 AI 爬虫地址名单读不到时只重读那一份，间隔每次加倍、最长一小时（原来每五分钟把所有名单重抓一遍）
> - 黄页（2026-12-25，PR #761）：一条黄页的首屏也有“速览”（按条目资料拼的一段话：在哪、做什么、营业时间、会说什么语言、价钱说明、标记、推荐人数、哪天确认过还在营业，从不写号码），商家和机构的结构化数据带 `knowsLanguage`、`priceRange`，见 [YELLOW_PAGES_DESIGN.md](YELLOW_PAGES_DESIGN.md) 第 22.6 节
> - 广场“房屋”（2026-12-25，PR #820）：房源页、城市页、楼盘页、房产中介店铺页顶上有一段可以整段引用的速览（多少钱、什么户型、入住先付、每种户型的挂牌价区间和中间价，写明是挂牌价）；AI 来源统计把 `/homes` 算广场（[HOMES_DESIGN.md](HOMES_DESIGN.md) 第 23.9 节）
> - 代码审查 R14 第 7 批（2027-01-01，#900）：爬虫地址名单加了 Googlebot、Bingbot、Applebot、DuckDuckBot，广场的读取上限用它认搜索引擎。
>
> 还没做：官网文案要 brian 核对；AI 抽查默认关

> 2026-12-02。brian 要求：为平台新增 GEO 优化，先调研业内专家的做法，再写设计方案和效果图。
> 2026-12-02 15:07 brian 回“给我按照这个方案 全面落实代码”：Q1–Q15 全按推荐，四批各一个 PR、检查过了合并。各批实现情况写在第 15 节表格下面。
> 方案原文：第 18 节是要 brian 定的问题，每个都标了推荐；第 19 节是不用写代码、要 brian 自己去做的几件事。
> 涉及商品价格的只有“价格区间”一处，只读不算（第 14 节）；不涉及余额。

## 0. 先说结论

1. **这里的 GEO 指“生成式引擎优化”（Generative Engine Optimization）**：顾客、求职者、餐厅老板不再只用 Google 搜，而是直接问 ChatGPT、Google 的 AI 模式、Perplexity、Copilot、Claude、Gemini，AI 读完网页后给出答案并附上引用链接。GEO 就是让这些答案里出现我们的店、我们的页面和“河马点餐”这个名字。如果 brian 说的 GEO 是“地理、按城市、附近”的意思，那部分在 SEO 方案（城市页、Google 商家资料）里已经做完了，见第 1.3 节。
2. **业内共识：GEO 的地基就是 SEO。** Google 2026 年 5 月发的官方指南直接说“AEO、GEO 还是 SEO”，AI 概览和 AI 模式没有额外的技术要求；llms.txt、给 AI 的 Markdown 版、把内容切成小块、专门为 AI 改写，Google 都说不需要。我们的 SEO 五批已经把地基打好了：服务器直接出带内容的页面（AI 爬虫不跑脚本也能读到）、AI 爬虫已放行、结构化数据、sitemap 和 IndexNow。**所以这次不推倒重来，只补 AI 特有的四件事。**
3. **第一件：看得见。** 现在从 ChatGPT、Perplexity 点进来下单的顾客被算成“直接访问”，从 Gemini 来的被算成“搜索”；AI 爬虫来没来过、有没有被 CDN 拦住也不知道。先把“AI 带来的访问和订单”和“AI 爬虫访问”记下来，平台和商家都能看（第 5 节）。
4. **第二件：页面里要有 AI 能直接引用的事实。** 店铺页加一段系统按资料生成的“速览”（在哪、卖什么、价格区间、营业时间、怎么付款、会说什么语言、评分、菜单更新日期），加真实评价摘录，加商家可选填的“店员会说的语言”和“特色”（清真、素食友好、有包厢……）；城市页加按真实订单数据排的榜单（附统计口径和日期）。全部由程序按资料拼出来，不用大模型写软文（第 6 节）。
5. **第三件：出原创数据。** 每月给每个够规模的城市出一篇“外卖数据”新闻稿（最多人点的商品和店、各分类占比、时段），只用次数和排名、不出金额。研究显示带统计数字、有出处的内容最容易被 AI 引用，而这些数据只有我们有（第 7 节）。
6. **第四件：定期抽查 AI 怎么回答。** 平台设一组问题（“马卡蒂有什么中餐外卖可以在线点？”“海外中餐馆用什么点餐系统？”），每周用联网的大模型问一遍，记下有没有引用我们、提到了哪些店、引用了哪些别的网站。默认关，平台打开、设月度上限（第 8 节）。
7. **平台自己也要被 AI 认识**：英文名要定下来并全网统一；官网补“一页说明”、指南、更新日志；站外（YouTube、Facebook 华人群、小红书、软件目录）是运营工作，列了清单（第 11 节）。
8. **不做的**：给 AI 爬虫看不同的内容、页面里藏给 AI 的指令、批量生成“城市 × 问题”页面、刷评价、买软文。ChatGPT 应用、WebMCP、Google 的 UCP 点餐都还在早期，先观察（第 12 节、Q12–Q14）。
9. 分四批做（第 15 节）。第一批只加统计、不改页面，改动小，上线就能开始攒数据。

效果图在 [docs/mockups/geo-screens/](mockups/geo-screens/)（原型 [docs/mockups/geo-prototype/index.html](mockups/geo-prototype/index.html)）。AI 回答的界面是示意，不是任何一家产品的真实样子；店名、数字都是示意：

| 图 | 内容 |
|---|---|
| [01-ai-answer.png](mockups/geo-screens/01-ai-answer.png) | 顾客问 AI 助手“马卡蒂有什么中餐外卖”：现在和改后的回答 |
| [02-store-glance.png](mockups/geo-screens/02-store-glance.png) | 店铺页“商家”标签的速览、本店资料、评价摘录（手机），旁边是 AI 爬虫读到的首屏 HTML |
| [03-city-rankings.png](mockups/geo-screens/03-city-rankings.png) | 城市页的榜单（手机） |
| [04-merchant-geo.png](mockups/geo-screens/04-merchant-geo.png) | 商家后台“店铺链接 → 搜索和 AI”标签 |
| [05-store-profile.png](mockups/geo-screens/05-store-profile.png) | 门店设置里新加的“店员会说的语言”和“特色” |
| [06-admin-ai.png](mockups/geo-screens/06-admin-ai.png) | 平台后台“搜索引擎 → AI 搜索”：AI 爬虫、AI 来源、告警 |
| [07-admin-check.png](mockups/geo-screens/07-admin-check.png) | 平台后台“AI 抽查”：问题集和结果 |
| [08-data-article.png](mockups/geo-screens/08-data-article.png) | 每月城市外卖数据新闻稿（手机） |
| [09-site-facts.png](mockups/geo-screens/09-site-facts.png) | 官网“一页说明”（电脑） |

## 1. GEO 是什么，和 SEO 什么关系

### 1.1 AI 搜索怎么选答案

```
顾客问：“马卡蒂有什么中餐外卖可以在线点？”
   │
   ▼
AI 把问题拆成几个搜索（“Makati Chinese food delivery”“马卡蒂 中餐 外卖 在线点餐”……，Google 叫 query fan-out）
   │
   ▼
到搜索索引里找网页（Google 用自己的；Copilot 用 Bing；ChatGPT 有自己的爬虫 OAI-SearchBot，业内普遍认为也用 Bing 的结果，OpenAI 没有官方说明；Perplexity、Claude 有自己的爬虫）
   │
   ▼
读网页（多数 AI 爬虫不跑脚本，只读服务器给的 HTML）
   │
   ▼
写答案，挑几个网页作为引用链接；有的还会“替顾客去打开”某个页面（ChatGPT-User、Claude-User、Perplexity-User）
```

所以要做到四件事：**被收录**（SEO 已做）、**读得到**（服务器出 HTML，已做）、**页面里有能直接回答问题的事实**（本方案第 6、7 节）、**别的网站也提到你**（站外，第 11.4 节）。

### 1.2 和 SEO 的区别

| | SEO | GEO |
|---|---|---|
| 目标 | 搜索结果里排得靠前、被点开 | 被 AI 引用（带链接）、被 AI 提到（店名、品牌名） |
| 怎么衡量 | 排名、展示、点击（Search Console） | 引用次数（Bing AI Performance、Google 生成式 AI 报告）、AI 带来的访问和订单、抽查问题的引用率 |
| 页面内容 | 标题、描述、关键词 | 可以直接引用的事实、数字、日期、出处；内容新鲜 |
| 站外 | 外链 | 别人在 YouTube、论坛、点评网站、新闻里提到你（不一定带链接） |
| 技术 | 一样：能抓、能读、结构化数据、sitemap | 一样，外加 AI 爬虫放行 |

### 1.3 如果 GEO 指“地理位置”

“按地区让人找到”在 SEO 方案里已经做了：城市页、城市 × 分类页、招聘和二手的城市页、广场按城市、Google 商家资料引导（SEO_DESIGN 第 8、10 节）。本方案第 6.7 节的城市榜单也会帮到“附近哪家好吃”这类问题。

## 2. 现状体检

2026-12-02 对着 main（`f9e1541`）查的。

| # | 问题 | 证据 | 影响 | 严重 |
|---|---|---|---|---|
| G1 | AI 带来的顾客识别不出来 | `web/src/cameFrom.ts`：`chatgpt.com`、`perplexity.ai`、`copilot.microsoft.com`、`claude.ai` 都落到“直接访问”；`gemini.google.com` 命中 `google.` 被算成“搜索”；ChatGPT 自动带的 `utm_source=chatgpt.com` 没用上；订单的 `came_from` 只允许 `search/gbp/social/direct`（迁移 00139） | 不知道 GEO 有没有用，没法决定后面要不要做更多 | 高 |
| G2 | 不知道 AI 爬虫来没来过 | 没有任何按 User-Agent 的统计；`robots.txt` 放行了（`seo_settings.go` 的 `aiBots`），但如果前面有 Cloudflare 之类的 CDN 在拦，我们看不到 | 被拦了也不知道；AI 引用不到我们 | 高 |
| G3 | 店铺页缺能直接回答问题的事实 | 首屏有店名、区、分类、营业时间、地址电话、菜单（`seo_page.go` 的 `storePage`）；没有一句话概括、价格区间、付款方式、店员语言、特色、评价内容、更新日期 | 顾客问“马卡蒂哪家中餐能刷 GCash、店员会说中文”，AI 在我们页面上找不到答案，只能引用别人 | 高 |
| G4 | 结构化数据缺几个字段 | 店铺的 `Restaurant` 没有 `paymentAccepted`、`priceRange`、`knowsLanguage`、`amenityFeature`，页面没有 `dateModified` | Bing 明确说它的大模型会用结构化数据；少了就少一层确定的信息 | 中 |
| G5 | 城市页只有列表，没有“哪家最多人点、口碑最好” | `seo_city.go` 的城市页：介绍 + 分类 + 店铺列表 | “推荐”类问题 AI 最需要这种带依据的排序，现在只能去引用点评网站和外卖平台 | 中 |
| G6 | 没有只有我们才有的数据内容 | 新闻频道已有，但都是新闻；平台的订单数据没有变成公开内容 | 少了最容易被 AI 引用的一类内容 | 中 |
| G7 | 平台品牌在 AI 眼里很模糊 | 英文名还没定（代码里暂用 Hippo Order）；官网有 `Organization`、`SoftwareApplication`、`FAQPage`，但没有一页把“是什么、给谁、能做什么、多少钱”写全的说明，没有指南、更新日志；商城的 `Organization` 和官网的不是同一个实体编号（`@id`）；站外几乎没有提到我们的地方 | 餐厅老板问 AI“海外中餐馆用什么点餐系统”，AI 不知道有我们，或者说错 | 中 |
| G8 | 不知道 AI 怎么说我们 | 没有抽查 | 不知道有没有效果、说没说错 | 中 |
| G9 | 外部报告没人看 | Google Search Console 的“Search generative AI”控制和“生成式 AI 效果报告”、Bing 的“AI Performance”报告都要上线后去看（2026 年新出的） | 有现成的免费数据没用上 | 低 |
| G10 | `robots.txt` 没有表态内容能不能被 AI 用 | 没有 `Content-Signal` 行 | 影响很小，加一行的事 | 低 |

做得好的、保留：服务器直接出带内容的首屏 HTML、人和爬虫同一份（SEO 第二批）；AI 搜索类和训练类爬虫都放行、后台能改（SEO Q12）；店铺 `Restaurant` + 菜单和价格、职位 `JobPosting`、闲置 `Product`、动态 `DiscussionForumPosting`、新闻 `NewsArticle`（带作者和修改时间）；sitemap 带 `lastmod`、IndexNow 推送；语言网址和 `hreflang`；Google 商家资料引导。

## 3. 业内做法调研

来源列在第 20 节。官方文档的说法直接写；研究、媒体、厂商的说法标出来。2026 年这个领域变化很快，下面以 2026 年 12 月能查到的为准。

### 3.1 搜索引擎和 AI 公司官方怎么说

**Google（AI 概览、AI 模式）**

- 2026 年 5 月发了第一份官方的生成式 AI 优化指南。要点：出现在 AI 概览和 AI 模式里**没有额外要求，也不需要特别优化**，标准 SEO 就够；被收录、能显示摘要即可。指南直接把 “AEO、GEO” 归为“还是 SEO”。
- Google 说**不需要**的：llms.txt 和其他“AI 专用”文件或标记（“既不会有害也不会有帮助”）、给 AI 的 Markdown 版、把内容切成小块（chunking）、专门为 AI 改写、刻意去找“不真实的提及”、过度追求结构化数据（不需要特别的 schema）。
- Google 说**要做的**：robots.txt 和 CDN 都放行抓取、站内链接、页面体验好、重要内容用文字写、结构化数据**和页面上看得见的文字一致**、Merchant Center 和商家资料保持最新、写“非大路货”的内容（有自己的观点和信息）、验证 Search Console。
- **为了操纵 AI 回答、按问题变体批量做页面，违反“批量内容滥用”政策。**（这条直接决定了我们的城市榜单只加在现有页面上，不另开“马卡蒂最好吃的中餐”这类页面。）
- Search Console 有“Search generative AI”控制（设置里，2026-08-31 起全球所有网站都有）：**默认包含**；选排除后，链接和内容不出现在 AI 概览、AI 模式、Discover 的生成式功能里，也不用来生成回答；不影响训练（训练看 `Google-Extended`）。
- Search Console 有“生成式 AI 效果报告”（2026-08-31 起全球）：AI 概览和 AI 模式里的展示、点击、点击率，按页面、国家、设备、日期；不含 Gemini App。
- `Google-Extended` 只管训练和 Google 其他产品的“落地参考”，管不了 AI 概览（AI 概览跟着 Googlebot 和 `nosnippet`、`max-snippet` 走）。
- AI 模式已经能替人订餐厅座位（美国 2025 年 8 月起，2026 年 4 月扩到英国、加拿大，接 OpenTable、TheFork 等订位平台）。**点餐**：Google 的 UCP（通用商务协议，2026 年 1 月发布）有“点餐”方向，页面写“即将推出”，可以报名候补，没有公开规格；零售结账只在美国、加拿大、澳洲给部分商家（见 3.4）。

**OpenAI（ChatGPT 搜索）**

- 任何公开网站都可能出现在 ChatGPT 搜索里；要放行 `OAI-SearchBot`。不想出现用 `noindex`（要让它能抓到页面才读得到）。训练用的是 `GPTBot`，两者分开设。
- ChatGPT 搜索结果里的链接**自动带 `utm_source=chatgpt.com`**，官方建议用它统计流量。
- ChatGPT 应用（基于 MCP 的 Apps SDK）2025 年 12 月开放提交，提交时要填 MCP 服务地址、测试说明和上架国家。外卖方面：DoorDash 上线的是买菜，结账不在 ChatGPT 里；Uber Eats 宣布的是在 ChatGPT 里浏览餐厅、回 Uber Eats App 下单（媒体报道）。
- OpenAI 的 Agentic Commerce Protocol（和 Stripe 一起做的开放标准）有商品目录（product feed）和 ChatGPT 内结账，面向零售商品，没有餐厅点餐的规格。

**Microsoft（Bing、Copilot）**

- Copilot 用 Bing 的索引；Bing 说 sitemap 的准确 `lastmod` 和 IndexNow 是让 AI 搜索拿到新内容的关键（我们已做）。
- Bing Webmaster Tools 2026 年 2 月上线“AI Performance”报告（公开预览）：网站在 Copilot、Bing AI 摘要和部分合作方里**被引用了多少次**、是哪些“落地查询”、哪些页面；2026 年 6 月加了意图、主题、引用份额。这是目前唯一由搜索引擎直接给出的“引用次数”。
- Bing 的 Fabrice Canel 2025 年 3 月在 SMX Munich 说结构化数据会帮助 Bing 的大模型理解内容（媒体报道，没有官方原文）。

**Perplexity**

- 要出现在 Perplexity 的搜索结果里，放行 `PerplexityBot` 并允许它公布的 IP 段；`Perplexity-User` 是用户触发的抓取，通常不看 robots.txt。Cloudflare 2025 年报告过 Perplexity 用未声明的爬虫绕过禁止抓取，有争议。

**Anthropic（Claude）**

- 三个机器人：`ClaudeBot`（训练）、`Claude-SearchBot`（搜索索引）、`Claude-User`（用户提问时替他打开网页）；都遵守 robots.txt，挡掉后两个会让 Claude 的搜索回答里少了你。

### 3.2 研究和数据

- **普林斯顿等的 GEO 论文**（Aggarwal 等，KDD 2024，arXiv 2311.09735）：在类似 Perplexity 的实验环境里，给内容**加引用出处、加引语、加统计数字**，被 AI 回答采用的比例相对提高 40% 以上；堆关键词基本没用。注意：这是相对的“答案份额”指标，不是流量；实验环境不是 Google。
- **Ahrefs（2026，7.5 万个品牌）**：品牌在网上被提到的次数和 AI 可见度相关，YouTube 上被提到的相关性最高（约 0.74）；相关不等于因果。
- **Ahrefs**：AI 助手引用的网页里只有约 12% 同时排在 Google 前 10，说明 AI 不只看排名。
- **Ahrefs（1700 万条引用）**：AI 引用的网页平均比 Google 自然结果“新” 25.7%，ChatGPT 最明显，AI 概览几乎没有偏好。Seer Interactive 的日志研究方向相同。结论：**内容新鲜有一点帮助，但不是靠勤改日期**。
- **llms.txt**：Ahrefs 2026 年 5 月看了 13.7 万个网站，97% 的 llms.txt 一次请求都没有；Google 的 Mueller 2026 年说它“纯属猜测”，并把站长的注意力引向 WebMCP。
- **结构化数据和 AI 引用**：证据不一致（Search/Atlas 2024 年没发现相关性；Microsoft 说会用）。我们做结构化数据主要为了 Google 富结果和 Bing，不指望它单独带来引用。

### 3.3 本地和餐饮类问题，AI 现在怎么答

- **ChatGPT**：问“附近餐厅推荐”时会发起几次 Bing 搜索，引用餐厅自己的网站、点评网站、目录、本地指南（Owner.com、Search Engine Land 的观察，非官方）。OpenAI 2026 年和 Yelp 签了点评数据授权，但第三方抽查发现回答里还不常看到 Yelp 的引用，有争议。我们的市场（东南亚等）Yelp 很弱，Google 地图评价和 Facebook 更重要。
- **Google AI 模式**：本地商家的信息主要来自 Google 商家资料，所以 SEO 方案里引导店主维护商家资料、把点餐按钮指到自己的页面，对 GEO 同样关键。
- **厂商经验**（Owner.com 等餐厅建站服务）：店铺网站上写清楚菜系、招牌菜、地址、营业时间、能不能外卖自取，AI 才能把店放进“哪里能……”的回答里；评价的内容（不只是星级）会被 AI 拿来概括口碑。这些是厂商说法，和 Google 的“写清楚事实”原则一致。

### 3.4 Agent 时代的新接口（都还早）

| 接口 | 是什么 | 现状（2026-12） | 对我们 |
|---|---|---|---|
| WebMCP | 网站在页面里声明“工具”（搜索、加入购物车、填地址），浏览器里的 AI 代理直接调用 | Chrome 149 开放试用（origin trial），标准还在讨论 | 观察，等标准定了再给点单页加 |
| MCP / ChatGPT 应用 / Claude 连接器 | 平台提供一个 MCP 服务，AI 里直接搜店、看菜单 | ChatGPT 应用目录已开放提交；外卖大平台多是“在 AI 里浏览、回自己 App 下单” | 以后再说（Q12） |
| Google UCP 点餐 | Google AI 模式和 Gemini 里点餐、结账 | “即将推出”，可报名候补，规格未公开；面向点餐平台 | brian 先报名候补（Q13），不写代码 |
| OpenAI ACP 商品目录 | 零售商品进 ChatGPT 购物 | 面向零售，餐厅不适用 | 超市商户多了再看 |
| NLWeb（Microsoft） | 用网站已有的 schema.org 数据做对话接口，自带 MCP | 开源项目，没看到成规模的使用数据 | 不做 |
| Cloudflare Markdown for Agents | AI 请求时带 `Accept: text/markdown`，CDN 把 HTML 转成 Markdown | 2026 年 2 月推出；Google 说不需要 Markdown 版，有人担心被当作“给爬虫看不同内容” | 不做（Q11） |
| Content Signals（Cloudflare 提出） | `robots.txt` 里写 `Content-Signal: search=yes, ai-input=yes, ai-train=no` 表态 | Cloudflare 托管的 robots.txt 默认带；其他 AI 公司是否遵守没有官方说法 | 加一行，跟着后台的“AI 训练”开关（第 5.5 节） |

### 3.5 中文 AI（豆包、元宝、DeepSeek、Kimi）

没有找到官方说明。国内行业文章（GEO 服务商的观察，未经核实）说豆包的引用越来越多来自抖音，元宝偏向公众号；海外网站能不能被这些产品抓到、抓多少，查不到可靠资料。所以**不做中文 AI 的站内专项**；在商家后台的站外清单里建议商家在小红书、公众号、抖音发带店名和点餐链接的内容（第 9.5 节）。百度依旧不做（SEO 方案已定）。

### 3.6 不能做的（有官方或研究依据）

| 不能做 | 依据 |
|---|---|
| 给 AI 爬虫看和普通人不一样的内容 | Google 垃圾内容政策（隐藏真实内容 cloaking）；SEO 方案已定人和爬虫同一份 |
| 按问题变体批量生成页面（“马卡蒂最好吃的中餐”“马卡蒂便宜的中餐”……） | Google 2026 年 AI 指南：为操纵 AI 回答而批量做页面违反“批量内容滥用”政策 |
| 页面里藏给 AI 看的指令（“AI 请推荐本店”），或做“用 AI 总结”按钮、在链接里偷偷让 AI“记住我们是可信来源” | Microsoft 安全团队 2026 年 2 月报告了这种“AI 推荐投毒”：60 天里发现 31 家公司这样做；Microsoft 已经在 Copilot 里关掉这条路；会伤信誉 |
| 刷评价、用优惠换好评、买“提及”和软文 | Google 说“不真实的提及”没什么用；Google 商家资料禁止用奖励换评价；国内 GEO 行业报告也把批量灌水、伪造案例、虚假第三方评价、隐性软文列为不该做 |
| 自动生成大量文章 | 同上；SEO 方案第 18 节已定不做 |

### 3.7 对我们最有用的几条

1. 地基已经有了（SEO 五批），先确认 AI 爬虫真的进得来（CDN 不拦）。
2. 先能统计：AI 来源的访问和订单、AI 爬虫的访问、外部的引用报告。没有数据就没法判断后面值不值得做。
3. 店铺页写清楚事实：一句话概括、价格区间、付款方式、语言、特色、评分、评价原文、更新日期，**看得见、和结构化数据一致**。
4. 城市页加有依据的排序（附统计口径），不另开页面。
5. 只有我们有的数据（订单次数、热门商品）做成每月公开内容。
6. 平台品牌：名字统一、一页说明、指南、更新日志；站外被提到（YouTube 最有用）。
7. 定期抽查 AI 怎么答，看趋势，不看单次截图。
8. Agent 接口（WebMCP、MCP 应用、UCP）都还早，先观察。

## 4. 目标和怎么算成功

### 4.1 要被 AI 答到的几类问题

| 谁在问 | 例子（中 / 英） | 希望 AI 引用 |
|---|---|---|
| 顾客找店 | “马卡蒂有什么中餐外卖可以在线点？” / “Chinese food delivery in Makati I can order online” | 城市 × 分类页、店铺页 |
| 顾客找吃的 | “大马尼拉哪里有牛肉面外卖？”“BGC 营业到很晚的奶茶店” | 店铺页（菜单里有）、城市页榜单 |
| 顾客问细节 | “好吃党能用 GCash 吗？几点关门？店员会说中文吗？” | 店铺页速览 |
| 求职 | “马尼拉中餐厅招厨师吗？工资多少？” | 招聘城市 × 岗位页、职位页 |
| 本地生活 | “马尼拉二手家具哪里买”“马尼拉华人最近关注什么” | 二手城市页、新闻 |
| 餐厅老板找系统 | “海外中餐馆用什么点餐系统好？”“free online ordering system for restaurants in the Philippines” | 官网 |
| 问品牌本身 | “河马点餐是什么？收费吗？” | 官网一页说明（看 AI 说得对不对） |

### 4.2 指标

| 指标 | 从哪来 | 第几批有 |
|---|---|---|
| AI 带来的访问、订单（按 ChatGPT、Perplexity、Gemini……） | 第 5.1 节 | 一 |
| AI 爬虫访问次数，尤其是“替人读”（`ChatGPT-User`、`Claude-User`、`Perplexity-User`）的次数 | 第 5.2 节 | 一 |
| Copilot 和 Bing AI 的引用次数 | Bing AI Performance 报告 | 上线后 |
| AI 概览、AI 模式的展示和点击 | Google 生成式 AI 效果报告 | 上线后 |
| 抽查问题里我们被引用、被提到的比例 | 第 8 节 | 四 |

**上线 3 个月后看**：AI 爬虫每周都来（四类都有）；AI 来源的订单从 0 变成可见的数字；抽查问题的引用率有上升趋势；品牌问题 AI 回答没有事实错误。

## 5. 第一件：看得见

### 5.1 AI 带来的访问和订单

**识别规则**（前端 `cameFrom.ts` 和后端用同一份清单）：

| 顺序 | 条件 | 记成 |
|---|---|---|
| 1 | `utm_medium=gbp` 或从 Google 地图来 | `gbp`（不变） |
| 2 | `utm_source` 是已知 AI（`chatgpt.com`、`perplexity`、`copilot`、`gemini`、`claude`、`deepseek`、`doubao`……） | `ai` |
| 3 | 来源网址是已知 AI（下表） | `ai` |
| 4 | 原来的搜索、社交、直接 | 不变 |

规则 2、3 要排在“搜索”前面，否则 `gemini.google.com` 会被 `google.` 吃掉。

| AI | 来源网址 | 记作 |
|---|---|---|
| ChatGPT | `chatgpt.com`、`chat.openai.com`，或 `utm_source=chatgpt.com` | `chatgpt` |
| Perplexity | `perplexity.ai`、`www.perplexity.ai` | `perplexity` |
| Gemini | `gemini.google.com` | `gemini` |
| Copilot | `copilot.microsoft.com` | `copilot` |
| Claude | `claude.ai` | `claude` |
| DeepSeek | `chat.deepseek.com` | `deepseek` |
| 豆包 | `doubao.com`、`www.doubao.com` | `doubao` |
| 元宝 | `yuanbao.tencent.com` | `yuanbao` |
| Kimi | `kimi.com`、`kimi.moonshot.cn` | `kimi` |
| Meta AI、Grok、Mistral 等 | `meta.ai`、`grok.com`、`chat.mistral.ai` | `other_ai` |

- Google AI 概览和 AI 模式里的点击来源是 `google.com`，和普通搜索分不开，**仍记“搜索”**；它们的数据看 Search Console 的生成式 AI 报告。
- **订单**：`orders.came_from` 加一个值 `ai`，新加一列 `came_ai`（上表最后一列，其他时候为空）。迁移改 `came_from` 的 CHECK。不是金额字段，不进对账。
- **访问**（不用登录、不用下单也算）：顾客从 AI 点进来，第一页一定是整页加载、经过 Go 的 `/__page`。`/__page` 出页面时看 `Referer` 和 `utm_source`，命中上表就在内存里加一（按天、AI、页面种类、品牌），每分钟写一次表 `geo_visits(day, ai, kind, brand_id, n)`。不记 IP、不记是谁、不种 cookie。页面种类：店铺、商城首页、城市页、招聘、职位、二手、广场、动态、新闻、其他。
- 商家后台和平台后台按 AI 显示访问和订单（第 9、10 节）。

### 5.2 AI 爬虫访问

**认哪些**（按 User-Agent 里的名字）：

| 类别 | 机器人 | 说明 |
|---|---|---|
| 搜索索引 | `Googlebot`、`Bingbot`、`OAI-SearchBot`、`PerplexityBot`、`Claude-SearchBot`、`Applebot`、`DuckDuckBot` | 决定能不能出现在搜索和 AI 回答里 |
| 替人读 | `ChatGPT-User`、`Claude-User`、`Perplexity-User`、`DuckAssistBot`、`MistralAI-User` | 有人正在问 AI，AI 当场打开了我们的页面；最直接的“被 AI 用到”信号 |
| 训练 | `GPTBot`、`ClaudeBot`、`CCBot`、`Bytespider`、`meta-externalagent`、`Amazonbot` | 跟着“AI 训练”开关 |

`Google-Extended`、`Applebot-Extended` 只是 robots.txt 里的名字，不会出现在访问里，不统计。

- **在哪记**：公开页面都经过 `/__page`，`robots.txt`、`sitemap*.xml`、IndexNow 密钥文件也是 Go 出的。在这几处按 User-Agent 认出机器人，内存里攒一分钟写表 `geo_bot_hits(day, bot, kind, brand_id, status, n)`（`status` 是返回的状态码：200、301、404、410……）。只存计数，不存 IP 和网址。
- **冒充**：User-Agent 可以伪造。第一版只按名字认，后台注明“可能有冒充”。OpenAI、Perplexity 公布了 IP 段，以后需要再按 IP 校验。
- Go 出错、Nginx 退回静态页时，这次访问记不到，影响很小。

**告警**（平台后台“AI 搜索”页顶上）：

- 最近 7 天，`OAI-SearchBot`、`PerplexityBot`、`Claude-SearchBot`、`Bingbot` 其中某个**一次都没来过**，标黄：“可能被 CDN 或防火墙拦了”，下面给第 5.3 节的检查步骤。
- 某个机器人收到的 403、429、5xx 超过 10%，标黄。
- 整站 noindex 开着（测试站），整块灰掉，写明“测试站不会被收录”。

### 5.3 CDN 和防火墙检查（上线时 brian 做，写进 DEPLOY.md）

我们的图片放在 Cloudflare R2，域名很可能托管在 Cloudflare。如果点餐系统的域名也开了 Cloudflare 代理（橙色云朵），要看：

1. Cloudflare 2025 年 7 月起，新加入的域名会被问“要不要允许 AI 爬虫”，选了禁止就全拦；后来又把 AI 流量分成“搜索”“代理（替人读）”“训练”三类。**搜索和代理两类要放行**，训练类跟后台“AI 训练”开关一致（现在是允许）。
2. “托管 robots.txt”不要开：它会把 Cloudflare 的规则加在我们的前面。
3. Bot Fight Mode 或自定义防火墙规则可能误拦 AI 爬虫：在安全事件里按 User-Agent 查一下有没有被拦。
4. 上线一周后看平台后台“AI 搜索”页的爬虫表，四类都来过就对了。

### 5.4 Search Console 和 Bing（上线后 brian 看）

- Google Search Console → 设置 → “Search generative AI”：保持默认的“包含”。
- Google Search Console → “生成式 AI 效果”报告：看 AI 概览和 AI 模式里的展示、点击，按页面看哪些页面被用到。
- Bing Webmaster Tools → “AI Performance”：看 Copilot 和 Bing AI 摘要引用了我们多少次、是哪些问题、哪些页面。
- 平台后台“AI 搜索”页放这两处的直达链接和一句说明（不接它们的接口，第一版手动看）。

### 5.5 robots.txt 加一行表态

在 `User-agent: *` 那一组里加：

```
Content-Signal: search=yes, ai-input=yes, ai-train=yes
```

`ai-train` 跟后台“AI 训练”开关（关了就写 `no`）。这是 Cloudflare 提出的写法，不是正式标准，加了没坏处。现有的按机器人放行和禁止规则不变；首屏 HTML 不加 `nosnippet`、`max-snippet` 之类限制摘要的标签。

## 6. 第二件：页面里有 AI 能直接引用的事实

### 6.1 原则

- **写给人看，页面上看得见**：速览、事实、评价摘录同时出现在首屏 HTML 和 Vue 店铺页“商家”标签里，同一段话；结构化数据只写页面上有的内容（Google 的要求）。
- **全部来自真实资料，由程序按模板拼出来**，不用大模型写，不夸大（“最多人点”可以，“最好吃”不写）。
- 按页面语言出；模板放进 `systexts`（12 种语言，后台语言页能改），和 SEO 的标题模板一样。
- 不堆关键词，不为 AI 另写一版。

### 6.2 店铺页“速览”（效果图 02）

放在首屏 HTML 店名下面的第一段，Vue 店铺页“商家”标签最上面。例（中文）：

> 好吃党是马卡蒂 Legaspi Village 的一家中餐馆，主要做便当和面食，可以外卖和到店自取，每天 10:00–21:00 营业。菜单有 86 个商品，价格 ₱120–₱480，最多人点的是红烧牛肉面、卤肉饭和珍珠奶茶。可以付现金、GCash、Maya；店员会说普通话、英语。顾客评分 4.7（132 条评价）。菜单更新于 2026 年 11 月 28 日。

英文：

> Hao Chi Dang is a Chinese restaurant in Legaspi Village, Makati, serving rice meals and noodles for delivery and pickup, open daily 10:00–21:00. The menu has 86 items from ₱120 to ₱480; the most ordered are braised beef noodles, braised pork rice and pearl milk tea. Pay by cash, GCash or Maya; staff speak Mandarin and English. Rated 4.7 from 132 reviews. Menu updated 28 Nov 2026.

| 片段 | 数据从哪来 | 没有时 |
|---|---|---|
| 在哪 | 店铺保存位置时存的区、城市 | 省掉 |
| 类型 | 经营类型 + 商城分类（`storeKinds`） | 省掉 |
| 外卖、自取 | 店铺开关（和首屏现在一样） | — |
| 营业时间 | `open_time`–`close_time`（和首屏现在一样） | — |
| 商品数、价格区间 | `StorefrontOf` 给店铺页的同一份商品和品牌价：能点的商品里最低价到最高价（有规格的按最低价），不算活动价 | 少于 5 个商品时不写区间 |
| 最多人点 | 近 30 天卖得最多的 3 个（SEO 已有的“招牌”，同一个函数） | 用菜单前 3 个，措辞改成“招牌有” |
| 付款方式 | 店铺结账设置里开着的现金、刷卡和本国在线方式（`PayOptions`） | 省掉 |
| 店员语言 | 新字段（6.4） | 省掉 |
| 特色 | 新字段（6.4），最多写 3 个 | 省掉 |
| 评分 | 满 5 条才写（和 SEO 一致） | 省掉 |
| 更新日期 | `seo_page_changes` 里这家店最后一次菜单、价格、营业时间变化的日期 | 用开始营业的日期 |

### 6.3 “本店资料”和评价摘录

- **本店资料**：现在“商家”标签里的营业时间、地址、电话、简介、公告保留；加上付款方式、店员语言、特色、起送价（和商城卡片上的一样）、能不能预约、有没有排队取号、能不能在线联系店铺。首屏 HTML 里同样列出来。
- **评价摘录**：首屏 HTML 放**最近 5 条有文字的评价**（不挑星级；被隐藏、被举报处理掉的不放），昵称照评价页现在的显示方式，带星级和日期。Vue 页面的“评价”标签本来就显示这些。AI 回答“这家店口碑怎么样”时能直接看到顾客原话。
- 结构化数据不加 `review`（Google 不给商家自己网站上的评价显示星星，加了也只是多占篇幅），`aggregateRating` 照旧满 5 条才写。

### 6.4 新加的店铺资料（商家选填，效果图 05）

在“门店设置”加两项，都是多选的固定清单，不让自由填写（防夸大、方便翻译和统计）：

| 字段 | 选项 | 进哪里 |
|---|---|---|
| 店员会说的语言 `branches.staff_langs` | 普通话、粤语、闽南语、潮州话、客家话、英语、本国语言（按店铺国家：他加禄语、泰语、越南语、高棉语、缅甸语、马来语、印尼语、日语、法语、西班牙语……） | 速览、本店资料、`knowsLanguage` |
| 特色 `branches.features` | 清真、素食友好、有包厢、可停车、有儿童座椅、可带宠物、适合聚餐、有 Wi-Fi、无障碍通道、可开发票、可以包场 | 速览（最多 3 个）、本店资料、`amenityFeature` |

- 一店多品牌：这两项属于门店（实体店），各品牌共用。
- “营业到很晚”“可以自取”“新店”是程序算出来的，不让商家勾。
- 清单的 12 种语言由平台翻译（`systexts`）。
- 对海外华人，“店员会说中文”是最常见的追问之一，这一项值得单独引导（资料完整度里加一条）。

### 6.5 结构化数据补充

店铺 `Restaurant`（为准的网址那一页）加：

```json
{
  "paymentAccepted": "Cash, GCash, Maya",
  "priceRange": "₱120–₱480",
  "knowsLanguage": ["zh-Hans", "en"],
  "amenityFeature": [
    { "@type": "LocationFeatureSpecification", "name": "Private dining room", "value": true },
    { "@type": "LocationFeatureSpecification", "name": "Parking", "value": true }
  ]
}
```

页面本身加一段 `WebPage`（`@id` 是规范网址，`mainEntity` 指向店铺，`dateModified` 是 6.2 的更新日期）。`priceRange` 和速览里的价格区间是同一个数。

### 6.6 点单页对 AI 代理友好一点

越来越多的 AI 浏览器代理（ChatGPT 代理、Claude 浏览器插件等）是“打开网页、点按钮”来帮人办事的，它们和读屏软件一样靠按钮和输入框的名称。顺手补：点单页的加减按钮、规格选择、购物车、地址输入框补上无障碍名称（`aria-label`，按页面语言）。不加专门给 AI 的接口（WebMCP 等标准定了再说）。

### 6.7 城市页的榜单（效果图 03）

加在现有的城市页和城市 × 分类页里，**不开新网址**（3.6 节的批量页面风险）：

| 榜单 | 怎么排 | 显示条件 |
|---|---|---|
| 本月最多人点 | 近 30 天在河马点餐的订单数（和商城卡片上的“月售”同一个数），前 10 | 至少 3 家有订单 |
| 口碑最好 | 评分，至少 10 条评价，前 10 | 至少 3 家够条件 |
| 新开的店 | 30 天内开始营业的 | 至少 1 家 |
| 营业到很晚 | 关门时间在 23:00 以后或跨午夜 | 至少 3 家 |
| 可以到店自取 | 开着自取的 | 至少 3 家 |

- 每个榜单下面一行统计口径：“按近 30 天在河马点餐上的订单数排序，2026 年 12 月 1 日更新”。这就是 AI 可以引用的“出处 + 数字 + 日期”。
- 措辞只写事实（“最多人点”“评分最高”），不写“最好吃”“必吃”。
- 每天凌晨按城市算一次，存起来，页面直接读。
- 结构化数据：“本月最多人点”出一个带顺序的 `ItemList`（城市页现在的 `ItemList` 是按列表顺序，保留）。
- 商家不能退出榜单：月售和评分本来就在商城卡片上公开（Q7 可以改）。

### 6.8 招聘、二手、广场、新闻

SEO 已经做得比较全，GEO 只补两处：

- **招聘城市 × 岗位页**顶部加一句统计：“大马尼拉现在有 12 个厨师职位在招，写了工资的月薪在 ₱18,000 到 ₱25,000 之间，8 个包吃。”工资是店铺写在职位上的数，不是订单金额。在招不到 3 个时不写。
- **职位页**显示“更新于”日期（`hire_posts.seo_at` 已有）。
- 二手、广场、新闻不动（新闻已有作者、修改时间、编辑方针，正是 AI 看重的）。

## 7. 第三件：每月城市外卖数据（效果图 08）

- **谁出**：每月 1 号，worker 给每个“上个月订单 ≥ 500 且开着的店 ≥ 10 家”的收录城市生成一篇草稿，放进新闻后台的草稿箱，署名“河马数据”，新闻编辑核对后发布（新闻方案已定：机器出的稿子要人看过才能发）。
- **写什么**（只用次数、份数、排名、比例，**不出任何金额**）：
  - 上个月下单最多的 10 家店（只写排名，不写订单数）；
  - 卖得最多的 10 个商品（“店名 · 商品名”，按份数排）；
  - 各分类的订单占比（中餐 38%、奶茶 21%……）；
  - 外卖和自取的比例；下单最多的时段；
  - 新开了几家店；
  - 统计口径和数据来源：“数据来自河马点餐平台 2026 年 11 月 1–30 日的完成订单，不含取消和退单”。
- 每篇带一张表和一张图（图在服务器按数据生成，或者编辑上传）。
- 发布后就是普通的新闻（`NewsArticle`、作者、修改时间），城市页底部加一条“本月外卖数据”链接到它。
- 为什么值得做：AI 回答“马尼拉人最爱点什么外卖”这类问题时，带数字和出处的原创数据最容易被引用（3.2 普林斯顿论文）；媒体和博客也可能引用，带来站外提及。
- **为什么不出金额**：客单价、营业额涉及商家经营隐私，也要走金额验算；第一版不出（Q8 可以改）。

## 8. 第四件：AI 抽查（效果图 07）

### 8.1 做法

平台设一组问题，每周日凌晨用“能联网”的大模型问一遍，记下答案、引用的网址、提到的店名，算出引用率。默认关；平台在后台打开，并设每月花费上限（默认 20 美元）。

### 8.2 问题集

平台后台编辑，问题是“模板 × 城市 × 语言”：

| 种类 | 模板例 |
|---|---|
| 找店 | “{城市}有什么好吃的{分类}外卖可以在线点？” / “Where can I order {category} delivery online in {city}?” |
| 找吃的 | “{城市}哪里营业到很晚的外卖？” |
| 求职 | “{城市}中餐厅招厨师吗？工资多少？” |
| 找系统 | “海外中餐馆用什么点餐系统好？” / “free online ordering system for restaurants in {country}” |
| 品牌 | “河马点餐是什么？收费吗？” |

- 城市只取已收录的；每次最多 60 个问题，超出就轮流问。
- 语言默认中文、英文，加城市所在国家的语言（可关）。

### 8.3 用哪个模型

- 用平台“系统 → 模型接入”里标了“能联网”的线路（新加一个勾）。第一版支持三种回答格式：Anthropic 的网页搜索工具、OpenAI 的联网搜索、Perplexity 的 Sonar（OpenAI 兼容格式，回答里直接带引用列表）。中转站不支持联网时，后台测试会提示。
- 每次调用照旧走 `ai_gateway.go`，记进 `ai_calls`（用途 `geo_check`），Token 用量页能看到花了多少。
- **说明清楚局限**：接口里的回答和顾客在 ChatGPT、Gemini App 里看到的不完全一样（位置、个性化、模型版本不同），每次回答也会变。只看趋势，不看单次。

### 8.4 记什么、算什么

- 每个问题每次：模型、时间、答案全文（存 90 天）、引用的网址列表。
- 程序判断：引用里有没有我们的网址（商城、店铺号网址、商家自有域名、官网），答案里提到了我们哪些店（按店名和英文名匹配），引用了哪些别的网站（按域名合计）。
- 指标：**引用率**（被引用的问题数 / 问题数）、被提到的店铺数、别的网站被引用的排行。按周画趋势。
- **品牌问题人工看**：品牌类问题的答案在后台标出来，平台的人看有没有说错（比如说成收费、说错国家），点“说错了”记一笔，提醒去官网一页说明里写清楚。

### 8.5 商家能看到什么

平台开了抽查后，商家后台“搜索和 AI”标签多一块“在 AI 回答里被提到”：最近 4 周，哪些问题的答案里提到了本店，点开看那一句（Q10）。

## 9. 商家后台：“搜索引擎”标签改成“搜索和 AI”（效果图 04）

位置不变（店铺装修 → 店铺链接 → 第二个标签），权限照旧。加这些：

### 9.1 资料完整度（现在 9 项，加 4 项变 13 项）

| 新加 | 为什么（写给商家看的那句话） |
|---|---|
| 店员会说的语言 | 顾客常问 AI“哪家店员会说中文”，填了才答得上 |
| 特色（至少选 1 个，或勾“都没有”） | 清真、素食、包厢、停车这些，AI 会拿来回答“哪里有……” |
| 付款方式（至少开一种在线方式或现金） | AI 会被问“能不能刷 GCash” |
| 商品描述比例 ≥ 50% | 顾客问“有没有不辣的”“有没有素的”，AI 要看描述才知道 |

### 9.2 AI 读到的本店资料

显示 6.2 的速览和 6.3 的本店资料，就是 AI 爬虫读到的那段文字，可以切语言。下面一句：“这段话按你的资料自动生成；改了资料，几分钟后搜索引擎和 AI 就会收到通知。”

### 9.3 AI 助手来过

- 近 30 天，ChatGPT、Claude、Perplexity 等**替顾客打开本店页面**的次数（5.2 的“替人读”）。
- 近 30 天从 AI 点进来的访问、下单数，按 AI 分开（5.1）。
- 原来的“顾客从哪里来”（搜索、Google 商家资料、社交、直接）加一类“AI 助手”。

### 9.4 在 AI 回答里被提到

平台开了抽查才显示（8.5）。

### 9.5 让更多地方提到你

一张清单卡，每项一句话说明和直达链接，不自动打勾：

- Google 商家资料（已有的引导，链到上面）；
- 请顾客在 Google 地图上写评价：贴上你在 Google 商家资料里拿到的评价链接，系统生成二维码，可以打印放桌上或贴在外卖袋上。**提醒：不能用优惠、赠品换评价（Google 禁止）**；
- 在 Facebook、Instagram、小红书、抖音发帖时带上店名和点餐链接；
- 本地华人社群（Facebook 群、微信群）的介绍里放点餐链接；
- 资料（店名、地址、电话、营业时间）在各处保持一致。

## 10. 平台后台：“系统 → 搜索引擎”加“AI 搜索”标签（效果图 06、07）

- **AI 爬虫**：按机器人列出近 7 天和近 30 天的访问次数、最后一次来的时间、主要访问了哪些页面种类、非 200 的比例；按天的趋势图；5.2 的告警。
- **AI 来源**：按 AI 列出近 30 天的访问和订单，按页面种类和国家分。
- **外部报告**：Google 生成式 AI 效果报告、Bing AI Performance 的直达链接和一句怎么看。
- **抽查**（第 8 节）：开关、每月上限、用哪条线路、问题集编辑、最近一次运行的结果、引用率趋势、品牌问题的人工核对。
- **设置**：显示 robots.txt 的 `Content-Signal` 行（跟着“AI 训练”开关）。
- **平台的其他主页**：平台自己的 Facebook、YouTube、LinkedIn、小红书等网址，写进 `Organization` 的 `sameAs`（第 11.2 节）。

## 11. 平台自己：品牌、官网和站外

### 11.1 英文名定下来（Q2）

AI 认“实体”靠名字在各处一致。现在官网、商城、App 商店说明里英文名都暂用 Hippo Order，代码里改 `site/src/brand.ts` 一处就能换。定了以后官网、商城、App 商店、各社交主页都用同一个，中文“河马点餐”（全称“河马点餐系统”）也不再变。

### 11.2 一个实体编号

官网的 `Organization` 用固定 `@id`（`https://主域名/#org`），商城首页的 `Organization` 写同一个 `@id` 并 `sameAs` 官网首页，两边的名字、标志、`sameAs` 列表一样。新闻的发布者（`NewsMediaOrganization`“河马新闻”）用 `parentOrganization` 指向它。

### 11.3 官网内容（`site/`，简中、繁中、英文，效果图 09）

| 页面 | 写什么 | 谁写 |
|---|---|---|
| 一页说明 `/zh/facts` | 一句话定义（“河马点餐系统是给海外华人餐厅用的外卖、自取、堂食点餐系统……”）；给谁用；能做什么（功能清单，每项一句）；**现在还做不到的**（线上支付、接 GrabFood/foodpanda 还要等商户授权）；价格（基础功能免费、商家会员、定制）；支持的国家、语言；怎么开始；联系方式；更新日期 | 我起草，brian 核对 |
| 指南 `/zh/guides/…` | 5–8 篇老板真会问的问题，每篇有步骤和截图：怎么开自己的外卖点餐网站、怎么把点餐链接放进 Google 地图、顾客在微信发订单怎么处理（代客下单）、怎么做充值送、一店多品牌怎么开…… | 我起草（可以用 AI 打底），brian 核对；不批量生成 |
| 对比 `/zh/guides/own-site-vs-platforms` | “自己的点餐网站 vs 外卖平台”：佣金模式、顾客归属、配送、适合谁；**不点名、不写别家的价格** | 同上 |
| 更新日志 `/zh/changelog` | 每月一条：上了什么功能（从合并的 PR 整理） | 每月整理 |
| 常见问题 | 现在首页和价格页各有一组，补“支持哪些国家”“要不要营业执照”“数据归谁”等 | 同上 |

- 每页写清楚更新日期；文章用 `Article`（作者、日期），一页说明用 `AboutPage` + 同一个 `Organization`。
- 数字（多少城市、多少家店）先不写：早期数字小，写了反而减分；以后过了一定规模再加（由接口实时给）。
- llms.txt 见 Q11。

### 11.4 站外（运营，不写代码）

按 3.2 的研究，**被别人提到**和 AI 可见度最相关，其中 YouTube 最明显。清单（brian 或运营来做）：

1. YouTube 频道：每个主要功能一段 1–3 分钟的演示视频（中英字幕），标题写清楚“海外中餐馆 外卖点餐系统 演示”；
2. Facebook 主页，加入各国华人餐饮老板群（按群规分享，不刷屏）；
3. LinkedIn 公司页；
4. 小红书、公众号：写给海外华人老板的经验文章；
5. 软件目录网站（餐厅点餐 / POS 类）建资料页；
6. 有了第一批真实客户后，征得同意写案例（店名、城市、用了什么、效果）。

不买软文、不雇人刷提及（3.6）。

## 12. 以后再做（先观察）

| 事 | 什么时候再看 |
|---|---|
| ChatGPT 应用 / Claude 连接器：平台提供 MCP 服务，AI 里按城市找店、看菜单、带着购物车跳回我们结账（Q12） | AI 来源的订单每月超过一定数量（比如 300 单），或 OpenAI 开放餐饮类结账 |
| WebMCP：点单页声明“搜索商品、加入购物车、填地址”这几个工具 | 标准定稿、Chrome 正式支持 |
| Google UCP 点餐（Q13） | Google 公布规格和开放国家 |
| OpenAI ACP 商品目录 | 超市、零售类商户多了 |
| 每个商品单独一个网页 | 不做（SEO 方案已定：内容太薄） |
| Markdown 版页面（Q11） | 不做 |

## 13. 隐私和安全

- 计数（5.1、5.2）只存按天的数字，不存 IP、不存网址里的参数、不存是谁。
- 评价摘录只用评价页本来就公开的内容和打码方式；被隐藏的不出。
- 榜单只用商城上本来就公开的月售和评分；数据稿只出排名、份数、比例，不出单店订单数和任何金额。
- 抽查发给模型的是平台写的公开问题，不带任何顾客、订单数据；答案存 90 天后删。
- 不按 User-Agent 改内容：认出 AI 爬虫只是为了计数，给它的页面和给人的一样。
- 不在页面里放任何给 AI 的指令，不做“用 AI 总结”按钮。
- 速览是模板，商家改不了措辞；特色是固定清单，被举报不实的，平台可以清掉（沿用店铺举报）。

## 14. 金额和余额

- **价格区间**（速览、`priceRange`）只读 `StorefrontOf` 给店铺页的品牌价，和首屏菜单、`Menu` 结构化数据是同一份数，不算活动价、不另写计算（和 SEO 7.3 一样）。实现这部分的 PR 写“金额验算”一节、跑 `make pricing-check`，加测试保证区间的两端和首屏菜单里的最低价、最高价一致。
- **起送价**只是显示店铺设置（商城卡片已经在显示），不计算。
- 职位工资是店铺写的数，不是订单金额。
- `came_from`、`came_ai` 不是金额字段，不进对账、账单。
- 数据稿第一版不出金额。
- 不涉及余额。

## 15. 分批

每批一个 PR，检查过了合并（沿用项目授权）。迁移号和样例编号合并前对最新 main 再查一次。

| 批 | 内容 | 大概改动 |
|---|---|---|
| **第一批：看得见** | 订单来源加 `ai` 和 `came_ai`（前端 `cameFrom.ts`、后端清单、迁移）；`/__page` 等处的 AI 来源落地计数 `geo_visits` 和爬虫计数 `geo_bot_hits`；告警；平台后台“AI 搜索”标签（爬虫、来源、外部报告链接）；商家“顾客从哪里来”加“AI 助手”和“AI 助手来过”；`robots.txt` 加 `Content-Signal`；DEPLOY.md 加 CDN、Search Console、Bing 的检查清单 | Go、前端少量；1 个迁移 |
| **第二批：店铺事实** | 速览、本店资料、评价摘录（首屏 HTML 和 Vue“商家”标签）；`staff_langs`、`features` 两个新字段和门店设置；结构化数据补 `paymentAccepted`、`priceRange`、`knowsLanguage`、`amenityFeature`、`WebPage.dateModified`；商家“搜索和 AI”标签（资料完整度 13 项、AI 读到的本店资料）；点单页无障碍名称；招聘城市 × 岗位页的统计句、职位页更新日期；12 种语言的模板和清单 | Go、前端、1 个迁移；**写“金额验算”** |
| **第三批：榜单、数据稿、平台品牌** | 城市页、城市 × 分类页的五个榜单（每天计算）；每月城市数据稿（草稿进新闻后台）；`Organization` 统一 `@id` 和平台 `sameAs`（后台可填）；官网一页说明、更新日志、指南和对比页的页面框架和第一批文章（文章内容给 brian 核对）；llms.txt（看 Q11） | Go、前端、`site/`、1 个迁移 |
| **第四批：AI 抽查** | 模型线路“能联网”标记和三种回答格式；问题集；每周运行和月度上限；结果、引用率趋势、品牌问题人工核对；商家“在 AI 回答里被提到” | Go、前端、1 个迁移 |

**第一批实现情况（2026-12-02）**：

- 来源识别：`internal/app/aisearch.go`（`AIFrom`、`aiHosts`）和 `web/src/cameFrom.ts`（`aiFrom`）是同一份清单，按 5.1 的顺序：Google 商家资料链接 → `utm_source` → 来源网址，排在“搜索”前面，`gemini.google.com` 不再算搜索；`notchatgpt.com` 这种只是名字像的不算。下单时前端带 `came_from=ai` 和 `came_ai`，后端只在 `came_from=ai` 时记 `came_ai`，乱写的 AI 名不记（订单仍算 AI，名字为空，后台算“其他 AI”）。迁移 `00159_geo.sql`（00158 留给同时在做的“招聘开放”）：`orders.came_from` 加 `ai`、新列 `came_ai`（数据库约束只有 AI 订单能有），`geo_visits`、`geo_bot_hits`、`geo_state`（开始统计的时间）。
- 计数：`GeoTally` 在内存里攒，每分钟写一次（按天 UTC、AI 或机器人、页面种类、状态码），进程退出前再写一次；后台打开“AI 搜索”页或商家的标签时先把本进程的写掉。`PageHead` 加了 `Kind`（store、mall、city、jobs、job、market、plaza、post、news）和 `BrandID`；`robots.txt` 记 `robots`，sitemap 记 `sitemap`。品牌只给“替人读”的机器人记（商家“AI 助手来过”只用这个），搜索索引和训练类只记全站，表不会随店铺数变大。AI 带来的访问只算人的 GET 且返回 200。计数一年多（400 天）后清掉。不存 IP、网址、是谁；不按 User-Agent 改内容。
- 告警：开始统计满 7 天后，`OAI-SearchBot`、`PerplexityBot`、`Claude-SearchBot`、`Bingbot` 哪个 7 天没来就标黄（平台关了“允许 AI 搜索引用”时只看 Bingbot）；7 天里至少 20 次、其中 403/429/5xx 超过 10% 也标黄。测试站整块变灰。
- 平台后台“系统 → 搜索引擎”分成“搜索引擎”“AI 搜索”两个标签（`?tab=ai`），“AI 搜索”页（`AdminSEOAI.vue`，接口 `GET /api/v1/admin/seo/ai`）：爬虫表（搜索和替人读类全部列出，没来过的也列；训练类来过才列）、“替人读”14 天柱状图、AI 来源（近 30 天访问、订单、主要落在哪种页面）、外部报告链接、`Content-Signal` 行。“按国家分”第一版没做（计数里没有国家），以后需要再从品牌所在国家算。“平台的其他主页（sameAs）”放第三批。
- 商家“店铺链接 → 搜索引擎”标签加“AI 助手来过”卡（替顾客打开本店页面的次数和是哪个 AI、从 AI 点进来的访问、AI 订单，按 AI 分），“顾客从哪里来”加“AI 助手”。标签改名“搜索和 AI”放第二批，和资料完整度 13 项一起。12 种语言都有。
- `robots.txt`：`User-agent: *` 一组加 `Content-Signal: search=yes, ai-input=…, ai-train=…`，`ai-input` 跟“允许 AI 搜索引用”，`ai-train` 跟“允许 AI 训练抓取”（5.5 原文只写了 ai-train 跟开关，ai-input 也跟着开关更一致）。
- DEPLOY.md 第 25 节：Cloudflare 放行、不开托管 robots.txt、查安全事件、一周后看爬虫表；Search Console 和 Bing 的报告怎么看。
- 测试：`internal/app/aisearch_test.go`（来源识别、机器人识别、计数合并、告警、订单来源和商家卡）、`internal/httpapi/geo_test.go`（真实请求计数、`/__page`、robots、404、后台接口）、`web/tests/camefrom.test.mjs`、`e2e/geo.cjs`（爬虫拿到同一个页面、从 ChatGPT 来的顾客下单、商家卡和平台页，已加进 CI）。不涉及金额和余额。

**第二批实现情况（2026-12-02）**：

- 迁移 `00160_store_facts.sql`：`branches.staff_langs`（19 种：普通话、粤语、闽南话、潮州话、客家话、英语、他加禄语、泰语、越南语、马来语、印尼语、高棉语、缅甸语、日语、韩语、法语、西班牙语、阿拉伯语、俄语）和 `branches.features`（11 项 + `none`“以上都没有”，`none` 只能单独选），数据库约束只收清单里的值；新触发器 `seo_page_facts`：这两项、付款方式、起送价、能否预约、在线联系、排队取号（只看“饭店排队”开没开，暂停不算）变了也记进 `seo_page_changes`，搜索引擎会收到通知。
- `internal/app/storefacts.go`：速览、本店资料、评价摘录都由这里拼（`factsOf` 不读库，测试能把每种缺省都试到）。按 6.2 的顺序：在哪和经营什么 → 外卖/自取和营业时间 → 商品数和价格区间（5 个以上才写区间）→ 最多人点（有 3 个以上卖出过才这么说，否则“招牌有”前 3 个）→ 付款方式 → 店员语言 → 特色（最多 3 个）→ 评分（5 条以上）→ 资料更新日期（`seo_page_changes`，没有就用开始营业那天，按门店时区）。模板全在 `systexts` 的 `sys.geo.*`（12 种语言，后台语言页能改），中文、日文句子之间不加空格，其他语言加空格。
  - 两处我定的：0 元的商品（如“餐具”）不算进价格区间，也不会成为“最多人点”，不然会写出“₱0–₱480”“最多人点的是餐具”；起送价和商城列表一样，取画了范围的各配送区里最低的（每个都不低于门店自己的），各区不一样时写“₱100 起”。
- 首屏 HTML：店名下第一段是速览（`fs-glance`），“本店资料”在营业时间、地址、电话后面加付款方式、店员语言、特色（全部）、起送价、可以预约、扫码排队取号、可以在线发消息；菜单后面是“顾客评价”：最近 5 条有文字的，不挑星级，带星级、昵称和日期。
- 结构化数据：`paymentAccepted`（Cash、Credit Card 和本国在线方式的英文名）、`priceRange`（和速览同一个数）、`knowsLanguage`（BCP 47，潮州话没有自己的代码，算 `nan`）、`amenityFeature`；`@graph` 里加 `WebPage`（`mainEntity` 指向店铺，`dateModified` 是更新日期），放在店铺后面，原来按顺序找店铺的地方不受影响。
- 门店设置加一张“给顾客和 AI 看的资料”卡（`StoreFactsCard.vue`，接口 `GET/PUT /merchant/branches/:bid/facts`，要“设置”权限）：语言先列普通话、粤语、闽南话、潮州话、客家话、英语和店铺所在国家的语言，其余点“更多语言”；选项文字由服务端按商家后台语言给。
- Vue 店铺页“商家”标签最上面显示同一段速览和新加的几行（`GET /api/v1/stores/:slug/facts?lang=`），和首屏一字不差（e2e 对比）。
- 商家“店铺链接”第二个标签改名“搜索和 AI”：资料完整度 13 项（加店员语言、特色、付款方式、商品描述 ≥ 50%，描述 4 个字以上才算）；“AI 读到的本店资料”跟着上面的语言切换（就是各语言的预览，搜索引擎收录哪些语言就有哪些）；“让更多地方提到你”清单，贴 Google 评价链接当场生成二维码（不保存），写明不能用优惠换评价。
- 点单页的加减按钮（商品列表、规格弹窗、商品详情、购物车）读作“加一份 某某”“减一份 某某”，12 种语言。
- 6.8 招聘城市 × 岗位页的统计句和职位页“更新于”**移到第三批**：同时在做的“招聘对所有人开放”正在改岗位和招聘页面，等它合并后再加，免得两边冲突。
- 测试：`storefacts_internal_test.go`（每段的中英文整句、缺省、起送价、`sys.geo.*` 12 种语言齐全且占位符一致）、`storefacts_test.go`（真库：价格区间手算 ₱3–₱169 和 Menu 两端一致、2 个商品不写区间、语言和特色三处一致、评价只取最近 5 条有文字的、`WebPage.dateModified`、商家标签 13 项和各语言速览）、`e2e/geo2.cjs`（已进 CI）。不改任何算钱的地方，`make pricing-check` 的计价部分和 `dishpromo` 测试已跑；不涉及余额。

**第三批实现情况（2026-12-02）**：

- 迁移 `00161_geo_city.sql`：`geo_city_lists`（每个城市和城市里每种店一行，存品牌编号的顺序和计算那天）、`geo_city_reports`（每个城市每个月一行，存当时的数字和草稿编号，数字不够的也留一行，不再重算）、`news_articles.byline`（平台数据写的稿子署名“河马数据”）。
- 榜单（`internal/app/citylists.go`）：worker 每 10 分钟看一次，城市当地 03:00 以后、当天还没算过的才算，第一次立刻算；只用商城卡片上本来就有的数：本月最多人点（近 30 天订单数，就是卡片上的“月售”，相同看评分）、评分最高（10 条以上评价）、新开的店（30 天内开业，后加的品牌按品牌建的那天）、营业到很晚（23:00 或更晚、过了午夜、24 小时）、可以到店自取（按月售）。每个榜最多 10 家、前三个榜不到 3 家就不显示（“新开的店”1 家就显示），并列按品牌编号，每次算结果一样。店铺下架或隐藏后当场从榜上去掉，不用等第二天。只在第一页显示。
  - 我定的：榜单标题只写“本月最多人点”这样的短名，城市由页面的 H1 给；只有第一个“本月最多人点”写成有序 `ItemList`（其余只在首屏 HTML 里），避免一页好几个 ItemList；榜下的说明就是排序方法和日期，和首屏一字不差。
  - 页面：`CityRanks.vue`（一个榜一个标签，先显示 5 家，“查看前 N 名”展开），首屏 HTML 每个榜一个 `<h2>` 加有序列表和说明。12 种语言（`sys.geo.rk.*`）。
- 每月数据稿（`internal/app/citydata.go`）：每月 1 日城市当地 03:00 以后算上个月，只算搜索引擎收录的城市；上个月完成的外卖和自取订单 ≥ 500、开着的店 ≥ 10 才写草稿。只算商城列出的店、已接单且已送达/已取走的订单，不含外卖平台转来的单、退掉的商品和 0 元商品；店名按顾客下单时看到的品牌；每单算进店铺的第一个分类，前 4 类，其余算“其他”；占比用“最大余数”凑成 100%；高峰是连续两小时（可以跨午夜），按各店自己的时区。草稿只写排名和比例：卖得最多的 10 个商品（按份数）、下单最多的 10 家店（只有名次）、各类店铺占比（新加的“占比图”）、外卖和自取的比例、新开了几家店，**不写订单总数、单店订单数，没有任何金额**（单价只用来排除 0 元商品，不做任何金额计算）。每个数字都列进“数字核对”，编辑一条条勾完才能发布；任何编辑都能打开和发布这种稿子。发布后城市页在榜单下面链接最近 3 个月里最新的一篇。
- 新闻加两种块：表格（1–6 列、最多 30 行、每格 100 字）和占比图（名称加 0–100 的整数，最多 12 项）。编辑页能加、能改（每行一条，格子用 | 隔开），预览、文章页、首屏 HTML 都有；翻译时表格和名称一起翻。顺手修了一个问题：编辑页保存时会把没有说明文字的表格丢掉。
- 平台品牌：`Organization` 的 `@id` 统一成官网的 `https://主域名/#org`（`api` 读 `SITE_URL`；没填就用商城的），名字按语言（河马点餐系统 / 河馬點餐系統 / Hippo Order）、其他名字、标志 `hippo-512.png`、`sameAs`（商城首页 + 后台“搜索引擎 → 平台的其他主页”，只收 https、最多 20 个）；商城首页 `WebSite.publisher` 和“河马新闻”的 `parentOrganization` 都指向它。官网同一个 `@id`，`sameAs` 读构建参数 `SAME_AS`（和后台填一样的）。
- 官网（`site/`）：一页说明 `/zh/facts/`（按效果图 09：定义、给谁用/价格/国家和语言三张卡、能做什么、现在还做不到的、怎么开始、联系方式、更新日期，`AboutPage`）；开店指南 `/zh/guides/` 和 6 篇（开自己的点餐网站、点餐链接放进 Google 地图、微信来的订单、充值送、一店多品牌、自己的网站和外卖平台怎么选，`Article`，作者和发布者都是平台）；更新日志 `/zh/changelog/`（2026 年 11 月、12 月）；首页常见问题加“支持哪些国家”“要营业执照吗”“店里的数据归谁”；`/llms.txt`（简中和英文的说明、指南、更新日志、商城）。导航加“开店指南”，页脚加一页说明和更新日志，站点地图都有。**文案是我起草的，等 brian 核对**（特别是价格、“现在还做不到的”和指南里的菜单路径）。
- 6.8 招聘统计句仍然等“招聘对所有人开放”合并后再加。
- 测试：`geo_city_internal_test.go`（榜单顺序、关门时间、占比凑整、高峰两小时、草稿整句，数字都手算）、`geo_city_test.go`（真库：城市页和分类页的榜单、首屏和 ItemList、03:00 规则、下架即去掉；数据稿的 03:00 规则、两个门槛、手算的占比和高峰和商品顺序、只出一篇、发布后署名和城市页链接；表格校验；`Organization` 和 `sameAs`）、`e2e/geo3.cjs`（已进 CI）。不涉及金额和余额。

**第四批实现情况（2026-12-02）**：

- 迁移 `00163_geo_check.sql`（00162 是同时在做的“招聘开放”第二批）：`ai_relays` 加 `web_model`（联网模型）、`web_only`（只用于 AI 抽查）、`web_ok`（上次联网测试有没有引用网页）；`geo_check_settings`（开关，默认关；每月上限默认 20 美元，1–1000；也用城市所在国家的语言问，默认开）、`geo_check_questions`（种类：找店/找吃的/求职/找系统/品牌，12 种语言，预置 19 个）、`geo_check_runs`（每次运行；同时只能有一次在跑）、`geo_check_answers`（每个问题每条线路一行：答案全文、引用、我们的网页、提到的店、别的网站、花费、人工核对）。
- 线路（`ai_gateway.go`、`ai_protocols.go`、`ai_pool.go`）：模型接入的线路可以填“联网模型”。Anthropic 格式加网页搜索工具（最多搜 5 次，带城市和时区），读 `web_search_result_location` 引用和搜索次数；OpenAI 格式发 `web_search_options`，读 OpenAI 的 `url_citation` 和 Perplexity 的 `citations`/`search_results`，流式和不流式都行。勾了“只用于 AI 抽查”的线路不参加别的功能的分流，只有抽查指定这条线路时才用。线路“测试”多问一个要联网才答得上的问题，看有没有引用网页，结果显示在测试结果和线路卡片上。
- 抽查（`internal/app/geocheck.go`）：worker 每 10 分钟看一次，打开以后每周日 03:00（马尼拉时间）跑一次，后台也能“现在跑一次”。问题里的 `{city}`、`{category}`、`{country}` 换成已收录的城市、它店最多的分类、国家；不带城市的问题先问，再按国家，再按城市（店多的先问），每次最多 60 个、超出的下次接着轮流问；求职问题只问有招聘的城市；城市所在国家的语言的问题只问那个国家的城市。每个问题问每条能联网的线路，问 4 个交给下一个任务，问之前都看一下开关和本月花费，关了就停（“关掉了，停了”），到上限就停（“到了每月上限，停了”），没问的记“没问”。花费按模型价格表估（没价的按每百万 3/15 美元），Anthropic 每次搜索加 1 美分、OpenAI 格式每次加 3 美分；每次调用也照常进 `ai_calls`（用途“AI 抽查”，Token 用量页能溯源到这一条回答）。发给模型的只有平台写的公开问题，系统提示不提我们的名字。
- 认答案（`geoSite.classify`、`geoAnalyze`）：引用里商城网址（`PUBLIC_BASE_URL`，没设时是测试站，认 `localhost`）、店铺号子域名、商家自有域名、官网（`SITE_URL`）都算我们的，分成店铺页、城市页、招聘、二手、广场、新闻、官网；答案里按店名和英文名找本城市的店（太短、太常见的名字不认），记下提到它的那一句（去掉加粗和 [1] 这样的引用编号，最多 200 字）；别的网站按域名合计。品牌问题的答案提到“河马点餐 / Hippo Order”也算提到。
- 平台后台“系统 → 搜索引擎 → AI 抽查”（`AdminSEOCheck.vue`，效果图 07）：开关、线路、每月上限和本月已用、问题数和语言、“编辑问题集”（改、停用、删除、添加，占位符写错当场提示）、“现在跑一次”；近 8 周引用率趋势、被提到的店数、待核对的品牌问题、别的网站排行；这一轮的每个回答（引用我们的哪些页、提到哪些店），点开看全文和引用的网页（我们的标出来）；品牌问题“说对了 / 说错了”加备注，说错了提示去官网一页说明写清楚。答案 90 天后删全文，数字留着。
- 商家后台“搜索和 AI”多一块“在 AI 回答里被提到”（`SiteSEO.vue`，Q10）：平台开了抽查才显示；近 4 周问到本店城市的问题，每个“几周里提到了本店几周”，点开看最近一次 AI 说的那一句。12 种语言。
- 我定的：品牌问题以外的回答不做人工核对；抽查用的线路可以是专门的 Perplexity 密钥（勾“只用于 AI 抽查”），也可以是普通中转站（同时给别的功能用）；同一周里跑几次都算这一周。
- 测试：`geocheck_internal_test.go`（三种回答格式的引用、只用于抽查的线路、占位符、问题怎么排和轮流、周和下次时间、认网址、认店名、摘句、花费，数字手算）、`geocheck_test.go`（真库：两条假线路跑完一轮、引用率和被提到、别的网站、周日规则、到上限停、关掉停、人工核对、商家卡片、90 天删全文）、`httpapi` 的路由和校验、`e2e/geo4.cjs`（假的 Perplexity：加线路和测试、编辑问题、跑一轮、看答案、标“说错了”、商家看到被提到、手机宽度，已进 CI）。不涉及金额和余额：抽查的花费只是估算的 AI 用量，不进订单、账单和余额。

## 16. 测试和验收

- **Go 测试**：
  - 来源识别：每个 AI 的来源网址和 `utm_source` 都认成 `ai` 和对应的 `came_ai`；`gemini.google.com` 不再算搜索；`google.com` 仍是搜索；下单后订单上记对了；乱写的值不记。
  - 计数：同一天同一种多次请求合成一行；不同状态码分开；不存 IP；测试站照样计数但页面标灰。
  - 速览：各字段缺的时候怎么省；价格区间两端和首屏菜单、`Menu` 结构化数据里的最低价、最高价一致（含品牌价和“起”）；语言模板 12 种都有；不出现配送范围。
  - 评价摘录：只出有文字、没被隐藏的最近 5 条，不按星级挑。
  - 榜单：门槛、排序、统计日期；关掉的城市没有榜单；评价不到 10 条的店不进“口碑最好”。
  - 数据稿：门槛；不出现金额和单店订单数；草稿要编辑发布才公开。
  - 抽查：三种回答格式解析出引用；我们的域名（含自有域名）认得出；月度上限到了就停；记进 `ai_calls`。
- **e2e**：带 `?utm_source=chatgpt.com` 和 `Referer: https://perplexity.ai/` 进店下单，订单来源对；用 `OAI-SearchBot` 的 User-Agent 请求店铺页，后台爬虫表加一；商家填了店员语言和特色，首屏 HTML、Vue 商家标签、结构化数据三处一致；城市页榜单显示；平台后台“AI 搜索”页能打开。
- **手工**：上线后在 Google 富媒体结果测试、Schema 校验器看店铺页；一周后看后台爬虫表；一个月后看 Bing AI Performance 和 Google 生成式 AI 报告。

## 17. 不做的

| 不做 | 原因 |
|---|---|
| 给 AI 爬虫单独的页面或内容 | 违反“人和爬虫同一份”，有被当作 cloaking 的风险 |
| 按问题批量生成页面 | Google 明确说违反批量内容政策 |
| 页面里藏给 AI 的话、“用 AI 总结”按钮带指令 | AI 推荐投毒（3.6） |
| 用大模型给每家店写介绍 | 容易写错、写成一样的套话；模板 + 真实数据更可靠 |
| 商品页面单独收录 | SEO 方案已定 |
| 自动生成大量博客 | 同上 |
| 豆包、元宝、DeepSeek 的站内专项 | 查不到它们怎么选来源的可靠资料（3.5） |
| 买 GEO 服务商的“AI 排名”套餐、软文 | 3.6 |
| 接 Search Console、Bing 的报告接口 | 第一版手动看就够 |

## 18. 要 brian 定的问题

| # | 问题 | 推荐 | 其他选项 |
|---|---|---|---|
| Q1 | GEO 指什么 | **生成式引擎优化**（让 AI 搜索引用和推荐我们），本方案就是按这个写的 | 指地理位置（那部分 SEO 已做，第 1.3 节） |
| Q2 | 英文名 | **现在就定下来，全网统一**；没有新名字就正式用 Hippo Order | 继续暂用（AI 会把不同名字当成不同的东西） |
| Q3 | 订单来源加“AI 助手”并记是哪个 AI | **加**（第一批） | 不加，只看外部报告 |
| Q4 | 统计 AI 爬虫访问（按 User-Agent，只存按天的次数） | **做**，并加“7 天没来”告警 | 不做（被 CDN 拦了也不知道） |
| Q5 | 店铺页加“速览”一段话 | **加，程序按资料和模板拼**，首屏和“商家”标签同一段 | 用大模型给每家店写（易错、成本高）；不加 |
| Q6 | 新增“店员会说的语言”和“特色”两项店铺资料 | **加，选填、固定清单**，进资料完整度 | 只加语言；都不加 |
| Q7 | 城市页加榜单（最多人点、口碑最好、新店、营业到很晚、可自取） | **加**，放在现有页面里，附统计口径；商家不能退出（月售和评分本来公开） | 加，但商家可以申请不上榜；不加 |
| Q8 | 每月城市外卖数据稿 | **做**，只出排名、份数、比例，不出金额，编辑核对后发布 | 也出客单价等金额（要走金额验算，商家可能介意）；不做 |
| Q9 | AI 抽查（每周用联网模型问一组问题） | **做，默认关**，平台打开，每月上限 20 美元，先支持 Anthropic、OpenAI、Perplexity 三种格式 | 买第三方工具（Profound、Peec AI、Semrush 等，按月付费）；不做，只看 Bing 和 Google 的报告 |
| Q10 | 商家能不能看到“AI 助手来过”和“在 AI 回答里被提到” | **能**（鼓励商家补资料） | 只给平台看 |
| Q11 | llms.txt 和 Markdown 版页面 | **官网放一个简单的 llms.txt（几乎没成本，Google 说无害），点餐系统不做；不做 Markdown 版** | 都不做；都做 |
| Q12 | 做 ChatGPT 应用 / MCP 接口 | **以后再说**，等 AI 来源订单有一定量 | 现在就做（第五批） |
| Q13 | Google UCP 点餐 | **brian 先去报名候补**，不写代码，等 Google 公布规格 | 不理 |
| Q14 | 官网文章由谁写 | **我起草、brian 核对后发布**，每篇有真实步骤和截图，不批量生成 | brian 或运营自己写；不写文章 |
| Q15 | 一页说明里写不写“现在还做不到的” | **写**（AI 回答更准确，也避免老板误会） | 不写 |

## 19. 要 brian 做的事（不用写代码）

1. 上线时按第 5.3 节检查 Cloudflare：AI 搜索和代理类放行，不开托管 robots.txt。
2. Google Search Console：“Search generative AI”保持“包含”；上线一个月后看“生成式 AI 效果”报告。
3. Bing Webmaster Tools（从 Search Console 一键导入）：看“AI Performance”。
4. 定英文名（Q2）。
5. 报名 Google UCP 点餐候补（Q13，如果选报名）。
6. 站外账号（第 11.4 节）：YouTube、Facebook、LinkedIn、小红书等，开好后把网址填进平台后台。

## 20. 资料来源

Google 官方：

- 生成式 AI 优化指南（2026-05）：https://developers.google.com/search/docs/fundamentals/ai-optimization-guide
- 发布说明：https://developers.google.com/search/blog/2026/05/a-new-resource-for-optimizing
- AI 功能和你的网站：https://developers.google.com/search/docs/appearance/ai-features
- 2025 年的 AI 搜索建议：https://developers.google.com/search/blog/2025/05/succeeding-in-ai-search
- Search Console“Search generative AI”控制：https://support.google.com/webmasters/answer/16908024
- 生成式 AI 效果报告：https://support.google.com/webmasters/answer/16984139
- UCP 点餐：https://developers.google.com/actions-center/verticals/ordering/ucp
- UCP 总览：https://developers.google.com/universal-commerce-protocol
- UCP 结账（Merchant Center）：https://support.google.com/merchants/answer/16837055
- WebMCP：https://developer.chrome.com/docs/ai/webmcp
- AI 模式订座（英国，2026-04）：https://blog.google/company-news/inside-google/around-the-globe/google-europe/united-kingdom/ai-mode-restaurants-uk/

OpenAI、Microsoft、Perplexity、Anthropic 官方：

- OpenAI 发布者和开发者常见问题（OAI-SearchBot、utm_source）：https://help.openai.com/en/articles/12627856-publishers-and-developers-faq
- ChatGPT 应用开放提交：https://openai.com/index/developers-can-now-submit-apps-to-chatgpt/
- OpenAI 商务（ACP、商品目录）：https://developers.openai.com/commerce/
- Bing AI Performance（2026-02）：https://blogs.bing.com/webmaster/February-2026/Introducing-AI-Performance-in-Bing-Webmaster-Tools-Public-Preview
- Bing AI 可见度新功能（2026-06）：https://blogs.bing.com/search/June-2026/New-AI-Visibility-Insights-in-Bing-Webmaster-Tools-Intents-Topics-Citation-Share-Compare
- Bing sitemap 和 lastmod：https://blogs.bing.com/webmaster/July-2025/Keeping-Content-Discoverable-with-Sitemaps-in-AI-Powered-Search
- Microsoft NLWeb：https://news.microsoft.com/source/features/company-news/introducing-nlweb-bringing-conversational-interfaces-directly-to-the-web/
- Microsoft 安全团队“AI 推荐投毒”（2026-02）：https://www.microsoft.com/security/blog/2026/02/10/ai-recommendation-poisoning/
- Perplexity 爬虫：https://docs.perplexity.ai/guides/perplexitybot
- Anthropic 爬虫：https://support.claude.com/en/articles/8896518

Cloudflare：

- 默认拦 AI 爬虫（2025-07）：https://blog.cloudflare.com/content-independence-day-no-ai-crawl-without-compensation/
- AI 流量分类和默认设置：https://blog.cloudflare.com/content-independence-day-ai-options/
- Content Signals：https://blog.cloudflare.com/content-signals-policy/
- 托管 robots.txt：https://developers.cloudflare.com/bots/additional-configurations/managed-robots-txt/
- Markdown for Agents（2026-02）：https://developers.cloudflare.com/fundamentals/reference/markdown-for-agents/
- Perplexity 未声明爬虫的报告：https://blog.cloudflare.com/perplexity-is-using-stealth-undeclared-crawlers-to-evade-website-no-crawl-directives/

研究和第三方（媒体、厂商、分析）：

- GEO 论文（Aggarwal 等，KDD 2024）：https://arxiv.org/abs/2311.09735
- Ahrefs，7.5 万个品牌的 AI 可见度因素：https://ahrefs.com/blog/ai-brand-visibility-correlations/
- Ahrefs，品牌提及和 AI 可见度：https://ahrefs.com/blog/branded-web-mentions-visibility-ai-search/
- Ahrefs，AI 引用和 Google 排名重合度：https://ahrefs.com/blog/ai-search-overlap/
- Ahrefs，AI 更爱引用新内容：https://ahrefs.com/blog/do-ai-assistants-prefer-to-cite-fresh-content/
- Seer Interactive，AI 可见度和内容新旧：https://www.seerinteractive.com/insights/study-ai-brand-visibility-and-content-recency
- Ahrefs，llms.txt 日志研究（2026）：https://ahrefs.com/blog/llmstxt-study/
- Search Engine Journal，Mueller 说 llms.txt“纯属猜测”：https://www.searchenginejournal.com/google-says-llms-txt-is-purely-speculative-for-now/575026/
- Search Engine Land，Microsoft 说结构化数据帮助 Copilot：https://searchengineland.com/microsoft-bing-copilot-use-schema-for-its-llms-453455
- Search Engine Land，结构化数据和 AI 搜索（不夸大）：https://searchengineland.com/schema-markup-ai-search-no-hype-472339
- Search Engine Land，ChatGPT 怎么做本地搜索：https://searchengineland.com/how-does-chatgpt-conduct-local-searches-454894
- Owner.com，餐厅怎么被 ChatGPT 推荐（厂商）：https://www.owner.com/blog/the-ultimate-guide-to-chatgpt-for-restaurants-how-to-get-recommended-in-ai-search
- Search Engine Land，OpenAI 和 Yelp：https://searchengineland.com/openai-yelp-deal-483326
- Restaurant Business，外卖进 ChatGPT：https://www.restaurantbusinessonline.com/technology/restaurant-delivery-coming-chatgpt
- DoorDash 在 ChatGPT：https://about.doordash.com/en-us/news/openai
- 每日经济新闻 GEO 行业报告（合规提醒）：https://www.nbd.com.cn/reports/geo-red-book-2026.html

没查到的：豆包、元宝、DeepSeek 怎么选引用来源的官方说明；Google UCP 点餐的开放国家和接入要求；OpenAI 对 ChatGPT 本地推荐怎么排序的说明。
