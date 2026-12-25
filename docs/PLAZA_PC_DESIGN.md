# 广场电脑版优化 · 设计方案 v0.1

> **状态（2026-12-17 整理）：已落实** · PR #259、#261、#268、#269 · 全部文档见[总目录](README.md)。正文是当时写的，和这一格不一样的地方以这一格为准。 **2026-12-25 改过：频道栏最前面多了“关注”（`/plaza/following`，电脑上右边一张“我的关注”卡片），“动态”里的“关注”标签去掉了，见 [FOLLOW_DESIGN.md](FOLLOW_DESIGN.md) 第 23.2 节（PR #756）。**
>
> 后来改过：
> - 2026-12-16 去掉左侧栏，频道放顶上（brian 选方向 A，PR #445；效果图在 docs/mockups/plaza-simple-screens/）
> - 2026-12-24 顶上加第五个频道“活动”（动态后面），电脑顶上一行多“发起活动”和“我的活动”，见 [MEETUP_DESIGN.md](MEETUP_DESIGN.md) 第 20.2 节（PR #666）
> - 2026-12-25 顶上加第六个频道“黄页”（排最后），在黄页频道顶上一行的主按钮是“登记一条”，“我的”菜单多“我的黄页”，见 [YELLOW_PAGES_DESIGN.md](YELLOW_PAGES_DESIGN.md) 第 22.2 节（PR #733）
> - 2026-12-24 横着拍的视频打开是更宽的窗口：左边视频、正文在下面，右边只有评论；左右键归视频用（快退快进 10 秒），见 [PLAZA_VIDEO_DESIGN.md](PLAZA_VIDEO_DESIGN.md) 第 24 节（PR #699）

- 日期：2026-12-02
- 状态：brian 2026-12-02 回“给我按照这个方案 全面落实代码”，第 18 节 Q1–Q15 全按推荐；按第 16 节分三批实现，实现记录见第 20 节
- **2026-12-16 改版**：brian 说左侧栏太复杂，选了效果图方向 A“频道放顶上，去掉左栏”。电脑上不再有左侧栏，城市、频道、搜索、主按钮、“我的”放顶上一行，排序和筛选放第二行。见第 21 节；第 5 节的左侧栏和第 9、10 节里“筛选在侧栏”作废
- 相关：[FEED_PLAZA_DESIGN.md](FEED_PLAZA_DESIGN.md)（广场和动态）、[PLAZA_RADIUS_DESIGN.md](PLAZA_RADIUS_DESIGN.md)（城市 100 公里）、[SECONDHAND_JOBS_DESIGN.md](SECONDHAND_JOBS_DESIGN.md)（二手、招聘）、[NEWS_DESIGN.md](NEWS_DESIGN.md)（新闻）、[SEO_DESIGN.md](SEO_DESIGN.md)（服务器首屏）、[GEO_DESIGN.md](GEO_DESIGN.md)
- 效果图：[plaza-pc-screens/](mockups/plaza-pc-screens/)，原型 [plaza-pc-prototype/index.html](mockups/plaza-pc-prototype/index.html)（`?s=1..10`，`node docs/mockups/plaza-pc-prototype/render.cjs` 重新导出）

| 效果图 | 内容 |
|---|---|
| [01-now.png](mockups/plaza-pc-screens/01-now.png) | 现状：电脑上 12 个问题，标在截图上 |
| [02-feed.png](mockups/plaza-pc-screens/02-feed.png) | 动态（1440 宽）：左侧栏放城市、发言、频道；上面只留一行；卡片 4 列 |
| [03-post.png](mockups/plaza-pc-screens/03-post.png) | 点开动态：在当前页弹出大窗口，左图右文，网址变成 /p/编号 |
| [04-news.png](mockups/plaza-pc-screens/04-news.png) | 新闻：主栏 + 右边快讯和热门，头条图在左、字在右 |
| [05-article.png](mockups/plaza-pc-screens/05-article.png) | 新闻文章页：不再套“个人中心”，正文 640 宽，右边相关新闻 |
| [06-market.png](mockups/plaza-pc-screens/06-market.png) | 二手闲置：筛选直接摆在左侧栏，物品 4 列 |
| [07-listing.png](mockups/plaza-pc-screens/07-listing.png) | 点开闲置：同样弹出大窗口，价格和“聊一聊”第一屏就看到 |
| [08-jobs.png](mockups/plaza-pc-screens/08-jobs.png) | 求职招聘：左边职位列表、右边职位详情 |
| [09-person.png](mockups/plaza-pc-screens/09-person.png) | 别人的主页：左边资料卡、右边 4 列卡片 |
| [10-laptop-ipad.png](mockups/plaza-pc-screens/10-laptop-ipad.png) | 小笔记本（1024 宽）和 iPad 竖屏（820 宽） |

现状截图（2026-12-02 本地演示数据）：[动态 1440](mockups/plaza-pc-screens/now-feed-1440.png)、[动态 820](mockups/plaza-pc-screens/now-feed-820.png)、[动态 390](mockups/plaza-pc-screens/now-feed-390.png)、[新闻](mockups/plaza-pc-screens/now-news-1440.png)、[二手](mockups/plaza-pc-screens/now-market-1440.png)、[招聘](mockups/plaza-pc-screens/now-jobs-1440.png)、[动态详情](mockups/plaza-pc-screens/now-post-1440.png)、[闲置详情](mockups/plaza-pc-screens/now-listing-1440.png)、[职位详情](mockups/plaza-pc-screens/now-job-1440.png)、[别人的主页](mockups/plaza-pc-screens/now-person-1440.png)。

## 1. 一句话方案

**电脑上不再把手机版拉宽，而是换成“左侧栏 + 内容区”**：左侧栏固定放城市、“发言”和四个频道（动态·新闻·二手闲置·求职招聘），二手和招聘的筛选也直接摆在左侧栏；内容区上面只留一行（话题、搜索、排序），卡片变小变多（4 列）。**点开一条不离开列表**：动态和闲置在当前页弹出大窗口（左图右文，网址照样变，可以分享），招聘用左边列表、右边详情；看完回来停在原来的位置。详情页不再套“个人中心”。手机版不变，iPad 竖屏只做小调整。网址、服务器首屏和 Google 收录都不变。

