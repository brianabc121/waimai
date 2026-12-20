# 大图橱窗（gallery）1.0.0

平台自带的模板，给图比字重要的店：奶茶、甜品、烘焙、颜值高的餐厅（`fit`：`tea`、`bakery`）。外卖和扫码点单都能用（[STORE_THEME_DESIGN.md](../../../../docs/STORE_THEME_DESIGN.md) 第 6.3 节第 2 套，效果图 08）。

## 长什么样

- 封面大图铺到顶（没有封面用第一张宣传图），上面压着返回商城（只在商城里）、搜索、收藏、换语言四个圆按钮；店铺头像压在封面下沿，下面居中店名、评分、销量、起送。
- 活动写成圆角小标签（点开看全部活动），可领的券在下面（平台的 `HmCoupons`）。
- “人气推荐”横滑一排大图卡（店主挑商品，不挑就放有图的卖得最好的）。
- 分类一排横滑，滚动时吸在顶上，最前是搜索和“全部”，滚到哪个分类就标亮哪个；商品是大图卡片：手机两列、平板三列、电脑四列；商品活动贴在图左上角。
- 购物车用平台的悬浮条（`HmCartBar place="bottom"`，本来就是浮在底部的圆角卡片，没另加 `float`）。
- 扫码点单（`TablePage.vue`）：顶栏店名 · 桌名、换语言、“点单 / 已点”，下面同一套分类和大图卡，本轮购物车条送厨房，“已点”是平台的 `HmBill`。

## 设置

| 设置 | 选项 | 默认 |
|---|---|---|
| `shape` 商品图形状 | `square` 方形、`tall` 竖长（3:4） | `square` |

区块（店主可开关、排顺序）：

| 区块 | 说明 | 设置 | 一开始 |
|---|---|---|---|
| `deals` 活动和领券 | 活动小标签 + 领券 | `coupons` 显示可领的券（默认开） | 开 |
| `picks` 推荐商品 | 横滑大图卡 | `title` 标题、`items` 挑商品（最多 8）、`count` 最多几件（2–8，默认 6） | 开 |
| `media` 宣传图和视频 | 平台的轮播 `HmMedia` | — | 关 |
| `goods` 商品 | 分类 + 大图卡，必须有 | — | 开 |
| `reviews` 顾客评价 | 平台的 `HmReviews` | — | 关 |

配色方案：奶白 `milk`（默认，圆体）、薄荷 `mint`（圆体）、可可 `cocoa`（系统字体）。字体组可选 `system`、`rounded`。

## 要准备的图

首屏要 6 张商品图（`needs.item_photos`）；有封面图或宣传物料最好。没图的商品用配色方案的底色 + 名字第一个字代替，不会空着。

## 文件

- `Home.vue`：有桌台（`useTable()`）走 `TablePage.vue`，否则 `StorePage.vue`。
- `StorePage.vue`：外卖店铺页（封面、店名、`HmSections` 画区块、举报、购物车条）。
- `TablePage.vue`：扫码点单页。
- `Shelf.vue`：分类栏 + 商品大图格子，外卖的 `goods` 区块和扫码点单共用；`Card.vue` 一件商品的大图卡；`state.ts` 封面的搜索按钮和分类栏共用的搜索词。
- `sections/`：五种区块。
- `theme.json`、`presets/*.json`：要和平台的模板清单（`internal/app/store_themes_builtin.go`）一致，`TestThemesMatchTheirFiles` 检查。
- `strings.json`：模板自己的文案，12 种语言；“搜索商品”“全部”“必选”“评价”等用平台文案。
- `screenshot.png`：1200×900 电脑版截图。
