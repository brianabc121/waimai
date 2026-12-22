# 项目文档总目录

整理日期 2026-12-17，对照 main `b3822e2`。新增方案、推翻旧决定、方案落实完，都要同步改这份目录和对应文档顶部的状态格（规矩见文末）。

## 怎么用

- **动金额、余额之前**：先读 [PRICING_CHECK.md](PRICING_CHECK.md) 和 [BALANCE_CHECK.md](BALANCE_CHECK.md)，这是 brian 定的铁规则，没有例外。
- **改某个功能之前**：在下面找到它的方案，先看方案顶部的“状态”格（落实到哪、后来改了什么、还有什么没做），再读正文。正文是当时写的，和状态格或后来的方案不一样的地方，以状态格和后来的方案为准；方案里“实现记录”一节也比前面的方案部分新。
- **看效果图**：每份方案的效果图在 `docs/mockups/<名字>-screens/`，可点开的原型在 `docs/mockups/<名字>-prototype/`，方案开头有图表。
- **项目还没上线**：重构直接换掉旧表、旧接口，不写数据搬运，所以老方案里“兼容老数据”的说法都不用管。

文件夹：

| 位置 | 放什么 |
|---|---|
| `docs/` 顶层 | 本目录、两份铁规则、部署教程和全部现行方案（代码注释按 `docs/XXX_DESIGN.md` 引用它们，所以不分子文件夹） |
| `docs/mockups/` | 每份方案的效果图（`<名字>-screens/`）和可点开的原型（`<名字>-prototype/`） |
| `docs/archive/` | 已废弃的方案和 Codex 原始资料，只留着查当时为什么这样定 |

状态的意思：

| 状态 | 意思 |
|---|---|
| 现行 | 一直在用、随功能更新的规则或教程 |
| 已落实 | 方案全部写成代码合并了（个别要密钥或真手机才能实测的写在“还没做”） |
| 部分落实 | 方案里有几块没做，写在“还没做” |
| 只有方案 | 还没开始写代码 |
| 已废弃 | 整份被后来的方案换掉了，只留着查当时为什么这样定 |
| 历史记录 | 评审、审查、首版设计这类记录，不再更新 |
| 草稿 | 给 brian 自己用的材料草稿 |

## 目录