## 2. 现在电脑上的问题（实测）

2026-12-02 在本地演示数据上，用 1440 × 900 的浏览器窗口检查（[01-now.png](mockups/plaza-pc-screens/01-now.png)）。手机版（390 宽）没问题，问题都在 1024 以上。

| 地方 | 现在 | 问题 |
|---|---|---|
| 动态顶部 | 红色顶栏下面还有四行：城市和搜索、频道、推荐/最新/关注、话题 | 一共约 270 像素，内容从第 272 像素才开始 |
| 动态卡片 | 每张卡 290 宽，图最高 420 | 第一屏只看得到 4 张完整的卡，1920 宽的大屏也是这 4 张 |
| 发言按钮 | 手机的右下角浮动按钮 | 在电脑上压住右下角的卡片 |
| 新闻首页 | 头条图 1200 × 675；列表标题在最左、缩略图在最右 | 头条图占满第一屏，标题要往下翻；列表一行隔着 1000 像素 |
| 求职招聘 | 一条职位拉满 1200 宽 | 职位名在最左、工资在最右，眼睛要横跨整屏 |
| 二手、招聘筛选 | 手机的底部弹出面板 | 电脑上点一次“筛选”才知道有哪些条件，改完还要点“显示结果” |
| 点开动态、闲置、职位、新闻 | 套在“个人中心”里（左边订单、优惠菜单） | 顶栏亮的是“个人中心”不是“广场”，像跑到了别的地方 |
| 返回列表 | 列表重新加载 | **实测：滚到 700 像素，点开再返回，回到 0**；手机上也一样 |
| 闲置详情 | 大图 630 高 | 价格和“聊一聊”在第一屏外；“聊一聊”拉满 820 宽 |
| 按钮 | “聊一聊”“投递”拉成一整条 | 像手机底栏 |
| 别人的主页 | 红色头部铺满整屏，内容只有 960 宽，还有手机的返回箭头 | 四格只用了左边，右边空着；卡片和广场的样子也不一样 |

原因：这几页是先按手机做的，电脑上只是加了 `max-width`，没有专门的电脑布局。店铺点餐页（store-pc-layout）和商家后台已经有电脑版，广场是顾客端里剩下最“手机”的一块。

## 3. 业内做法调研

### 3.1 各家怎么在宽屏上摆

| 产品 | 宽屏怎么摆 | 点开一条 | 我们学什么 |
|---|---|---|---|
| Material Design 3（谷歌的设计规范） | 定了三种“标准布局”：信息流（feed）、列表 + 详情（list-detail）、主区 + 辅助栏（supporting pane）。宽度 ≥ 840 就该用两栏，辅助栏约占三成 | 列表 + 详情：点左边，右边换 | 动态用信息流，招聘用列表 + 详情，新闻用主区 + 辅助栏 |
| 小红书网页版 | 左边竖着的导航（发现、发布、通知、我），右边瀑布流卡片 | 在当前页弹出大窗口，左边图片、右边正文和评论；网址变成 /explore/笔记号，刷新或分享打开是独立页 | 左侧栏、瀑布流、弹出大窗口。**不学：2026-12-02 从境外打开要先登录才看得到内容（实测）**，我们不登录也能看，Google 要收录 |
| Pinterest | 固定列宽（经典是 236 像素）的瀑布流，屏越宽列越多 | 进单独页面，下面接着推荐相似的 | 每张卡放进当前最短的一列；往下加载时已有的卡不动（Gestalt Masonry 说明）。我们的广场已经是这样放的 |
| Instagram 网页版 | 中间一栏 | 在当前页弹出，网址变成 /p/编号 | 和小红书同一个做法：弹窗也有自己的网址 |
| X（Twitter） | 三栏：左导航、中间约 600 宽的帖子、右边趋势和推荐 | 进单独页面 | 中间不随屏幕变宽，多出来的宽度给两边 |
| Facebook | 左边快捷方式、中间动态、右边联系人；中间那栏不随屏幕变宽 | 照片全屏打开，网址变成照片号 | 同上 |
| Facebook Marketplace | 左侧栏放搜索、“发布”按钮、位置和半径、分类和筛选；右边商品格子 | 左图右文，网址变成商品号 | **二手照这个做**：筛选摆在左侧栏，改了马上生效 |
| 闲鱼网页版（goofish.com） | 内容居中，左边分类，商品 4 列；右边一条浮动工具条（发闲置、消息、反馈、客服）（2026-12-02 实测） | 进商品页 | 内容居中不铺满；“发闲置”一直看得到 |
| Google 新闻 | 内容居中约 1040–1140 宽；主栏 + 右栏；头条图在左、几条相关报道在右（2026-12-02 实测） | 跳到原网站 | **新闻照这个做** |
| 今日头条网页版 | 左边频道、中间信息流、右边热榜 | 进文章页 | 新闻右栏放“快讯”和“这周大家在看” |
| Reddit | 左导航、中间帖子、右栏放这个社区的介绍和规则（2026-12-02 实测） | 进帖子页 | 社区规则、“关于广场”放在侧栏，不用翻到底 |
| LinkedIn、Indeed、BOSS 直聘 | 左边职位列表、右边职位详情 | 点左边不跳页，右边换；网址带职位号，可以分享 | **招聘照这个做**。LinkedIn 2020 年改版就是为了“看职位不丢列表”。LinkedIn 从境外不登录同样要先登录（实测），我们不学 |

### 3.2 点开一条：弹窗还是新页面

- 小红书、Instagram 都用“**有网址的弹窗**”：从列表点开是弹窗，网址同时变成这一条的地址；刷新、分享、从 Google 点进来，看到的是同样内容的独立页面。这样同时有弹窗的好处（不丢列表、看得快）和页面的好处（能分享、能收录）。
- 什么时候不该用弹窗（Smashing Magazine 2026 年的“弹窗还是页面”判断树、NN/g）：要填很多内容、分好几步的事情要用页面；点弹窗外面会误关，**正在填的内容会丢**（NN/g“误关弹窗”）。所以：**看是弹窗，写是页面**。发言、发闲置、发职位、投递仍然是页面；弹窗里写了一半的评论，关之前先问一句。
- 招聘是“看一条比一条”的场景（工资、距离、班次），列表 + 详情比弹窗合适（Material list-detail、LinkedIn）。

