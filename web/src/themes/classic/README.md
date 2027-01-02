# 经典（classic）1.1.3

平台自带的第一套店铺模板，也是兜底模板：店主没选过模板时用它；别的模板 3 秒没加载出来、加载失败或运行出错时，外壳都退回它（[STORE_THEME_DESIGN.md](../../../../docs/STORE_THEME_DESIGN.md) 第 9 节）。所以它要支持所有店：商品店、服务店（预约）、集运店（`kinds` 里的 `parcel` 只有经典支持）。

## 长什么样

- 商城的深红、米色、金色（`.warm` 外观），不吃配色方案里除主色外的变量；主色给扫码点单页、平板和登录页用。
- 顶上是宣传图（物料轮播，没有就用封面图），店铺卡压在图下沿；下面四个标签：商品、评价、动态（有动态才有）、商家。
- 手机：左边分类、右边商品，底部购物车条压在顾客导航上；电脑：右边一直是购物车卡片，商品在左。
- 服务店（[SERVICE_STORE_STYLE_DESIGN.md](../../../../docs/SERVICE_STORE_STYLE_DESIGN.md)）：店铺头换成服务店的（店内照片、评分和约过几次、执照、导航电话问商家），下面一排“最早可约”，再是项目、技师、评价、到店须知；手机上选了项目底部出一条，电脑右边一直有“预约”那块。又卖商品的店在商品和服务之间切换。
- 集运店：估价、线路和自提点（平台的 `HmParcelHome` 块）。

## 设置

| 设置 | 选项 | 默认 |
|---|---|---|
| `layout` 商品排法 | `list` 一行一件、`featured` 招牌商品大图在前、`grid` 两三列格子 | `list`，平板（`ipad`）默认 `grid` |

配色方案：活力橙 `orange`（默认）、中国红 `red`、青绿 `teal`、紫罗兰 `violet`，只有主色不同。

## 要准备的图

不要求。有宣传物料就轮播物料，没有就用封面图；商品没图显示首字。商品图越多，`featured` 和 `grid` 越好看。

## 文件

- `Home.vue`：看渠道分两页：外卖（商城店铺页、店铺自己的网站）是 `StorePage.vue`，扫码点单和平板（`useTable()` 有桌台）是 `TablePage.vue`。都只 import `@hm/theme` 和本文件夹。
- `StorePage.vue`：外卖店铺页整页。
- `TablePage.vue`：扫码点单和平板：顶栏（店名 · 桌名、换语言、“点单 / 已点”切换）、堂食活动、商品列表、本轮购物车条（`HmCartBar`）和已点（`HmBill`）。吃配色方案的主色（`HmPage look="brand"`），平板默认 `grid`。
- `sections/ServiceHead.vue`：服务店的店铺头。
- `sections/MenuList.vue`：三种排法的商品列表（分类栏、商品行、加减按钮），两页共用；后台模板页的预览还用 `views/MenuList.vue`，第二批店主端换成真预览。
- `theme.json`、`presets/*.json`：要和平台的模板清单（`internal/app/store_themes.go` 的 `Themes`）一致，`TestThemesMatchTheirFiles` 检查。
- `strings.json`：经典没有自己的文案，全部用平台文案（`t()` 先找模板文案再找平台的）。
- `screenshot.webp`：1200×900 电脑版截图，店主选模板时看。

## 和以前的店铺页

1.0.0 是把原来的 `views/StoreView.vue` 拆成外壳（`views/StoreShell.vue`：取数据、算钱、购物车、登录、退回经典）和这套模板，页面看不出变化（手机、平板、电脑、宽屏 42 张截图逐像素对过，只剩图片缩放的个别像素差）。扫码点单和平板原来的 `views/TableView.vue`、`views/DineMenu.vue` 同样拆成外壳 `views/TableShell.vue`（配对、开台、本轮购物车、送厨房、已点）和 `TablePage.vue`，12 张截图对过。

## 版本

- 1.1.3（电脑端统一宽度，[PAGE_WIDTH.md](../../../../docs/PAGE_WIDTH.md)）：电脑上的内容宽度跟全站一样（窗口宽 1600 起最宽 1680）；这么宽时商品一行 3 个，购物车宽 400。手机和平板不变。
- 1.1.2（服务店第三批，[SERVICE_STORE_STYLE_DESIGN.md](../../../../docs/SERVICE_STORE_STYLE_DESIGN.md) FD20–FD23，要 SDK 1.9）：第一个标签跟着店走，有课表的写“课表”、只有计时场地的写“场地”；店铺头里，只上门的店写服务哪一带、上门费多少，计时场地的店写“按时间收钱”“直接来就能开台”，收指定费的店写指定要加多少。
- 1.1.1（服务店第二批，[SERVICE_STORE_STYLE_DESIGN.md](../../../../docs/SERVICE_STORE_STYLE_DESIGN.md) FD18，要 SDK 1.8）：电脑上右边“预约”那块能选人选时间，比窗口高的时候跟着页面往上走，停在“去确认”看得见的地方（用 `--hm-side` 算），不再是块里面自己滚。
- 1.1.0（服务店的店铺页改版，[SERVICE_STORE_STYLE_DESIGN.md](../../../../docs/SERVICE_STORE_STYLE_DESIGN.md) 第一批，要 SDK 1.7）：服务店换了店铺头、“最早可约”、项目和技师的卡片，搜索框能搜项目和技师，标签“服务”改叫“项目”。只卖商品的店和集运店不变；店铺页的设置没变。
- 1.0.7（客户端下单的开关，[MERCHANT_FEATURES_DESIGN.md](../../../../docs/MERCHANT_FEATURES_DESIGN.md) 第 22.4 节，要 SDK 1.6）：商家关了“客户端下单”，店铺页只看商品，商品行上没有加号和“选规格”，点商品照样看详情；扫码点单和平板不受影响。
- 1.0.6（商家端提速第三批，[MERCHANT_PERF_DESIGN.md](../../../../docs/MERCHANT_PERF_DESIGN.md) SD19）：效果图从 `screenshot.png` 换成 `screenshot.webp`，店主打开“模板”页少下载一半多；页面样子没变。
- 1.0.5（代码审查 d70f746 第 8 批）：给订单加单、在拼单里点东西时，顶上有平台的提示条，电脑上左边的分类栏不再比屏幕高出一截（最大高度减去 `--hm-top`）。
- 1.0.4（提速，[PERFORMANCE_DESIGN.md](../../../../docs/PERFORMANCE_DESIGN.md) P11）：商品列表用小图。
- 1.0.3（顾客评价页改版，[STORE_REVIEW_DESIGN.md](../../../../docs/STORE_REVIEW_DESIGN.md)）：“评价”标签换成卡片（SDK 1.2.1 的 `HmReviews` 改用配色变量）；这套模板的页面是商城的深红米金，所以在评价区外面包了一层 `.shop-reviews`，把 `--hm-surface` 等变量设成商城的颜色；电脑上评价不再套在整块米色面板里。
- 1.0.2（代码审查 21f1e0c 第 5 批）：给订单加单时顶上的提示条不再盖住吸顶的标签栏和分类栏（SDK 1.2 的 `--hm-top`）；既卖商品又卖服务的店，购物篮“去选必选分类”先回到商品一侧；键盘用的“跳到商品”在评价、动态、店铺标签下先切回商品。
- 1.0.1（商家评分规则，PR #611）：还没有评价的店不写“(0)”“0 条评价”，店铺分按平台的评分规则给。