- [一、铁规则、总览和部署](#一铁规则总览和部署)
- [二、订单和点单](#二订单和点单)
- [三、金额、优惠和余额](#三金额优惠和余额)
- [四、商品](#四商品)
- [五、配送范围和地址](#五配送范围和地址)
- [六、顾客端、多语言和搜索引擎](#六顾客端多语言和搜索引擎)
- [七、消息和聊天](#七消息和聊天)
- [八、广场和社区](#八广场和社区)
- [九、服务行业和集运](#九服务行业和集运)
- [十、员工](#十员工)
- [十一、库存和连锁店](#十一库存和连锁店)
- [十二、商家开店、平台后台和开放接口](#十二商家开店平台后台和开放接口)
- [十三、存储、模型和安全](#十三存储模型和安全)
- [十四、审查记录](#十四审查记录)
- [没有单独方案文档的改动](#没有单独方案文档的改动)
- [维护规矩](#维护规矩)

## 一、铁规则、总览和部署

动金额、余额之前必读的两份铁规则，首版总设计和部署教程。

| 文档 | 讲什么 | 状态 | 落实的 PR | 要注意 |
|---|---|---|---|---|
| [PRICING_CHECK.md](PRICING_CHECK.md) | 金额验算方法：凡是动商品价格、订单金额的改动，都要按它验算（`make pricing-check`、手算样例、PR 写“金额验算”） | **现行** | #125 起，每次动钱都更新第 2–4 节 |  |
| [BALANCE_CHECK.md](BALANCE_CHECK.md) | 余额验算方法：凡是动余额（店铺余额、储值、平台余额、余额账本）的改动，都要按它重新验算（`make balance-check`） | **现行** | #158 起，每次动余额都更新 |  |
| [DEPLOY.md](DEPLOY.md) | 部署教程：服务器、Docker Compose、HTTPS、备份恢复、托管数据库、对象存储、沙箱站等 | **现行** | #7 起，随功能更新 |  |
| [DESIGN.md](DESIGN.md) | 首版设计稿 v1.1：首版范围（外卖优先）、基础业务规则、首批假设 | **历史记录** | #1–#8 | 后来改过：界面和商品名从“中英双语”改成 12 种语言，见 [I18N_DESIGN.md](I18N_DESIGN.md)、[I18N_SIMPLE_DESIGN.md](I18N_SIMPLE_DESIGN.md)；订单类型、单号和编号见 [ORDER_TYPES_DESIGN.md](ORDER_TYPES_DESIGN.md)、[ORDER_KIND_DESIGN.md](ORDER_KIND_DESIGN.md)、[ORDER_NO_DESIGN.md](ORDER_NO_DESIGN.md)；活动和金额计算换成统一计价引擎，见 [PRICING_REVIEW.md](PRICING_REVIEW.md)，现行规则以 [PRICING_CHECK.md](PRICING_CHECK.md) 第 2 节为准；规格、加料、口味换成选项模板，见 [OPTION_TEMPLATE_DESIGN.md](OPTION_TEMPLATE_DESIGN.md)；界面文案“菜/菜品”统一改成“商品”（PR #165）；外卖平台订单：店员手录（PR #141）和外卖平台推单接口（[OPEN_API_DESIGN.md](OPEN_API_DESIGN.md) 第五批）<br>还没做：线上支付、GrabFood / foodpanda 官方对接（要等商户授权） |
| [APP_STORE_LISTING.md](APP_STORE_LISTING.md) | 员工工作台上架 Google Play / App Store 要填的内容草稿 | **草稿** | #25 | 还没做：提交商店（由 brian 自己提交） |
| [archive/codex-pack-v1.0](archive/codex-pack-v1.0/) | Codex 原始资料包（首版设计稿的来源） | **历史记录** | #1 |  |

## 二、订单和点单

订单种类和编号、店员下单、加单、退货、改资料、配送调度、叫号。

| 文档 | 讲什么 | 状态 | 落实的 PR | 要注意 |
|---|---|---|---|---|
| [ORDER_TYPES_DESIGN.md](ORDER_TYPES_DESIGN.md) | 订单分 5 类和店内单号（DineIn-1、品牌码+会员号、GF-123、Hippo-1、Online-1）、店铺专属页面和域名、平台下单 | **已落实** | #138–#142 | 后来改过：订单又按种类分商品订单、服务订单、集运单，见 [ORDER_KIND_DESIGN.md](ORDER_KIND_DESIGN.md)、[PARCEL_DESIGN.md](PARCEL_DESIGN.md)；加了全平台唯一的 20 位订单编号，对外只给编号；这里的店内单号照旧，见 [ORDER_NO_DESIGN.md](ORDER_NO_DESIGN.md)；代客单号前缀从“商家代码”改成品牌代码，见 [MULTI_BRAND_DESIGN.md](MULTI_BRAND_DESIGN.md)；取餐码 `pickup_code` 删掉，取餐屏、短信、开放接口改用门店每日序号 #23，见 [ORDER_SEQ_DESIGN.md](ORDER_SEQ_DESIGN.md) |
| [ORDER_KIND_DESIGN.md](ORDER_KIND_DESIGN.md) | 商品订单 / 服务订单（S- 编号、服务活动、券适用哪种订单、经营方式） | **已落实** | #266、#267，服务订单本身在 #272 | 后来改过：集运单是第三种订单（kind=parcel，编号 P-），见 [PARCEL_DESIGN.md](PARCEL_DESIGN.md) |
| [ORDER_NO_DESIGN.md](ORDER_NO_DESIGN.md) | 全平台唯一订单编号（20 位 = 门店当地时间 + 随机数 + 校验位），对外不再给内部 id | **已落实** | #492、#495、#496、#498、#500、#501 | 后来改过：文中提到的门店每日序号已落实（PR #488），见 [ORDER_SEQ_DESIGN.md](ORDER_SEQ_DESIGN.md)；店员订单页“搜序号”和“订单编号或尾号 6 位”合成一个搜索框；代码审查 4985cb9 第 2 批：平台订单查询按手机号只认完整号码、订单卡片改成后台白名单视图、开放接口翻页游标改用时间加订单编号（12.7） |
| [ORDER_SEQ_DESIGN.md](ORDER_SEQ_DESIGN.md) | 门店每日序号 #23（所有商品订单和外卖品牌共用、接单时拿号、每天清零） | **已落实** | #488 | 后来改过：代码审查 4985cb9 第 3 批：清零时间改早、新时间今天已过的，生效日再推一天；开新店复制设置连待生效的清零时间一起复制；取餐屏只列商品订单（12.1） |
| [MANUAL_ORDER_DESIGN.md](MANUAL_ORDER_DESIGN.md) | 代客下单（店员替微信顾客下外卖、自取单）、店铺会员和会员号 | **部分落实** | #81、#82、#84、#85、#100 | 后来改过：拆成“堂食下单” `/merchant/order/dine` 和“外卖下单” `/merchant/order/delivery` 两页（PR #133）；商家代码换成品牌代码、会员按品牌分开（[MULTI_BRAND_DESIGN.md](MULTI_BRAND_DESIGN.md)）；连锁店一个品牌的所有分店共用一个会员号（[CHAIN_DESIGN.md](CHAIN_DESIGN.md) 第三批，PR #379）；加料和口味换成选项模板（[OPTION_TEMPLATE_DESIGN.md](OPTION_TEMPLATE_DESIGN.md)）；“看图点菜”PR #118 加过，brian 要求去掉，PR #137 删了，外卖下单只用编号/名称输入；地址框见 [MANUAL_ADDRESS_DESIGN.md](MANUAL_ADDRESS_DESIGN.md)、[ADDRESS_UNIT_DESIGN.md](ADDRESS_UNIT_DESIGN.md)；号码已注册平台账号时提示店员核对（PR #480）；外卖下单页改版（brian 2026-12-17，PR #504）：规格、加料、口味在每行商品详情里选，去掉最右窄栏（待接单、最近代客单）和底栏的客户来源；底栏“复制订单”改成复制订单表格图片（brian 2026-12-19）；下单成功弹窗只留店名单号标题和总价、地址、在线查看链接三行，按钮只有“复制告诉客户”“确认”（brian 2026-12-20）；订单图片改成收据卡片样式，下单后自动复制带二维码（扫码看订单进度）的订单图片，“复制告诉客户”也复制这张图片（brian 2026-12-20）；商品备注、订单备注、店内备注下面多了店员自己的“常用”（[NOTE_MEMORY_DESIGN.md](NOTE_MEMORY_DESIGN.md)，PR #526）；多品牌门店防选错品牌（[MULTI_BRAND_DESIGN.md](MULTI_BRAND_DESIGN.md) 第 16.9 节，PR #534）；选定会员后锁定会员 ID，叉号清空会员和商品草稿，页面关掉浏览器自动填充；右栏不显示滚动条，滚轮照样能滚（brian 2026-12-21）；点“确认下单”先弹确认框（总价、付款、地址、送达、顾客、件数），框里再点才下单（brian 2026-12-22）<br>还没做：锁单、午市/晚市、拼音搜索、已收款、Excel 编号列；代码审查 4985cb9 第 2 批：会员框离开时数字按会员号样子、电话、称呼查（不再一律当会员号）；号码已注册查询每人每分钟 30 次 |
| [DINE_IN_ORDER_DESIGN.md](DINE_IN_ORDER_DESIGN.md) | 堂食下单（桌台图、点选点单、账单、结账、换桌） | **已落实** | #103、#105 | 后来改过：加了“退桌”：开台没点单的桌直接释放（PR #168）；口味模板换成选项模板（[OPTION_TEMPLATE_DESIGN.md](OPTION_TEMPLATE_DESIGN.md)）；堂食结账收现金按国家凑整（[CASH_CHANGE_DESIGN.md](CASH_CHANGE_DESIGN.md)，PR #494）；同一样加料可加多份，像外卖下单（PR #520）；备注区改版：写字框一直开着、常写的、整轮备注可手写（第 14 节）；“常写的”改叫“常用”：店员自己写过的在前、“店里常写”补在后，整轮备注和这桌备注多了“我常写”（[NOTE_MEMORY_DESIGN.md](NOTE_MEMORY_DESIGN.md)，PR #526）；选规格弹框“已选了什么”移到顶部商品名下面，写法同这一轮的商品行 |
| [NOTE_MEMORY_DESIGN.md](NOTE_MEMORY_DESIGN.md) | 常用备注：堂食下单、外卖下单记住店员自己写过的备注，顾客端记住登录顾客写过的，下次点一下就填上 | **已落实** | 方案 #524，第一批（店员）#526，第二批（顾客）#530 | brian 选全部按推荐（Q1–Q13 全 A）；和方案不一样的地方见第 15 节（“、”不拆句、页面带 `hand_tags`、顾客购物车里写备注也出“我常写的”）；不涉及金额和余额 |
| [ADD_ON_ORDER_DESIGN.md](ADD_ON_ORDER_DESIGN.md) | 加单（外卖骑手取餐前、自取取走前、堂食结账前，同一张单加批次） | **已落实** | #104、#107 | 后来改过：顾客自助加单确认页电脑版改成左右两栏（PR #478） |
| [VOID_ITEM_DESIGN.md](VOID_ITEM_DESIGN.md) | 退菜（界面现在叫“退货”）、后厨确认、按商品退款、退货记录 | **已落实** | #109、#113 | 后来改过：店铺原因退货时活动金额按剩下商品的比例保留（PR #117）；退到最后一件商品时连包装费、它的税和配送费一起退（PR #154）；界面文案“退菜”统一改成“退货”（PR #165） |
| [COOKING_PROGRESS_DESIGN.md](COOKING_PROGRESS_DESIGN.md) | 烹饪进度（哪些商品在做、做好了、催单、出餐用时） | **已落实** | #108 | 后来改过：界面文案“催菜”改成“催单”（PR #165） |
| [ORDER_EDIT_DESIGN.md](ORDER_EDIT_DESIGN.md) | 下单后改联系人、电话、地址、备注、时间（店员改、顾客申请、换区重算配送费） | **已落实** | #473、#477、#481、#482、#484、#486 | 后来改过：代码审查 4985cb9 第 2 批：服务人员看不到改前改后的电话和聊天账号、顾客的旧地址不带骑手、顾客选回原地址恢复联系人电话、申请事件按配送费算动不动钱（16.7，迁移 00300）；店员入口改成订单详情卡片右上角“修改”、屏幕中间弹窗，改动记录在弹窗第二个标签（[ORDER_EDIT_POPUP_DESIGN.md](ORDER_EDIT_POPUP_DESIGN.md)，#552） |
| [ORDER_EDIT_POPUP_DESIGN.md](ORDER_EDIT_POPUP_DESIGN.md) | 订单详情“改资料”按钮挪到配送地址、顾客卡片右上角，点了屏幕中间弹窗改，改动记录在同一个弹窗的第二个标签里看 | **已落实** | #552（方案和代码）、#577 | 效果图 mockups/order-edit-popup-screens/；Q1–Q7 全按推荐（2026-12-20）；和方案不一样的地方见第 6 节；外卖单的配送地址编辑区已去掉“怎么走”输入框（PR #578）；后来改过（2026-12-21 brian）：从卡片点修改只显示那一块、订单备注没写也有修改（6.1） |
| [DISPATCH_DESIGN.md](DISPATCH_DESIGN.md) | 配送调度页（待配送 · 等待配送 · 配送中三栏、打包好才能派、骑手回来一次确认、外部跑腿） | **已落实** | #479、#483、#489、#493 | 后来改过：三栏最前面加了序号列（旧系统的 ID 栏），见 [ORDER_SEQ_DESIGN.md](ORDER_SEQ_DESIGN.md)（PR #488）；代码审查 4985cb9 第 1 批修了交回、重新配送、排队、跑腿几处，见第 21 节；出发前核对订单号：“派单并出发”“交给骑手”“交跑腿”要输袋子上小票的后 3 位，中栏写已核对、没打小票，顶上“今天拦下拿错”，见 [HANDOFF_CHECK_DESIGN.md](HANDOFF_CHECK_DESIGN.md)（PR #513、#514）；连锁两家店的骑手正在给别的店送单时不算空闲、不排成“下一个”，骑手卡写“在 X 店送单”，见 [ORDERS_RIDER_BAR_DESIGN.md](ORDERS_RIDER_BAR_DESIGN.md) Q9（PR #516）；三栏改成卡片、顶部只留“下一位骑手”、骑手排队可以手动调序（要写原因，迁移 00303），见第 22 节；交给外部跑腿的弹窗改成自己写平台名称、骑手信息、跟踪链接，跑腿费选填，去掉跑腿单号（迁移 00309），见第 23 节；骑手排队弹窗只剩一个队列（在店里等的可拖动、在路上的接在后面），不再显示交回现金和给零钱，见第 24 节；中栏每张货到付款单按单备零钱、派单前确认，右栏“完成”一次确认送达并交回，见 [RIDER_FINISH_DESIGN.md](RIDER_FINISH_DESIGN.md) 第 11、12 节；“配送中”栏已移除骑手筛选框；骑手排队弹窗新增无人可派空状态和未回店、未上班名单，见第 25 节（PR #578）；交给外部跑腿不再管门口要不要收钱：货到付款的单也能交，跑腿出发时先把钱交给店里、订单当时记已付，跑腿取消退钱（迁移 00321），见第 26 节；在路上能换骑手了（骑手报车坏了以后），推翻第 8 节“在路上换人不做”，见 [RIDER_SWAP_DESIGN.md](RIDER_SWAP_DESIGN.md)；顶上“今天已送达”列表（第 6 节写了没做）做出来了，能筛“换过骑手”，见 RIDER_SWAP_DESIGN 第 13.2 节（PR #598） |
| [RIDER_FINISH_DESIGN.md](RIDER_FINISH_DESIGN.md) | 配送中“完成”：选骑手一次交回，每张货到付款单按“顾客用多少付”备零钱，确认框列应交回和每单门口收 / 备零钱 / 带回（已付不备） | **已落实** | #541、#542、#543 | brian 选全部按推荐（Q1–Q8），分两批：第一批按单备零钱（国家现金表没核对的不推算，见第 11 节）；第二批右栏“完成”和完成确认框（实交对不上回 200 带差额，见第 12 节） |
| [HANDOFF_CHECK_DESIGN.md](HANDOFF_CHECK_DESIGN.md) | 骑手出发前核对订单号（输袋子上小票的订单编号后 3 位才能开始送餐，小票后 3 位大字，店员替骑手出发也要输） | **已落实** | #513、#514 | 方案 PR #512，brian 选全部按推荐（Q1–Q12 全 A）；和方案不一样的地方见第 15 节（连错次数现算不加列、店员弹窗一袋一袋核对、错误码） |
| [DELIVERY_FAIL_DESIGN.md](DELIVERY_FAIL_DESIGN.md) | 送不到的外卖单：骑手联系不上先门口等候、拍门口照片，通知顾客，店里送失败提醒，关闭时分谁的原因（顾客原因可扣下一部分已付的钱）、原料记送失败损耗（2026-12-22 改成带回走报损，见 FAIL_WASTE_STATS_DESIGN）、顾客原因的送失败记录，外部跑腿“送失败带回” | **已落实** | 方案 #581；第一批 #582；第二批上 #583；第二批下 #585 | brian 选 Q1–Q13 全按推荐；第一批（等候、照片、通知、订单页、黄卡、提醒、送失败记录）、第二批上（关闭分谁的原因、扣下算营业额、送失败损耗，PRICING_CHECK 第 2.2m 节 SB1–SB5、样例 SB-S1–SB-S6、余额 B-S63，推翻 DESIGN.md 12.2“不收费不记损耗”）、第二批下（外部跑腿送失败带回、“取消了”改名“没来取”并通知顾客、送失败单直接交跑腿，SB1、SB2、样例 SB-S7、余额 B-S69，改 DISPATCH_DESIGN 第 13 节和 PS6；跑腿门口照片没做）都已做，实现记录第 13 节；骑手在路上报“车坏了 / 出事故”改成先报备、店里换人接手，不再直接报送失败（第 4.1 节，见 [RIDER_SWAP_DESIGN.md](RIDER_SWAP_DESIGN.md)） |
| [FAIL_WASTE_STATS_DESIGN.md](FAIL_WASTE_STATS_DESIGN.md) | 送失败带回走报损（关闭时带回的商品写报损单、还能卖的放回库存）和后台新页面“店铺统计”（概况、报损、送失败三块，选日期看、导出 Excel） | **已落实** | 方案 #587；第一批 #589；第二批 #591；第三批 #593 | brian 选 Q1–Q9 全按推荐，三批都已做；第一批送失败带回走报损已做（新内置原因“送失败带回”、`stock_docs.fail_order_id`、`delivery_fails` 开始记，改 [DELIVERY_FAIL_DESIGN.md](DELIVERY_FAIL_DESIGN.md) 的 SB5，PRICING_CHECK 第 3 节第 110 格、样例 SB-S8、SB-S9，实现记录第 10 节）；第二批店铺统计·报损、送失败已做（新权限 `report.view`、`/merchant/stats`、Excel、手机版，PRICING_CHECK 第 2.2n 节 TJ1、TJ2、第 111 格、样例 TJ-S1，实现记录第 10.2 节）；第三批店铺统计·概况已做（营业额直接用对账页的算法、等于总部营业报表这家店，TJ3、第 112 格、样例 TJ-S2，实现记录第 10.3 节）；后来换骑手“店里重做”也照这里写报损单，原因“换骑手重做”，见 [RIDER_SWAP_DESIGN.md](RIDER_SWAP_DESIGN.md) 第 13.2 节（PR #598） |
| [RIDER_SWAP_DESIGN.md](RIDER_SWAP_DESIGN.md) | 配送途中换骑手（车坏了、出事故）：骑手报“车坏了”带定位，店里提醒，配送调度“换骑手”选人去路上接手（在店里等的或在路上近的），新骑手逐袋输小票后 3 位接手、零钱跟着袋子走，顾客收到新的预计送达；也能带回店里或店里重做 | **已落实** | 方案 #592、第一批 #595、第二批 #598 | brian 2026-12-22 选全部按推荐（Q1–Q14），两批都已做；第一批（路上交接、带回店里，迁移 00332，PRICING_CHECK 第 2.2o 节 JJ1–JJ5、第 113 格、样例 JJ-S1–JJ-S3，工作汇总“接手 / 交接出去”）改了 [DISPATCH_DESIGN.md](DISPATCH_DESIGN.md) 第 8 节“在路上换人不做”、[DELIVERY_FAIL_DESIGN.md](DELIVERY_FAIL_DESIGN.md) 第 4.1 节“车坏了直接报送失败”、PS9、LQ9；第二批（店里重做、配送调度“今天已送达”列表和筛选“换过骑手”、Webhook `order.rider_swapped`，迁移 00333，JJ6、第 114 格、样例 JJ-S4）改了 JJ6“重做再扣一次卖出”（改成卖出不动、原来那份按现在的平均成本报损）、[FAIL_WASTE_STATS_DESIGN.md](FAIL_WASTE_STATS_DESIGN.md) 多一个报损原因“换骑手重做”；实现记录第 13 节 |
| [ORDERS_RIDER_BAR_DESIGN.md](ORDERS_RIDER_BAR_DESIGN.md) | 全部订单页顶部去掉订单数等五个数字，换成骑手栏（送餐中在送哪几单 · 等取餐 · 空闲 · 没上班和今天排班） | **已落实** | #516 | brian 选四栏分组、全部按推荐（Q1–Q9 全 A）；和方案不一样的地方见第 16 节；顺带改了配送调度：在别的店送单的骑手不算空闲（Q9） |
| [QUEUE_DISPLAY_DESIGN.md](QUEUE_DISPLAY_DESIGN.md) | 排队叫号屏（奶茶店取餐屏、饭店按桌型排队） | **已落实** | #135、#136 | 后来改过：奶茶店取餐屏的号码换成门店每日序号 #23，平台单下面小字平台单号，不再撞号，见 [ORDER_SEQ_DESIGN.md](ORDER_SEQ_DESIGN.md)（PR #488）；取餐屏只列商品订单，集运单不上屏（同文 12.1） |
| [MULTI_BRAND_DESIGN.md](MULTI_BRAND_DESIGN.md) | 一店多品牌（一个堂食品牌 + 多个外卖品牌、品牌代码、品牌菜单和价、按品牌合并或分开看） | **已落实** | #143–#151 | 后来改过：品牌从门店升到总部：一个品牌下的所有分店共用会员和会员号（会员仍按品牌分开），见 [CHAIN_DESIGN.md](CHAIN_DESIGN.md) 第三批（PR #379–#383）；文中提到 OpenIM 的地方已过时：OpenIM 在 2026-12-05 删掉了，聊天都走本系统自己的接口（[SECURITY_DESIGN.md](SECURITY_DESIGN.md) SEC-12，PR #307）；外卖下单页防选错品牌：品牌栏固定、汇总和下单按钮写品牌、会员框认品牌代码、换品牌保留顾客资料（第 16.9 节，PR #534） |

## 三、金额、优惠和余额

计价引擎、结账优惠、券、余额和储值、现金零钱。改这些先读第一组的两份铁规则。

| 文档 | 讲什么 | 状态 | 落实的 PR | 要注意 |
|---|---|---|---|---|
| [PRICING_REVIEW.md](PRICING_REVIEW.md) | 订单金额计算评审和重构（统一计价引擎、每件商品分摊、金额流水、活动规则表） | **已落实** | #114–#117 | 后来改过：现行规则和阶段以 [PRICING_CHECK.md](PRICING_CHECK.md) 第 2 节为准，这份是当时的评审和实施记录 |
| [CHECKOUT_DISCOUNT_DESIGN.md](CHECKOUT_DISCOUNT_DESIGN.md) | 活动拆成外卖活动和堂食活动、结账优惠（打折/抹零/改实收）、付款方式、商家对账页 | **已落实** | #110–#112 | 后来改过：骑手出发后整单改价、送达核对门口要收，见 [CASH_CHANGE_DESIGN.md](CASH_CHANGE_DESIGN.md) |
| [COUPON_DESIGN.md](COUPON_DESIGN.md) | 复购礼券、四种券叠加、平台券（按国家/省份）、商家账单和平台账单 | **已落实** | #59、#60、#62、#64 | 后来改过：服务单和集运单用券的四处修正（PR #325）；连锁券和总部活动见 [CHAIN_DESIGN.md](CHAIN_DESIGN.md) 第四批 |
| [REFUND_BALANCE_DESIGN.md](REFUND_BALANCE_DESIGN.md) | 商家退款到店铺余额（按门店、复式记账、防套现） | **部分落实** | #152–#154 | 后来改过：连锁店的退款余额和储值改成全连锁通用（同币种），见 [CHAIN_DESIGN.md](CHAIN_DESIGN.md) 第五批（PR #390–#393）；余额账本后来加固（哈希链、每小时检查等），见 [BALANCE_REVIEW.md](BALANCE_REVIEW.md)、[BALANCE_CHECK.md](BALANCE_CHECK.md)<br>还没做：附录 A 平台余额（按国家、任何商家可用）：brian 定先不做 |
| [STORED_VALUE_DESIGN.md](STORED_VALUE_DESIGN.md) | 充值送（店铺储值）、顾客店铺“优惠活动”页、余额页分现金余额和赠送金 | **已落实** | #155–#157 | 后来改过：连锁店的储值方案改在总部定、全连锁通用，见 [CHAIN_DESIGN.md](CHAIN_DESIGN.md) 第五批（PR #390、#392） |
| [BALANCE_REVIEW.md](BALANCE_REVIEW.md) | 余额架构评审和业内做法（复式账、去向科目、哈希链、受限角色、每小时检查） | **部分落实** | #158 | 后来改过：现行验算规则以 [BALANCE_CHECK.md](BALANCE_CHECK.md) 为准<br>还没做：第四批平台余额（按国家）还没出方案 |
| [CASH_CHANGE_DESIGN.md](CASH_CHANGE_DESIGN.md) | 骑手出发后整单改价、货到付款零钱（按国家现金表凑整、顾客说用多少钱付、骑手零钱） | **已落实** | #485、#487、#490、#491、#494、#497、#499 | 后来改过：金额验算不对的单收现金回 `MONEY_CHECK`，见第 14.7 节（代码审查 4985cb9 第 1 批）；“给零钱”从配送调度搬到核款页，见 [DISPATCH_DESIGN.md](DISPATCH_DESIGN.md) 第 24 节；“骑手一份零钱”换成按单备零钱，见 [RIDER_FINISH_DESIGN.md](RIDER_FINISH_DESIGN.md) 第 11 节 |
| [BALANCE_FIRST_DESIGN.md](BALANCE_FIRST_DESIGN.md) | 付款时优先用余额：顾客结算页、扫码点单、堂食结账、外卖下单四处都先用顾客的店铺余额（退款余额 + 储值），剩下的再用现金或别的方式；店员动余额要顾客点头（短信码、余额付款码或顾客授权自动扣） | **已落实** | 方案 #584；第一批 #586、第二批 #588、第三批 #590，见方案第 13 节 | brian 2026-12-22 选 Q1–Q11 全按推荐，分三批。第一批：结算页余额放第一行写现金和赠送、加单默认用余额、扫码账单“用余额买单”、一张单可分几次用、店员凭验证码用余额给顾客发消息；规则 W57、W58，样例 B-S65、B-S67、B-S68 第一条；推翻 [REFUND_BALANCE_DESIGN.md](REFUND_BALANCE_DESIGN.md) 第 14 节第 3 条。第二批：店员查余额记审计、外卖下单余额优先和下单前验证码、余额待确认、堂食结账“顾客余额”和不用余额的一问、会员详情余额；规则 W55，样例 B-S64；外卖下单“用多少钱付”按骑手收的（[CASH_CHANGE_DESIGN.md](CASH_CHANGE_DESIGN.md)）。第三批：余额付款码（60 秒一个、用一次、输错 5 次锁 10 分钟）、顾客授权自动扣（只顾客本人开、每单上限、门店最高 `auto_spend_max` 默认 ₱2,000、店员能帮关不能帮开）、三种点头方式；规则 W55 扩展、W56，样例 B-S66、B-S68 后两条；改了 REFUND_BALANCE 第 8 节第 7 条 |

## 四、商品

选项模板、导入、上下架。

| 文档 | 讲什么 | 状态 | 落实的 PR | 要注意 |
|---|---|---|---|---|
| [ITEM_EDITOR_DESIGN.md](ITEM_EDITOR_DESIGN.md) | 商家商品编辑弹窗（基本信息、销售与制作、规格与选项、库存与手册） | **已落实** | #575 | 桌面宽弹窗、手机全屏，底栏固定，跨标签校验定位字段。 |
| [OPTION_TEMPLATE_DESIGN.md](OPTION_TEMPLATE_DESIGN.md) | 商品选项模板（加料、口味、规格、整单备注合成商家自己起名的模板；每个商品自带“商品备注”） | **已落实** | #266、#270、#271 | 后来改过：4.4 节购物车、结算、订单详情、后厨屏、小票的写法换成外卖下单表格的统一写法（brian 2026-12-19，#519），不再分红/金标签；登录顾客的商品备注（商品弹框、购物车）和结算页订单备注下面多了“我常写的”（[NOTE_MEMORY_DESIGN.md](NOTE_MEMORY_DESIGN.md)，PR #530） |
| [archive/NOTE_TEMPLATE_DESIGN.md](archive/NOTE_TEMPLATE_DESIGN.md) | 商品口味备注模板（少糖、去冰） | **已废弃** | #101、#102（2026-12-02 换掉） | 后来改过：整套换成 [OPTION_TEMPLATE_DESIGN.md](OPTION_TEMPLATE_DESIGN.md)；同时期的“加料模板”（PR #119、#124，没有单独文档）也一起换掉了 |
| [MENU_IMAGE_IMPORT_DESIGN.md](MENU_IMAGE_IMPORT_DESIGN.md) | 批量导入（Excel）和图片识别导入（上传价目表图片、识别、商家确认、可撤销） | **已落实** | #172、#175 | 还没做：真模型没实测，等填好模型中转站密钥后试 |
| [BULK_OFFSALE_DESIGN.md](BULK_OFFSALE_DESIGN.md) | 商品批量上架/下架、总部在门店下架、上下架记录 | **已落实** | #412–#414 |  |

## 五、配送范围和地址

配送区、顾客收货地址、地址库、门牌和整段识别、电话号码校验。

| 文档 | 讲什么 | 状态 | 落实的 PR | 要注意 |
|---|---|---|---|---|
| [MAP_ZONES_DESIGN.md](MAP_ZONES_DESIGN.md) | 商家配送地图（定位店铺、画配送区、重叠选择、防缝） | **已落实** | #15–#18 | 后来改过：顾客端不显示配送区（[CUSTOMER_LOGIN_ADDRESS_DESIGN.md](CUSTOMER_LOGIN_ADDRESS_DESIGN.md) v0.2，PR #40、#44）；下单后换配送区重算配送费，见 [ORDER_EDIT_DESIGN.md](ORDER_EDIT_DESIGN.md)；配送区颜色只在配送地图页设、各处区域标签统一用它（第 11 节，2026-12-20） |
| [MAP_ZONES_OPTIMIZE.md](MAP_ZONES_OPTIMIZE.md) | 配送地图优化（重叠部分真正切掉、画区时鼠标变笔、图层跟随缩放） | **已落实** | #39、#42、#43 | 还没做：第 3 节没在真的 Google 地图上看过，要在配了密钥的服务器上看 |
| [DELIVERY_ADDRESS_STATS_DESIGN.md](DELIVERY_ADDRESS_STATS_DESIGN.md) | 客户地址和送餐热力图（商家和平台两页、31 天排行、地图标点） | **已落实** | #94、#95 | 后来改过：按品牌合并或分开看、地图点按品牌上色（PR #148、#149） |
| [CUSTOMER_LOGIN_ADDRESS_DESIGN.md](CUSTOMER_LOGIN_ADDRESS_DESIGN.md) | 顾客短信登录、收货地址簿、结算页改版、门口照片 | **已落实** | #37、#38、#40、#41 | 后来改过：顾客不再选配送区，去掉“列表选择”模式（PR #44）；登录手机号可选国家或地区区号，不再固定 +63（PR #132）；新增收货地址整页改成先地图选点再填写，见 [ADDRESS_PICK_DESIGN.md](ADDRESS_PICK_DESIGN.md) |
| [ADDRESS_BOOK_DESIGN.md](ADDRESS_BOOK_DESIGN.md) | 平台地址库（代客下单地址去重入库、下拉先推荐地址库、“更多”才查谷歌） | **已落实** | #86 | 后来改过：推荐统一成一个模块，顾客端也先用地址库，见 [ADDRESS_PLACE_DESIGN.md](ADDRESS_PLACE_DESIGN.md)；地址库每栋楼一条（楼栋算地址不算门牌），见 [ADDRESS_UNIT_DESIGN.md](ADDRESS_UNIT_DESIGN.md)（PR #321） |
| [ADDRESS_PLACE_DESIGN.md](ADDRESS_PLACE_DESIGN.md) | 地标型地址（谷歌推荐带地点名）、地址推荐统一模块 | **已落实** | #160、#163、#164 |  |
| [ADDRESS_PICK_DESIGN.md](ADDRESS_PICK_DESIGN.md) | 顾客新增收货地址改版（先地图选点、附近推荐、搜索、联系人推荐、粘贴识别） | **已落实** | #286、#303、#305 | 后来改过：“粘贴识别”改由后端负责，见 [ADDRESS_PASTE_DESIGN.md](ADDRESS_PASTE_DESIGN.md) |
| [MANUAL_ADDRESS_DESIGN.md](MANUAL_ADDRESS_DESIGN.md) | 外卖下单的地址选择和陌生地址（粘贴定位、地图在左、可靠程度、骑手送达点） | **已落实** | #306、#309、#310 | 后来改过：v0.4、v0.5：不要顾客在系统里确认位置，去掉核对卡（地址框下只一行字），以文档 v0.5 为准 |
| [ADDRESS_UNIT_DESIGN.md](ADDRESS_UNIT_DESIGN.md) | 地址框认出门牌（高亮、门牌号栏同步、楼栋算地址、七语四轮测试集） | **已落实** | #311–#317、#319–#322 | 后来改过：`6789 tower` 这种数字就是楼名的不再当门牌；外卖下单和顾客端地图选点问谷歌一律用整段原文，门牌不去掉（第 22 节，brian 2026-12-22） |
| [ADDRESS_PASTE_DESIGN.md](ADDRESS_PASTE_DESIGN.md) | 整段识别改由后端负责（规则识别、颜色标注、模型兜底、平台“粘贴识别”页） | **已落实** | #323、#324、#326 |  |
| [PHONE_CHECK_DESIGN.md](PHONE_CHECK_DESIGN.md) | 全平台号码校验和整理（谷歌号码库、一个号码框、红黄灰三种提示、统一存 E.164、按看的人显示本地或国际写法） | **已落实** | 方案 #525；第一批 #532；第二批 #536 | brian 选全按推荐（Q1–Q12 全 A），分两批；第一批：号码模块、号码框、顾客端、外卖下单、会员资料；第二批：其余号码框、名单和搜索、开放接口、平台推单原文、显示、25 个号码列约束<br>还没做：Excel 导入按用途检查号码；效果图 docs/mockups/phone-check-screens/ |

## 六、顾客端、多语言和搜索引擎

商城、多语言、SEO、GEO 和官网。顾客端各页面的外观改版没有单独文档（见文末）。

| 文档 | 讲什么 | 状态 | 落实的 PR | 要注意 |
|---|---|---|---|---|
| [MALL_DESIGN.md](MALL_DESIGN.md) | 外卖商城（网站首页，左上角定位、右上角消息、店铺列表） | **已落实** | #50 | 后来改过：PR #56 一度不显示送不到的店，PR #65 改成在可配送店后面列 50 公里内“暂不配送”的店；二手闲置、求职招聘入口从商城首页移到广场（PR #244） |
| [I18N_DESIGN.md](I18N_DESIGN.md) | 多语言（12 种语言、商品自动翻译、店铺信息三语、后台“语言适配”） | **已落实** | #71–#73、#75、#77、#78 | 后来改过：商家端看到的样子按 [I18N_SIMPLE_DESIGN.md](I18N_SIMPLE_DESIGN.md) 简化过；聊天翻译改成像微信一样长按点“翻译”才翻（PR #238） |
| [I18N_SIMPLE_DESIGN.md](I18N_SIMPLE_DESIGN.md) | 商家端多语言简化（表单只留一种语言、每处一个“多语言”按钮） | **已落实** | #166、#167、#170、#171 |  |
| [SEO_DESIGN.md](SEO_DESIGN.md) | SEO（首屏 HTML、一店一网址、语言前缀、城市页、结构化数据） | **已落实** | #223、#224、#227、#228、#230、#233 | 还没做：上线后要设 PUBLIC_BASE_URL、填 Search Console 验证码 |
| [GEO_DESIGN.md](GEO_DESIGN.md) | GEO（让 AI 搜索引用和推荐我们：爬虫统计、店铺事实、榜单数据稿、AI 抽查） | **已落实** | #257、#258、#262、#263、#265 | 还没做：官网文案要 brian 核对；AI 抽查默认关 |
| [STORE_THEME_DESIGN.md](STORE_THEME_DESIGN.md) | 店铺模板市场（像 WordPress 主题一样换店铺页：平台外壳 + 模板、7 套模板、模板市场和装修、审查七关、上线后自动退回）；配接口规范 [STORE_THEME_API.md](STORE_THEME_API.md)（顾客端接口分五级、十条规矩、模板 SDK，v1.1 现行） | **已落实** | #553（方案）、#554（第一批上）、#555（第一批中）、#556（第一批下）、#557（第二批上）、#558（第二批中①）、#559（第二批中②）、#560（第二批中③上）、#561（第二批中③下）、#562（第二批下）、#563（第三批上）、#564（第三批中上）、#565（第三批中下）、#566（第三批下上）、#568（第三批下下①）、#570（第三批下下②）、#571（第四批上）、#573（第四批下） | brian 2026-12-20 选全部按推荐（Q1–Q16 全 A），分四批落实；第一批完成：`store_themes` 换掉 `channel_templates`、头像封面挪到店铺资料、店铺接口只给顾客字段 + `theme`、模板 SDK `@hm/theme`、店铺页和扫码/平板都拆成外壳 + 经典模板、退回经典、`make theme-check` 第一关、入门模板 `starter` 和 `make theme-new`、接口规范定稿；第二批上：店主改配色、发布前检查（对比度不够不让发布）、版本记录和退回、预览链接、适合你吗、市场用量的接口；第二批中①：店主“模板”页的“正在用”和装修（店里真实页面实时预览、自动存草稿、撤销重做、发布前检查弹窗、版本记录退回、扫码预览），模板 `owner_tokens`；第二批中②：模板市场（按行业、入口筛，推荐排序）、模板详情（用自家页面预览、配色、适合你吗、扫码看、使用这个模板存成草稿）、“换模板”，模板要支持店里卖的每一种；第二批中③上：模板声明区块（服务器校验、SDK `useSections` / `<HmSections>`、入门模板四个区块）、七种新设置、店主写的字自动翻译、`THEME_DEV` 给开发中的模板；第二批中③下：装修页“区块”“文字”两个标签（排顺序、开关、再加一个、区块设置、预览里标出和点选区块、文字一处写和多语言）；第二批下：连锁总部在“设置下发”统一店铺页面模板（外卖、扫码、平板三项，照某家店的样子，锁定或建议），锁定的门店只能挑区块里的商品、分类和图片；第三批上：16 家测试店（假数据）和 `make theme-lab`、渲染测试（三种设备 × 测试店 × 配色，看报错、撑破、金额、结算、售罄、关店、从右往左、键盘）、Lighthouse 质量分、截图对比和报告页，`make theme-check` 四关一起跑，CI e2e 第 3 组只查改到的模板；第三批中上：模板要平台审核（上传检查报告、人工看六项）、挑店试用、上架才有店能用，停用的店退回经典，已上架模板的新版本合并就生效、待复核，MB14 版本号检查（平台自带的模板不在原文件夹出大版本）；第三批中下：平台后台“店铺模板 › 模板审核”页（列表、上传报告、截图墙、人工六项、挑店试用、上架和停用）、店主端标出试用和停用；第三批下上：店铺页按模板版本统计打开、出错、加购、去结算、首屏，出错超过 1% 自动停用（退回经典）、转化下降只提醒、停用和恢复都通知店主，平台页面看近 7 天和提醒；第三批下下①：模板市场“新”标签和“最新”排序、店主报名“抢先用新模板”（平台挑试用店时排最前，选中就通知）、详情“平台测过”的分数、平台看试用对照经典；第三批下下②：平台在后台给模板加配色方案（过对比度检查才能加、所有店马上能选、颜色不改只能收起来）；第四批上：三套新模板大图橱窗（奶茶甜品烘焙，大图卡片）、速点（快餐档口，一行一件带编号、我常点）、品牌故事（品牌餐厅，整屏大图和品牌故事），平台审核上架后店才能用；第四批下：三套新模板超市货架（超市便利店生鲜，搜索第一、分类宫格、货架横滑）、夜宵（烧烤宵夜，深色霓虹、“今晚特价”按活动时段倒数）、平板点单（堂食平板横屏，左分类、中间大图、右边“本次下单”一直开着），SDK 1.1（活动每天时段、桌台购物车卡片），渲染测试也查平板横屏；七套模板都有了；还没做：设置种类里的颜色 `color` |
| [WEBSITE_DESIGN.md](WEBSITE_DESIGN.md) | 企业官网（面向餐厅老板，site/ 目录） | **部分落实** | #130（GEO 加了事实页和指南页） | 后来改过：“申请入驻”改成自助开店，官网“免费开店”直接到 `/signup`（[MERCHANT_SIGNUP_DESIGN.md](MERCHANT_SIGNUP_DESIGN.md)）；价格页改成“基础功能免费，部分功能需开通商家会员”（[STICKER_DESIGN.md](STICKER_DESIGN.md) Q24）；文中提到 OpenIM 的地方已过时：OpenIM 在 2026-12-05 删掉了，聊天都走本系统自己的接口（[SECURITY_DESIGN.md](SECURITY_DESIGN.md) SEC-12，PR #307）<br>还没做：第 10 节第 2、3 批（其余功能详情页、业态解决方案页、FAQ、App 下载页、更多语言、演示站） |

## 七、消息和聊天

所有聊天都走本系统自己的接口和实时通道。OpenIM 在 2026-12-05 安全方案第 3 批删掉了。

| 文档 | 讲什么 | 状态 | 落实的 PR | 要注意 |
|---|---|---|---|---|
| [IM_UX_DESIGN.md](IM_UX_DESIGN.md) | 顾客端聊天像 WhatsApp（一个收件箱、一套聊天页、引用/回应/撤回/语音/翻译/离线、推送） | **已落实** | #226、#229、#231、#232、#234–#238 | 后来改过：OpenIM 删掉以后没有“消息通道”开关了，文中 OpenIM 和切换通道的部分已过时（[SECURITY_DESIGN.md](SECURITY_DESIGN.md) SEC-12）；翻译改成长按点“翻译”才翻（PR #238）；电脑版消息按钮改成弹出消息小窗和“全屏”（PR #444）；加了对方“在线 / 多久前在线”和顾客的隐藏开关（§6.18，PR #533、#544），商家订单详情弹窗“联系顾客”后面加了顾客“未注册 / 在线 / 多久前在线”标签 |
| [READ_RECEIPT_DESIGN.md](READ_RECEIPT_DESIGN.md) | 聊天已读 / 未读（参考 Telegram）：真看到那条才算读、长按看已读时间、店里记哪位店员看过和“已读未回”、店铺标为未读和全部标为已读、粉丝群“店员看过”和几人已读、语音听过没告诉对方、一台设备读了别的设备跟着变 | **已落实** | 方案 #594；第一批上 #599；第一批下 #600；第二批上 #601；第二批下① #602；第二批下② #603 | brian 选 Q1–Q14 全按推荐，全部落实：店铺聊天、平台客服、顾客收件箱、骑手会话、闲置和招聘会话、“小林 看过”、已读未回、粉丝群（店员看过、几人已读）、语音听过没、新回应 ❤ 按钮；和方案不一样的见第 18 节；改了 [IM_UX_DESIGN.md](IM_UX_DESIGN.md) §6.3、§6.4、§6.8、§6.11、§6.18；不涉及金额和余额 |
| [archive/CHAT_DESIGN.md](archive/CHAT_DESIGN.md) | 顾客和商家聊天（基于 OpenIM 的第一版） | **已废弃** | #51、#53、#54、#58 | 后来改过：OpenIM 整套在 2026-12-05 删掉（[SECURITY_DESIGN.md](SECURITY_DESIGN.md) SEC-12，PR #307），现在的聊天看 [IM_UX_DESIGN.md](IM_UX_DESIGN.md)；商家消息页、平台“所有会话”、举报拉黑这些功能还在，做法以 IM_UX 和后来的方案为准 |
| [RIDER_CHAT_DESIGN.md](RIDER_CHAT_DESIGN.md) | 顾客联系骑手（按订单的会话、语音视频、网络通话、商家只读“骑手会话”） | **已落实** | #177、#182、#183 | 后来改过：语音视频存进对象存储（PR #468）；会话按订单编号认（PR #496）；商家“骑手会话”页改成客户消息页的样子（PR #548）；文中提到 OpenIM 的地方已过时：OpenIM 在 2026-12-05 删掉了，聊天都走本系统自己的接口（[SECURITY_DESIGN.md](SECURITY_DESIGN.md) SEC-12，PR #307）<br>还没做：网络通话和安卓 App 麦克风没在真手机上试 |
| [CARD_MESSAGE_DESIGN.md](CARD_MESSAGE_DESIGN.md) | 卡片消息（选卡片、发给谁、防骚扰、定位卡、复制粘贴卡片） | **已落实** | #204、#207–#209 | 后来改过：文中提到 OpenIM 的地方已过时：OpenIM 在 2026-12-05 删掉了，聊天都走本系统自己的接口（[SECURITY_DESIGN.md](SECURITY_DESIGN.md) SEC-12，PR #307）<br>还没做：静态地图要谷歌密钥开 Maps Static API；链接预览等上线实测 |
| [STICKER_DESIGN.md](STICKER_DESIGN.md) | 聊天表情和动图、“商家会员” | **已落实** | #205、#211、#215 | 后来改过：文中提到 OpenIM 的地方已过时：OpenIM 在 2026-12-05 删掉了，聊天都走本系统自己的接口（[SECURITY_DESIGN.md](SECURITY_DESIGN.md) SEC-12，PR #307）<br>还没做：上传时 AI 建议默认关，真模型没实测 |
| [CUSTOMER_GROUP_DESIGN.md](CUSTOMER_GROUP_DESIGN.md) | 商家客户群（顾客端“粉丝群”：群聊、进群礼、群券、抢券、投票、接龙） | **已落实** | #212、#217、#220、#222、#225 | 后来改过：商家“客户群”页改成客户消息页的样子（PR #548）；分享群二维码（商家在群聊标题栏、顾客在群资料里，群友分享记来源，登录回来直接进群，第 7.6 节，PR #550）；群主页和群专享动态（群头像和群名打开群主页，“⋯”改叫群设置，店铺发到群里的动态出提醒卡片，精华（店员把群聊消息设为精华，本人可以不同意，精华不受保留期限制）和商家右栏“群动态”标签，见 [PROFILE_MOMENTS_DESIGN.md](PROFILE_MOMENTS_DESIGN.md) 第 16.3、16.4 节，PR #574）；文中提到 OpenIM 的地方已过时：OpenIM 在 2026-12-05 删掉了，聊天都走本系统自己的接口（[SECURITY_DESIGN.md](SECURITY_DESIGN.md) SEC-12，PR #307） |
| [MESSAGE_ASSISTANT_DESIGN.md](MESSAGE_ASSISTANT_DESIGN.md) | 大模型消息助手第一版（AI 先接待、问清需求、带原话溯源的需求卡片） | **已落实** | #184、#187 | 后来改过：升级见 [MESSAGE_ASSISTANT_V2_DESIGN.md](MESSAGE_ASSISTANT_V2_DESIGN.md) 和 [MESSAGE_ASSISTANT_COST_DESIGN.md](MESSAGE_ASSISTANT_COST_DESIGN.md)；连锁店的助手开关和通用问答由总部下发（[CHAIN_DESIGN.md](CHAIN_DESIGN.md) 第五批，PR #397）；文中提到 OpenIM 的地方已过时：OpenIM 在 2026-12-05 删掉了，聊天都走本系统自己的接口（[SECURITY_DESIGN.md](SECURITY_DESIGN.md) SEC-12，PR #307）<br>还没做：平台总开关默认关；真模型评测等填好中转站后跑 |
| [MESSAGE_ASSISTANT_V2_DESIGN.md](MESSAGE_ASSISTANT_V2_DESIGN.md) | 消息助手升级：懂店铺、记得顾客、会学习（知识库自动维护） | **已落实** | #190、#193、#196–#198、#201 | 后来改过：文中提到 OpenIM 的地方已过时：OpenIM 在 2026-12-05 删掉了，聊天都走本系统自己的接口（[SECURITY_DESIGN.md](SECURITY_DESIGN.md) SEC-12，PR #307） |
| [MESSAGE_ASSISTANT_COST_DESIGN.md](MESSAGE_ASSISTANT_COST_DESIGN.md) | 消息助手省钱：按任务分模型、调试页比较模型、知识库上限和压缩、顾客记忆上限 | **已落实** | #190、#193、#196–#198、#201 |  |

## 八、广场和社区

商家动态、附近广场、新闻、二手闲置、求职招聘。

| 文档 | 讲什么 | 状态 | 落实的 PR | 要注意 |
|---|---|---|---|---|
| [FEED_PLAZA_DESIGN.md](FEED_PLAZA_DESIGN.md) | 商家动态和附近广场（店铺动态、顾客发言和晒单、个人主页隐私、审核防刷屏） | **已落实** | #206、#210、#214、#216 | 后来改过：所有国家默认开放顾客发言，没下过单也能发，前 3 条先审（PR #247）；按城市看改成看城市中心 100 公里内，见 [PLAZA_RADIUS_DESIGN.md](PLAZA_RADIUS_DESIGN.md)；广场分成动态、新闻、二手闲置、求职招聘几个频道（PR #244、#252）；电脑版见 [PLAZA_PC_DESIGN.md](PLAZA_PC_DESIGN.md) |
| [PROFILE_MOMENTS_DESIGN.md](PROFILE_MOMENTS_DESIGN.md) | 点头像看资料和动态：资料卡、朋友圈样子的个人主页、粉丝群的群主页和群动态（群专享、精华）、商家点顾客头像看社区资料和动态 | **已落实** | #567（方案）、#569（第一批）、#572（第二批）、#574（第三批） | brian 2026-12-20 选全部按推荐（Q1–Q17 全 A），分三批落实；第一批（资料卡、店铺卡、官方卡、骑手卡，个人主页相册时间线，封面和签名）、第二批（商家在客户消息、客户群、骑手会话、订单详情点顾客看资料卡和动态，顾客“让店铺看我的动态”开关，平台看每店每天看了几位）、第三批（商家写动态“只发到粉丝群”和群里提醒、群主页的公告福利和动态照片晒单、进群页预览，群专享动态不出任何公开列表；精华和本人“不同意”、商家客户群右栏“群动态”、群主页置顶、群头像小红点）都已落实，和方案不一样的见第 16 节；落实时会改：个人主页样子（[FEED_PLAZA_DESIGN.md](FEED_PLAZA_DESIGN.md) 第 9 节）、粉丝群里点头像和群资料（[CUSTOMER_GROUP_DESIGN.md](CUSTOMER_GROUP_DESIGN.md) 第 6.3、8.6、9.3 节）；效果图在 docs/mockups/profile-moments-screens/ |
| [PLAZA_RADIUS_DESIGN.md](PLAZA_RADIUS_DESIGN.md) | 广场、二手、招聘按“城市附近 100 公里”看（自动合并附近城市、后台设中心和半径） | **已落实** | #250、#251 |  |
| [PLAZA_PC_DESIGN.md](PLAZA_PC_DESIGN.md) | 广场电脑版（大窗口、招聘左列表右详情、新闻两栏、返回不丢位置） | **已落实** | #259、#261、#268、#269 | 后来改过：2026-12-16 去掉左侧栏，频道放顶上（brian 选方向 A，PR #445；效果图在 docs/mockups/plaza-simple-screens/） |
| [NEWS_DESIGN.md](NEWS_DESIGN.md) | 新闻页（平台编辑采集发布、评论点赞、转发、推送、今日要闻） | **已落实** | #249、#252、#253、#255 | 还没做：推送要配好 VAPID 推送密钥才会发；后台写稿页改版方案见 [NEWS_DESK_DESIGN.md](NEWS_DESK_DESIGN.md) |
| [NEWS_DESK_DESIGN.md](NEWS_DESK_DESIGN.md) | 新闻写稿页改版：中间像读者页面直接写、右栏检查/设置/AI 助手/备注/版本、事实和写法标在正文里、发布面板和四种预览、自动保存和谁在改、已发布稿子先改修改稿、手机写快讯和复核 | **落实中** | #604（方案）、#PRNO（第一批） | brian 2026-12-22 选全部按推荐（Q1–Q19 全 A），分三批落实；第一批换了写稿页（新布局、连着的正文、右栏检查/设置/AI 助手、自动保存和防覆盖、发布面板），取代 [NEWS_DESIGN.md](NEWS_DESIGN.md) 第 6.3 节的写稿页，和方案不一样的见第 15.1 节；还没做：第二批（检查进正文、写法词表、列表快捷筛选、快讯有效到）、第三批（谁在改和接手、备注、修改稿、版本恢复、预览链接、手机版）；效果图在 docs/mockups/news-desk-screens/ |
| [SECONDHAND_JOBS_DESIGN.md](SECONDHAND_JOBS_DESIGN.md) | 二手闲置和求职招聘（发布、会话、见面点、互评、降价提醒） | **已落实** | #213、#218、#219、#221 | 后来改过：入口从商城首页移到广场（PR #244）；招聘开放给所有人和各行业，见 [OPEN_HIRING_DESIGN.md](OPEN_HIRING_DESIGN.md)；全城看改成按城市中心 100 公里，见 [PLAZA_RADIUS_DESIGN.md](PLAZA_RADIUS_DESIGN.md)；文中提到 OpenIM 的地方已过时：OpenIM 在 2026-12-05 删掉了，聊天都走本系统自己的接口（[SECURITY_DESIGN.md](SECURITY_DESIGN.md) SEC-12，PR #307） |
| [OPEN_HIRING_DESIGN.md](OPEN_HIRING_DESIGN.md) | 招聘对所有人和各行业开放（“只招人”的商家、个人发布、14 个行业，不要营业执照） | **已落实** | #248、#260、#264 |  |
| [SEEKER_CARD_DESIGN.md](SEEKER_CARD_DESIGN.md) | 求职名片改版（名片头、四组卡片点哪改哪、精简名片四处共用） | **已落实** | #246 |  |

## 九、服务行业和集运

预约到店的服务商家，和从中国寄到海外的集运商家。

| 文档 | 讲什么 | 状态 | 落实的 PR | 要注意 |
|---|---|---|---|---|
| [SERVICE_DESIGN.md](SERVICE_DESIGN.md) | 服务行业通用方法（七个问题、十二块积木、行业模板：按摩、美业、课程、上门、计时场地） | **已落实** | #266、#272–#277、#280 |  |
| [BOOKING_DESIGN.md](BOOKING_DESIGN.md) | 理发店预约（服务行业的第一个样板） | **已落实** | #266、#272–#277、#280 | 还没做：Google 官方预约（Actions Center）上线后再申请 |
| [PARCEL_DESIGN.md](PARCEL_DESIGN.md) | 快递集运商家（入库称重、合箱、线路报价、批次轨迹、自提点、平台比价） | **已落实** | #278、#279、#281–#284 | 后来改过：集运商家店铺页改成“先估价”（brian 选方向 B，PR #447） |

## 十、员工

员工工作台、登录权限、考勤班次、申请奖惩、每日清单、培训考试。

| 文档 | 讲什么 | 状态 | 落实的 PR | 要注意 |
|---|---|---|---|---|
| [RIDER_APP_DESIGN.md](RIDER_APP_DESIGN.md) | 员工工作台（原骑手端，安卓/iPhone/网页通用、多身份、店内任务、骑手任务） | **已落实** | #19–#24 | 后来改过：派单改成在配送调度页做、打包好才能派，见 [DISPATCH_DESIGN.md](DISPATCH_DESIGN.md)<br>还没做：安卓 App 外壳和后台定位没在真手机上验证 |
| [STAFF_ACCESS_DESIGN.md](STAFF_ACCESS_DESIGN.md) | 商家后台员工登录和角色权限（店主/经理/接单员、登录选身份、经理授权） | **已落实** | #96–#99 | 后来改过：连锁总部角色和员工跨店见 [CHAIN_DESIGN.md](CHAIN_DESIGN.md) 第一批；两步验证（[SECURITY_DESIGN.md](SECURITY_DESIGN.md) 第 2 批，PR #304）；库存权限拆成七个（PR #401） |
| [STAFF_REPORT_DESIGN.md](STAFF_REPORT_DESIGN.md) | 考勤和工作汇总（上下班、每单谁做的、骑手的趟和里程、Excel） | **已落实** | #27–#33 | 还没做：Google 推荐路线等配好密钥后实测 |
| [SHIFT_DESIGN.md](SHIFT_DESIGN.md) | 班次和班次报表（早/中/晚班、可跨午夜、交班点钞） | **已落实** | #173、#176、#179 |  |
| [STAFF_REQUEST_DESIGN.md](STAFF_REQUEST_DESIGN.md) | 员工申请和奖惩（请假、换班、借钱、报销、采购、警告信、罚款、奖励、排班表） | **已落实** | #333、#334、#339、#343、#346、#349、#353、#355、#365 |  |
| [CHECKLIST_DESIGN.md](CHECKLIST_DESIGN.md) | 每日清单（几点做什么、拍照留痕、到点提醒、逾期告诉经理） | **已落实** | #328、#330–#332、#336 |  |
| [TRAINING_DESIGN.md](TRAINING_DESIGN.md) | 培训手册（文档/视频/步骤、商品做法卡、必学、带教确认） | **已落实** | #327、#329、#335、#337、#338、#340 |  |
| [TRAINING_EXAM_DESIGN.md](TRAINING_EXAM_DESIGN.md) | 培训考试（题库、练习、正式考试、合格证） | **已落实** | #342、#345、#348、#350 |  |

## 十一、库存和连锁店

原料库存、出入库填表、票据识别，和连锁总部。

| 文档 | 讲什么 | 状态 | 落实的 PR | 要注意 |
|---|---|---|---|---|
| [INVENTORY_DESIGN.md](INVENTORY_DESIGN.md) | 库存管理（配方扣减、自动售罄、进货、盘点、损耗、调拨、保质期、成本） | **已落实** | #341、#344、#347、#351、#352、#354、#356、#358、#359 | 后来改过：要货单 2026-12-13 取消，门店之间只写调拨单（PR #407）；文中“要货”的部分已过时；调拨改成对方确认收货才扣调出店、只在同币种门店之间（PR #408、#409）；盘点修正（两张盘点单不重复扣、盲盘不显示数量、营业中盘点，PR #410、#411）；商品按件选扣哪样库存品（PR #415–#417） |
| [INVENTORY_FORM_DESIGN.md](INVENTORY_FORM_DESIGN.md) | 出入库填表优化、出入库模板、电脑版表格录入、店员申请退货、库存权限拆开 | **已落实** | #381、#384、#386、#388、#389、#391、#394、#395、#398–#403 | 后来改过：要货单 2026-12-13 取消（PR #407）；文中“要货”的部分已过时 |
| [INVOICE_SCAN_DESIGN.md](INVOICE_SCAN_DESIGN.md) | 供应商票据拍照识别（手机三步，收货时拍送货单/发票自动填） | **已落实** | #404–#406 | 还没做：真模型等填密钥、给 30 张以上真票据再测 |
| [CHAIN_DESIGN.md](CHAIN_DESIGN.md) | 连锁店（总部后台、商品库下发和价格方案、品牌和分店、会员一个号、全连锁钱包和店间往来、总部活动和连锁券、设置下发） | **已落实** | #368–#380、#382、#383、#385、#387、#390、#392、#393、#396、#397 | 后来改过：要货单取消，门店之间只写调拨单（PR #407）；设置下发加了“出发前核对订单号”一项，见 [HANDOFF_CHECK_DESIGN.md](HANDOFF_CHECK_DESIGN.md)（PR #514）；设置下发加了“店铺页面模板”一组（外卖、扫码、平板），见 [STORE_THEME_DESIGN.md](STORE_THEME_DESIGN.md) 第 17.9 节 |

## 十二、商家开店、平台后台和开放接口

| 文档 | 讲什么 | 状态 | 落实的 PR | 要注意 |
|---|---|---|---|---|
| [MERCHANT_SIGNUP_DESIGN.md](MERCHANT_SIGNUP_DESIGN.md) | 商家自助开店（不用审批）、开店引导、新店期和平台巡检 | **已落实** | #186、#188、#191、#194 |  |
| [ADMIN_DESIGN.md](ADMIN_DESIGN.md) | 平台管理员后台第一版（商户门店账号商品、Worker 和任务队列、API 监控） | **已落实** | #11–#14 | 后来改过：商家现在自己注册开店，不用平台审批，见 [MERCHANT_SIGNUP_DESIGN.md](MERCHANT_SIGNUP_DESIGN.md)；后台后来加的页面（密钥设置、存储、模型接入、Token 用量、AI 搜索、开放平台等）见各自方案 |
| [OPEN_API_DESIGN.md](OPEN_API_DESIGN.md) | 开放接口（商家 API、外卖平台推单 API、Webhook、限流、平台监控、开发者页、沙箱站） | **已落实** | #436、#438–#441、#443、#446、#448、#450、#451、#453、#455、#467、#470–#472，审查修复 #474–#476 | 还没做：沙箱站要照 [DEPLOY.md](DEPLOY.md) 第 27 节自己搭。后来改过：订单列表翻页游标改用时间加订单编号，没有内部 id（代码审查 4985cb9 D-4）；`POST /orders/{order}/handoff` 交出外卖单要带 `check_digits`（错误码 `CHECK_REQUIRED`、`CHECK_DIGITS`、`CHECK_WRONG`、`CHECK_WAIT`），见 [HANDOFF_CHECK_DESIGN.md](HANDOFF_CHECK_DESIGN.md)（PR #514）；Webhook 多一种 `order.rider_swapped`（配送途中换了骑手），见 [RIDER_SWAP_DESIGN.md](RIDER_SWAP_DESIGN.md) 第 13.2 节（PR #598） |

## 十三、存储、模型和安全

| 文档 | 讲什么 | 状态 | 落实的 PR | 要注意 |
|---|---|---|---|---|
| [OBJECT_STORAGE_DESIGN.md](OBJECT_STORAGE_DESIGN.md) | 对象存储（R2 / S3 兼容）直传、CDN、文件清理、搬迁旧文件 | **已落实** | #178、#181、#468 | 后来改过：聊天图片、语音视频不再直传，由服务器加密后存（[SECURITY_DESIGN.md](SECURITY_DESIGN.md) 第 3 批）；2026-12-16 补齐：骑手会话和聊天语音进对象存储、搬迁清单 29 类、外部图片链接转存（PR #468）<br>还没做：真实 R2 没实测，等填密钥 |
| [AI_USAGE_DESIGN.md](AI_USAGE_DESIGN.md) | 模型接入（token 中转站）和 Token 用量明细页 | **已落实** | #185、#187、#189 | 后来改过：一个中转站的设置换成中转站池和智能分流（后台“模型接入” `/admin/ai-relays`），见 [AI_RELAY_POOL_DESIGN.md](AI_RELAY_POOL_DESIGN.md) |
| [AI_RELAY_POOL_DESIGN.md](AI_RELAY_POOL_DESIGN.md) | 中转站池和智能分流（多中转站多密钥、主力/备用/兜底、出错换线路、自动停用恢复） | **已落实** | #192、#195 | 还没做：真实中转站没实测，加好后点“测试” |
| [SECURITY_DESIGN.md](SECURITY_DESIGN.md) | 全项目安全检查和聊天加密（SEC-1–20：传输加固、分级加密存储、查看留痕、删 OpenIM） | **已落实** | #285、#287、#288、#304、#307、#308 |  |

## 十四、审查记录

全仓库审查的核对和修复记录。从 2026-12-18 起每次审查都登记在审查台账 [reviews/](reviews/README.md)（总表、每次一页总结）；条目原文和回执仍在项目文件 `code-review/` 里，没放进仓库。

| 文档 | 讲什么 | 状态 | 落实的 PR | 要注意 |
|---|---|---|---|---|
| [CODE_REVIEW_FIX_PLAN.md](CODE_REVIEW_FIX_PLAN.md) | codex 第一次全仓库审查（基线 bd3a6ed，31 项）的核对和修复方案 | **历史记录** | #159、#161、#162 | 后来改过：文中提到 OpenIM 的地方已过时：OpenIM 在 2026-12-05 删掉了，聊天都走本系统自己的接口（[SECURITY_DESIGN.md](SECURITY_DESIGN.md) SEC-12，PR #307）<br>还没做：员工独立聊天身份另出方案，还没做 |
| [SECURITY_REVIEW_NEW_MODULES.md](SECURITY_REVIEW_NEW_MODULES.md) | 新模块安全专项审查（安全方案第 0 批） | **历史记录** | #287、#288 |  |
| [CODE_REVIEW_DESIGN.md](CODE_REVIEW_DESIGN.md) | 以后怎么做代码审查：审查台账（每次审了哪个提交、哪些代码、总结）、按“PR × 文件”算哪些没审过、发起时选“只审新增”或“全局重审”、分块和档位、工具 `tools/reviewscope` | **已落实** | 方案 #507、实现 #508 | 台账在 [reviews/](reviews/README.md)：总表、R1–R11 每次一页总结、覆盖清单、已定的事 [KNOWN.md](reviews/KNOWN.md)、审查和核实简报；`make review-status` 看还有多少没审。实现时改的细节见方案第 15 节；第一次“只审新增”是 R11（2026-12-22），分块规则加到 71 块，见方案第 16 节 |

## 没有单独方案文档的改动

下面这些是按 brian 给的效果图或一句话要求直接改的，没有写方案文档，要查做法看 PR。

| 内容 | PR |
|---|---|
| 顾客端页面外观和细节 | 点餐页 #36、#56、#57、#68、#76、#87；订单 #47、#88、#93；我的 #48、#52、#55、#67、#69、#74、#245；结算页 #89；收货地址列表 #90；新增地址表单 #46 |
| 商家后台外观 | 商品管理页改版 #127；后台各页统一样式 #128、#129；左侧菜单分组 #134 |
| 商家订单详情弹窗 | 进度条、顾客和配送卡片、商品像小票、金额卡、手机铺满整屏 #517（效果图 docs/mockups/order-detail-screens/，原型 order-detail-prototype/）；取消订单、拒单、结束订单、售后的原因弹窗（常用原因点一下就填，替代浏览器自带的输入框，配送调度的“结束订单”也用它）#527；弹窗加宽到 1040、“顾客和配送”下面一条横贯窗口的分割线、商品区块加边框、商品和金额两张卡片加阴影 #529；商品名前显示商品代码（取商品现在的代码）、商品名只按后台语言显示一个、分割线改成 70% 宽居中 #549；“改资料”“改动记录”从“顾客和配送”标题右边挪到各张卡片右上角，见 [ORDER_EDIT_POPUP_DESIGN.md](ORDER_EDIT_POPUP_DESIGN.md) #552 |
| 商家后台客户消息页 | 三栏合一块、筛选一行标签、头像按顾客固定颜色（没名字写尾号后两位）、标题栏一行（拉黑举报收进“⋯”）、进行中订单钉在标题下、聊天米色底、右栏分块、没选顾客时显示未读/待处理/助手接待三个数字、手机聊天铺满整屏 #546（效果图 docs/mockups/customer-messages-screens/，原型 customer-messages-prototype/）；共用样式 web/src/views/chat/deskpage.css 的 dk-*，客户群、骑手会话页照着用 |
| 商家后台客户群、骑手会话页 | 照客户消息页的效果图和共用 dk-* 样式改：三栏一块、标签带数字、标题栏一行（客户群公告和全员禁言收进“⋯”）、米色聊天区、右栏卡片加数字；没选时显示三个数字（客户群：未读 / @我 / 有举报，电脑版不再自动打开第一个群；骑手会话：进行中 / 未接通话 / 已关闭）；骑手会话订单钉在标题下 #548（截图在项目文件 customer-messages/groups-rider/） |
| 商家后台消息助手页 | 设置分块、接待方式三张卡片、三个开关收进“更多设置”、右栏“本月”和顾客看到的样子、底部固定保存栏（有改动提示）；知识库动态卡片、问答操作在每条右上角；周报直接答完柱状图、本周六个数字格、以前的周折叠；试一试右栏点店铺问答的问题 #547。平台后台 /admin/assistant 没改 |
| 商品详情写法统一 | 规格、加料、口味、备注在各处都照外卖下单表格写：每组一行蓝色小标签，规格口味用“、”连，加料一行一样写“×份数 · 价钱”，备注最后（订单详情弹窗、后厨屏、烹饪进度、员工工作台、小票、复制订单图片、堂食下单（含选规格弹框顶部），顾客购物车、结算、订单详情、扫码点餐、加单确认；共用 web/src/itemRows.ts + views/ItemRows.vue）#519 |
| 会员 | 会员管理页 #83；会员多地址 #85 |
| 商家全部订单列表 | 下单时间放第一列、精确到秒 #531；分两行，时间在上、日期在下 #535；状态列加宽到 220（brian 看过“只显示一个状态”的效果图后选保留原来的标签）#538 |
| 商品营销 | 每单限购、每日限购、第二件半价 #169；买赠 #174（金额规则在 PRICING_CHECK.md） |
| 加料模板 | #119、#124（已被选项模板取代） |
| 宣传物料和图片 | 点餐页宣传物料区 #45；图片上传裁剪 #49 |
| 货币和地区 | 店铺国家地区、地址搜索限定国家 #44；货币跟随店铺国家 #63；登录区号 #132 |
| 平台客服 | #58（当时走 OpenIM，后来搬到本系统，见 IM_UX_DESIGN.md） |
| 电脑版消息小窗 | #444 |
| 广场电脑版去掉左栏 | #445（效果图 docs/mockups/plaza-simple-screens/） |
| 集运店铺页先估价 | #447 |
| 代客单挂到同号码顾客 | #480（外卖下单页号码已注册时提示） |
| 长译文和字号 | #79、#80 |
| CI 提速 | #360、#362–#364（只改 docs/ 和 .md 的 PR 跳过后端和 e2e） |

## 维护规矩

1. **新方案**：写在 `docs/<主题>_DESIGN.md`，效果图放 `docs/mockups/<主题>-screens/`、原型放 `docs/mockups/<主题>-prototype/`（原型引用 `web/` 的样式要写 `../../../web/...`）；同一个 PR 在本目录对应分组加一行，状态写“只有方案”。
2. **方案落实**：每批合并时把本目录这一行的状态和 PR 更新；全部落实后，文档顶部状态格写“已落实”和 PR。实现和方案不一样的地方写进方案的“实现记录”一节。
3. **推翻旧决定**：在旧文档顶部状态格的“后来改过”加一条，指向新方案或 PR；本目录那一行的“要注意”同步加。不要只改新文档。
4. **整份被换掉**：旧文档状态改成“已废弃”，写明被哪份取代，挪进 `docs/archive/`，代码注释和其他文档里指向它的路径一起改。
5. **铁规则文档**（PRICING_CHECK.md、BALANCE_CHECK.md）只按 AGENTS.md 的规矩改，不在这里整理。