### 3.3 一行字多长

- Baymard 研究：英文正文一行 50–75 个字母最好读。中文一个字大约占两个字母的宽，折算下来**一行约 30–40 个汉字**（这是我们自己折算的；W3C《中文排版需求》没有给具体数字）。
- 现在新闻文章 720 宽，一行约 42 个字；改成 640 宽、17 号字，一行约 35 个字。

### 3.4 往下翻：自动加载还是“加载更多”

- NN/g：随便逛的信息流适合往下翻自动加载；问题是页脚永远翻不到。**我们把社区规则、关于、举报放进左侧栏**，页脚的问题就没了，动态、二手、招聘继续自动加载。

### 3.5 共同结论

1. **宽屏不把手机版拉宽**：中间内容有上限，多出来的宽度给侧栏（Material、Google 新闻、X、Facebook、Reddit）。
2. **导航和“发布”放在一直看得到的地方**（小红书左侧栏、Facebook Marketplace、闲鱼右侧工具条）。
3. **图片内容用瀑布流，卡片小一点、多放几列**（Pinterest、小红书）。
4. **点开不离开列表**：有网址的弹窗（小红书、Instagram），或左列表右详情（LinkedIn、Indeed、BOSS 直聘）。
5. **筛选直接摆出来**，改了马上生效（Facebook Marketplace、闲鱼）。
6. **不登录也能看**：小红书、Pinterest、LinkedIn 在境外要先登录，我们要被 Google 收录，也不想挡住新顾客，这一点不学。

## 4. 方案总览

断点照全站：手机 < 768、平板 768–1023、电脑 ≥ 1024。

| 宽度 | 布局 |
|---|---|
| ≥ 1024（电脑、iPad 横屏） | 红色顶栏下面：**左侧栏 216 宽 + 内容区**，整体最宽 1240，和红色顶栏对齐居中。1440 宽的窗口里内容区约 952 宽 |
| 768–1023（iPad 竖屏） | 保持现在的顶部频道，只把话题和排序合成一行；详情改成广场的样子（不套个人中心），不用弹窗 |
| < 768（手机） | 不变（只多了“返回不丢位置”，见第 13 节） |

左侧栏跟着页面固定（sticky），往下翻时城市、发言和频道一直看得到；侧栏比窗口高时侧栏自己滚动。

## 5. 左侧栏（[02-feed.png](mockups/plaza-pc-screens/02-feed.png) 标 1、2、3、5）

> 2026-12-16 起作废：电脑上改成顶上两行，没有左侧栏了，见第 21 节。

从上到下：

1. **城市卡**：城市名、“切换”、圈里有哪些市和多少家店（“含 Makati、Pasay 等 2 个市 · 中心 100 公里内 · 9 家店”，来自广场按圈的方案）。点“切换”在旁边弹出城市小窗，不再是整页弹层。
2. **主按钮**（深红实心）：动态和新闻是“发言”，二手是“发闲置”，招聘是“发职位”（商家）或“我的求职名片”（顾客）。国家只开放浏览时不出现，换成一行灰字说明。
3. **四个频道**竖着排：动态、新闻、二手闲置、求职招聘；网址不变（/plaza、/news、/market、/jobs）。新闻有新稿时显示“3 条新”。国家关掉的频道照样不显示。
4. **这个频道的筛选**：二手的分类（带数量）、价格、成色、距离、可送货、搬家急出；招聘的岗位、工作方式、福利、距离，“最低工资”“语言”放在“更多条件”里。改了马上刷新右边。
5. **我的**：动态是社区记录、屏蔽的人、隐私设置；二手是我的闲置；招聘是我的求职、我的名片；新闻是我的新闻、我的评论。
6. 最下面一行小字：社区规则、关于广场、举报。

## 6. 动态（[02-feed.png](mockups/plaza-pc-screens/02-feed.png)）

- 内容区上面**只留一行**：话题（全部、晒单、求推荐、新店、优惠、商家动态）、搜索框、推荐/最新/关注。原来四行变一行，内容从第 140 像素开始。
- 卡片 **4 列**，每张约 226 宽，图最高 3:4（约 300 高）；第一屏看到 8–10 张。内容区窄于 900 时 3 列（1024 宽的小笔记本）。列数按内容区宽度算，不再按窗口宽度。
- 放法不变：每张卡放进当前最短的一列，往下加载时已有的卡不动。
- 鼠标移上去：卡片浮起一点、底部出现“点开看详情”；图片不放大，免得晃。键盘 Tab 能走到每张卡，回车打开。
- 圈里看完接“更远的动态”，和现在一样，只是也是 4 列。

## 7. 点开动态和闲置：弹出大窗口（[03-post.png](mockups/plaza-pc-screens/03-post.png)、[07-listing.png](mockups/plaza-pc-screens/07-listing.png)）

- **从列表点开**（电脑）：在当前页弹出 1040 × 780 的大窗口，后面的列表变暗但还在。浏览器网址照样变成 /p/编号、/market/编号，可以复制分享。
- **动态**：左边图片和视频（多张左右翻，视频在这里播放）；右边作者和“关注”、正文、话题、晒单的店铺卡（“同款”+“进店点单”）、位置，评论和回复在右边滚动；点赞、收藏、转发和写评论固定在右下。纯文字的动态没有左边，窗口变成 640 宽一栏。商家的动态最上面是店铺名和“进店”。
- **闲置**：左边大图和缩略图；右边价格、标题、搬家急出、成色、可送货，位置和平台推荐的见面点，看过和想要的人数，卖家的信用和他还在卖的；“想要”“分享”“聊一聊”固定在右下，“聊一聊”不再拉满。
- **关闭**：右上角 ✕、按 Esc、点外面暗的地方、浏览器“返回”都能关；关掉回到列表原来的位置，不重新加载。评论框里写了字没发时，关之前先问“不发了吗”。
- **上一条、下一条**：窗口两边的箭头和键盘 ← →，顺序跟后面的列表一样；翻到列表最后一条时先加载下一页。
- **直接打开**（刷新、分享的链接、从 Google 点进来）：不是弹窗，是同样左右两栏的独立页面，外面套着广场的左侧栏，顶栏亮“广场”。
- 弹窗里点“进店点单”“聊一聊”“想要”这些会离开广场的按钮，照现在一样跳页。
- 无障碍：弹窗打开时焦点进窗口、Tab 不跑到后面；关掉后焦点回到原来那张卡。

