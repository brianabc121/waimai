# 经典（classic）1.0.0

平台自带的第一套店铺模板，也是兜底模板：店主没选过模板时用它；别的模板 3 秒没加载出来、加载失败或运行出错时，外壳都退回它（[STORE_THEME_DESIGN.md](../../../../docs/STORE_THEME_DESIGN.md) 第 9 节）。所以它要支持所有店：商品店、服务店（预约）、集运店（`kinds` 里的 `parcel` 只有经典支持）。

## 长什么样

- 商城的深红、米色、金色（`.warm` 外观），不吃配色方案里除主色外的变量；主色给扫码点单页、平板和登录页用。
- 顶上是宣传图（物料轮播，没有就用封面图），店铺卡压在图下沿；下面四个标签：商品、评价、动态（有动态才有）、商家。
- 手机：左边分类、右边商品，底部购物车条压在顾客导航上；电脑：右边一直是购物车卡片，商品在左。
- 服务店：“预约服务”标签列服务，约好就是服务订单；又卖商品的店在商品和服务之间切换。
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
- `sections/MenuList.vue`：三种排法的商品列表（分类栏、商品行、加减按钮），两页共用；后台模板页的预览还用 `views/MenuList.vue`，第二批店主端换成真预览。
- `theme.json`、`presets/*.json`：要和平台的模板清单（`internal/app/store_themes.go` 的 `Themes`）一致，`TestThemesMatchTheirFiles` 检查。
- `strings.json`：经典没有自己的文案，全部用平台文案（`t()` 先找模板文案再找平台的）。
- `screenshot.png`：1200×900 电脑版截图，店主选模板时看。

## 和以前的店铺页

1.0.0 是把原来的 `views/StoreView.vue` 拆成外壳（`views/StoreShell.vue`：取数据、算钱、购物车、登录、退回经典）和这套模板，页面看不出变化（手机、平板、电脑、宽屏 42 张截图逐像素对过，只剩图片缩放的个别像素差）。扫码点单和平板原来的 `views/TableView.vue`、`views/DineMenu.vue` 同样拆成外壳 `views/TableShell.vue`（配对、开台、本轮购物车、送厨房、已点）和 `TablePage.vue`，12 张截图对过。
