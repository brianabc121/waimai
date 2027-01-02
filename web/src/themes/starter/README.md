# 入门模板（starter）0.2.3

写新模板从这里开始：`make theme-new KEY=xxx NAME=名字` 把这个文件夹抄一份成 `web/src/themes/xxx/`，改好 `theme.json` 里的 `key`、`name`、版本。它不是给店主选的模板（`builtin: false`，平台的模板清单里没有它），只是一张最小的、能过 `make theme-check` 的店铺页。

## 长什么样

- 顶上店铺头像、店名（整页唯一的 h1）、换语言；下面平台的状态条（打烊、暂停、试单、正在加单）。
- 分类是一排胶囊按钮，粘在顶上，点了滚到那个分类；必选分类后面写“必选”。
- 商品是格子：图、名字、优惠标签、价格、“+”；卖完的灰一点，点商品打开平台的商品页。
- 底部平台的购物车条；页脚“举报商家”。
- 颜色全部用配色方案的变量（`--hm-bg`、`--hm-surface`、`--hm-ink`、`--hm-muted`、`--hm-line`、`--hm-brand`、`--hm-on-brand`、`--hm-accent`、`--hm-radius`），平台的弹层（商品页、选规格、购物车）跟着主色走（`HmPage look="brand"`）。

## 设置

| 设置 | 选项 | 默认 |
|---|---|---|
| `columns` 每行几件 | `1`、`2`（电脑上翻倍） | `2` |

配色方案只有一套 `default`“默认”（米白底、砖红主色）。

## 要准备的图

不要求。商品没图显示一块底色。

## 文件

- `Home.vue`：整页，只 import `@hm/theme` 和 `vue`。
- `theme.json`、`presets/default.json`：模板说明和配色方案，格式见 `web/src/themes/theme.schema.json`。
- `strings.json`：模板自己的文案，键以 `starter.` 开头，12 种语言都要有。
- `screenshot.webp`：1200×900 的效果截图，店主选模板时看。

## 改成自己的模板

1. 换掉 `Home.vue` 的排版和样式，平台的块（`HmPage`、`HmStatusBar`、`HmCartBar`、`HmLangButton`、`HmSkipLink`、`HmReportLink`）和 `data-hm` 标记留着。
2. 文案写进 `strings.json`（键改成自己的前缀），代码里不写中文或英文。
3. 金额只用 `HmMoney` 显示，不自己加减（规矩 R3）。
4. 跑 `make theme-check THEME=xxx`，全过了再提交。规矩见 [STORE_THEME_API.md](../../../../docs/STORE_THEME_API.md)。

## 版本

- 0.2.3（电脑端统一宽度，[PAGE_WIDTH.md](../../../../docs/PAGE_WIDTH.md)）：要 SDK 1.10。电脑上的内容宽度用 `--hm-page-w`，跟全站一样；窗口宽 1600 起商品一行多放一个。手机和平板不变。
- 0.2.2（商家端提速第三批，[MERCHANT_PERF_DESIGN.md](../../../../docs/MERCHANT_PERF_DESIGN.md) SD19）：效果图从 `screenshot.png` 换成 `screenshot.webp`，店主打开“模板”页少下载一半多；页面样子没变。
- 0.2.1（代码审查 21f1e0c 第 5 批）：商品区块声明了 `section` 属性（原来没声明，页面上多出一个 `section="[object Object]"`；`make theme-new` 抄的就是这份）；吸顶的分类栏用 `top: var(--hm-top, 0px)`，加单提示条出现时让开它。