## 8. 新闻和文章（[04-news.png](mockups/plaza-pc-screens/04-news.png)、[05-article.png](mockups/plaza-pc-screens/05-article.png)）

新闻首页（像 Google 新闻）：

- 主栏 + 右栏 300 宽。
- 头条：图 340 宽在左，标题、导语、栏目在右，下面跟两条相关新闻；不再是 1200 × 675 的大图。
- 快讯移到右栏，一直在第一屏，“提醒”还是黄色；下面是“这周大家在看”前 5 条和“在 Google 上收藏河马新闻”。
- 专题三张一排；列表标题和导语在左，16:9 缩略图紧挨着在右（148 宽）。

新闻文章：

- 不再套“个人中心”，外面是广场的左侧栏，顶栏亮“广场”。
- 正文 640 宽、17 号字（一行约 35 个汉字）；封面图在正文宽度里。
- 右栏：相关新闻和快讯，跟着页面固定。
- 写评论、有用、收藏、转发固定在正文下方，和正文一样宽。
- 新闻文章**不用弹窗**：文章长、要读完，Google 新闻和今日头条也是进页面。

## 9. 二手闲置（[06-market.png](mockups/plaza-pc-screens/06-market.png)）

- 像 Facebook Marketplace：“发闲置”和筛选在左侧栏，分类竖着排、带数量。
- 上面一行：附近/最新/免费送、当前条件的一句话（“Makati 附近 5 公里 · 几乎全新 · 126 件”）、搜索；“我的闲置”在右上角。
- 物品 4 列，图 1:1；标题、价格、成色和距离、谁在卖和几人想要；鼠标移上去浮起，点开弹出大窗口（第 7 节）。
- 卖家自己的页面（我的闲置、交易页、发闲置）仍然是页面。

## 10. 求职招聘（[08-jobs.png](mockups/plaza-pc-screens/08-jobs.png)）

- 左边职位列表 384 宽：职位名和工资挨在一起，下面店名、距离、标签；已投递的标绿色。
- 右边职位详情：店铺、地图、班次、工作身份、福利、描述和平台承诺；“投递”在详情右下角，220 宽。
- 点左边一条，右边换，网址跟着变成 /jobs/编号（可以分享）；左边列表不动、不重新加载。
- 别人打开分享的链接（电脑）：左边是这个城市的职位列表，右边是这个职位；这个职位不在当前列表里时，左边照样列，右边照样显示。
- 求职名片的提示缩小放进左侧栏。
- 投递仍然弹出现在的投递面板。

## 11. 别人的主页和其他页面（[09-person.png](mockups/plaza-pc-screens/09-person.png)）

- **别人的主页**：左边资料卡 300 宽（头像、名字、城市、发言/获赞/在卖、屏蔽和举报、常去的店——对方设了不公开就不显示），上面“返回广场”；右边发言用广场一样的卡片 4 列，点开也弹窗；“在卖”用二手的卡片。不再有手机的返回箭头。
- **发言、发闲置、发职位、投递、我的闲置、我的求职、社区记录**：仍然是页面，电脑上外面套广场的左侧栏（顶栏亮“广场”），表单 640 宽居中。不改成弹窗（第 3.2 节：写的东西不能因为点到外面就丢）。没有效果图，按同一套样式做。

## 12. 小笔记本和 iPad（[10-laptop-ipad.png](mockups/plaza-pc-screens/10-laptop-ipad.png)）

- **1024–1279（小笔记本、iPad 横屏）**：同样有左侧栏（窄一点，196 宽），动态和二手 3 列，搜索框缩短。
- **768–1023（iPad 竖屏）**：不加左侧栏（820 宽放侧栏后内容太挤）。城市和搜索一行、频道一行、话题和排序合成一行（原来两行）；“发言”仍然是右下角浮动按钮（手指够得着）。点开动态、闲置不弹窗，跳到同样左图右文的页面；招聘不分栏，点开是单独的职位页。详情同样不套个人中心。
- 平板上的卡片列数照现在（3 列）。

## 13. 返回不丢位置（所有宽度）

- 实测现在：动态滚到 700 像素，点开再返回，列表从头加载、回到 0。手机上一样。
- 改成：动态、新闻、二手、招聘这四个列表页和别人的主页在内存里保留（`KeepAlive`，最多 6 个），返回时直接用原来的内容和位置，不重新请求。回来时只补必要的：动态离开超过 10 分钟，后台读第一页，有新的就在顶部提示“有 N 条新动态，点这里看”，不把用户顶走；招聘重新读“我投过的”，刚投的职位马上标“已投递”；新闻重新读“看过的”，看过的标题变灰。
- 这一条手机上也受益。

## 14. Google 收录和 GEO 不受影响

- 网址一个都不变：/plaza、/plaza/:国家/:城市、/p/:id、/u/:handle、/news、/news/:id、/market、/market/:id、/jobs、/jobs/:id。
- 服务器给的首屏 HTML（Go 的 `/__page`）、标题、canonical、结构化数据都不变。弹窗只在用户已经打开网页、从列表里点的时候出现；Google 和 AI 爬虫、分享的链接拿到的都是独立页面。
- 后端不改。

## 15. 技术方案（给开发看的）

前端为主，后端不动。

| 改哪里 | 做什么 |
|---|---|
| `web/src/wide.ts`（新） | `useWide()`：`matchMedia('(min-width: 1024px)')`，和 `shell.ts` 同一个断点 |
| `views/plaza/PlazaFrame.vue` | 电脑版渲染 `PlazaRail` + 内容区（一行工具栏插槽 `#bar`、侧栏筛选插槽 `#rail`、主按钮插槽 `#action`）；平板和手机照现在。频道链接沿用 `plaza-channels`、`plaza-ch-*` 这些 data-testid（同一时间只渲染一份） |
| `views/plaza/PlazaRail.vue`（新） | 城市卡、主按钮、竖排频道、筛选插槽、我的、页脚小字；城市小窗复用现在的城市选择 |
| `views/plaza/PlazaCards.vue`、`market/ListingGrid.vue` | 列数改按内容区宽度（`ResizeObserver`）：≥ 900 四列、≥ 640 三列、否则两列；卡片悬停样式；最短列放法不变 |
| `views/plaza/PlazaOverlay.vue`（新） | 有网址的弹窗：列表里点卡片时（电脑）`router.push({ path: '/p/6', state: { backdrop: 当前列表地址 } })`；`App.vue` 看到 `history.state.backdrop` 就同时渲染后面的列表（保留的那份）和弹窗——Vue Router 的“modal 路由”写法。直接打开时没有 `backdrop`，渲染独立页面 |
| `feed/PostDetail.vue` → 拆出 `PostBody.vue` | 正文、店铺卡、评论这块由页面和弹窗共用 |
| `market/ListingView.vue` → 拆出 `ListingBody.vue` | 同上 |
| `jobs/JobView.vue` → 拆出 `JobBody.vue` | 职位详情由单独页面和招聘分栏共用 |
| `views/plaza/PlazaPage.vue`（新） | /p/:id、/market/:id、/jobs/:id、/news/:id、/u/:handle 以及发言、发闲置等页面在 ≥ 768 时用它代替 `MePage`（不再出现个人中心菜单，顶栏亮“广场”）；手机照现在 |
| `market/MarketHome.vue`、`jobs/JobsHome.vue` | 筛选抽成 `MarketFilters.vue`、`JobFilters.vue`，`mode="rail"` 摆在左侧栏、`mode="sheet"` 仍是底部面板；`JobsHome` 电脑上左列表右 `JobBody`，/jobs/:id 在电脑上也进这个分栏 |
| `news/NewsHome.vue`、`NewsArticle.vue` | 主栏 + 右栏（`NewsToday`、热门、`NewsGoogle` 搬过去）；文章 640 一栏 + 右栏 |
| `plaza/PersonPage.vue` | 资料卡 + 右边卡片 |
| `router.ts`、`App.vue` | `scrollBehavior` 返回 `savedPosition`；顾客端 `<KeepAlive :max="4">` 保留四个列表页（`PlazaHome`、`NewsHome`、`MarketHome`、`JobsHome`）；离开超过 10 分钟回来时后台刷新第一页 |

其他：

- 新文案照多语言规则加齐 12 种语言；左侧栏 216 宽要放得下长译文（`?pseudo=1` 和 `e2e/longtext.cjs` 检查，放不下按 `fit.ts` 先缩字号）。新文案照“商品”用词规则写。
- 测试：新 `e2e/plazapc.cjs`（1440 × 900）：左侧栏和 4 列、点开弹窗网址变 /p/编号、Esc 关掉后 `scrollY` 不变、← → 换条、直接打开是独立页、招聘分栏点左边右边换、二手侧栏筛选马上生效；820 和 390 宽用现有 `e2e/responsive.cjs` 检查没变。放进 CI。
- 不涉及商品价格、订单金额和余额，`PRICING_CHECK`、`BALANCE_CHECK` 不适用。
- GEO 方案的几批也会动新闻和服务器页面：每批开工前对最新 main 检查 `NewsArticle.vue`、`NewsHome.vue` 有没有被改过。

## 16. 分批

每批一个 PR，CI 过了合并。

| 批 | 内容 |
|---|---|
| 第一批：框架和动态 | `PlazaFrame` 电脑版和左侧栏、一行工具栏、4 列卡片和悬停、动态弹窗、`PlazaPage` 代替个人中心（动态详情、别人的主页）、返回不丢位置（四个列表页）、`e2e/plazapc.cjs` |
| 第二批：二手和招聘 | 二手侧栏筛选、4 列、闲置弹窗；招聘侧栏筛选、左列表右详情；对应页面套 `PlazaPage` |
| 第三批：新闻和收尾 | 新闻首页两栏、文章页、发言/发闲置/发职位等页面套广场外框、1024 和 iPad 竖屏收尾 |

## 17. 第一版不做

- 1920 以上的大屏加宽或加第 5 列（见 Q2）。
- 动态右边再加一栏（热门话题、推荐店铺）：内容区够用，先不加。
- 鼠标移上去视频自动播放、图片放大。
- J/K 之类更多快捷键、拖动调栏宽、深色模式。
- 发言、发闲置改成弹窗。

## 18. 需要 brian 决定的问题

| # | 问题 | 选项 | 推荐 |
|---|---|---|---|
| Q1 | 电脑版整体怎么摆 | A 左侧栏（城市、发言、频道、筛选）+ 内容区；B 保留顶部频道，右边加一栏；C 只修小问题（按钮、卡片大小），不改布局 | **A**，小红书、Facebook Marketplace 都这样，第一屏内容最多 |
| Q2 | 最宽多宽 | A 1240，和红色顶栏对齐，更宽的屏两边留白；B 1920 的大屏放宽到 1440、动态 5 列 | **A**，Google 新闻、闲鱼也是居中留白；卡片已经从 4 张变 8–10 张 |
| Q3 | 动态卡片几列 | A 4 列（1024 宽 3 列）；B 5 列（卡片约 180 宽，字太小）；C 照现在 | **A** |
| Q4 | 点开动态 | A 在当前页弹出大窗口，网址照样变，刷新和分享是独立页；B 跳到新页面（不套个人中心） | **A**，看完不丢列表；小红书、Instagram 一样 |
| Q5 | 点开闲置 | A 同样弹窗；B 跳页面 | **A** |
| Q6 | 求职招聘 | A 左边列表、右边详情；B 改成卡片格子；C 只限宽一栏 | **A**，找工作要一条条比，LinkedIn、BOSS 直聘都这样 |
| Q7 | 新闻首页 | A 主栏 + 右边快讯和热门；B 一栏 760 宽 | **A** |
| Q8 | 新闻文章页 | A 广场左侧栏 + 正文 640 + 右边相关新闻；B 只去掉“个人中心”菜单 | **A** |
| Q9 | “发言”“发闲置”放哪 | A 左侧栏主按钮；B 保留右下角浮动按钮 | **A**，电脑上浮动按钮会压住卡片 |
| Q10 | 二手、招聘的筛选 | A 直接摆在左侧栏，改了马上生效；B 仍然点“筛选”弹出 | **A** |
| Q11 | 话题和排序 | A 和搜索合成一行；B 两行 | **A** |
| Q12 | iPad 竖屏（768–1023） | A 保留顶部频道，只合并一行、详情不套个人中心；B 也用左侧栏 | **A**，820 宽放侧栏后内容太挤 |
| Q13 | 别人的主页 | A 左边资料卡 + 右边 4 列；B 只限宽 | **A** |
| Q14 | 弹窗里的快捷键 | A Esc 关、← → 上一条下一条；B 不要快捷键 | **A** |
| Q15 | 怎么上线 | A 三批，每批一个 PR，CI 过了合并；B 一个 PR 全做完 | **A** |

## 19. 资料出处（2026-12-02 查）

- Material Design 3 / Android 标准布局（信息流、列表 + 详情、辅助栏）：[Android Developers：Canonical layouts](https://developer.android.com/develop/ui/compose/layouts/adaptive/canonical-layouts)
- 小红书网页版弹窗和路由：[掘金《小红书路由处理大揭秘》](https://juejin.cn/post/7343883765540962355)、[掘金：小红书 PC 端瀑布流怎么实现](https://juejin.cn/post/7322655035699396660)
- Pinterest 瀑布流放法：[Gestalt Masonry：How Masonry works](https://cdn.jsdelivr.net/npm/@swipebox/morphe@177.1.0/src/Masonry/README.md)、[CSS 瀑布流草案说明（W3C CSSWG）](https://github.com/w3c/csswg-drafts/blob/master/css-grid-2/MASONRY-EXPLAINER.md)
- X（Twitter）三栏布局：[Ahmad Shadeed：Twitter 的 CSS 布局](https://ishadeed.com/article/twitter-css/)、[TechCrunch 2019：左导航、右趋势](https://techcrunch.com/2019/06/26/twitter-tests-out-another-desktop-redesign-with-trends-on-the-right-navigation-on-the-left)
- Facebook 2020 网页改版：[Engadget：Why Facebook redesigned Facebook.com](https://www.engadget.com/facebook-web-browser-redesign-interview-133006571.html)
- Facebook Marketplace 电脑版侧栏和位置半径：[Dummies：Browsing and buying on Facebook Marketplace](https://www.dummies.com/article/technology/social-media/facebook/browsing-buying-facebook-marketplace-252557)、[Digital Trends：分类导航改版](https://digitaltrends.com/social-media/facebook-updates-marketplace-with-simpler-category-navigation)、[Private Internet Access：改位置](https://www.privateinternetaccess.com/blog/how-to-change-location-on-facebook-marketplace/)
- 闲鱼网页版上线：[腾讯新闻 2024-07-03](https://news.qq.com/rain/a/20240703A03CS700)、[人人都是产品经理：闲鱼网页版](https://www.woshipm.com/share/6093871.html)；页面布局 2026-12-02 实测
- 今日头条网页版：[IT之家](https://www.ithome.com/0/502/771.htm)
- LinkedIn 职位列表 + 详情：[LinkedIn Engineering 2020：The new LinkedIn Jobs experience](https://engineering.linkedin.com/blog/2020/the-new-linkedin-jobs-experience)、[LinkedIn 2018：职位搜索更新](https://blog.linkedin.com/2018/august/22/updates-to-jobs-search-make-it-easier-than-ever-to-find-the-right-job)；[Indeed 帮助：搜索结果](https://www.indeed.com/help/job-seekers/articles/about-search-results-and-recommendations)；[人人都是产品经理：五大招聘 App 首页拆解](https://www.woshipm.com/pd/5754652.html)
- 弹窗还是页面：[Smashing Magazine 2026：Modal vs. Separate Page 判断树](https://www.smashingmagazine.com/2026/03/modal-separate-page-ux-decision-tree/)、[NN/g：误关弹窗](https://www.nngroup.com/articles/accidental-overlay-dismissal/)
- 自动加载：[NN/g：Infinite scrolling tips](https://nngroup.com/articles/infinite-scrolling-tips)、[Baymard：Load more vs pagination vs infinite scrolling](https://baymard.com/blog/external-load-more-vs-pagination-vs-infinite-scrolling)
- 一行多长：[Baymard：Line length readability](https://baymard.com/blog/line-length-readability)、[W3C《中文排版需求》](https://www.w3.org/TR/clreq/)
- Google 新闻、Reddit、闲鱼、小红书、Pinterest、LinkedIn 页面：2026-12-02 用 1440 和 1920 宽的浏览器打开看（截图只做参考，不放进仓库；BOSS 直聘没打开成功）

## 20. 实现记录

### 20.1 第一批：框架和动态

- 断点：`web/src/wide.ts` 的 `wide`（≥ 1024）和 `tablet`（≥ 768），都是 `matchMedia`。
- 左侧栏 `views/plaza/PlazaRail.vue`：城市卡（“切换”、圈里有几个城市和多少公里）、主按钮插槽 `#act`（“发言”、“发闲置”从右下角浮动按钮搬进来）、竖排四个频道、筛选插槽 `#rail`（第二批二手和招聘用）、“我的”（每个频道不同）、页脚规则。侧栏是网格的一项，`position: sticky` 跟着页面停在顶上，太高时自己滚。
- `PlazaFrame.vue` 电脑上是“左侧栏 216 宽 + 内容区”，最宽 1240；1024–1279 侧栏 196 宽。内容区顶上一行：话题（`#tools`）、搜索、排序（`#sort`）。平板和手机渲染原来的一套（只渲染一份，`data-testid` 不重复）。
- 卡片列数按内容区宽度：≥ 840 四列、≥ 600 三列、否则两列（方案写的 900 / 640 在别人的主页 1440 宽时只有三列，所以调低）。电脑上鼠标移上去卡片微微抬起，顶上提示“点开看详情”。
- 弹窗（`plazaOverlay.ts`、`PlazaOverlay.vue`、`App.vue`）：电脑上从列表点卡片，`router.push` 带 `state.over = 列表地址`；`App.vue` 读到 `history.state.over` 且列表页已经加载过，就照旧渲染那份保留的列表，再在上面盖弹窗。网址就是 /p/编号，刷新或直接打开没有 `over`，是独立页面。← → 换上一条、下一条（`router.replace`，快到底时自动读下一页），Esc、✕、点空白、浏览器后退都关掉，关掉后列表位置不变。弹窗打开时列表自己的评论、举报等面板不渲染，交给弹窗。
- 动态左图右文 `feed/PostPanes.vue`：左边图片或视频（多图左右切、点图放大），右边正文、评论，底部写评论、点赞、“同款”。弹窗和平板以上的独立页面共用；没有图的动态只显示右边一栏，窄一些。
- 独立页面 `views/plaza/PlazaPage.vue`：≥ 768 代替 `MePage`，顶栏亮“广场”，电脑上左边是广场侧栏，平板上是返回 + 标题；手机仍用 `MePage`。第一批用在动态详情；别人的主页电脑上改成左边资料卡（“返回广场”、屏蔽、举报；自己的主页是隐私设置）、右边 4 列卡片，点卡片同样弹窗。
- 返回不丢位置：`router.ts` 的 `scrollBehavior` 后退前进时回到原来的位置（等页面高度够了再滚，最多等 1.5 秒），其他跳转照旧不滚。`App.vue` 用 `KeepAlive` 保留动态、新闻、二手、招聘和别人的主页（见第 13 节）。
- 新文案 7 条（切换、点开看详情、上一条、下一条、看大图、返回广场、有 N 条新动态），12 种语言齐。
- 测试：`e2e/plazapc.cjs`（1440 × 900 和 390 × 844）放进 CI 和 `make e2e`。

### 20.2 第二批：二手和招聘

- **二手**（`MarketHome.vue`）：电脑上筛选摆进左侧栏，改了马上生效（价格在离开输入框或回车时生效）：分类竖排、价格、成色、距离、可送上门、回国清仓，有条件时出现“重置”。后端没有每个分类的件数，第一版分类不带数量；“我的闲置”在左侧栏“我的”里，不在右上角再放一个。顶上一行：附近/最新/免费送和当前条件的一句话。手机和平板照旧（筛选面板）。
- **物品列数**（`ListingGrid.vue`）改按内容区宽度，和动态一样（≥ 840 四列、≥ 600 三列、否则两列）；电脑上鼠标移上去卡片微微抬起。
- **闲置弹窗**：`ListingView.vue` 拆出 `ListingBody.vue`，`split` 时左右两栏：左边大图和缩略图，右边卖家（“TA 在卖”）、价格、标题、标签、位置、描述、卖家信用、交易提醒，底部“想要”“分享”“聊一聊”。弹窗（`PlazaOverlay.vue` 加 `kind`：`p` 动态、`market` 闲置）和平板以上的独立页面共用；手机一栏照旧。← → 按二手列表的顺序换。别人主页“在卖”点开也弹窗（不能左右换）。
- **招聘**（`JobsHome.vue`）：电脑上左边职位列表 384 宽（1024–1279 是 320），右边职位详情（`JobView.vue` 拆出 `JobBody.vue`，`pane` 时一张卡片停在顶上、自己滚，“投递”220 宽在右下角）。点左边一条，网址变成 /jobs/编号，列表不动（第一次是新的一步，之后换职位是替换，后退回到列表）；没选时右边先显示第一条。直接打开 /jobs/编号（分享的链接）在电脑上也是左列表右详情。侧栏：最上面是“发招聘”（招聘开放给各行业后加的，手机仍是右下角浮动按钮），下面求职名片的提示缩小；筛选是行业（选了行业再出这个行业的岗位）、类型（全职/兼职/小时工/临时工）、发布人（商家/个人）、福利、距离，“更多条件”里是最低工资和语言。平板和手机不分栏，职位页套广场外框。
- **弹窗的列表**（`plazaOverlay.ts`）：登记时带种类，列表页每次回到屏幕上都重新登记（顺带修了第一批：从别人的主页回到广场再点开，← → 用的是主页的列表）。
- 新文案 3 条（行业、岗位、更多条件），12 种语言。
- 测试：`e2e/market.cjs` 加电脑一段（侧栏价格马上生效、点开弹窗网址变、Esc 关、直接打开是两栏页面），`e2e/jobs.cjs` 加电脑一段（左列表右详情、点了网址变、分享的链接同样分栏）。

### 20.3 第三批：新闻和收尾

- **新闻首页**（`NewsHome.vue`）：电脑上主栏 + 右栏 300 宽（1024–1279 是 250）。栏目摆进顶上一行，搜索在右边。头条改成左图（340 宽）右字；快讯和“在 Google 上收藏河马新闻”放右栏，第一屏就看到；专题三张一排。iPad 竖屏头条也是左图右字（图 320 宽），不再是 780 宽的大图。
- **没做的两处**：头条下面的两条相关新闻、右栏“这周大家在看”前 5 条。新闻首页接口没有这两份数据（头条不带相关新闻，也没有按周的阅读排行），第一版先不摆，以后接口加上再放。
- **文章页**（`NewsArticle.vue`）：套 `PlazaPage`（顶栏亮“广场”、左侧栏）。电脑上正文 640 宽，右栏 300（1024–1279 正文自适应、右栏 240），跟着页面停在顶上：相关新闻、今日要闻、“在 Google 上收藏”。方案写的右栏快讯换成了今日要闻：文章页不读整个新闻首页，用现成的今日要闻接口。写评论、有用、转发的条和正文一样宽。手机和平板一栏照旧。
- **顺带修的老问题**：文章封面的 class 是 `cover`，被 `styles.css` 里店铺封面图的 `.cover { height: 132px }` 压成 132 高，图片盖住了正文（手机上也是）。文章页自己的样式改回 `height: auto`。
- **其他页面套广场外框**：`PlazaPage` 加了 `open`（默认任何人能看；`false` 时没登录先去登录，和 `MePage` 一样）、`narrow`（640 宽居中，标题放在上面）、`tab`（手机底部亮哪个：自己的页面仍亮“我的”）。改用 `PlazaPage` 的：发言（`PlazaCompose`）、发闲置和改闲置（`ListingForm`）、个人发职位和我的招聘（招聘开放给各行业后加的页面）、我的闲置、我的求职、求职名片、社区记录、我的新闻、新闻栏目和地区列表、作者页、关于河马新闻、二手和招聘的城市页。招聘频道侧栏“我的”加了“我的招聘”。手机仍然是原来的 `MePage`，没变。
- **仍在“个人中心”里的**：屏蔽名单、隐私设置（账号设置，“我的”里也进得去）；闲置交易页、我的投递详情和个人招聘的投递人页（是聊天，从“消息”进）。
- **平板**：`PlazaFrame` 话题和排序合成一行（原来两行）；独立页面的返回条右边放页面自己的按钮（闲置页平板上不再重复“⋯”）。
- 测试：`e2e/news.cjs`、`news2`、`news3`、`plaza`、`plazapc`、`market`、`jobs` 本地全过；新闻首页、文章页、表单页在 1440、1024、820、390 截图核对过。

## 21. 2026-12-16 改版：频道放顶上，去掉左栏

brian 2026-12-16 说电脑版左栏（城市卡、发言、四个频道、“我的”三项、社区规范，二手和招聘还有一长串筛选）太复杂，先出效果图。效果图 9 张在 [plaza-simple-screens/](mockups/plaza-simple-screens/)，原型 [plaza-simple-prototype/index.html](mockups/plaza-simple-prototype/index.html)（`?s=1..9`，`node docs/mockups/plaza-simple-prototype/render.cjs` 重新导出）。brian 选方向 A“频道放顶上，去掉左栏”。

| 效果图 | 内容 |
|---|---|
| [01-now.png](mockups/plaza-simple-screens/01-now.png) | 改之前：左栏的问题标在截图上 |
| [02-compare.png](mockups/plaza-simple-screens/02-compare.png) | 两个方向的结构对比 |
| [03-a-feed.png](mockups/plaza-simple-screens/03-a-feed.png)–[06-a-news.png](mockups/plaza-simple-screens/06-a-news.png) | 方向 A：动态、二手、招聘、新闻 |
| [09-a-1024.png](mockups/plaza-simple-screens/09-a-1024.png) | 方向 A 在 1024 宽 |
| 07、08 | 方向 B（左栏只留导航），没选 |

### 21.1 做了什么

- **第一行**（`PlazaTop.vue`）：城市按钮 · 四个频道（当前频道下面红线）· 搜索 · 主按钮 · “我的 ▾”。主按钮动态是“发言”、二手“发闲置”、招聘“发招聘”，新闻没有；国家只开放浏览时不出现，和以前一样。城市按钮悬停显示“含 Makati、Pasay 等 · 附近 100 公里”。
- **第二行**（`PlazaFrame.vue` 的 `pz-row2`）：先排序（推荐/最新/关注、附近/最新/免费送、附近/最新/工资高），再话题或筛选，右边一行小字：动态是城市圈说明，二手和招聘是“已选的条件 + 重置”。新闻是栏目。
- **筛选改成下拉按钮**（`PzPick.vue`）：二手 分类、价格、成色、距离，“可送上门”“回国清仓”直接点；招聘 行业、岗位（选了行业才有）、类型、发布人、福利（可多选）、距离、更多条件（最低工资、语言）。选了的按钮变红并写出选了什么，点外面或按 Esc 收起；改了马上刷新。
- **“我的 ▾”**（`PlazaMine.vue`）：四个频道是同一个菜单：社区记录、我的闲置、我的求职、求职名片、我的招聘、我的新闻，分隔线下黑名单、隐私设置，最下面社区规范（新闻多一条编辑方针）。国家关掉的频道不列。没登录点了先去登录。
- **内容占满宽**：动态和二手 1440 宽一行 5 张、1024 宽 4 张（按列表实际宽度算：≥1100 五列）。招聘保留左列表（400 宽）右详情，“填好求职名片”挪到列表最上面一条。
- **点开的页面**（`PlazaPage.vue`）：上面只有第一行，没有左栏；表单和“我的”页面仍 640 宽居中，动态详情（单独打开时）居中，最宽 1120。
- **iPad 竖屏和手机不变**（`wide` 以下还是原来的顶栏）。
- **顺带修的 bug**：招聘左栏“我的”第三项在中文显示成 `hp.nav`。原因是这条字在 `personHire.ts` 里，只有进过“我的招聘”页面才加载。现在挪到 `plaza.ts`，菜单也把各频道的文字一起加载。
- 删掉 `PlazaRail.vue` 和它的样式；没加新文案（全用现有的词）。

### 21.2 测试

- `e2e/plazapc.cjs`：没有左栏；第一行有城市、频道、搜索、发言、“我的”；第二行有排序和话题、城市圈说明；1440 五列、1024 四列且第一行不换行；“我的”菜单九项、不出现 `hp.nav`、Esc 收起；详情、发言、新闻页都有第一行。
- `e2e/market.cjs`：第一行有发闲置和“我的”，第二行有分类、价格、成色、可送上门、回国清仓；点“价格”填最低价马上生效、按钮写出价格，“重置”清掉；五列。
- `e2e/jobs.cjs`：第一行有发招聘，点“行业”弹出行业和“全部行业”，Esc 收起。
- 1440、1024、834（iPad 竖屏）、390 截图核对过。

