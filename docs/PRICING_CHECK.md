# 金额计算验算方法

版本 v1.0 · 2026-11-25 · brian 定的铁规则：**凡是新增或改动涉及商品价格、订单金额的功能，都必须按本文验算，验算全部通过才能合并。**

金额架构本身见 [PRICING_REVIEW.md](PRICING_REVIEW.md)（第 5 节目标架构、第 9 节实施记录）。本文只讲“怎么证明没算错”。

---

## 0. 什么时候必须验算

改动只要碰到下面任何一项，就要走完第 5 节的流程：

- 菜品价格、规格加价、加料（topping）、套餐、会员价、时段价
- 活动：满减、折扣、免配送费、指定菜品打折、第二份优惠，以及以后新加的任何活动类型
- 优惠券：店铺券、平台券、配送费券、复购券
- 结账优惠：打折、抹零、改实收
- 服务费、包装费、配送费、税（含税 / 不含税）
- 改单：加单、退菜（顾客原因 / 店铺原因）、按菜退款、换桌、堂食加菜和结账
- 对账、账单、金额流水、退款记录、币种
- `internal/pricing/`、`internal/app/money.go`、`rules.go`、`promos.go`、`coupons.go`、`checkout.go`、`addon.go`、`voids.go`、`dinein.go`、`quote.go`、`order.go`、`members.go`（代客下单）、`reconcile.go`、`bills.go`、`gifts.go`（买赠），以及 `web/src/dishPromo.ts`
- 任何直接改 `orders` 金额列、`order_items` 分摊列、`order_discounts`、`order_refunds`、`order_money_events` 的迁移或 SQL

拿不准算不算，就当算。

---

## 1. 一键运行

```bash
# 需要本地 PostgreSQL；空库即可，测试会自己建表
export TEST_DATABASE_URL='postgres://USER:PASS@localhost:5432/waimai_test?sslmode=disable'
make pricing-check
```

它跑三样东西：

| 部分 | 文件 | 查什么 |
|---|---|---|
| 计价引擎 | `internal/pricing/check.go`、`check_test.go` | 第 4 节手算样例逐分相等；5 万组随机订单全部满足第 2.1 节；第 3 节的“换个写法结果不变”；验算器自己能抓出故意改错的金额 |
| 真库上的订单 | `internal/app/money_check.go`、`pricecheck_chain_test.go`、`zz_pricecheck_test.go`（以及已有的 `pricing_fix_test.go`、`zz_ledger_test.go`） | app 包所有测试建出来的每一张订单（下单、代客下单、堂食、加单、退菜、退款、结账优惠、券、菜品活动）都满足第 2.2 节，并且**重放**结果和库里存的一分不差；一张订单从下单到全部退款每一步都验 |
| 前端预估 | `web/tests/dishpromo.test.mjs` | 购物车用的 `web/src/dishPromo.ts` 和后端算法给出一样的数 |

CI（`.github/workflows/ci.yml` 的 backend）每个 PR 都会跑 `go test ./...`，上面的 Go 部分都在里面，失败就不能合并。

查线上或本地真实数据（只读，不改任何数据）：

```bash
DATABASE_URL='postgres://...' make pricing-check-db          # 最近 30 天的订单
DATABASE_URL='postgres://...' make pricing-check-db DAYS=0   # 全部订单
```

有问题的订单会逐条列出违反的规则编号（如 `R2`、`D4`），退出码为 1。上线新版本前后各跑一次，结果应该都是 `0 broken`。

河马平台月结（codex 第二次审查 H4）：`go run ./cmd/pricecheck -settlement-audit`（同样要 `DATABASE_URL`，只读）列出把外卖平台自己出的优惠算进去的旧月结，每张写明金额、应为多少、多算多少，已付的要手动更正。

---

## 2. 不变式（必须永远成立的规则）

金额全部是整数，单位是该币种的 1/100（36800 = 368.00）；比例是基点（1200 = 12%）；每个金额只在算出来的那一步四舍五入一次（`MulDivRound`）。

### 2.1 计价引擎（`pricing.Check`，编号 C）

| 编号 | 规则 |
|---|---|
| C1 | 每道菜的结果就是输入的那道菜；优惠 0 ≤ 优惠 ≤ 原价，净额 = 原价 − 优惠，服务费、税不为负 |
| C2 | 小计 = 各道菜原价之和 |
| C3 | 每条优惠减的钱等于它自己的规则在“这一步还剩下的钱”上算出来的数：固定金额封顶到剩余；比例 = 剩余 × 比例（有封顶就封顶）；结账打折 = 剩余 − 剩余 × 还收的比例；免配送费 = 剩余配送费。阶段顺序固定：单品 → 整单 → 结账打折 → 配送费 → 服务费/税 → 平台出资 → 抹零/改实收，和传入顺序无关 |
| C4 | 每条菜品上的优惠分摊到它覆盖的菜：分摊之和 = 它减的钱；只分给它覆盖的菜（指定菜品活动不会落到别的菜上）；每份 ≤ 那道菜还剩的钱；每份和精确比例相差不到 1 分（最大余数法；比较时用大整数，越南盾这类数字大的币种、金额很大的单也不会溢出，2026-12-01 审查 J22）；每道菜的优惠 = 各条优惠分给它的之和 |
| C5 | 订单的菜品优惠 = 单品 + 整单各条之和；结账打折、配送费优惠、平台出资、抹零同理；各道菜优惠之和 = 菜品优惠 + 结账打折；配送费优惠 ≤ 配送费 |
| C6 | 服务费 = 各道菜净额之和 × 服务费率（折后收服务费）；各道菜服务费之和 = 服务费 |
| C7 | 税 = (菜品净额 + 包装费 + 服务费) × 税率，含税时 × 税率 /(1 + 税率)；**配送费不计税**；各道菜的税之和 ≤ 税（差额是包装费那一份），没有包装费时相等 |
| C8 | 应付 = 小计 + 包装费 + 配送费 + 服务费 − 菜品优惠 − 结账打折 − 配送费优惠（+ 税，不含税时）− 平台出资 − 抹零；平台出资不超过平台出资前的应付；应付 ≥ 0 |
| C9 | 改实收时，应付就是输入的那个数 |
| C10 | 平台出资和抹零/改实收**每一条**都按自己的规则、在轮到它时“还剩的应付”上算，不只是加起来对：平台出资 = 它的金额，封顶到还剩的应付；抹零 = 它的金额；改实收 = 还剩的应付 − 输入的数。2026-12-01 审查 J22 加：之前只验了合计，两条平台出资一多一少能互相抵掉 |

### 2.2 库里的订单（`App.CheckOrderMoney`，编号 D 和 R）

| 编号 | 规则 |
|---|---|
| D1 | 订单上任何金额、任何优惠明细行都不为负 |
| D2 | 应付 = 小计 + 包装费 + 配送费 + 服务费 − 总优惠 − 结账打折 − 抹零（+ 税，不含税时） |
| D3 | 店铺出资 + 平台出资 = 总优惠 |
| D4 | 优惠明细（`order_discounts`）之和 = 总优惠（活动、菜品活动、每张券各一行） |
| D5 | 退掉的菜不再分摊任何优惠、服务费、税 |
| D6 | 金额流水（`order_money_events`）的应收变化之和 = 现在的应付（流水只追加，改或删会被数据库拒绝） |
| D7 | 退款之和 ≤ 应付（逐单检查）；把菜全部退完、每次都按建议金额退时正好等于应付，不多不少一分：最后一道菜的建议金额是“还没退的全部”，包括包装费、它的税和配送费（样例 S11；`TestPricingCheckChain`、`TestRefundLastDishTakesFees` 验） |
| D7a | **分次退 = 一次退**：按菜退款的建议金额 = “去掉之前退过的菜的单” − “再去掉这次的菜的单”（都按第 2.1 节重新算），所以同样几道菜分几次退、和一次退，累计一样多（样例 S12、S13；`TestRefundSplitSamples_S12_S13`、`TestRefundSplitEqualsOnce` 验）。2026-11-28 之前每次都拿整张原单来减，带菜品活动会多退、带满减（顾客原因）会少退；老订单用 `pricecheck -refund-audit` 列出来看，不自动更正 |
| D7b | **只退收到的**：可退的上限 = 实收 − 已退。实收 = 已付的单是应付；没付清的单（骑手少收或没收）是 店铺余额/储值付的 + 骑手收到的现金，不超过应付（样例 S14；`TestRefundOnlyWhatWasReceived` 验）。现金和余额各退多少的比例也按实收算 |
| D7c | **订单记住下单时的活动条款**：满减、折扣、免配送费这类整单活动，优惠行（`order_discounts.rule`）存下单时的种类、门槛、面额、封顶；之后退菜、退款、加菜重新算时用存下来的条款，不读活动现在的设置。店铺改了活动、结束了活动，旧单不受影响。按菜退款（顾客已收到或已结账）只算订单自己的活动，不换到别的活动，堂食也一样（样例 S15；`TestPricingSampleS15_OrderKeepsItsPromotion`、`TestDineRefundStaysWithItsPromotion`）。**送达前顾客原因退菜重新挑活动时，同一个活动也只用存下来的条款**，商家后来改的门槛、面额不算；能换的只有别的活动（2026-12-01 brian 定，审查 D1；样例 S31，`TestPricingSampleS31_SamePromotionKeepsItsTerms`）。2026-11-28 之前的订单没存条款，仍按活动现在的设置算 |
| D8 | 各道菜服务费之和 = 服务费；各道菜税之和 ≤ 税，没有包装费时相等 |
| D9 | 各道菜优惠之和 = 各条优惠明细的分摊之和 + 结账打折 |
| D10 | 平台单（`order_type='platform'`）：服务费、配送费、结账打折、抹零都是 0；优惠明细只有 `platform_merchant_promo`（商家在平台上的活动，店铺出资）和 `platform_promo`（平台出资，税后）两种，不带本店的活动和券（docs/ORDER_TYPES_DESIGN.md 9.1） |
| D11 | 平台单：只有一条佣金（`order_platform_fees`）；佣金的基数 = 菜品小计 − 店铺出资优惠（或按原价时 = 菜品小计）；没手改时佣金 = 基数 × 佣金比例四舍五入到分（`pricing.Commission`）；预计到账 = 应付 + 平台出资 − 佣金 − 其他扣费 ≥ 0，改佣金、加扣费和**每次重新算钱（退菜、加单）**都查，退菜会让它变负时拒绝，先把佣金或扣费改对（`saveMoney` 里的 `checkPayout`；`TestPlatformVoidKeepsPayout`）。佣金不进订单金额 |
| D12 | 网店单（`order_type='web'`，顾客在店铺专属页面下的单）没有平台出资的优惠行，平台出资 = 0：平台券只限商城单（docs/ORDER_TYPES_DESIGN.md 9.4）。服务订单、集运单也一样：店铺页预约的服务订单、顾客自己申请的集运单都是网店单，结账、付款选券时不列平台券，点名也不用（2026-12-08，docs/PARCEL_DESIGN.md 第 21.2 节） |
| D13 | 订单的每条活动明细（活动、菜品活动）对应的活动在下单时适用于订单的品牌（`order_discounts.brand_ids` 快照含订单品牌；没有快照的老行不验）；每张店铺券的发券品牌 = 订单的品牌；平台券、平台单的两种平台优惠不受这条限制（docs/MULTI_BRAND_DESIGN.md 11.2） |
| D14 | 平台单的“品牌 + 平台”在 `branch_platforms`（按品牌）里有这家店；佣金行是这个平台的，比例是下单时这个品牌在这个平台的比例（或手改的，快照在 `order_platform_fees.rate_bp`）（docs/MULTI_BRAND_DESIGN.md 11.2） |
| R | 对账、账单按品牌（docs/MULTI_BRAND_DESIGN.md 11.2、第 12 节）：每个品牌单看的单数、收款合计、退款、平台应收、佣金、预计到账相加 = “全部品牌”合并视图；把所有品牌一个个点名合起来 = 门店（不分品牌）的结果；合并视图里“营业额按品牌”一块相加 = 合计；账单汇总（完成单数、菜品原价、商家/平台优惠、实付、收入、退款）同理。钱箱（现金清点、骑手交回）只在门店视图里出现。检查：`App.CheckBrandViews`，`pricecheck` 对每个多品牌门店最近 31 天跑一遍 |
| D15 | 代客单（`order_type='staff'`）的会员和订单是同一个品牌；单号 = 品牌代码 + 本品牌 6 位会员号（同日再下加 `-2`）（docs/MULTI_BRAND_DESIGN.md 11.2） |
| R1 | **重放**：只用订单自己存的东西（下单时的税率/服务费率/包装费/配送费快照、还在的菜、菜品活动的规则快照、活动和每张券当时减的钱、结账打折比例、抹零）重新交给引擎算一遍，结果满足 2.1 节全部规则 |
| R2 | 重放出来的小计、服务费、税、总优惠、店铺/平台出资、结账打折、抹零、应付和库里存的**一分不差** |
| R3 | 重放出来每道菜的优惠、服务费、税分摊和 `order_items` 里存的一分不差 |
| D16 | **赠品是 0 元的行**（买赠，`internal/app/gifts.go`）：赠品行（`order_items.is_gift`）的单价、小计、分摊到的优惠、服务费、税全是 0，所以不进小计、不计入任何满减或券的门槛、不分摊优惠；订单上还在的赠品数量 ≤ 赚到它的那一行（`gift_for`）还在的数量 × 每件送几件（`gift_per`），那一行退掉多少，赠品跟着退多少；平台单没有赠品行。退赠品行不重新算钱（抹零也不动）；按商品退款不能退赠品，买的商品全部退完就算整单退完（连包装费、配送费一起退，同 D7）。样例 S20；`TestPricingSampleS20_BuyOneGetAnother`、`TestGiftRules`、`TestGiftDineIn`、`TestGiftStaffOrder` |

### 2.2a 收款（编号 P；`prepaidDue`、`RiderDeliverPaid`、`handoff`、`SettleShort`、对账）

| 编号 | 规则 |
|---|---|
| P1 | **预付单加菜，只收差额**：代客下单时记了“已付款”的外卖、自取单，取餐（骑手取走、顾客取走）前加了菜、应付变多时，订单回到“未付”，已经付的那笔留着；还要收的 = 应付 − 余额付的 − 已预付的。外卖由骑手送达时收，自取在取餐时收，都是现金。把加的菜退掉、应付回到已付的数，订单又是已付。收齐后：订单的付款方式不变，现金那份记在 `orders.topup_cash`；对账里原付款方式那一行 = 应付 − 余额付的 − 现金那份，现金那份进“现金”行（样例 S16） |
| P2 | **骑手少收的单要有人说了算**：骑手收的不够，订单留在“未付”，核款页显示“少收多少”。店员（有核款权限）选“补收了”：差额记 `orders.late_cash`，算店里收的现金；或“差额不收了”（必须写原因）：差额记 `orders.short_waived`，不算营业额。两种之后订单都是已付，按确认那天进对账。可退的上限仍是实收：不收的那部分不能退（样例 S17）。逐单检查：这三个数只有已付的单才有，各自不超过要收的钱，补收和不收不同时有，退款 ≤ 应付 − 不收的 |
| P3 | **现金按钱动的那天算**：骑手收的现金按收的那天算，不管订单付没付清；骑手交回的现金按店员核款（交回）的那天（班次）进钱箱，不管是哪天收的，“未交回”是这段时间收的、到这段时间结束还没交回或没核款的，回头再看收钱那天，数字不会因为后来交回而变（样例 S36，审查复查 M02，brian 2026-12-01 定）；退款的现金按退的那天算，先退进余额、后来改成现金的那部分按改的那天算（样例 S17、S18）。钱箱应有 = 店里收的现金 + 骑手已交回 − 现金退款 + 储值收的现金 − 退储值的现金 + 现金多收 − 现金退多收（P6）。店里收的现金里，每张单的差额只算一次：预付单的差额记在 `topup_cash`，单子后来改成“现金”付的，它自己那份是 应付 − 余额付的 − 现金那份（样例 S25） |
| P4 | **余额只付还没付的那部分**（`useCredit`、`settleTenders`、`returnOverpaid`）：外卖、自取单用店铺余额付款时，最多付 应付 − 已用余额付的 − 已预付的；余额付清差额后订单马上是已付，送达或取走时不再收钱，付款方式和预付的那笔不变。加的菜又退掉、订单变小时，先保留预付的那笔，多出来的余额退回。骑手已经在门口收过钱（有核款记录）的单不能再用余额，差的钱在核款页处理（`CREDIT_AT_DOOR`）。逐单检查：用了余额的外卖、自取单，余额付的 + 其他方式收到的（`amount_received`）≤ 应付（堂食和服务订单的 `amount_received` 是顾客递过来的钱、含找零，不查）。老代码多扣的余额，在取餐或送达时自动退回（样例 S23，BALANCE_CHECK.md B-S11） |
| P5 | **记“店铺余额”付款的单，余额付了全部**：`pay_type = 'credit'` 的单 credit_paid + 次卡付的（`pack_paid`，BK6）= 应付。只用余额补了差额的预付单保留原来的付款方式（样例 S23 的 E）；服务订单全部由次卡（或次卡加余额）付清的，也记成 `credit`（样例 S46 的第 2–4 次） |
| P6 | **预付单多收的钱要退给顾客**（`overpaid.go`，codex 第二次审查 N3，brian 2026-11-29 定）：代客下单记了已付的外卖、自取单（`payment_method = 'prepaid'`，不含平台单、堂食），多收 = 预付的（`amount_received`）+ 余额付的 − 应付；取消或拒单的单应付算 0，预付的全部是多收。余额那份在订单变小或取消时自己退回（P4），所以多收的都是预付的钱。订单页和核款页显示“多收多少、要退给顾客”，顾客取走或送达（或取消、拒单）后店员按原付款方式退，点“已退给顾客”记在 `order_overpaid_refunds`（只追加，可分几次，合计不超过多收的）；之前还可能加单，不能记。对账：营业额仍按应付算，取消、拒单的预付单不算营业额（和平台单一样）；多收和已退另列，不算营业额；现金多收、现金退多收进钱箱（P3）。多收的钱不是按商品退款：`order_refunds`、按商品退款的上限（仍按应付）和账单都不变。逐单检查：已退 ≤ 多收（样例 S27、S28） |
| P7 | **员工的钱按动的那一刻进钱箱**（员工申请第三批上，docs/STAFF_REQUEST_DESIGN.md 第 7.4、16.3 节）：从钱箱付给员工的现金（借钱、报销款）按付款那一刻的日子和班次减钱箱应有，员工交回钱箱的现金按交回那一刻加；员工点“没收到”、付款的人撤销的那笔现金按撤销那一刻回到钱箱（原来那天不变）。转账和店主自己掏钱付的不进钱箱，只在对账“员工往来”里列出来。钱箱应有 = P3 的各项 − 付给员工（`staff_out` = 钱箱付出 − 撤销回来的）+ 员工交回（`staff_in`）。员工的钱不是营业额、不是退款，订单金额一分不动；只在整店对账里有（品牌对账不显示钱箱，规则 R 不受影响）。读的是付款记录表 `staff_money_moves`，和账本 `store_staff_cash` 由 BALANCE_CHECK.md W29 对上；各班 + 班次外 = 全天（SH2）照样成立（样例 S61） |

### 2.3 店铺余额和储值（`checkOrderCredit` 逐单 + `App.CheckWallet` 全账本，编号 W；docs/REFUND_BALANCE_DESIGN.md 第 11 节、docs/STORED_VALUE_DESIGN.md 第 11 节）

> **余额的完整验算方法（怎么记账、W1–W20 全部规则、记账手算样例 B-S1 到 B-S11、改动流程）在 [BALANCE_CHECK.md](BALANCE_CHECK.md)。** 涉及余额的改动除了本文，还要按 BALANCE_CHECK.md 第 6 节走一遍、跑 `make balance-check`。下表是和订单金额直接相关的部分；W16–W20（退款余额那份冲回消费、平台余额、哈希链、日终关账、幂等）见 BALANCE_CHECK.md 第 3 节。

店铺余额是一种**付款方式**，不是优惠：计价引擎不变，订单的应付照旧，`orders.credit_paid` 记用余额付了多少，还要收的 = 应付 − credit_paid。记账是复式的（`wallet_accounts`、`wallet_journals`、`wallet_postings`）。

| 编号 | 规则 |
|---|---|
| W1 | 每张凭证至少两行、借贷相加 = 0，全部是同一门店（平台凭证全部是平台账户）、同一币种，每行的账户种类是规则表允许的；每家门店每种币种所有账户余额相加 = 0（顾客余额合计 = 店铺那边的负数） |
| W2 | 每个账户的余额 = 它所有明细相加 = 最后一行明细记下的余额；顾客余额不会小于 0（数据库 CHECK 也拦） |
| W3 | 一张单动到的余额只能是本店、本币种的 |
| W4 | 0 ≤ 用余额付的 ≤ 应付；取消、拒单后用余额付的 = 0（已退回）；账本上这张单扣掉的余额（扣减 − 退回）= 订单记的 credit_paid |
| W5 | 各种退款之和 ≤ 应付（和 D7 一起） |
| W6 | 退款里“现金那份”之和 ≤ 现金实付（应付 − credit_paid），真正退出去的钱（退款 − 存入余额）也 ≤ 现金实付；用余额付的那份一定回到余额 |
| W7 | 退款记录写着存入余额多少，账本上这张单的退款凭证（减去撤回）就是多少，一分不差 |

| W8 | 每张充值单和账本一一对应：已付款的充值单记进储值本金 = 实收、赠送 = 档位快照；待付款、已取消的不在账上；撤销的充值单净额为 0 |
| W9 | 订单金额变小时退回的余额按这张单用掉的比例拆成退款余额、本金、赠送三份（前两份向下取整，零头算赠送，每份不超过用掉的）；每次储值消费：赠送那份 = ⌊x × 赠送余额 ÷ (本金余额 + 赠送余额)⌋（扣之前的余额），本金那份 = x − 赠送那份；先用退款余额，再用储值 |
| W10 | 每张单：0 ≤ 储值本金付的 + 储值赠送付的 ≤ credit_paid ≤ 应付（credit_paid 是所有余额合计付的）；取消、拒单后都 = 0 |
| W11 | 订单的 `stored_principal_paid`、`stored_bonus_paid` = 账本上这张单从本金、赠送扣掉的（扣减 − 退回），分开相等 |
| W12 | 退款按累计目标拆成现金、退款余额、本金、赠送四份，前三份向下取整、零头落在赠送；每份累计 ≤ 原来付的，全部退完各自正好退回 |
| W13 | 储值付的那份只回储值（本金回本金、赠送回赠送），退款记录写的两份 = 账本上的退款凭证 |
| W14 | 退储值：顾客原因退现金 = max(0, 剩余本金 − 已用赠送)，门店原因 = 剩余本金；扣回的 = 剩余本金 − 退的现金；剩余赠送作废；之后本金、赠送都 = 0；账本上退的钱、扣回、作废赠送分别记在 `store_cashout`、`store_clawback`、`store_bonus_void`，和退储值记录一致 |
| W15 | 每家门店每种币种：顾客的退款余额、本金、赠送合计 = 店铺那边（退款、储值充值、赠送、储值销售）的负数；对账钱箱里的储值现金 = 现金充值 − 撤销 − 退储值现金 |

储值（“充值送”，docs/STORED_VALUE_DESIGN.md）和店铺余额一样是**付款方式**：计价引擎不变，订单的应付照旧，储值付的是 credit_paid 的一部分。W10–W13 进 `CheckOrderMoney`；W8、W14、W15 由 `CheckWallet` 验。

W4–W7 进 `CheckOrderMoney`（每个 `checked` 都验）；W1、W2 等全账本规则由 `CheckWallet` 验，`make pricing-check`（`cmd/pricecheck`）跑一次，线上后台任务每小时查新记的账、每天查全部，结果在平台后台“余额账本”页，有问题推送告警（BALANCE_CHECK.md 第 5 节）。凭证和明细只能追加，改或删会被数据库拒绝；账户余额只能由记账函数 `wallet_post_journal` 改。

R 这一组是最重要的：任何一条改金额的路径如果绕开了 `loadMoney → choosePromo → priceMoney → saveMoney`，或者读了门店/活动“现在”的值，或者手写了一个金额，存进去的数就会和重放对不上。

被拒单、取消的订单只验 D1、D6、D7；没有任何菜品行的订单（`make seed` 写的演示销量）不做重放。

---

### 2.2b 班次报表（编号 SH；`App.ShiftDay`、`App.ShiftRange`，docs/SHIFT_DESIGN.md 第 5、6 节）

| 编号 | 规则 |
|---|---|
| SH1 | **不另算钱**：班次报表的收款、退款、钱箱、储值各块，就是对账页的查询（`App.reconcile`），只是把“门店的哪几天”换成“哪个班次日的哪个班”（`reconWin`）。时间归哪个班由数据库函数 `work_shift_at` 说了算，每个时刻只属于一个班次日里的一个班或“班次外” |
| SH2 | **各班相加 = 全天**：一个班次日里，各班加上“班次外”的订单数、销售额、优惠、每种付款方式的收款、退款、净收款、钱箱应有、储值充值，相加都等于全天那一列（`shiftsAddUp` 验） |
| SH3 | **和对账页对得上**：班次从 00:00 开始时班次日就是自然日，全天那一列和对账页同一天的收款合计、每种付款方式、钱箱、退款、储值、让利一分不差（`TestShiftReportMatchesReconciliation`、`TestBalanceSampleShiftReport` 验）；班次不从 00:00 开始时，连着的几个班次日和同一段时间的几个自然日是同一笔钱（样例 S22） |
| SH4 | **销售按下单时间，收款按收到钱的时间**：销售额 = 这个班下的单（订单上记的班次，取消和拒单不算）的应付之和；收款按付款时间归班。所以同一个班的销售额和收款合计可以不一样 |
| SH5 | **交班点钞不算钱**：每个班点钞记下的“应有”就是 SH1 那个班的钱箱应有现金（同一个查询，保存时重新取），点钞只是一条记录，不改订单和任何金额；对账页“当天各班点钞合计”是这些记录相加（`TestShiftStaffAndCount` 验：早班 82.45 + 中班 167.45 = 249.90，点钞前后报表各数不变） |

### 2.2c 订单种类（编号 K；docs/ORDER_KIND_DESIGN.md 第 11 节）

订单分商品订单（`orders.kind = 'goods'`）和服务订单（`'service'`）。**计价引擎不加阶段**，只是按种类挑活动、券、费用；算钱仍只走 `loadMoney → choosePromo → priceMoney → saveMoney` 和 `pricing.Price`。

| 编号 | 规则 |
|---|---|
| K1 | **种类定死**：订单建好以后种类不变（数据库触发器 `orders_kind_fixed` 拒绝改）。现有的单都是商品订单。服务订单（服务第一批）可以有服务行、系统行和商品行，商品行不进后厨、不收包装费，钱跟着服务订单的规矩 |
| K2 | **活动按种类**：`promotions.scope` 有 `delivery`（配送、自取的商品订单）、`dine_in`（堂食）、`service`（服务活动，只给服务订单）三套，互不串；挑哪套由 `promoScope(service_type)` 定（`visit`、`home` 是服务订单）。商品营销（指定商品打折、第二件半价、买赠、限购）也按这三套。服务活动可以是**免上门费**（就是免配送费，只对上门单 `home` 起作用，到店的单没有上门费、这条活动不参加挑选，服务第四批 G7）；“每人限几次”可以用（服务订单知道顾客）。服务订单里的商品行进服务活动的门槛（样例 S37 (b)） |
| K3 | **券按种类**：券批次和顾客手里的券都有 `order_kinds`（商品订单 / 服务订单 / 都可以，默认商品订单）；顾客的券在领到时抄下批次当时写的（触发器 `customer_coupons_kinds`），批次以后改了不影响已经领的。结账只列这张单能用的券（`pickCoupons` 按 `orderKindOf(service)` 过滤）。免配送费券只给商品订单；复购券只给商品订单（CHECK `coupon_batches_repurchase_goods`） |
| K4 | **费用按种类**：服务订单不收包装费；配送费只用在上门服务（上门费）；服务费按门店“服务订单收服务费”开关（默认关，服务第一批加）；税按门店设置，两种订单一样。都在建单时存进订单（只读自己的快照）。活动试算选“服务订单”时已经按这条算（不收包装费、服务费） |
| K5 | **约时的价钱就是快照，到店取低**：服务订单约好时，订单行存下单价、规格（时长档、加项）、级别差价、点钟费、房费，另记一份约时单价 `order_items.booked_unit`（这就是报价）；**到店核价**（`ArriveService`）时每个约好的行在“约时单价”和“现价”（`priceLines` 现算，级别差价、点钟费按现在的设置）里取**低的**，只会往下改；到店后加的按现价。改约（不管谁改的）不改快照。之后改单只读订单自己的快照（样例 S41、S44） |
| K6 | **活动按服务那天**：服务订单的 `Opened` 是预约开始时间，约时的预计金额按这一天挑服务活动（`bookPolicy`）；到店核价、加项目、结账时在“已有的活动（按存下的条款）”和“这一天能用的服务活动”里取更省的（`svcPolicy`，和加单“满减只升不降”一样）；**顾客自己改约**清掉旧活动、按新时间重选（`bookPolicy` + 清活动）；**店里改约、店里换人换房**留旧活动（`storeMovePolicy`）。活动的“每人限几次”和总量在**结账时**才占（`claimPromotionAs(held)`：约时选上、后来店里停了的活动，结账仍按存下的条款给，名额和每人限几次照样查；名额被别的单用完了就去掉活动重算、请前台确认新金额）；券只在结账时选、结账时核销（样例 S44） |
| K7 | **取消和爽约不算钱**：取消、爽约的服务订单 `acceptance_status = 'cancelled'`（约束 `orders_service_shape` 定死：取消、爽约 ⇔ 已取消），所以营业额、对账、账单、会员消费、客户群和卡片的统计都不算它；金额留着当时的预计不动（D2 等对已取消的单不查）；没占活动名额、没核销券；班次只在结账时给（触发器 `orders_work_shift`）。店里撤销爽约回到“已约”，又是正常的单（`TestCancelledBookingIsNoSale`） |

### 2.2d 选项模板（编号 T；docs/OPTION_TEMPLATE_DESIGN.md 第 6 节）

加料、口味、规格、备注合成商家自己起名的“选项模板”（`option_templates`、`option_template_items`）。**计价引擎不加阶段**：会加钱的模板就是商品的规格组，不加钱的只是标签。

| 编号 | 规则 |
|---|---|
| T1 | **会加钱的模板选项就是商品规格**：模板“会加钱”（`priced`）时，套用到的每个商品上都有一个跟着它的规格组（`option_groups.template_id`、`options.template_item_id`，`syncItemTemplates` 原地同步，id 不变），订单进 `order_items.options`，按现有规格规则加价。模板允许“一样选几份”（`allow_qty`）时同一选项可以选多次，按“加价 × 份数”（现有） |
| T2 | **不加钱的就是 0 元**：不加钱的模板，选项价钱由数据库触发器 `option_template_items_free` 约束为 0；选中的进 `order_items.note_tags`（带模板标题快照），不进金额、不进活动门槛。整单备注（`purpose = 'order_note'`，按经营方式开：外卖、自取、堂食扫码、代客下单、预约）不能设必选、不能加钱，选中的进 `orders.note_tags`，同样不进金额（同一单选不选备注，金额逐项一样） |
| T3 | **单个商品改价**：商品上某个会加钱的模板选项可以单独改价钱或不卖（`menu_item_option_overrides`，价钱写在这个商品自己的规格项 `options.price_delta`，标 `price_custom`）；模板以后再改价不覆盖它，“恢复跟模板”才跟回；隐藏后剩下的选项不能少于必选数（`TEMPLATE_TOO_FEW`）。默认选中（`preset`）只是页面先勾上，不改价钱；“加几分钟”（`extra_min`）只排时间，不进金额（样例 S39） |
| T4 | **改模板只影响以后**：改价、删选项、停用、改标题只影响以后的购物车；已下的单按自己的快照（`options`、`note_tags`）不变 |
| T5 | **价钱写明**：会加钱的选项每一页都显示加价；包装费按商品设，不随选项变 |
| T6 | **商品备注不碰钱**：每家店有一个拿不掉的“商品备注”模板（`purpose = 'item_note'`，开店时自动建），每个商品最后都有它；常用标签进 `order_items.note_tags`（`note: true`），自己打的字进 `order_items.note`（不超过模板设的字数）。永远 0 元；同一件商品备注不同就是两行，各自按规格算钱，合起来和不分行一样（样例 S38） |

### 2.2e 服务订单（编号 BK、G；docs/BOOKING_DESIGN.md 第 14 节、docs/SERVICE_DESIGN.md 第 10 节）

服务第一批（理发、美甲、美容、按摩足疗、宠物美容）加的规则。**计价引擎不加阶段**：级别差价、点钟费、时长档、加项都是规格（`order_items.options`），房费是一行系统商品（`line_kind = 'fee'`），加钟是一行普通服务；算钱仍只走 `loadMoney → choosePromo → priceMoney → saveMoney` 和 `pricing.Price`，预计金额、试算由后端给（`/stores/:slug/booking/estimate`、`service-estimate`），前端不算，不碰 `dishPromo.ts`。

| 编号 | 规则 |
|---|---|
| BK1 | **预约报价**：服务行的单价 = 约时存下的报价和到店时的现价取低（就是 K5）；报价包括级别差价、规格和加项 |
| BK2 | **级别价**：指定某人 → 那个人的级别价（这一级没填按基础价），差价作为系统规格（名称是级别名，`sys: level`）进 `options`；不指定 → 基础价，没有级别规格。**店里按轮钟派的人（排钟板、取号上钟，`by_store`）和不指定一样**：基础价、没有级别规格、没有点钟费，不算点钟（样例 S45）。店里原因换掉顾客指定的人：级别差价按两个人里低的算、去掉点钟费（G2）；顾客要求换成别人，店员点“按新的人算价”才按新的人重算这一行（级别差价 + 点钟费，约时单价跟着改） |
| BK4 | **快照**：级别差价、点钟费都在 `options` 里，退货、按商品退款按快照，不读服务和级别现在的价格 |
| G1 | **时长档和加项**：时长档、加项（来自选项模板）是普通规格，按现有规格加价；它们带的“加几分钟”（`extra_min`）只排时间，不进金额 |
| G2 | **点钟费**：指定服务人员的服务行加点钟费（门店设置，服务上可以另设），作为系统规格（“点钟”，`sys: chosen`）进快照；加钟行不收；店里原因换掉了顾客指定的人，这一行去掉点钟费 |
| G3 | **加钟**：一行普通服务（店里建的“加钟 30 分钟”，有自己的价钱，可以只在店里卖），记在同一位服务人员、算指定，不收点钟费；同一张单按现价加（`AddToService`），活动按整单在结账时取更省的 |
| G4 | **几位顾客一张单**：行带 `guest_no`，只用来显示和提成，不影响金额；活动、券、结账打折、抹零按整单算 |
| G5 | **房费**：顾客选了收费的房间类型，约好时加一行“房费：<类型>”（名称和价钱快照；价钱取那一间自己写的，没写取类型上的），和普通行一样参加活动、进满减门槛、计税；一间房一次只加一行（两位共用一间记在第 1 位）。店里原因换到不收费的房间去掉这一行；换到更贵的房间按约时的房费（K5 取低）；顾客自己改约按新房间重新算 |
| BK5 | **提成基数**（服务第三批，`pricing.StaffBases`、`pricing.Commission`，`service_commission.go`）：只出报表，不进订单金额、不进余额和对账。一行的提成基数 = 这一行的净额（`Net`，扣了活动、券、结账打折）− 这一行的税（含税价时；不含税价时税在价外，不扣）− 按各行净额分摊的抹零和改实收（`pricing.Share`，先向下取整，差的几分按小数从大到小补，一样大先补前面的行）。提成 = 基数 × 比例，逢 5 进到分，每行单独算。比例按服务分类设“指定（点钟）/ 不指定（轮钟）”两个；没设的分类不算；加钟默认按指定算（店里可以改成按不指定）；店里按轮钟派的人（`by_store`）按不指定。服务订单里卖的商品按“卖商品”比例给卖的人；卖次卡、卖储值按实收的钱给收钱的人。小费和房费行不算提成（房费行照样分摊抹零，分到的那份不落在服务行上）。按结账那天算；结账后退款的行在**退款那天**按原来的基数和比例扣回；退卡、撤销充值也在那天扣回（样例 S49、S50） |
| BK6 | **次卡是付款方式**（服务第三批，`usePacks`，`pricing.CardShare`）：一次抵扣 = 这一行的基础价部分（行单价 − 各规格加价，就是不含级别差价、点钟费、时长档和加项；一行只能用一张卡、抵一次），**订单金额、活动、门槛、税一分不动**。抵扣里的本金 = 卡的剩余本金 ÷ 剩余次数，向上取整到分，最后一次扣完；其余记“次卡优惠”。订单记 `pack_paid = pack_principal_paid + pack_discount_paid`，还要收的 = 应付 − credit_paid − pack_paid；次卡和余额付的合计不超过应付（先用卡，之前用过的余额多出来的退回）。服务现在比一次的本金还便宜（`PACK_PRICE_LOW`）、合计超过应付（`PACK_OVER_TOTAL`）都拒。逐单检查：0 ≤ 次卡付的，次卡 + 余额 ≤ 应付，退的钱 ≤ 应付 − 次卡付的（样例 S46、S47） |
| BK7 | **次卡付的行退款，退回的是次数**（`returnPackUses`，`refundPolicy`）：按商品退款时，这一行次卡付的部分整次退回卡上（本金、优惠原样回去，卡的剩余次数 +1），不退钱；退款单的 `pack_part` 记退回卡上的金额，`amount` 只是退的钱（可以是 0）。应退的钱 = 这几行按快照算的金额 − 次卡付的部分，退款上限是实收（应付 − 次卡付的）。服务订单和堂食一样按存下的活动退，店里原因保留活动分摊。卡已经退了的，这一行不能再退款（`PACK_REFUNDED`）。服务订单在“已完成”后、还有没退完的行时可以按行退款（样例 S48） |
| G8 | **小费不进订单金额**（`order_tips`，`service_tips.go`）：结账时给某位服务人员加小费，不参加活动、不计税、不进提成、不进营业额；这次收的钱 = 应付 + 小费（现金小费和账单一起递过来时，找零按账单算）；可以和账单分开选付款方式。对账和班次报表单列“代收小费”（按人、按付款方式），现金小费进钱箱应有；订单退款不退小费，店里退小费单独操作（写原因、记操作），按退的那天出钱箱（样例 S50） |

| G6 | **计时**（服务第四批，`pricing.SplitBlocks`、`pricing.GroupBlocks`，`timed.go`）：计时价写在房间类型上（块长 L、平时价、高峰价、按星期几的高峰时段、宽限、最少几块），开台时抄进这一段（`timed_sessions.plan`，之后改类型不影响已开的台）。用时 = 结束 − 开始，按分钟、秒舍去；**整段 ≤ 宽限（包括 0 分钟）不收**；否则从开始每 L 分钟切一块，最后一块不满 L 分钟时不满的部分 ≤ 宽限不收、否则算一整块；不够最少块数的，补的块接在用过的时间后面。每块的价钱按**这一块开始的时刻**（门店时区）在不在高峰时段取；高峰时段结束不晚于开始的跨到第二天早上（周四 18:00–02:00 包括周五 01:30）。同一价钱的块合成一行，按第一次出现的顺序：“台费（平时 30 分钟）× 2”“台费（高峰 30 分钟）× 2”，没设高峰的写“台费（30 分钟）”。这些行是系统行（`line_kind = 'fee'`，带 `timed_id`），和普通行一样参加活动、进门槛、计税，按行退款按快照。暂停、换台、结账都结束这一段并马上写行；继续、换到的台是新的一段（换到的台按它自己的价），各段各自切块，**最少块数只在这一单的第一段算**。约好的台：预计金额按约的时段切块（`planned` 段的行），开台时删掉预计行、计价方案按 K5 取低（现在的方案每一项都不更贵才用现在的），迟到从预约时间还是开台时间算由门店设（`timed_late`）。还在计时或暂停的单不能结账（`TIMER_RUNNING`）；场地状态页的“如果现在结账”用同一条 `loadMoney → priceMoney` 现算、不保存（样例 S51） |
| G7 | **上门费**（服务第四批，`home.go`）：上门单 `service_type = home`，约的地址要落在门店的配送范围里（`locate`，范围外 `OUT_OF_ZONE`），上门费 = 那个配送区的配送费，存进订单的 `delivery_fee`，走引擎现有的配送费阶段：**不计税**（C7）、**不进满减和券的门槛**（D2，门槛按服务金额）、免上门费活动就是服务活动里的免配送费（和满减一样一张单只取省得多的那一个，K6 结账时可以换成更省的）、按商品退款退到最后一行时连上门费一起退（D7）。到店的服务单上门费恒为 0（约束 `orders_service_shape`）。路程缓冲（每单前后各留几分钟，服务人员的 `trip` 忙段）只排时间，不进金额（样例 S52） |
| G9 | **课程名额**（服务第四批，`classes.go`）：课程是一种服务（`book_shape = class`），店里排场次（老师、教室、总名额、网上名额，可以按周重复）；**约上一个名额就是一张服务订单**（一行，数量 1，单价是那节课的价钱，K5 约时单价取低），和别的服务订单一样到店核价、结账，可以用次卡（课包）按 BK6 抵扣（“课包结账”只给课包正好付清的名额结账，其余的去柜台）。名额不另占时间，老师和教室一节课只占一次（`service_busy` 的 `class` 段，排课时和预约互相挡）。候补没有订单，补上时才建单（按补上那一刻的价钱和活动）；名额的单不能改约（`CLASS_NO_MOVE`），只能取消再约。店里取消整节课，名额的单按门店原因取消、不扣课包。**迟取消和缺课扣次不是订单**：门店打开“扣课包”后，开课前 `class_late_min` 以内顾客自己取消、开课 15 分钟后没签到，扣一次课包，是一张余额凭证（BALANCE_CHECK.md W25），订单金额一分不动（样例 S53，余额样例 B-S20） |

结账走 `PayService`：先按 `svcPolicy` 重算，再按顺序用券、结账打折 / 抹零 / 改实收（和堂食结账一样校验），占活动名额、核销券；然后次卡（BK6）、店铺余额，剩下的收钱，最后记小费（G8），`checked` 全过。次卡、余额的记账见 BALANCE_CHECK.md（W21–W24），改到这里要跑 `make balance-check`。

### 2.2f 集运单（编号 JY，“集运”的拼音；docs/PARCEL_DESIGN.md 第 10 节）

快递集运第一批加的规则（JY12 和“退回卖家”是第三批加的，JY13 是第四批加的）。集运单是订单的第三种 `kind = 'parcel'`（单号 `P-`），**没有商品行，只有系统费用行**（`line_kind = 'fee'`，`fee_kind` 是 freight 运费 / over 超限附加费 / fixed 每票固定费 / extra 增值服务 / storage 仓储超期 / insurance 保价）。**计价引擎不加阶段**：运费由纯函数 `pricing.Freight` 按箱子和线路价目算出来，写成费用行，之后照样走 `loadMoney → choosePromo → priceMoney → saveMoney` 和 `pricing.Price`；`App.CheckOrderMoney` 对集运单另外调 `checkParcelOrder`（`parcel_check.go`），用每行存下的快照（`order_items.fee_calc`：箱子、线路价目、天数、申报价值）重算一遍，必须一分不差。

| 编号 | 规则 |
|---|---|
| JY1 | **一箱的计费重量**：体积重（克）= ⌈长 × 宽 × 高（整厘米）× 1000 ÷ 除数⌉；免抛的线路（除数 0）体积重 = 0。计费重量 = max(实重, 体积重)，再往上进位到线路的进位（100 g / 500 g / 1000 g）。全用整数克 |
| JY2 | **一票的计费重量** = 各箱计费重量相加（每箱先各自进位），不到最低计费重量按最低（样例 S55 写了“先加再进位”会差多少） |
| JY3 | **首重 + 续重**：运费 = 首重价 + ⌈(计费重量 − 首重) ÷ 续重单位⌉ × 续重价；不超过首重只收首重价 |
| JY4 | **阶梯单价**：按一票的计费重量落在哪一档（“到 10 kg”含 10 kg），整票按那一档的每公斤单价：运费 = 计费重量（克）× 每公斤单价 ÷ 1000，四舍五入到分，只取整一次；不累进。档位倒挂（重一点反而便宜）只在后台试算提醒，不拦（样例 S56 (b)） |
| JY5 | **按体积**：一票的体积 = 各箱长 × 宽 × 高相加，往上进位到 0.01 m³（10,000 cm³），不到最低立方按最低；运费 = 立方数 × 每立方价 |
| JY6 | **附加费和增值服务**：超重或超长的箱子每箱加收一次（又超重又超长也只收一次）；每票固定费一行；增值服务按单价 × 数量（按票、按箱、按包裹），**只收打包台打了勾的**；每行单价 × 数量 = 行金额。**退回卖家**的集运单（`parcel_shipments.kind = 'return'`，快递集运第三批）只有两种费用行：退回费（`fee_kind = 'return'`，门店设的每个包裹的价 × 包裹数）和仓储超期（JY7，算到申请那天）；没有箱子、运费、活动、券、上门费，不能到付，付清了店里才寄 |
| JY7 | **仓储超期费**：每个包裹的在库天数 = 申请打包那天 − 入库那天（仓库时区的日历日），超过免费天数的部分 × 每天单价，几个包裹合成一行；申请以后不再涨；报价过期后重新报价的，算到重新报价那天 |
| JY8 | **保价费** = 申报价值（顾客填的人民币，按门店设的汇率换成门店币种，四舍五入到分）× 费率，四舍五入到分，不到最低保费按最低；不保价没有这一行；门店没设汇率不能保价 |
| JY9 | **报价就是快照**：打包完成时写好费用行（线路价目、计费重量、每箱数据都存在 `fee_calc`），报价有效期内线路改价不影响；**换线路**按已经量好的箱子和新线路现在的价重算运费、附加费、固定费（增值服务、仓储、保价不变），活动、券按新金额重新挑；过期后“重新报价”按现价、仓储算到那天。**付款或选了到付以后不改价**；还没打包的集运单没有费用行；称过的箱子改了必须重新报价 |
| JY10 | **活动和券**：活动多一个范围 `parcel`（集运活动：满减、打折、免上门费，可以限线路），只给集运单；券的适用订单加“集运单”（`coupon_batches.order_kinds` 含 `parcel`，K3），商品券、服务券不上集运单，集运券不上别的单。门槛和折扣按全部费用行合计，**不含上门费**；免配送费类的活动、券对集运单就是免上门费。付款时按报价时挑好的活动（`parcelPayPolicy`），券在付款页选。店铺自己送的券（充值送的赠券、粉丝群的进群礼、群专享券、限时抢券）适用订单跟店铺卖什么走：卖商品的给商品订单、卖服务的给服务订单（满减配送费券除外）、做集运的给集运单（2026-12-08，docs/PARCEL_DESIGN.md 第 21.3 节） |
| JY11 | **费用按种类**：集运单不收包装费、不收服务费；送货上门的上门费 = 送货地址所在配送区的配送费（不计税、不进门槛，和上门服务 G7 一样）；自提点上门费为 0。税按门店设置，**目的国关税不进订单** |
| JY12 | **理赔建议金额**（`pricing.ClaimSuggest`，快递集运第三批）：保价的 = 出问题的包裹申报价值之和（人民币，按报价时保价那行用的汇率换成门店币种，四舍五入到分）；没保价的 = 这票全部运费行之和 × 线路快照的赔付倍数，再不超过申报价值；没填申报价值（0）就不封顶。没指定包裹（整票丢失）算这票全部包裹。商家可以赔别的金额，但要写理由。**赔付不改订单金额**：费用行、应付、退款记录都不动；赔进余额是新凭证 `claim_credit`（BALANCE_CHECK.md W26、W27），线下赔的只记在赔付单上；丢件的单另外可以照常按商品退款；还没付款（到付）的丢件单赔了就取消（不再收钱）。对账“赔付支出”= 当天赔进余额的 + 线下赔的，现金那份和“余额改现金”从钱箱出（`claims_out`）。`checkParcelOrder` 用赔付单存下的计算依据（`suggest_calc`）按 JY12 重算建议金额，必须一分不差 |
| JY13 | **会员等级价**（`pricing.LevelFreight`，快递集运第四批）：门店最多设 3 个等级（名称 + 比例，比例 50%–99.99%，存成万分比 5000–9999），店员给会员设等级；运费行 = 按线路算出的运费（JY1–JY5）× 等级比例 ÷ 10000，四舍五入到分，只取整一次。**只打运费行**：超限附加费、每票固定费、增值服务、仓储、保价、上门费都不打；打完的运费行就是这票的价，活动和券的门槛按它算（等级价不是活动，可以和集运活动、券一起用）。报价时的等级、比例和原价写进快照（`fee_calc` 的 `level`、`level_bp`、`list_freight`），之后改会员等级、改等级比例都不影响已给的报价（JY9）；换线路、过期重新报价按那时的等级重算；门店删了这个等级就按原价。`checkParcelOrder` 先按箱子重算原价，必须等于 `list_freight`，再按 `level_bp` 重算运费行，必须一分不差；比例不在 5000–9999 也报错 |

付款（`parcel_pay.go`）：先用券、再用店铺余额和储值（只扣应付的，走现有 `stored_spend`），剩下的转账（店员确认收到才算已付；店员点“没收到”时这张单退回待付款：用的券回到顾客手里，余额和储值用现有 `return`、`stored_return` 全部退回，活动名额放回、订单仍是报价时的活动，按没有券重算，顾客重新选券付款，报价过期了就先重新报价，样例 S60，2026-12-08）或到付（门店开了、对这位会员开了才行；送货上门骑手代收、自提点取件时收，可以抹零，走现有 P 规则）。发出前付清的记 `payment_method = 'prepaid'`，取消时余额、储值自己退回，现金、转账那份按多收退给顾客（P6）。余额、储值的记账见 BALANCE_CHECK.md 样例 B-S21，没有新凭证种类。

### 2.2g 库存（编号 KC；docs/INVENTORY_DESIGN.md 第 13、20 节）

库存第一批加的规则。**库存不进计价引擎、不改订单金额**：它只记“这张单用掉了多少原料、按平均成本值多少钱”，订单的 D、R 规则照跑。数量是基本单位的千分之一（`stock.Milli` = 1000，1 g 存成 1000），金额是分。纯函数在 `internal/stock`（`Out`、`In`、`Share`、`Need`、`Expand`、`Left`），记流水只有 `stock_sell.go` 的 `postMove`；`App.CheckStock`（`stock_check.go`）逐店查 KC1–KC5，`App.CheckOrderMoney` 对每张单另外调 `checkOrderStock` 查 KC6，`TestStockCheckOverAll` 对测试库里所有动过库存的门店跑一遍。

| 编号 | 规则 |
|---|---|
| KC1 | **流水只追加**：`stock_moves` 不能改、不能删（触发器 `stock_moves_frozen` 拒绝）；账面 `stock_levels` 的数量和金额只由流水的触发器 `stock_moves_post` 改，别的写法被 `stock_levels_guard` 拒绝（阈值、卖完就停这类设置列可以直接改）；更正只能记新流水（冲回、补差、调整） |
| KC2 | **数量对得上**：每家门店每件库存品的账面 = 它所有流水的数量之和 |
| KC3 | **金额对得上**：库存金额 = 所有流水的金额之和；账面为 0 时金额为 0；账面 > 0 时金额 ≥ 0；账面 < 0 时金额 = 账面 × 最近一次进价（四舍五入到分）；最近进价 = 最后一条数量为正的入库 |
| KC4 | **出库按平均成本**：一条出库的金额 = 四舍五入(出库数量 × 出库前金额 ÷ 出库前数量)（`stock.MulDiv`，大整数、四舍五入远离 0）；正好出完 = 出库前的全部金额；超出账面的部分按最近进价（账面本来就 ≤ 0 时整条按最近进价）；冲回按这一行还扣着的数量和金额的比例（`stock.Share`），最后一次冲回把剩下的全冲 |
| KC5 | **重放一分不差**：从第一条流水按顺序用 `stock.In` / `stock.Out` 重算一遍，每条销售出库和盘亏的金额、每条成本补差、最后的账面和金额都和存的一样；入库前账面 < 0 时，入库后金额应为 新账面 × 这次进价，差额记一条“成本补差”（`cost_adjust`，只有金额，样例 KC-S3）；“每天补到 N 份”记的“每日补满”（`refill`）按最近进价（`stock.Level.AtLast`，从没进过货为 0），补之前账面 < 0 的同样补差；**Excel 期初**的期初单（`QC-`）每行和入库一样记 `receive`（金额 = 四舍五入(数量 × 单价)，账面 < 0 时同样补差），有错的行一行都不记；7 天内整张撤销：每行记一条 `adjust` 负数，金额按撤销那一刻的平均成本（KC4），原来的流水不动，单子标“已撤销”，不能撤第二次（样例 KC-S14）；**盘亏**（`count_loss`）、**报损**（`waste`）和销售出库一样按 `stock.Out` 重算，**撤销报损**（`waste_back`）按原来出的数量和金额用 `stock.In` 重算（样例 KC-S15），**盘盈**（`count_gain`）按那一刻的价值（`stock.Level.Worth`：账面 > 0 按平均成本，否则按最近进价）用 `stock.In` 重算，账面 < 0 时同样补差（样例 KC-S5）；**退回供应商**（`supplier_return`）按 `stock.Out` 重算，**更正入库单冲回**（`receive_back`）按原来入的数量和金额用 `stock.Back` 重算（样例 KC-S16） |
| KC6 | **订单扣的对得上**（`checkOrderStock`）：同一行同一样库存品只扣一次（幂等键 `sale:行:库存品`）；取消、拒单、退掉的行，销售出库 + 销售冲回 = 0；还在的行，净出库 = 下单时扣的 × 现在的份数 ÷ 下单时的份数（冲回时四舍五入，差不超过冲回次数分）；做了才退的那几份，退货损耗（`void_waste`）和同一次的冲回数量、金额都相同（样例 KC-S4）；“每张外卖单另扣”的东西挂在订单上、不挂行（`order_item_id` 为空，幂等键 `extra:单:库存品`）：只有外卖、自取单扣，每样一张单只扣一次（加单不再扣），按平均成本；单子取消、拒单时全部冲回（`extraback:`），单子还在时不冲回（样例 KC-S11）；**服务项目的耗材**在结账（`PayService`）那一刻按服务行扣，下单、到店、做完都不扣，取消、爽约的预约什么都不扣（样例 KC-S13）；**选项用料**：商品自己单独改了某个选项的（`item_choice_stock` 有这一行），扣商品自己的那几行（可以是“不扣”），没改的扣选项模板写的（样例 KC-S12） |
| KC7 | **库存不碰订单金额**：库存的代码不写 `orders`、`order_items` 的金额和分摊列、`order_discounts`、`order_money_events`；打开库存前后同一组订单的金额一分不差（样例 KC-S1、KC-S10 的金额就是不管库存时的金额） |
| KC8 | **售罄跟着账面**：“卖完就停”的库存品账面不够一份时，用到它的商品（选项）可卖份数是 0、自动售罄（顾客看到“售罄”，看不到原因）；手动售罄优先；商品的可卖份数取各规格里最多的那个，有一个规格不被“卖完就停”的东西管着就不限；一张单要的超过账面整单拒绝 `ITEM_UNAVAILABLE`，什么都不扣；赠品按现有规则 D16：一行要送 n 份，可卖份数够 n 才送（样例 KC-S10）；**仍然卖**：店员（要 `menu.soldout` 权限）在代客下单、加单、堂食点单时对“只因库存”自动售罄的商品或选项可以照卖（手动售罄的不行，顾客和平台照旧拒绝，平台单本来就照收），金额照常算（KC7），账面变负，超出账面的那条流水 `forced` 记上，记谁点的（样例 KC-S11）；**服务项目**不跟库存售罄、也不被挡：耗材不够照样预约、照样结账，账面变负，流水不记 `forced`（没人点过“仍然卖”，样例 KC-S13） |
| KC9 | **盘点**（第二批上，盘点单 `PD-`）：每一行在**写下那一刻**存下当时的账面 `book` 和“已下单还没出餐”的单占着的数量 `pending`（这些单下单时已经扣过账面，东西还在柜子里：没被拒、没取消、那一行还在等做或在做）；差异 = 实盘 − (book + pending)，写下之后卖的、进的都不算差异；生效时每个盘了的行记一条流水（幂等键 `count:行`）：差异 < 0 记盘亏 `count_loss`，按生效那一刻的平均成本出（KC4）；差异 > 0 记盘盈 `count_gain`，金额 = 生效那一刻的价值（账面 > 0 按平均成本，否则按最近进价，从没进过货为 0），账面 < 0 时同样补差（`cost_adjust`，幂等键 `count:行:adj`）；生效后账面 = 生效前账面 + 差异，生效后的流水照常加减；没盘的行不记、不改账面；**复盘**：经理选几行让人再数（也是盲的），保留第一次的数，重新按再写下那一刻算；**超线** = 这一行差异金额的绝对值 ≥ 店设的金额（默认 ₱500.00），或 差异的绝对值 ≥ 应有数（book + pending）× 店设的百分比（默认 10%；应有数为 0 时有差异就算），设 0 不看那一项；“交了就生效”的盘点表只在没有超线的行时交上就生效，有超线的照样等人核；盘点不碰订单金额（KC7）；24 小时没交的作废，什么都不记（样例 KC-S5） |
| KC12 | **进货和欠款对得上**（第三批上，`checkPurchases`；余额那一边是 BALANCE_CHECK.md 的 W37–W40）：入库单 `RK-` 合计 = 各行金额之和，每行正好一条 `receive` 流水 = 这一行的数量和金额（按订货单收时当场拒收的数量不入库，全部拒收的行数量 0、没有流水；单价没填的按订货单上的价换算到收货的单位）；**进货杂费**（运费等）单独记在单子上，不摊进单价、不进库存金额；选了供应商的入库单记一张 `supplier_bill` = 各行金额 + 杂费（只写名字的不记）；7 天内**更正**：原单每行记一条 `receive_back` = −原来的数量和金额（`stock.Back` 原样退回，退完账面 ≤ 0 或金额 < 0 时按 KC3 设成 账面 × 最近进价，差额记成本补差），原单标“已更正”、它的 `supplier_bill` 被 `supplier_reverse` 反过来，再按更正后的单子入一次、记新的 `supplier_bill`，原来的流水和凭证都不动，一张单只能更正一次；**退回供应商** `TG-`：每行按那一刻的平均成本出（KC4，流水 `supplier_return`），欠款按供应商认的金额减（`supplier_return` 凭证 = 各行认的金额之和，默认这件东西从这个供应商最近一次的进价 × 数量），认的金额 − 出库金额 = 退回差价（成本报表第四批）；订货单 `DH-` 不动库存、不记账；进货不碰订单金额（KC7；样例 KC-S16，BALANCE_CHECK.md 的 B-S33） |
| KC14 | **报损**（第二批下，报损单 `BS-`）：每行按**生效那一刻**的平均成本出（KC4，流水 `waste`，幂等键 `waste-doc:行`）；按商品报损时按配方展开（规格、选项和下单一样用 `stock.Need`，按“不是外卖”算：外卖才扣的包材不扣），现做现扣的半成品展开到原料，直接写库存品时现做现扣的半成品也展开；不能管库存的人报的单，估算金额（按写下那一刻的平均成本）**超过**店设的线（默认 ₱500.00，等于不算超过，设 0 都不等）就先“待批”，账面不动、报表不算；批准时按**批准那一刻**的平均成本出；驳回、撤回什么流水都不记；经理 7 天内能撤销已生效的单：每行记一条 `waste_back`，数量和金额 = 原来那条 `waste`（`stock.In`，账面 < 0 时同样补差，幂等键 `waste-back:行:adj`），原来的流水不动、单子标“已撤销”、不能撤第二次；对账（`checkWastes`）：没生效过的单没有流水，生效过的每行正好一条 `waste` = −这一行的数量和金额，还生效着的没有 `waste_back`，撤销了的正好一条 = 这一行，单子合计 = 各行之和；损耗报表（本周从店铺时区周一 0 点起）按流水算：`waste` + `waste_back` + 退货损耗 `void_waste`；报损不碰订单金额（KC7；样例 KC-S15） |

扣多少（`stock.Need`）：商品的配方按规格分列（某个规格单独写的那一行优先于“所有规格”那一行），选项的“调整 %”先对配方里同一样东西按比例增减（减到 0 为止，四舍五入到千分之一），再加上选项的“加”（每份 × 选了几份）；“外卖才扣 / 堂食才扣”的行按订单的取餐方式（自取、外卖算外卖）；半成品“展开”的按一批的配比拆成原料（最多两层，`stock.Expand`，样例 KC-S1 的熟珍珠）。按件卖的商品（以前的 `stock_qty` 限量）是一件同名的库存品，每份扣 1。

## 3. 必测场景清单

新功能要说明它落在下面哪几格，并保证这几格都有测试；表里没有的新情况就加一行并写测试。所有在 app 包里建订单的测试，最后都会被 `TestPricingCheckOverAllOrders` 自动按第 2.2 节验一遍，所以**新场景只要在测试里真的建出订单，就自动进了验算**；但每一步的结果还应该在测试里调 `checked(t, "步骤", orderID)` 立刻验。

| # | 场景 | 现有测试 |
|---|---|---|
| 1 | 外卖、自取、堂食三种，含税和不含税两种 | 样例 S1、S4、S7；`TestDineInFullLoop`、`TestVoidDelivery` |
| 2 | 满减、折扣（含封顶）、免配送费，自动挑最省的；堂食、外卖活动互不通用 | 样例 S2、S7；`TestCouponsStackInOrder`、`TestDineCheckoutDiscount` |
| 3 | 指定菜品打折、第二份优惠（两件一组：第 2、4 件优惠，第 3、5 件原价）；菜品活动之后满减按折后金额算门槛；商品限购（每单、每人每天）只拦下单、不改金额，被拦下的加单不动订单；店铺券的门槛也按减完商品活动后的商品金额判断，和整单满减活动一样（2026-12-01 brian 定，审查 D2） | 样例 S5、S19；`TestDishPromotions`、`TestDishPromotionAddon`、`TestPricingSampleS19_SecondHalfInPairs`、`TestItemLimitPerOrder`、`TestItemLimitPerDay`、`TestItemLimitDineIn`；样例 S34；`TestPricingSampleS34_CouponAfterDishPromotions` |
| 4 | 店铺券（满减券、无门槛券、配送费券）、平台券，固定顺序叠加；平台券在税后；满减券、满减配送费券的门槛按减完商品活动后的商品金额（D2） | 样例 S3；`TestCouponsStackInOrder`、`TestPricingCheckChain`、`TestPricingSampleS34_CouponAfterDishPromotions` |
| 5 | 结账打折、抹零、改实收；打折只打菜品，抹零和改实收不影响税；堂食结账的打折和别处一样校验：改实收要原因、不能和百分比打折叠加、不认识的方式不当抹零（审查 J2） | 样例 S3、S6；`TestDineCheckoutDiscount`、`TestStaffOrderDiscountAndPrepaid`、`TestCloseTableChecksTheDiscount` |
| 6 | 规格加价、加料；图片识别导入写进来的商品（多个价格转成“最低价 + 规格加价”）、导入改价和撤销改价之后，新单按新价、老单不变 | `TestStaffOrderOptionQuantities`、`TestToppingTemplates`；样例 S21，`TestPricingSampleS21_ImageImport`、`TestParseMenuPrice`、`TestImageRowSpecs` |
| 7 | 代客下单 | `TestStoreMembersAndStaffOrders`、`TestPricingFixStaffOrderPromotion` |
| 8 | 加单：活动只升不降、配送费不另收、打折跟着走、抹零清掉、新加的菜能凑第二份；顾客加单没收到回复再发一次、重新打开页面再发，都只加一次（同一个幂等键） | `TestStaffAddonDelivery`、`TestAddonPromotionOnlyGoesUp`、`TestDishPromotionAddon`、`TestCustomerAddonSentAgainAddsOnce` |
| 9 | 退菜：顾客原因按剩下的菜重算门槛；店铺原因活动按比例保留；券封顶到活动减完后的剩余；接单前退掉的菜接单后仍是退掉的；顾客原因退菜重新挑活动时，同一个活动只用存下来的条款，能换的只有别的活动（D1）；手动退赠品不改金额、不算活动降了（J19） | 样例 S24；`TestVoidDelivery`、`TestVoidDineIn`、`TestPricingFixVoidDiscountLines`、`TestPricingSampleS24_VoidBeforeAccept`；样例 S31、S33；`TestPricingSampleS31_SamePromotionKeepsItsTerms`、`TestPricingSampleS33_ReorderLeavesGiftOut` |
| 10 | 按菜退款：带上活动、券、结账打折和抹零；退款进对账；分几次退和一次退一样多；只能退实际收到的（骑手少收、没收的单） | 样例 S8、S11、S12、S13、S14、S15；`TestPricingFixDineRefundPromo`、`TestPricingFixRefundStaffDiscount`、`TestRefundLastDishTakesFees`、`TestRefundSplitSamples_S12_S13`、`TestRefundSplitEqualsOnce`、`TestRefundOnlyWhatWasReceived`、`TestPricingSampleS15_OrderKeepsItsPromotion`、`TestDineRefundStaysWithItsPromotion` |
| 11 | 商家改了活动规则、服务费率、税率之后，老订单的改单仍按下单（开台）时的快照 | `TestPricingFixServiceChargeDrift`、`TestPricingFixPromoKindDrift`、`TestDishPromotions` |
| 12 | 一张单走完全程：下单（菜品活动 + 满减 + 店铺券 + 平台券）→ 打 9 折 → 加单 → 店铺原因退菜 → 顾客原因退菜 → 抹零 → 取走 → 逐道退款到全部退完，每一步都验 | `TestPricingCheckChain` |
| 13 | 金额流水：每种改动都有记录、合计等于应付、不能改删 | `TestMoneyLedgerOverAllOrders` |
| 14 | 对账、账单的各项合计和订单、退款对得上；平台单按平台汇总（应收、佣金、扣费、扣款、预计到账、实际到账）、营业额按类型合计等于收款合计、平台单不进现金；预付单改成现金付后差额不重复算进钱箱；河马平台月结和平台券统计只算河马自己的平台券，不算外卖平台（Grab 等）自己出的优惠；月结补出最近 12 个完整月里漏掉的、已有的不动（审查复查 M03）；退进余额后又改成现金：退款那天仍算“退进余额”，现金在改的那天出钱箱，账单的“退进余额”也算上改成现金的（审查 J3） | 样例 S25、S26；`TestReconciliation`、`TestBills`、`TestPlatformReconciliation`、`TestPricingSampleS25_CorrectedToCash`、`TestSettlementLeavesOutDeliveryPlatforms`；样例 S32；`TestPricingSampleS32_RevokedRefundKeepsItsDay`；样例 S35（漏掉的月份补出月结）；`TestPricingSampleS35_MissedMonthWritten`；样例 S36（骑手隔天交回的现金按交回那天进钱箱，班次同理）；`TestPricingSampleS36_RiderCashOnTheDayHandedIn` |
| 15 | 币种：按店铺国家定币种，老订单保留原币种 | `TestCurrencyTableMatchesMigration` |
| 16 | 平台订单：平台价下单（手设价优先，没设按加价取整）、商家出资 + 平台出资优惠、一律含税、佣金；店铺原因退菜商家优惠按比例保留、平台优惠不变；改了加价之后加单仍按下单时的加价；顾客原因退菜；手改佣金、其他扣费、记录平台扣款（进退款）、平台取消；不套本店活动；手加其他扣费、记录平台扣款，同一个幂等键重发只记一次（审查 J4）；预计到账在订单页、报价、核对各处用同一个算法（应收 = 应付 + 平台出资 − 平台扣款，预计到账 = 应收 − 佣金 − 其他扣费，审查 J16） | 样例 S9；`TestPlatformOrder`、`TestPlatformOrderChain`、`TestPlatformOrderOverHTTP`、`TestPlatformReconciliation`、`TestPlatformChargesOncePerKey` |
| 17 | 商城单和网店单：同一购物车在商城和店铺专属页面下单金额一分不差（没有平台券时）；网店单不用平台券（不列、点名要也不用），顾客多付的正好是平台券的钱；商城报价不能拿到专属页面下单；服务订单、集运单的网店单同样不列、不用平台券，商城预约的服务订单照券上写的种类用（D12） | `TestMallVsWebOrder`、`TestStoreSiteOverHTTP`、`TestPlatformCouponOffOwnSiteParcel`、`TestPlatformCouponOffOwnSiteService` |
| 18 | 一店多品牌：同一购物车在两个品牌下单按各自的品牌价；活动、券不跨品牌（列表里不出现、点名也不用）；加单按订单品牌的菜单价；代客单号和会员按品牌；顾客在品牌专属页面/商城品牌卡片下单按该品牌的价和活动（S10 的 150.00 / 157.00），一个品牌页面的报价不能拿到另一个品牌下单，商城单号按品牌各自编；平台单按“品牌 + 平台”的店：平台价从品牌价加价、佣金按这家店（S10a）；对账、账单按品牌相加 = 合并，平台到账按“品牌 + 平台”录（规则 R） | 样例 S10、S10a；`TestBrandPricing`、`TestBrandPromoCouponScope`、`TestBrandAddonPrice`、`TestBrands`、`TestBrandSites`、`TestBrandPlatformOrder`、`TestBrandReconciliation`（规则 R） |
| 19 | 店铺余额付款和退到店铺余额：下单用余额（结账页显示的金额变了要重新确认）→ 加单 → 退菜 → 结账打折（订单变小时先减还没收的现金，再把多出的余额退回）→ 取走（只用余额付清的单记“店铺余额”）→ 按菜退款两种去向（退钱时余额付的那份回余额；顾客同意后全部存入余额）→ 全部退完现金那份正好是向下取整的比例 → 取消单退回余额 → 两单同时抢同一笔余额只扣一次 → 重复提交退款只记一次 → 别的门店、别的币种看不到也用不了 → 冻结后不能用 → 限额（单笔要经理、每日要店主）和撤回（顾客已用掉就不能撤）→ 店员录入的单要短信验证码，A 品牌退进去、B 品牌用掉 → 改坏数据能被 W4、W7 抓到；配送失败结束订单，余额、券、活动都退回（审查 J1）；退进余额又改成现金的仍算进当天的限额（D3）；用余额付（验证码）、改成现金，同一个幂等键重发找回第一次的结果（J7） | 样例 W-S1、W-S2、W-S3；`TestStoreCreditFlow`、`TestStoreCreditOrderShrinks`、`TestStoreCreditConcurrentSpend`、`TestStoreCreditLimitsAndRevoke`、`TestStoreCreditByCode`、`TestStoreCreditCheckCatchesTampering`、`TestWalletCheckOverAll`、`TestStoreCreditRoutes`；样例 B-S13、B-S14；`TestBalanceSampleFailedDeliveryGivesBack`、`TestBalanceSampleRevokedStillCounts`、`TestBalanceButtonsReplay` |
| 20 | 储值充值和消费（充值送）：充值（顾客出示充值码 / 店员按手机号发短信验证码）→ 首充限一次、档位关了不能充 → 用储值下单（先用退款余额，再按比例扣本金和赠送）→ 加单 → 退菜、结账打折让订单变小（先减没收的现金，再按这张单用掉的比例退回退款余额、本金、赠送）→ 取走 → 按菜退款两次退完（储值那份回储值，本金、赠送各自正好退回）→ 和现金混合付、取消单全退回 → 充值用过了不能撤销 → 退储值（顾客原因扣掉已用赠送 / 门店原因退全部本金，金额变了要重新确认）→ 多张单同时抢同一笔储值只扣一次 → 别的门店、别的币种看不到 → 国家关掉后不能再充 → 超过上限要经理授权 → 对账钱箱、储值卡片和账单列对上 → 改坏数据能被 W8、W11、W13 抓到；平台冻结了门店的余额，储值也不能充（柜台等确认的、没开过账户的顾客都不行，冻结期间新开的账户也是冻结的），解冻后照常（审查 J5） | 样例 SV-S1 到 SV-S7；`TestStoredTakeSamples`、`TestCreditGiveBackSamples`、`TestStoredRefundSplitSamples`、`TestCashoutPaySamples`、`TestStoredValueFlow`、`TestStoredValueCashout`、`TestStoredValueConcurrentSpend`、`TestStoredValueReconcile`、`TestStoredValueCheckCatchesTampering`；样例 B-S15；`TestBalanceSampleFrozenStoreTakesNoTopup` |
| 21 | 收款：预付单加菜只收差额（外卖骑手收、自取取餐时收、把加的菜退掉又是已付）；差额用店铺余额付（只付差额、马上已付、加的菜退掉余额退回、门口收过钱后不能再用余额、老代码多扣的在取餐或送达时退回）；骑手少收的单在核款页“补收了 / 差额不收了”；现金按钱动的那天进对账；改了活动的旧单退款不变 | 样例 S15、S16、S17、S18、S23；`TestPricingSampleS16_PrepaidOrderAddon`、`TestPricingSampleS17_ShortCollectionSettled`、`TestPricingSampleS18_RefundCashDay`、`TestBalanceSamplePrepaidAddonFromBalance` |
| 22 | 买赠（买商品送商品）：赠品 0 元、不计入满减门槛、不分摊优惠；买几件送几件；赠品卖完或下架照常下单不送；加单带赠品；退买的商品赠品跟着退；手动退赠品金额不变；按商品退款不退赠品；堂食、代客下单一样；限购只算买的不算送的；“再来一单”不带赠品，新单照样送（审查 J6） | 样例 S20；`TestPricingSampleS20_BuyOneGetAnother`、`TestGiftRules`、`TestGiftDineIn`、`TestGiftStaffOrder`；样例 S33；`TestPricingSampleS33_ReorderLeavesGiftOut` |
| 23 | 班次报表：跨班收款（一个班下单、下一个班付款）、跨午夜、班次日开始前的单算前一天、拒单、现金退款按退的时间归班；各班相加 = 全天；班次从 00:00 开始时全天 = 对账页；按品牌看不显示钱箱；储值充值、撤销、用储值付款 | 样例 S22；`TestPricingSampleS22_ShiftReport`、`TestShiftReportMatchesReconciliation`、`TestBalanceSampleShiftReport` |
| 24 | 预付单多收：预付单退货后变小，多收的钱在订单页、核款页提示，顾客取走前不能记“已退”，取走后可分几次退、同一次按两次只记一次、超过还要退的不行；对账营业额按应付，多收、已退另列，钱箱算现金那部分；取消、拒单的预付单不算营业额，预付的全部要退；没预付的单没有多收 | 样例 S27、S28；`TestPricingSampleS27_PrepaidVoidGivesBack`、`TestPricingSampleS28_PrepaidCancelledGivesAllBack`、`TestOverpaidOnlyForOrdersPaidInAdvance`、`TestOverpaidRefundOverHTTP`、`TestBalanceSamplePrepaidCancelledBalanceBack` |
| 25 | 卡片消息（docs/CARD_MESSAGE_DESIGN.md 第 10 节）：卡片只展示不计价。聊天里领券卡领到的券和店铺页领的是同一张券（`ClaimCoupon`），同一购物车下单金额逐项一样；平台客服发平台券卡就是“手工发”（`IssuePlatform`）换了入口，先放进顾客账户再发卡片，预算、每人一张不变，和按手机号手工发的券同一单金额逐项一样，平台出资一样 | 样例 S3（平台券在税后）；`TestCardCouponSameMoney`、`TestPlatformCouponCard` |
| 26 | 客户群（docs/CUSTOMER_GROUP_DESIGN.md 第 13 节）：群券（进群礼、群专享、限时抢券）和店铺券同一套，是 `coupon_batches` 里 `source='group'` 的一批，只经 `issueCoupon` 发、走同一个结算和计价引擎，叠加顺序、门槛算法（减完商品活动后的商品金额，D2）都不变；群里领的和店铺页领的同样的券，同一购物车下单金额逐项一样；退群后已经领的券照样能用；限时抢券 100 人同时抢 30 张正好发出 30 张；接龙单就是普通预约单：接龙只拦（不在群里、截止、时间或外卖自取不符、满了），不改金额，同一购物车接龙和不接龙金额逐项一样，加单、退货、取消照常算，接龙结束后订单金额不变 | 样例 S29、S30；`TestPricingSampleS29_GroupJoinGift`、`TestPricingSampleS30_GroupRushAndGift`、`TestGroupRushAtOnce`、`TestGroupRelayMoney` |
| 27 | 订单种类（docs/ORDER_KIND_DESIGN.md，规则 K）：同一家店商品订单和服务订单的活动互不串，服务活动再划算也不上商品订单（配送、自取）；服务活动只在服务订单（试算选“服务订单”）出现，不收包装费和服务费；只给服务订单的券在商品订单上不列、不用，“都可以”的券照常用，顾客的券留着领到时批次写的种类；免配送费券不能给服务订单；订单种类改不了；经营方式（卖商品 / 卖服务 / 都卖）保存和校验；店铺自己送的券（充值送的赠券、粉丝群券）给店铺卖的每种订单，满减配送费券不给服务订单，只招人的店给商品订单 | 样例 S37；`TestPricingSampleS37_KindsNeverMix`、`TestServiceOffersStayOffGoodsOrders`、`TestCouponsByOrderKind`、`TestOrderKindNeverChanges`、`TestStoreModes`；店铺自己送的券（充值送、粉丝群）适用订单跟店铺卖什么：`TestStoreGivenCouponKinds`、`TestGroupGiftFollowsWhatTheStoreSells`，样例 S60 |
| 28 | 选项模板（docs/OPTION_TEMPLATE_DESIGN.md，规则 T）：会加钱的模板套到商品上变成规格组、改模板商品跟着变（id 不变）、一样选几份按加价 × 份数、不允许多份时同一选项选两次被拒；不加钱的模板只有标签、价钱改不成非 0；商品备注每家店都有、拿不掉、在最后、字数超了被拒、备注不同分两行钱一样；改模板后已下的单不变；Excel“选项模板”列；翻译一次、商品上的拷贝不另翻。第二批：单个商品改价不被模板覆盖、恢复跟模板、隐藏选项不能少于必选数、只能改自己会加钱的模板；整单备注按经营方式给（结算、代客下单、堂食扫码），不在这个方式的、单选选两个被拒，选不选金额一样，堂食每轮加的只记一次；默认选中、加几分钟不改钱；行业示例和开店自动带 | 样例 S38、S39；`TestPricingSampleS38_OptionTemplates`、`TestFreeTemplatesOnOrders`、`TestPricedTemplates`、`TestItemNote`、`TestStarterTemplatesAndTranslation`、`TestTemplatesInMenuImport`、`TestPricingSampleS39_ItemPrice`、`TestOrderNotesForTheWholeOrder`、`TestTimedChoicesAndPresets`、`TestIndustryExamples` |
| 29 | 服务订单（规则 K5–K7、BK、G）：指定 / 不指定（级别差价是系统规格）、到店取号上钟（按现价，轮钟派的人按不指定、点名的按指定）、约时预计金额按服务那天挑活动、到店取低（报价和现价）、当场加项目按现价、两位一张单、时长档和加项、点钟费、加钟、房费行（约好就有，店里免费升级按约时房费，换到大厅去掉）、顾客自己改约重选活动、店里改约留旧活动、店里停了的活动结账仍按条款给、服务订单里卖商品进服务活动门槛；取消和爽约不算销售、不占活动名额，撤销爽约再结账才算；同一时间同一个人只能约给一位（并发）；结账前看到的金额（券 + 结账打折）就是结账收的 | 样例 S37 (b)(c)、S40–S45；`TestPricingSampleS45_RotationAndNumbers`、`TestPricingSampleS40_DirectorAndAnyone`、`TestPricingSampleS41_QuoteOrToday`、`TestPricingSampleS42_TwoGuestsAndMoreTime`、`TestPricingSampleS43_PrivateRoom`、`TestPricingSampleS44_EstimateAndCheckIn`、`TestPricingSampleS37_ServiceOrders`、`TestCancelledBookingIsNoSale`、`TestBookingRace`、`TestServiceCheckoutPreviewIsWhatIsPaid` |
| 30 | 次卡、小费、提成（服务第三批，规则 BK5–BK7、G8，BALANCE_CHECK.md W21–W24）：卖卡（验证码、要经理、国家开关、和储值合算上限、新店期、冻结）、结账用卡只抵基础价（指定的差价另付）、除不尽的本金向上取整最后扣完、全部次卡付记 `credit`、次卡付的行退款退回次数、只退现金那份、卡退了的行不能再退、退卡三种原因、冷静期、国家关了旧卡照样用；小费刷卡和现金（不进营业额、现金进钱箱、整单退款不退、单独退一次）；提成改实收后按实收不含税、退款那天扣回、加钟按指定、卖卡按比例（e2e `servicepacks.cjs`） | 样例 S46–S50；`TestPricingSampleS46_SessionCard`、`TestPricingSampleS47_CardShares`、`TestPricingSampleS48_RefundCardLine`、`TestPricingSampleS49_Commission`、`TestPricingSampleS50_Tips`、`TestBalanceSamplePackLimits`、`TestPricingCheckSamplesStaffAndCards` |
| 31 | 计时场地（服务第四批，规则 G6、K5）：开台计时、点饮料、“如果现在结账”的金额就是停表后的金额、按块切（宽限、跨高峰、块按开始时刻取价、跨午夜、周末、最少几块只算一次）、暂停（台留着、别人开不了）后继续、换台（台被占不能换）、结账先停表、开错台在宽限内撤销、超过宽限不能撤销；约台的预计、到店取低（现在更贵按约时）、迟到从预约时间算并换到空台、按开台算时用新价、取消预约的台不再计时；台在用时网上不给约 | 样例 S51；`TestPricingCheckSamples`（S51 两例）、`TestPricingCheckSamplesTimed`、`TestPricingSampleS51_BilliardTable`、`TestPricingSampleS51_WithinGrace`、`TestTimedPauseAndSwitch`、`TestTimedMinimumOnce`、`TestTimedBooking` |
| 32 | 上门服务（服务第四批，规则 G7、K2、K6、D7）：约上门（存好的地址、范围外不让约、提前 2 小时）、上门费进配送费不计税不进门槛、满减和免上门费只取省得多的、到店的单没有上门费也不参加免上门费、约好后店里加了免上门费结账时换成更省的（K6）、出发 / 到达（离地址 200 米内）/ 求助不动金额、上门后加项目、改约、最后一行退款连上门费一起退、取消（e2e `home.cjs`） | 样例 S52；`TestPricingCheckSamples`（S52 四例）、`TestPricingSampleS52_HomeCleaning`、`TestHomeVisitRules`、`TestServiceOffersStayOffGoodsOrders` |
| 33 | 课程名额（服务第四批，规则 G9、BK6，BALANCE_CHECK.md W23–W25）：按周排课、老师和教室和预约互相挡、课程不能按时段约（`CLASS_BY_SESSION`）、网上名额用完排候补、店员加人、同一人不能约两次、按时取消第一位候补自动补上（网上候补要有网上名额）、加名额补候补、换老师、两人抢最后一个名额、店里取消整节课、迟取消、过了候补截止关闭并通知、签到、没来的都记缺课、撤销缺课、课包结账（扣次和撤销按 W25 记账）、退卡把扣次算作已用（e2e `classes.cjs`） | 样例 S53；`TestPricingCheckSamples`（S53）、`TestPricingCheckSamplesStaffAndCards`、`TestPricingSampleS53_ClassPack`、`TestBalanceSampleClassForfeit`、`TestClassSeats`、`TestClassUnderWay`、`TestClassLateAndWaitCut`、`TestClassForfeitCheckCatchesTampering` |
| 34 | 集运单（快递集运第一批，规则 JY1–JY11、K3、P6）：开通和唛头、预报、入库（称重、无主件、认领）、申请打包（增值服务、保价、仓储算到当天）、打包报价（每箱进位、超长附加费、只收做了的增值服务）、集运券和集运活动（限线路，商品券不上集运单、商品活动不串）、余额和储值 + 转账、店员确认转账、换线路、线路改价报价不变、过期重新报价、到付（骑手门口收、自提点取件时收并抹零）、发出前取消退回、出批次、整批轨迹、到货、取件码核销；改坏费用行能被检查抓到（e2e `parcel.cjs`）；店员点“没收到”转账，这张单退回待付款（券、余额、储值、活动名额都退回，按没有券重算），顾客重新选券付款；充值送的券用在集运单上 | 样例 S54–S57、S60；`TestFreight`、`TestPricingCheckSamplesParcel`、`TestParcelFlow`、`TestParcelQuoteHolds`、`TestParcelCashOnDelivery`、`TestParcelCancelAndPayAtPoint`、`TestParcelCheckCatches`、`TestCouponBatchParcelKinds`；余额 B-S21 `TestBalanceSampleParcelStored`；店员点“没收到”转账退回待付款再付（券、余额、储值、活动名额退回）B-S23 `TestBalanceSampleParcelTransferRefused` |
| 35 | 集运售后（快递集运第三批，规则 JY6、JY7、JY12，BALANCE_CHECK.md W26、W27）：问题件顾客自己选（照常寄出、弃件，违禁的不能照常寄出）、7 天没选按店铺默认、到期前提醒、放太久提醒后弃件；退回卖家（只有退回费和仓储两行、没有活动券、过期没付自动取消并回到问题件、店员填快递单号寄回）；理赔（整票丢失、破损、少件，建议金额，赔进余额或线下赔，不按建议或不赔要写理由，撤回申请，余额改现金和超额拒绝，到付的丢件单赔了就取消，已付的丢件单照常按商品退款）；收件人证件（加密、查看留痕、90 天后和取消时删除）；入库合并推送；平台巡检和下架线路 | 样例 S58、B-S22；`TestPricingCheckSamplesParcelAftersale`、`TestParcelProblems`、`TestParcelKeptTooLong`、`TestParcelReturn`、`TestParcelClaims`、`TestParcelLostUnpaid`、`TestParcelReceiverID`、`TestParcelMergedNews`、`TestParcelWatch`、`TestBalanceSampleParcelClaim`（e2e `parcelaftersale.cjs`） |
| 36 | 集运会员等级价（快递集运第四批，规则 JY13、JY9）：门店设等级（名称去空格、最多 3 个、不能重名、比例 50%–99.99%）、店员给会员设等级、顾客看到自己的等级；预估和报价都按等级价、运费行写明“VIP 97折”；报价后改等级报价不变；换线路按新等级；门店删掉等级回到原价；改坏比例或原价能被检查抓到 | 样例 S59；`TestPricingCheckSamplesParcelLevel`、`TestParcelLevelPrice` |
| 37 | 库存（库存第一批，规则 KC1–KC8）：打开库存和起步模板；配方按规格、选项“加”和“调整 %”、外卖才扣的包材、半成品展开；下单扣（顾客、代客、堂食、加单、平台单、服务单的商品）、拒单取消全部冲回、退货没做的冲回、做了的冲回再记退货损耗，都按原来扣的金额；账面不够照卖（卖完就停关着）、入库成本补差；卖完就停：还能做（按规格）、自动售罄、仅剩 N 份、超出整单拒绝什么都不扣、选项自己售罄；赠品不够不送；按件限量（以前的 `stock_qty`）在商品页快速改、Excel 导入导出；改坏流水能被 KC2–KC6 抓到；第一批下：店员仍然卖（代客、加单、堂食，没权限 403，顾客照旧拒绝）、每张外卖单另扣（外卖、自取各扣一次，加单不重复，堂食不扣，取消冲回）、每天补到 N 份（开店前两小时、一天一次、按最近进价）（e2e `stock.cjs`）；第一批下②：商品单独改选项用料（覆盖、不扣、恢复模板、模板再存不动商品的）、服务项目耗材结账时扣（预约、到店不扣，取消爽约不扣，不够照样预约和结账）；第一批下③：Excel 期初（先看再导入、有错一行都不导入、同一个键只导入一次、新库存品连单位条码位置预警量一起建、已有的按名称对上、7 天内整张撤销按当时平均成本退出、过期或撤过的不能再撤）、工作台“库存”（只看数量不看金额、照送货单收货，同一个键只收一次）；第二批上：盘点（盘点表、盲盘看不到账面、营业中盘按写下那一刻的账面并加回已下单未出餐、混着单位写、超线标红、复盘保留第一次、确认生效记盘盈盘亏、账面为负的盘盈按最近进价补差、交了就生效、24 小时没交作废、ABC 建议、工作台手机盘点，e2e `stock.cjs`）；第二批下：损耗（报损单按库存品或按商品配方展开、原因和必须拍照、“其他”要写说明、超过线待经理批按批准那一刻的平均成本、驳回要写原因、撤回、经理 7 天内撤销按原来的金额退回、退货损耗进报表、本周按原因 / 库存品 / 人、占进货、工作台报损看不到金额，e2e `stock.cjs`）；第三批上：进货（供应商按商户共用、菜市场 / 零买自动有、订货建议补到标准量减账面减在途按进货单位向上取整和最低起订、一个供应商一张订货单、按供应商语言生成文字不带价钱、发出后算在途、按订货单收货短缺拒收换货、单价默认订货单的、杂费不摊、送货单照片、贵了 10% 标黄推送、7 天内更正冲回再入、退回供应商按平均成本出按认的金额减欠款、欠供应商账本、还欠着不能停用、工作台只看要收的订货单看不到价钱，e2e `stock_buy.cjs`） | 样例 KC-S1–KC-S5、KC-S10–KC-S16；`TestStockSampleKCS16_Correction`、`TestBalanceSampleSupplierBooks`、`TestStockOrders`、`TestSupplierChecksCatchTampering`、`TestStockPurchaseOverHTTP`；`TestStockSampleKCS15_Waste`、`TestStockWasteRules`、`TestStockWasteOverHTTP`、`TestStockSampleKCS5_Count`、`TestStockCountOverHTTP`、`TestStockSampleKCS14_Opening`、`TestStockOpeningOverHTTP`、`TestStockWorkbenchOverHTTP`、`TestStockSampleKCS12_ItemOwnChoice`、`TestStockSampleKCS13_ServiceConsumables`、`TestStockSampleKCS11_ForceAndBag`、`TestStockDailyRefill`、`TestStockForceOverHTTP`；`TestStockCheckSamples`、`TestStockReplay`、`TestExpandAndLoops`（`internal/stock`）、`TestStockSampleKCS1_RecipeSale`、`TestStockStopAndLeft`、`TestStockSampleKCS3_BelowZero`、`TestStockSampleKCS4_Voids`、`TestStockSampleKCS10_GiftShort`、`TestStockItemLimit`、`TestStockCheckOverAll`、`TestVoidStockAndPromotionRelease` |

---

## 4. 手算样例

每个样例的每一个数都是手算的（另用一个独立脚本复核），写在 `internal/pricing/check_test.go` 的 `TestPricingCheckSamples` 里。**这些数字不能为了让测试通过去改**；如果改动让它们变了，说明算法变了，要先在文档里写清楚为什么变、新数怎么算，并经 brian 同意。

样例门店（和 PRICING_REVIEW.md 第 3 节同一家）：税 12% 不含税、服务费 5%、包装费 10.00、配送费 69.00；鸡 169.00 × 2 = 338.00，水 30.00。小计 368.00。

分摊的规矩：按各道菜还剩的钱的比例分，先都向下取整，差的几分按小数部分从大到小一分一分补，小数一样大时先补排在前面的菜。

### S1 外卖，无优惠

- 服务费 = 368.00 × 5% = 18.40（鸡 16.90、水 1.50）
- 税基 = 368.00 + 包装 10.00 + 服务费 18.40 = 396.40；税 = 396.40 × 12% = 47.568 → **47.57**
- 税分摊（权重 鸡 354.90、水 31.50、包装 10.00）：42.5898 / 3.7802 / 1.2001 → 42.58 / 3.78 / 1.20 差 1 分，鸡小数最大 → 鸡 **42.59**、水 **3.78**
- 应付 = 368.00 + 10.00 + 69.00 + 18.40 + 47.57 = **512.97**

### S2 满减 100 + 无门槛券 50（分摊到每道菜）

- 满减 100.00：鸡 100 × 338/368 = 91.8478，水 8.1522 → 91.84 + 8.15 差 1 分给鸡 → **91.85 / 8.15**；剩 246.15 / 21.85
- 券 50.00：鸡 50 × 246.15/268.00 = 45.9235，水 4.0765 → 45.92 + 4.07 差 1 分给水 → **45.92 / 4.08**
- 每道菜优惠：鸡 137.77、水 12.23；净额 200.23 / 17.77，合计 218.00
- 服务费 = 218.00 × 5% = 10.90（鸡 10.01、水 0.89）
- 税 = (218.00 + 10.00 + 10.90) × 12% = 238.90 × 12% = 28.668 → **28.67**（鸡 25.23、水 2.24）
- 应付 = 368.00 + 10.00 + 69.00 + 10.90 − 150.00 + 28.67 = **336.57**

### S3 满减 100 + 结账 9 折 + 配送费券 20 + 平台券 10 + 抹零 0.97

（测试里故意把这几条倒着传进去，证明顺序由阶段决定，和传入顺序无关。）

- 满减同 S2：91.85 / 8.15，剩 246.15 / 21.85 = 268.00
- 9 折：268.00 − 268.00 × 90% = **26.80**；鸡 26.80 × 246.15/268 = 24.615，水 2.185，小数一样大，先补前面的鸡 → **24.62 / 2.18**
- 净额 221.53 / 19.67 = 241.20；服务费 = 12.06；税 = (241.20 + 10.00 + 12.06) × 12% = 263.26 × 12% = 31.5912 → **31.59**
- 配送费 69.00 − 20.00；平台出资前应付 = 368.00 + 10.00 + 69.00 + 12.06 − 100.00 − 26.80 − 20.00 + 31.59 = 343.85
- 平台券 10.00 → 333.85；抹零 0.97 → **332.88**
- 平台券和抹零都在税后，不改变店铺的税和服务费

### S4 堂食，含税 12%，服务费 10%，8 折活动

菜：鸡 169.00、鸡 169.00（两行）、水 30.00；小计 368.00；无包装费、无配送费。

- 8 折活动减 368.00 × 20% = **73.60**，正好分成 33.80 / 33.80 / 6.00
- 净额 294.40；服务费 = 29.44（13.52 / 13.52 / 2.40）
- 含税：税 = (294.40 + 29.44) × 12/112 = 323.84 × 12/112 = 34.697 → **34.70**（只是“其中含税”，不加到应付里）
- 税分摊（权重 148.72 / 148.72 / 26.40）：15.936 / 15.936 / 2.829 → 15.93 + 15.93 + 2.82 = 34.68 差 2 分：水小数最大先补，再补第一行鸡 → **15.94 / 15.93 / 2.83**
- 应付 = 368.00 − 73.60 + 29.44 = **323.84**

### S5 第二份半价（只落在鸡上），再满 200 减 100

- 鸡 2 份，第二份半价减 169.00 × 50% = **84.50**，只落在鸡这一行，水不分
- 剩 253.50 / 30.00 = 283.50（满减门槛按这个折后金额判断）
- 满减 100.00：鸡 100 × 253.5/283.5 = 89.418，水 10.582 → 89.41 + 10.58 差 1 分给鸡 → **89.42 / 10.58**
- 每道菜优惠：鸡 173.92、水 10.58；净额 164.08 / 19.42 = 183.50
- 服务费 = 183.50 × 5% = 9.175 → **9.18**（四舍五入，逢 5 进）
- 税 = (183.50 + 10.00 + 9.18) × 12% = 202.68 × 12% = 24.3216 → **24.32**
- 应付 = 368.00 + 10.00 + 69.00 + 9.18 − 184.50 + 24.32 = **296.00**

### S6 满减 100 后改实收 300.00

- 服务费 = 268.00 × 5% = 13.40；税 = (268.00 + 10.00 + 13.40) × 12% = 34.968 → **34.97**
- 改实收前应付 = 368.00 + 10.00 + 69.00 + 13.40 − 100.00 + 34.97 = 395.37
- 改实收 300.00：抹去 **95.37**，应付 **300.00**；税仍是 34.97（改实收不改税）

### S7 含税 12%、包装费 5.00、免配送费：配送费不计税

菜 100.00，配送费 69.00 全免，无服务费。

- 税 = (100.00 + 5.00) × 12/112 = **11.25**（配送费不在税基里）
- 应付 = 100.00 + 5.00 + 69.00 − 69.00 = **105.00**
- 税分摊（权重 菜 100.00、包装 5.00）：10.714 / 0.536 → 10.71 + 0.53 差 1 分给包装 → 菜 **10.71**（各道菜的税之和 < 税，差的就是包装那一份，见 C7）

### S8 堂食 8 折后按菜退一瓶水（真库测试 `TestPricingFixDineRefundPromo`）

PRICING_REVIEW.md 问题 1 的门店：含税 12%、服务费 5%。鸡 169.00 × 2 + 水 30.00，8 折，实付 **309.12**（= 368.00 − 73.60 + 服务费 14.72）。

- 退水：顾客原因按剩下的菜重新算活动（8 折没有门槛，照样 8 折）；店铺原因活动按剩下菜品的比例保留。两种都是水 30.00 − 8 折 6.00 = 24.00，加它的服务费 1.20，含税不另加 → 建议退款 **25.20**
- 之后对账：现金退款 25.20 从钱箱应有中扣掉

---

### S9 平台单：商家出资 50 + 平台出资 20，含税（真库测试 `TestPlatformOrder`）

门店同上（税 12%），平台单一律含税，没有服务费、包装费、配送费；Grab 加价 20%、取整到 1，佣金 30%（按商家优惠后的菜品金额）。

- 平台价：鸡 169.00 × 1.2 = 202.80 → **203.00**；水 30.00 × 1.2 = **36.00**（见 S9a）
- 菜：鸡 203.00 × 2 = 406.00，水 36.00，小计 **442.00**
- 商家出资 50.00（整单，按剩下的钱分摊）：鸡 50 × 406/442 = 45.9276，水 4.0724 → 45.92 + 4.07 差 1 分，鸡小数大 → **45.93 / 4.07**；净额 360.07 / 31.93 = 392.00
- 含税：税 = 392.00 × 12/112 = **42.00**；分摊 38.5789 / 3.4211 → 38.57 + 3.42 差 1 分给鸡 → **38.58 / 3.42**
- 平台出资 20.00（税后，不改税）：顾客实付 = 442.00 − 50.00 − 20.00 = **372.00**；商家应收 = 372.00 + 20.00 = **392.00**
- 佣金 30% × 392.00 = **117.60**；预计到账 = 392.00 − 117.60 = **274.40**（`TestPlatformCommission`）

店铺原因退一瓶水：按现有店铺原因规则（第 3 节第 9 格），商家出资优惠按剩下菜品比例保留 50.00 × 406/442 = 45.9276 → **45.93**，平台出资 20.00 不变；实付 = 406.00 − 45.93 − 20.00 = **340.07**；税 = 360.07 × 12/112 = 38.5789 → **38.58**；佣金 30% × 360.07 = 108.021 → **108.02**；预计到账 360.07 − 108.02 = **252.05**。

### S10 一店多品牌：同一购物车在两个品牌下单（`TestBrandPricing`，MULTI_BRAND_DESIGN.md 第 11.3 节）

门店税 12% 含税，外卖，配送费 50.00（不计税），无包装费、服务费。菜品库：小炒肉 58.00、米饭 3.00。一品湘用库价，活动“满 100 减 15”只适用一品湘；好吃党把小炒肉改名“辣椒炒肉”、**品牌价 52.00**，活动“满 100 减 10”只适用好吃党。购物车：小炒肉 × 2 + 米饭 × 2。

- 一品湘：小计 116.00 + 6.00 = **122.00**；满减 15 分摊 15 × 116/122 = 14.2623、15 × 6/122 = 0.7377 → 14.26 + 0.73 差 1 分，米饭小数大 → **14.26 / 0.74**；净额 101.74 / 5.26；税 107.00 × 12/112 = **11.46**（10.9007 / 0.5636 → **10.90 / 0.56**）；应付 122.00 + 50.00 − 15.00 = **157.00**
- 好吃党：小计 104.00 + 6.00 = **110.00**；满减 10 分摊 9.4545 / 0.5455 → 9.45 + 0.54 差 1 分，米饭小数大 → **9.45 / 0.55**；净额 94.55 / 5.45；税 100.00 × 12/112 = **10.71**（10.1304 / 0.5839 → **10.13 / 0.58**）；应付 110.00 + 50.00 − 10.00 = **150.00**
- 好吃党没有自己的活动（一品湘的不跨品牌）：应付 110.00 + 50.00 = **160.00**；税 110.00 × 12/112 = 11.7857 → **11.79**；分摊 11.1429 / 0.6429 → 11.14 + 0.64 差 1 分，小数一样大先补排在前面的 → **11.15 / 0.64**
- 券不跨品牌：好吃党的“满 100 减 20”复购券在一品湘下同样的单，应付仍是 **157.00**，结算页不列这张券，点名要用也不用。

### S9a 外卖平台的菜品平台价（`TestPlatformPrice`，ORDER_TYPES_DESIGN.md 第 6.2 节）

平台价 = 店铺价 × (1 + 加价)，**只取整一次**：取整单位为 0 时到分（四舍五入），否则到整 1 / 5 / 10（四舍五入，正好一半进位）。算法只有 `pricing.PlatformPrice` 一处，菜单页显示的“自动”价是后端算好给的（`platform_auto`），前端不算。商家手填的平台价优先，留空才按加价自动算。

- 鸡 169.00，Grab 加价 20%：202.80 → 取整 1 = **203.00**；不取整 **202.80**；取整 5 = **205.00**；取整 10 = **200.00**
- 水 30.00 × 1.2 = **36.00**
- 99.99 × 1.125 = 112.48875 → 到分 **112.49**
- 179.99 × 1.125 = 202.48875 → 取整 1 = **202.00**（直接从原数取整；先到分 202.49 再取整也是 202，但不能两次进位）
- 无加价、取整 5：127.50 → **130.00**（正好一半进位），127.40 → **125.00**

### S10a 平台价和佣金按品牌（`TestPlatformPrice`、`TestPlatformCommission`、`TestBrandPlatformOrder`，MULTI_BRAND_DESIGN.md 第 11.4 节）

接 S10 的门店。每个品牌在 Grab 上是一家单独的店：一品湘 Grab 佣金 30%、加价 20%；好吃党 Grab 佣金 25%、加价 15%；都取整 1。平台价从**品牌价**算（没有品牌价就是库价）；商家手填的平台菜价只属于主品牌。同一单：小炒肉 × 2 + 米饭 × 2，无优惠、无包装费，含税。

- 好吃党 Grab：辣椒炒肉 52.00 × 1.15 = 59.80 → **60.00**；米饭 3.00 × 1.15 = 3.45 → **3.00**；合计 120.00 + 6.00 = **126.00**；佣金 126.00 × 25% = **31.50**；预计到账 126.00 − 31.50 = **94.50**
- 一品湘 Grab：小炒肉 58.00 × 1.2 = 69.60 → **70.00**；米饭 3.00 × 1.2 = 3.60 → **4.00**；合计 140.00 + 8.00 = **148.00**；佣金 148.00 × 30% = **44.40**；到账 148.00 − 44.40 = **103.60**
- 一品湘在 Grab 手填小炒肉 75.00 后：一品湘 Grab 报价小炒肉 **75.00**，好吃党 Grab 仍是 **60.00**
- 好吃党没开 Grab 时，好吃党的 Grab 单报价被拒（PLATFORM_OFF）；事后改好吃党 Grab 的佣金、加价，已下的单金额和佣金不变

### S11 退最后一道菜时连包装费、它的税和配送费一起退（真库测试 `TestRefundLastDishTakesFees`，brian 2026-11-27 定）

门店：税 12% 另加、服务费 5%、包装费 10.00、配送费 69.00（不计税）。规则：这次退完后单上再没有没退的菜，建议金额 = 还没退的全部（应付 − 之前退的）；店员仍可改小。之前每道菜的建议金额只是“这道菜的那份”，包装费那份从来不在任何一道菜里，所以没有活动的单全部退完会少退包装费和它的税（有活动的单本来就封顶到“还没退的”，结果一样）。

- A 自取，茶 69.00 + 水 30.00：服务费 4.95，税 12% × (99.00 + 10.00 + 4.95 = 113.95) = 13.674 → 13.67，应付 **127.62**
  - 先退水：只剩茶的单 = 69.00 + 10.00 + 3.45 + 税 12% × 82.45 = 9.894 → 9.89 = 92.34，建议 127.62 − 92.34 = **35.28**
  - 再退茶（最后一道）：茶自己那份 = 127.62 − 只剩水的单（30.00 + 10.00 + 1.50 + 税 12% × 41.50 = 4.98 = 46.48）= 81.14；改后建议 = 还没退的 127.62 − 35.28 = **92.34**（多出的 11.20 = 包装费 10.00 + 它的税 1.20）；合计退 127.62 = 应付
- B 同样的单，水只退了 30.00：退茶时建议 127.62 − 30.00 = **97.62**，店员改成 92.34 也可以
- C 外卖只点茶：69.00 + 3.45 + 10.00 + 税 9.89 + 配送费 69.00 = **161.34**；退茶（最后一道）建议 **161.34**（茶自己那份只有 161.34 − (10.00 + 1.20 + 69.00) = 71.14）

---

### S12 第二份半价的单分次退款（真库测试 `TestRefundSplitSamples_S12_S13`，规则 D7a，brian 2026-11-28 定）

门店：自取，税 12% 另加、服务费 5%、包装费 10.00。三瓶水每瓶 30.00，水第二份半价。规则：这次的建议金额 = “去掉之前退过的菜的单” − “再去掉这次的菜的单”。

| | 菜 | 优惠 | 服务费 | 包装 | 税 | 应付 |
|---|---|---|---|---|---|---|
| 3 瓶，第二份半价 | 90.00 | −15.00 | 75.00 × 5% = 3.75 | 10.00 | 88.75 × 12% = 10.65 | **99.40** |
| 2 瓶，第二份半价 | 60.00 | −15.00 | 45.00 × 5% = 2.25 | 10.00 | 57.25 × 12% = 6.87 | **64.12** |
| 1 瓶 | 30.00 | 0 | 1.50 | 10.00 | 41.50 × 12% = 4.98 | **46.48** |

- 退第 1 瓶：99.40 − 64.12 = **35.28**
- 退第 2 瓶：64.12 − 46.48 = **17.64**（改之前程序又给 35.28，两次共 70.56，比一次退两瓶的 52.92 多退 17.64）
- 退第 3 瓶（最后一道，S11）：还没退的全部 = 99.40 − 35.28 − 17.64 = **46.48**
- 一次退两瓶：99.40 − 46.48 = **52.92** = 35.28 + 17.64
- 菜品活动不分谁的原因，剩下的菜按份数重新算，所以店铺原因和顾客原因一样

### S13 满减的单分次退款（同一个测试）

同样的门店和三瓶水，活动换成满 90 减 15，下单也是 **99.40**。

- **顾客原因**（剩下的菜不到门槛，活动没了）：2 瓶没活动 = 60.00 + 3.00 + 10.00 + 税 73.00 × 12% = 8.76 = **81.76**
  - 退第 1 瓶：99.40 − 81.76 = **17.64**
  - 退第 2 瓶：81.76 − 46.48 = **35.28**（改之前又给 17.64，两次共 35.28，比一次退两瓶的 52.92 少退 17.64）
  - 退第 3 瓶：**46.48**
- **店铺原因**（活动按剩下的菜的比例保留）：
  - 剩 2 瓶：活动留 15.00 × 60/90 = 10.00，单 = 50.00 + 2.50 + 10.00 + 税 62.50 × 12% = 7.50 = **70.00**，退 99.40 − 70.00 = **29.40**
  - 剩 1 瓶：活动留 15.00 × 30/90 = 5.00，单 = 25.00 + 1.25 + 10.00 + 税 36.25 × 12% = 4.35 = **40.60**，退 70.00 − 40.60 = **29.40**
  - 退第 3 瓶：**40.60**；三次合计 99.40

### S14 骑手少收的单只能退收到的（真库测试 `TestRefundOnlyWhatWasReceived`，规则 D7b，brian 2026-11-28 定）

外卖只点一杯茶，应付 **161.34**（样例 S11 的 C）。

- 骑手收到 0：实收 0，可退 **0**，退款被拒（`REFUND_NOT_PAID`）。改之前能退 161.34
- 骑手收到 100.00：实收 100.00，退茶（最后一道）建议 **100.00**，不能多
- 骑手收到 161.34：已付，建议 **161.34**，和原来一样；骑手多收（170.00）也算已付，多的在核款时看
- 店铺余额付了 50.00，还要收 111.34，骑手收到 100.00：实收 = 50.00 + 100.00 = **150.00**；全部退回时现金那份 = ⌊15000 × 10000 ÷ 15000⌋ = **100.00**，余额那份 **50.00** 回余额（比例按实收 150.00 算，不按应付 161.34）

### W-S1、W-S2、W-S3 店铺余额付的单按菜退款（`TestRefundSplitSamples`、`TestMulDivFloorSamples`；REFUND_BALANCE_DESIGN.md 第 11 节）

退款金额照旧按退菜规则算；这一笔里“现金那份”按**累计目标法**：现金那份 = ⌊(之前退的 + 这次退的) × 现金实付 ÷ 应付⌋ − 之前现金那份（没付清的单把“应付”换成“实收”，见 S14），其余是余额那份（必须回余额）。向下取整，所以现金永远不会多退一分，全部退完时两份各自正好退完。这几步在 `refundSplit`（`internal/app/wallet.go`），所以样例写在 `internal/app/wallet_internal_test.go`。

- **W-S1**：应付 150.00 = 余额 50.00 + 现金 100.00，退 60.00：现金 ⌊6000 × 10000 ÷ 15000⌋ = **40.00**，余额 **20.00**；再退剩下的 90.00：现金 ⌊15000 × 10000 ÷ 15000⌋ − 40.00 = **60.00**，余额 30.00。合计现金 100.00、余额 50.00
- **W-S2**：应付 299.00 = 余额 50.00 + 现金 249.00，先退 99.99：现金 ⌊9999 × 24900 ÷ 29900⌋ = ⌊8326.93⌋ = **83.26**，余额 **16.73**；再退 199.01：现金 24900 − 8326 = **165.74**，余额 **33.27**。合计正好 249.00 和 50.00
- **W-S3**（真库 `TestStoreCreditOrderShrinks`）：用余额付了一部分后退菜让应付小于已用余额：先减还没收的现金到 0，再把多出的余额退回，订单最后 应付 = 用余额付的、还要收 0，取走时记“店铺余额”
- 另外几个边界：没用余额 → 全是现金；全用余额 → 现金 0；应付 0.03 = 余额 0.01 + 现金 0.02，一分一分退：现金 0、0.01、0.01

### SV-S1 到 SV-S7 储值（`TestStoredTakeSamples`、`TestStoredRefundSplitSamples`、`TestCashoutPaySamples`、`TestCreditGiveBackSamples`；STORED_VALUE_DESIGN.md 第 11 节）

储值不进计价引擎，几步拆分都在 `internal/app/wallet.go`（`storedTake`、`creditGiveBack`、`storedRefundSplit`）和 `stored.go`（`cashoutPay`），样例写在 `internal/app/wallet_internal_test.go`。

- **SV-S1**：充 1000.00 送 200.00，用储值 300.00：赠送 ⌊30000 × 20000 ÷ 120000⌋ = **50.00**，本金 **250.00**；剩本金 750.00、赠送 150.00
- **SV-S2**：本金 1000.00、赠送 150.00，用 99.99：赠送 ⌊9999 × 15000 ÷ 115000⌋ = ⌊1304.217⌋ = **13.04**，本金 **86.95**
- **SV-S3**：订单 300.00 = 本金 250.00 + 赠送 50.00，先退 100.00：本金 ⌊10000 × 25000 ÷ 30000⌋ = **83.33**，赠送 **16.67**；再退 200.00：本金 25000 − 8333 = **166.67**，赠送 **33.33**；合计正好 250.00 和 50.00
- **SV-S4**：订单 500.00 = 现金 100.00 + 退款余额 100.00 + 本金 250.00 + 赠送 50.00，先退 99.99：现金 ⌊1999.8⌋ = **19.99**、本金 ⌊4999.5⌋ = **49.99**、退款余额 **19.99**、赠送 9999 − 1999 − 4999 − 1999 = **10.02**；再退 400.01：现金 **80.01**、本金 **200.01**、退款余额 **80.01**、赠送 **39.98**；四份各自正好退完
- **SV-S5**：充 1000.00 送 200.00，用了 300.00（本金 250.00 + 赠送 50.00），退储值：顾客原因 750.00 − 50.00 = **700.00**，门店原因 **750.00**；剩的赠送 150.00 作废
- **SV-S6**：充 100.00 送 100.00，用了 180.00（各 90.00），剩各 10.00：顾客原因 max(0, 10.00 − 90.00) = **0.00**（本金 10.00 记扣回），门店原因 **10.00**
- **SV-S7**（2026-11-27 改，`TestCreditGiveBackSamples`）：订单 200.00 = 退款余额 50.00 + 储值 120.00（本金 100.00 + 赠送 20.00）+ 到付 30.00，退菜后变 110.00：到付减到 0，再把 60.00 按这张单用掉的 170.00 拆：本金 ⌊6000 × 10000 ÷ 17000⌋ = ⌊3529.41⌋ = **35.29**、退款余额 ⌊6000 × 5000 ÷ 17000⌋ = ⌊1764.70⌋ = **17.64**、赠送 6000 − 3529 − 1764 = **7.07**；订单 110.00 = 32.36 + 64.71 + 12.93

### S15 活动改了，旧单退款不变（真库测试 `TestPricingSampleS15_OrderKeepsItsPromotion`，规则 D7c）

门店同 S12（自取，税 12% 另加、服务费 5%、包装费 10.00）。四瓶水每瓶 30.00，活动“满 90 减 15”。

| | 菜 | 优惠 | 服务费 | 包装 | 税 | 应付 |
|---|---|---|---|---|---|---|
| 4 瓶，减 15 | 120.00 | −15.00 | 105.00 × 5% = 5.25 | 10.00 | 120.25 × 12% = 14.43 | **134.68** |
| 3 瓶，减 15 | 90.00 | −15.00 | 3.75 | 10.00 | 88.75 × 12% = 10.65 | **99.40** |

- 顾客原因退一瓶：剩 3 瓶 90.00 仍到下单时的门槛 90，仍减 15：134.68 − 99.40 = **35.28**
- 下单之后店铺把活动改成“减 5”、把门槛提到 200、把活动结束、或者又建了一个更大的活动，这张单都还是退 **35.28**
- 改之前：活动改成减 5 后，3 瓶按现在的活动算 = 85.00 + 4.25 + 10.00 + 税 99.25 × 12% = 11.91 = 111.16，只退 134.68 − 111.16 = 23.52，少退 11.76；门槛提到 200 后活动没了，3 瓶 = 90.00 + 4.50 + 10.00 + 税 104.50 × 12% = 12.54 = 117.04，只退 17.64，少退 17.64
- 堂食（`TestDineRefundStaysWithItsPromotion`）：打 8 折结账的桌单退一瓶水 = 30.00 × 80% = 24.00，加它的 5% 服务费 1.20 = **25.20**；结账后店铺新开了 5 折活动，退款仍是 25.20

### S16 预付单加菜，骑手只收差额（真库测试 `TestPricingSampleS16_PrepaidOrderAddon`，规则 P1）

门店：税 12% 另加、服务费 5%、包装费 10.00、配送费 69.00（不计税）。

| | 菜 | 服务费 | 包装 | 税 | 配送费 | 应付 |
|---|---|---|---|---|---|---|
| 外卖一杯茶，下单时线上已付 | 69.00 | 3.45 | 10.00 | 82.45 × 12% = 9.89 | 69.00 | **161.34** |
| 加一瓶水 | 99.00 | 4.95 | 10.00 | 113.95 × 12% = 13.67 | 69.00 | **196.62** |

- 加菜后订单回到未付，还要收 196.62 − 161.34 = **35.28**；骑手收到 35.28 后订单已付，实收 196.62
- 当天对账：线上 **161.34**，现金 **35.28**（其中补收 35.28，在骑手手里），合计 **196.62**；全部退款最多退 196.62
- 加了水又在出餐前退掉：应付回到 161.34，订单又是已付，不用再收
- 自取同理：茶 69.00 + 3.45 + 10.00 + 税 9.89 = **92.34** 已付，加水后 99.00 + 4.95 + 10.00 + 税 13.67 = **127.62**，取餐时收现金 **35.28**，算店里收的现金
- 三张单（两张外卖一张自取，其中一张把水退了）合计：线上 161.34 × 2 + 92.34 = **415.02**，现金 35.28 × 2 = **70.56**

### S17 骑手少收的单：补收了，或者差额不收了（真库测试 `TestPricingSampleS17_ShortCollectionSettled`，规则 P2、P3）

外卖一杯茶货到付款 **161.34**，骑手只收到 100.00。

- 处理前：订单未付，当天营业额 0；骑手收的现金 100.00，少收 **61.34**
- “补收了”：订单已付；现金营业额 **161.34**，其中店里补收 **61.34**；骑手交回 100.00 后钱箱应有 61.34 + 100.00 = **161.34**；可退 161.34
- 另一张同样的单选“差额不收了”：订单已付；这张单的现金营业额 **100.00**，不收 **61.34**；可退最多 **100.00**
- 两张合计：现金营业额 161.34 + 100.00 = **261.34**；骑手收的现金 200.00（第二张的 100.00 还没交回）；钱箱应有 61.34 + 100.00 = **161.34**；按品牌相加 = 合计（规则 R）

### S18 退进余额后改成现金：按改的那天算现金（真库测试 `TestPricingSampleS18_RefundCashDay`，规则 P3）

前天一张自取单退了 20.00 进顾客的店铺余额，今天改成退现金。

- 前天的对账：退款 20.00，现金退款 **0**（那天钱箱没出钱）
- 今天的对账：现金退款 **20.00**
- 改之前：这 20.00 算在前天的现金退款里，两天的钱箱都对不上

### S19 第二件半价按两件一组算，第三、第五件原价（真库测试 `TestPricingSampleS19_SecondHalfInPairs`，商品营销）

门店同 S12：自取，税 12% 另加、服务费 5%、包装费 10.00，水每瓶 30.00，水第二件半价。每两件一组，每组里便宜的那件半价；单出来的那件原价。

| | 商品 | 优惠 | 服务费 | 包装 | 税 | 应付 |
|---|---|---|---|---|---|---|
| 3 瓶（第 3 瓶原价，同 S12） | 90.00 | −15.00 | 3.75 | 10.00 | 10.65 | **99.40** |
| 4 瓶（第 2、4 瓶半价） | 120.00 | 2 × −15.00 = −30.00 | 90.00 × 5% = 4.50 | 10.00 | 104.50 × 12% = 12.54 | **117.04** |
| 5 瓶（第 5 瓶原价） | 150.00 | −30.00 | 120.00 × 5% = 6.00 | 10.00 | 136.00 × 12% = 16.32 | **152.32** |

商品限购（每单限购、每人每天限购，`internal/app/item_limits.go`）不是优惠：它只在报价、下单、加单、堂食点单时拦住超出的数量（错误码 `ITEM_LIMIT`），不进计价引擎，订单上不留任何记录，所以退货、退款、重放验算都不读它。场景测试里每一步（到上限的单、被拦下的加单、退一件后再加单）都 `checked`。平台订单不受本店限购管。

### S20 买赠：买茶送水，赠品是 0 元的行（真库测试 `TestPricingSampleS20_BuyOneGetAnother`，规则 D16，brian 2026-11-28 定）

门店同 S12：自取，税 12% 另加、服务费 5%、包装费 10.00；茶 69.00，水 30.00。活动：每买 1 杯茶送 1 瓶水；另有满 150 减 20。brian 定：买几件送几件；赠品卖完或下架时照常下单，只是不送。

赠品不是优惠：订单里多一行水，单价 0、小计 0，标“赠送”，不出现在优惠明细里。

| 步骤 | 商品小计 | 优惠 | 服务费 | 包装 | 税 | 应付 |
|---|---|---|---|---|---|---|
| 2 杯茶，送 2 瓶水（赠品原价 60.00 不算进小计，138.00 不到 150，没有满减） | 138.00 | 0 | 6.90 | 10.00 | 154.90 × 12% = 18.59 | **173.49** |
| 2 杯茶 + 自己买 1 瓶水，送 2 瓶水（168.00 满 150 减 20） | 168.00 | −20.00 | 148.00 × 5% = 7.40 | 10.00 | 165.40 × 12% = 19.85 | **185.25** |
| 第一张单退 1 杯茶（顾客原因），赠的水跟着退 1 瓶 | 69.00 | 0 | 3.45 | 10.00 | 82.45 × 12% = 9.89 | **92.34** |
| 再加单 1 杯茶，又送 1 瓶水 | 138.00 | 0 | 6.90 | 10.00 | 18.59 | **173.49** |
| 店员手动退掉 1 瓶赠的水 | 138.00 | 0 | 6.90 | 10.00 | 18.59 | **173.49**（不变） |
| 取走后把 2 杯茶都退款 | | | | | | 退 **173.49**（买的都退完，全额退） |

第二行的分摊：20.00 按 138 : 30 分给茶 16.43、买的水 3.57，赠的水 0；服务费茶 6.08、水 1.32；税茶 127.65 × 12% = 15.32、水 27.75 × 12% = 3.33、包装费 1.20。

买赠不进计价引擎（引擎只看到一行 0 元的商品），引擎算法和 `web/src/dishPromo.ts` 都没改；验算器多了 D16。
### S21 图片识别导入的规格商品，再次导入改价，撤销（真库测试 `TestPricingSampleS21_ImageImport`，MENU_IMAGE_IMPORT_DESIGN.md 第 11 节）

价目表上印“牛肉面 小份 180 / 大份 240”。导入写成：商品价 180.00（最低的那个），一个必选规格组，小份 +0、大份 +60.00（240 − 180）。门店同 S12：自取，税 12% 另加、服务费 5%、包装费 10.00。图片导入不进计价引擎，只写商品价和规格加价；下面三行验的是写进去的数被引擎照常用。

| | 商品 | 服务费 | 包装 | 税 | 应付 |
|---|---|---|---|---|---|
| 大份 × 2 | (180.00 + 60.00) × 2 = 480.00 | 24.00 | 10.00 | 514.00 × 12% = 61.68 | **575.68** |
| 再次导入把价格改成 190 后，大份 × 1 | 190.00 + 60.00 = 250.00 | 12.50 | 10.00 | 272.50 × 12% = 32.70 | **305.20** |
| 撤销那次改价后，大份 × 1 | 180.00 + 60.00 = 240.00 | 12.00 | 10.00 | 262.00 × 12% = 31.44 | **293.44** |

改价和撤销之后，前面已经下的单金额不变（订单存的是自己的快照），每一步都 `checked`。卖出过的商品撤销导入时不会被移除。

价格文字怎么变成金额（`parseMenuPrice`，`TestParseMenuPrice` 里逐条手算）：₱95 → 95.00，180P → 180.00，1,200 → 1200.00，1.200,50 → 1200.50，12,50 → 12.50，12K → 12000.00；“时价”、“95-120”、“95/110”、两个数字、0、超过一千万的一律不认，这一行标成“需要补充”，由商家自己填，**程序不猜价格**。

### S22 班次报表：销售按下单时间，收款按收到钱的时间（真库测试 `TestPricingSampleS22_ShiftReport`，规则 SH1–SH4）

含税的店（服务费 5%、包装费 10.00），三个班：早班 08:00–17:00、中班 17:00–00:00、晚班 00:00–08:00。班次日 D 是 D 日 08:00 到次日 08:00。都是自取、付现金：

- 一杯茶 = 69.00 + 10.00 + 3.45 = **82.45**；一份鸡 = 169.00 + 10.00 + 8.45 = **187.45**；一瓶水 = 30.00 + 10.00 + 1.50 = **41.50**

| 单 | 下单 | 付款 | 销售算哪个班 | 收款算哪个班 |
|---|---|---|---|---|
| A 茶 82.45 | D 09:00 | D 09:30 | 早班 | 早班 |
| B 鸡 187.45 | D 16:50 | D 17:10 | 早班 | 中班 |
| C 水 41.50 | D 23:00 | 次日 01:00 | 中班 | 晚班 |
| D 茶（拒单） | 次日 02:00 | 没付 | 晚班，只记“取消和拒单” 1 张 | 无 |
| E 茶 82.45 | D 07:00 | D 07:05 | **前一天**的晚班 | 前一天的晚班 |

另外 D 日 18:00 退了 A 单 20.00 现金（算中班的退款）。

| 班次日 D | 订单数 | 销售额 | 收款 | 退款 | 净收款 | 钱箱应有 |
|---|---|---|---|---|---|---|
| 早班 | 2 | 82.45 + 187.45 = **269.90** | **82.45** | 0 | 82.45 | 82.45 |
| 中班 | 1 | **41.50** | **187.45** | **20.00** | 167.45 | 167.45 |
| 晚班 | 0（拒单 1） | 0 | **41.50** | 0 | 41.50 | 41.50 |
| 全天 | 3 | **311.40** | **311.40** | 20.00 | **291.40** | 291.40 |

- 前一个班次日：晚班 1 单，销售 82.45，收款 82.45
- 对账页按自然日：D 日收款 = A + B + E = 82.45 + 187.45 + 82.45 = **352.35**，次日 = C = **41.50**。两个自然日 352.35 + 41.50 = **393.85** = 两个班次日 82.45 + 311.40
- 同样五张单，班次改成 上午 00:00–12:00、下午 12:00–22:00（22:00 以后没有班）：班次日 = 自然日。D 日上午 2 单 164.90（收 164.90），下午 1 单 187.45（收 187.45，退 20.00），班次外 1 单 41.50（没收款），全天销售 **393.85**、收款 **352.35**，和对账页 D 日一分不差（`TestShiftReportMatchesReconciliation`）

### S23 预付单加菜，差额用店铺余额付（真库测试 `TestBalanceSamplePrepaidAddonFromBalance`，规则 P4、P5，codex 第二次审查 H3、N1；也是 BALANCE_CHECK.md 的 B-S11）

门店同 S16。顾客在店里有储值：本金 1,000.00 + 赠送 200.00 = 1,200.00，没有退款余额。

| 单 | 经过 | 余额付 | 其他方式收到 | 顾客剩余（本金 + 赠送） |
|---|---|---|---|---|
| A 外卖 | 茶线上预付 161.34，加水后 196.62，差 35.28，用余额付 | 35.28 = 本金 29.40 + 赠送 ⌊3528 × 20000 ÷ 120000⌋ = 5.88 | 线上 161.34，骑手不用收 | 970.60 + 194.12 |
| B 外卖 | 同 A，然后出餐前把水退了：应付回到 161.34 | 35.28 全部退回（本金 29.40、赠送 5.88） | 线上 161.34 | 970.60 + 194.12 |
| C 自取 | 茶线上预付 92.34，加水后 127.62，差 35.28，用余额付 | 35.28（仍是 5:1：29.40 + 5.88） | 线上 92.34，柜台不用收 | 941.20 + 188.24 |
| D 外卖 | 同 A，但没用余额，骑手只收到 20.00 | 不能再用（`CREDIT_AT_DOOR`） | 线上 161.34 + 骑手 20.00 + 店里补收 15.28 | 941.20 + 188.24 |
| E 外卖 | 老代码余额付了 35.28 但单子还是“未付”，送达 | 35.28 | 线上 161.34（老代码改成“店铺余额”付、收到 0） | 911.80 + 182.36 |
| F 自取 | 老代码：茶预付 92.34 后，余额又扣了整单 127.62（本金 106.35、赠送 21.27）；取餐时退回多扣的 92.34：本金 ⌊9234 × 10635 ÷ 12762⌋ = 76.95，赠送 15.39 | 35.28（本金 29.40、赠送 5.88） | 线上 92.34 | 882.40 + 176.48 |

- 每张已付的单：余额付的 + 其他方式收到的 = 应付（P4）；付款方式都还是“线上”（P5）
- 改之前：A 用余额会扣 196.62（多扣 161.34），送达时卡在数据库检查（`topup_cash` 变负）；B 退了水余额一分不退；E 对账里线上少 161.34
- 当天对账：线上 161.34 × 4 + 92.34 × 2 = **830.04**，储值 35.28 × 4 = **141.12**，现金 **35.28**（D 的差额），合计 **1,006.44**；店里收的现金 **15.28**，骑手收的 **20.00**

### S24 接单前退掉的菜，接单后仍是退掉的（真库测试 `TestPricingSampleS24_VoidBeforeAccept`，codex 第二次审查 M2）

门店同 S16，顾客下单外卖茶 + 水 = **196.62**，商家接单前把水退了：**161.34**。接单后水仍是“已退”，应付仍是 161.34。再加一杯茶：两杯茶 138.00，服务费 6.90（每杯 3.45），包装费 10.00，税 154.90 × 12% = 18.588 → **18.59**，配送费 69.00，应付 **242.49**；两杯茶各自的税 = 18.59 − 包装费的 1.20 = 17.39，平分 8.695，先都取 8.69，剩的 1 分给前一杯：**8.70、8.69**（`TestPricingCheckSamples` 同一组数）。改之前：接单把水改回“已做好”，重放算出 196.62 和存的 161.34 对不上，再加单会算成 277.77（多 35.28）。

### S25 预付单改成现金付，差额只算一次（真库测试 `TestPricingSampleS25_CorrectedToCash`，规则 P3，codex 第二次审查 M3）

自取茶线上预付 **92.34**，加水后 **127.62**，取餐时柜台收现金 **35.28**。对账：线上 92.34、现金 35.28、店里收的现金 35.28。店员把付款方式改成“现金”（其实整单都付的现金）：现金 **127.62**，店里收的现金 = (127.62 − 35.28) + 35.28 = **127.62**，钱箱应有 **127.62**。改之前店里收的现金算成 127.62 + 35.28 = 162.90，35.28 算了两次。

### S26 河马平台月结不算外卖平台自己出的优惠（真库测试 `TestSettlementLeavesOutDeliveryPlatforms`，codex 第二次审查 H4）

上个月：一张 Grab 单，Grab 自己出 10.00 优惠；一张自取单，用了河马平台券 5.00。河马平台给门店的月结 = **1 张单、5.00**（Grab 那 10.00 由 Grab 给门店，见 ORDER_TYPES_DESIGN.md 第 9.1 节）；本月平台券统计也不因为 Grab 单变。改之前月结是 2 张单、15.00。已经写好的旧月结用 `pricecheck -settlement-audit` 列出来（只读）：这张会显示“金额 15.00，应为 5.00，多算 10.00”；已付的月结要手动更正。

### S27 预付单退货后变小，多收的钱退给顾客（真库测试 `TestPricingSampleS27_PrepaidVoidGivesBack`，规则 P6，codex 第二次审查 N3）

门店同 S16。代客下单自取茶 + 水，GCash 预付 **127.62**（99.00 + 服务费 4.95 + 包装费 10.00 + 税 113.95 × 12% = 13.67）。顾客取餐前把水退了：茶 69.00 + 3.45 + 10.00 + 税 82.45 × 12% = 9.89 = **92.34**（`TestPricingCheckSamples` 同一组数：茶的税 72.45 × 12% = 8.694 → 8.69，水的税 31.50 × 12% = 3.78，包装费的税 1.20）。

| 步骤 | 应付 | 多收 | 已退 | 还要退 | 能不能记“已退” |
|---|---|---|---|---|---|
| 退掉水，顾客还没取 | 92.34 | 127.62 − 92.34 = **35.28** | 0 | 35.28 | 不能（`OVERPAID_NOT_YET`） |
| 顾客取走 | 92.34 | 35.28 | 0 | 35.28 | 能；实收仍是 127.62 |
| 退 20.00（同一次按两下只记一次） | 92.34 | 35.28 | 20.00 | **15.28** | 再退 16.00 不行（超过还要退的） |
| 再退 15.28 | 92.34 | 35.28 | 35.28 | 0 | 不能再记（`NOT_OVERPAID`） |

- 当天对账：线上 **92.34**（营业额按应付），多收 **35.28**、已退 **35.28**，退款后净额仍是 92.34；还没退时“还要退 35.28（1 单）”
- 之后按商品退茶：最多退 **92.34**（应付），不是 127.62
- 改之前：35.28 两边都不见，对账线上只有 92.34，系统里也没有地方记退给顾客的钱

### S28 预付单取消，预付的全部退给顾客，不算营业额（真库测试 `TestPricingSampleS28_PrepaidCancelledGivesAllBack`，规则 P3、P6，brian 2026-11-29 定）

同 S27 下单 **127.62**，店员把付款方式改成“现金”：对账现金 127.62，钱箱应有 **127.62**。然后取消：

- 应付算 0，多收 = 127.62 − 0 = **127.62**，马上能记“已退”
- 对账：营业额 **0**、0 单，现金行 0；多收 127.62（现金 127.62），钱箱应有 = 0 + 127.62 = **127.62**（钱还在钱箱里）
- 当面退现金 127.62：已退 127.62，钱箱应有 = 0 + 127.62 − 127.62 = **0.00**，营业额 0
- 加单的差额用店铺余额付过的，取消时余额那份自己退回，要按原方式退的只有预付的那笔（BALANCE_CHECK.md 样例 B-S12：预付 92.34 + 余额 35.28，取消后还要退 **92.34**）
- 拒单同理：茶一杯 GCash 预付 **92.34**，拒单后还要退 92.34（`TestOverpaidOnlyForOrdersPaidInAdvance`）；到店付款的单退了水没有多收
- 改之前：取消后对账照样算 127.62 营业额，钱退了系统里也看不出来

### S29 满减 100 + 进群礼无门槛券 20（真库测试 `TestPricingSampleS29_GroupJoinGift`，docs/CUSTOMER_GROUP_DESIGN.md 第 13 节的 GR-S1）

群券就是店铺券：进群礼是一张 `store_free`，和满减活动叠加，顺序同 S2。

- 满减 100.00：鸡 91.85、水 8.15（和 S2 一样）；剩 246.15 / 21.85，合计 268.00
- 进群礼 20.00：鸡 20 × 246.15 / 268.00 = 18.3694，水 1.6306 → 18.36 + 1.63 差 1 分，鸡小数大 → 鸡 **18.37**、水 **1.63**
- 每件优惠：鸡 **110.22**、水 **9.78**；净额 227.78 / 20.22，合计 248.00
- 服务费 = 248.00 × 5% = **12.40**（鸡 11.389、水 1.011 → 11.38 + 1.01 差 1 分给鸡 → **11.39 / 1.01**）
- 税 = (248.00 + 10.00 + 12.40) × 12% = 270.40 × 12% = 32.448 → **32.45**（权重 鸡 239.17、水 21.23、包装 10.00：28.7022 / 2.5478 / 1.2001 → 28.70 / 2.54 / 1.20 差 1 分，水小数最大 → **28.70 / 2.55** / 1.20）
- 应付 = 368.00 + 10.00 + 69.00 + 12.40 − 120.00 + 32.45 = **371.85**

### S30 抢到的满 300 减 40 券 + 进群礼无门槛券 20，没有活动，退群后下单（真库测试 `TestPricingSampleS30_GroupRushAndGift`，设计文档的 GR-S2）

两张券按券的固定顺序：满减券在前、无门槛券在后；满减券的门槛按商品原价 368.00 算（≥ 300）。退群不收回已经领的券（Q7）。

- 满减券 40.00：鸡 40 × 338 / 368 = 36.7391，水 3.2609 → 36.73 + 3.26 差 1 分给鸡 → **36.74 / 3.26**；剩 301.26 / 26.74，合计 328.00
- 无门槛券 20.00：鸡 20 × 301.26 / 328.00 = 18.3695，水 1.6305 → 18.36 + 1.63 差 1 分给鸡 → **18.37 / 1.63**
- 每件优惠：鸡 **55.11**、水 **4.89**；净额 282.89 / 25.11，合计 308.00
- 服务费 = 308.00 × 5% = **15.40**（鸡 14.1445、水 1.2555 → 14.14 + 1.25 差 1 分，水小数大 → **14.14 / 1.26**）
- 税 = (308.00 + 10.00 + 15.40) × 12% = 333.40 × 12% = 40.008 → **40.01**（权重 297.03、26.37、10.00：35.6454 / 3.1646 / 1.2001 → 35.64 / 3.16 / 1.20 差 1 分，鸡小数最大 → **35.65 / 3.16** / 1.20）
- 应付 = 368.00 + 10.00 + 69.00 + 15.40 − 60.00 + 40.01 = **442.41**
- 同一位顾客再用一张群专享“满 300 减 40”和一张店铺页领的“满 300 减 40”，同一购物车各下一单：两单应付、每件的优惠/服务费/税、优惠明细逐项一样

两个样例的每个数都是手算的，另用一个独立的小脚本（不调程序，按同样的分摊规矩）复核过，一分不差；那个脚本顺带算出 S2 也一分不差。

### S31 顾客原因退菜重新挑活动：同一个活动只用存下来的条款（真库测试 `TestPricingSampleS31_SamePromotionKeepsItsTerms`，规则 D7c，2026-12-01 审查 D1）

门店同 S16（自取，税 12% 不含税、服务费 5%、包装费 10.00）。活动“满 100 减 20”，自取茶 + 两瓶水：

- 下单：129.00 − 20.00 = 109.00；20.00 按 69 : 60 分：10.6977 / 9.3023 → 10.69 + 9.30 差 1 分，茶小数大 → 茶 **10.70**、水 **9.30**；服务费 109.00 × 5% = **5.45**（2.915 / 2.535，小数一样，给前一道 → 2.92 / 2.53）；税 (109.00 + 10.00 + 5.45) × 12% = 14.934 → **14.93**（权重 61.22 / 53.23 / 10.00：7.3444 / 6.3859 / 1.1997 → 7.34 + 6.38 + 1.19 差 2 分，给包装费和水 → **7.34 / 6.39** / 1.20）；应付 **139.38**
- 店铺把这个活动改成“满 50 减 10”。接单后顾客原因退一瓶水：剩 99.00，按订单存下来的“满 100 减 20”不够门槛，不减；服务费 4.95，税 113.95 × 12% = 13.674 → 13.67，应付 **127.62**（和 S27 同一组数）
- 如果店里同时还有别的活动“满 90 减 5”，就换到它：5.00 按 69 : 30 分：3.4848 / 1.5152 → 3.48 + 1.51 差 1 分给水 → **3.48 / 1.52**；净额 94.00，服务费 **4.70**（3.276 / 1.424 → 3.28 / 1.42），税 (94.00 + 10.00 + 4.70) × 12% = 13.044 → **13.04**（权重 68.80 / 29.90 / 10.00：8.2535 / 3.5869 / 1.1996 → **8.25 / 3.59** / 1.20），应付 **121.74**
- 改之前：重新挑活动时把订单自己的活动按**现在的**条款“满 50 减 10”算，89.00 应付 **115.86**，顾客退一瓶水反而少付了 11.76，店铺吃亏

### S32 退进余额后改成现金：退款那天的对账不变（真库测试 `TestPricingSampleS32_RevokedRefundKeepsItsDay`，规则 P3，2026-12-01 审查 J3）

含税门店，自取鸡一份，取走后按菜退 **20.00** 进店铺余额（顾客当面同意）。两天后顾客要现金，店员把这笔退款改成现金：

- 退款那天的对账：退款合计 **20.00**，其中退进余额 **20.00**、现金 **0**，钱箱退出 **0**；改成现金前后完全一样
- 改的那天（今天）：钱箱退出现金 **20.00**；今天没有新的退款，退款合计 **0**
- 今天的账单：已退 **20.00**，其中“退进余额” **20.00**（这一笔先进了余额、再从余额里换成现金，见 BALANCE_CHECK.md B-S14）
- 改之前：改成现金后，退款那天的退款明细回头变成“现金 20.00、退进余额 0”，和那天的钱箱（那天没出现金）对不上；账单的“退进余额”也少算了这 20.00

### S33 “再来一单”不带赠品（真库测试 `TestPricingSampleS33_ReorderLeavesGiftOut`，规则 D16，2026-12-01 审查 J6、J19）

门店同 S20，买茶送水。自取一杯茶 **92.34**（69.00 + 3.45 + 10.00 + 税 82.45 × 12% = 9.89），送一瓶水。

- “再来一单”只带茶一杯，不带 0 元的水；重新下单照样送一瓶，仍是 **92.34**。改之前：水按原价进购物车，顾客多付 30.00 再加它的服务费和税
- 两杯茶 + “满 100 减 10”：138.00 − 10.00 = 128.00，服务费 **6.40**，税 (128.00 + 10.00 + 6.40) × 12% = 17.328 → **17.33**，应付 **161.73**，送两瓶水
- 手动退一瓶赠品：应付不变 161.73，少收 0，也不提示“活动降了”（赠品不在门槛里）。改之前会提示活动降了，让店员以为要补差价

### S34 店铺券的门槛按减完商品活动后的金额（真库测试 `TestPricingSampleS34_CouponAfterDishPromotions`，2026-12-01 brian 定，审查 D2，docs/COUPON_DESIGN.md 第 4 节）

门店同 S16，茶第二杯半价，顾客有一张“满 120 减 20”的店铺券：

- 两杯茶：138.00 − 34.50 = 103.50，不到 120.00，券用不了（还差 **16.50**）；服务费 103.50 × 5% = 5.175 → **5.18**，税 (103.50 + 10.00 + 5.18) × 12% = 14.2416 → **14.24**（包装费那份 14.24 × 10.00 / 118.68 = 1.1999 → 1.20，茶 13.04），应付 **132.92**
- 三杯茶：207.00 − 34.50 = 172.50 ≥ 120.00，再减券 20.00 = 152.50；服务费 7.625 → **7.63**，税 (152.50 + 10.00 + 7.63) × 12% = 20.4156 → **20.42**（包装费 20.42 × 10.00 / 170.13 = 1.2003，茶 19.2197，差 1 分给小数大的茶 → **19.22** / 1.20），应付 **190.55**

### S35 漏掉的月份补出月结，已有的不动（真库测试 `TestPricingSampleS35_MissedMonthWritten`，2026-12-01 审查复查 M03）

三个月前：两张自取单，分别用了河马平台券 5.00、3.00；两个月前：一张用了 4.00，那时已经出了月结并且已付；十四个月前：一张用了 2.00。Worker 在三个月前那个月结束时没跑成（停了或前面的清理出错），之后再跑：

- 三个月前：补出一张月结，**2 张单、8.00**（5.00 + 3.00），待付
- 两个月前：原来那张不动，仍是 **1 张单、4.00、已付**
- 十四个月前：超出最近 12 个完整月，不补
- 再跑一次：什么也不多

改之前只算“上个月”、只看最近 70 天完成的单，三个月前那张永远补不回来；月结排在几十步清理的最后，前面任何一步出错它就不跑。

### S36 骑手隔天交回的现金：按交回那天进钱箱，收钱那天不变（真库测试 `TestPricingSampleS36_RiderCashOnTheDayHandedIn`，规则 P3，2026-12-01 审查复查 M02，brian 定“按交钱那天算”）

不含税门店，外卖一杯茶货到付款 **161.34**（同 S17：69.00 + 服务费 3.45 + 包装 10.00 + 税 82.45 × 12% = 9.89 + 配送 69.00）。

- 昨天：骑手收了第 1 单 161.34，当天没交。昨天的对账：现金营业额 **161.34**，骑手收的 **161.34**，已交回 **0**，未交回 **161.34**，钱箱应有 **0**
- 今天：第 1 单的 161.34 交回（核款）。回头再看昨天：和交回前**完全一样**（已交回 0、未交回 161.34、钱箱 0）。改之前：昨天变成已交回 161.34、钱箱 161.34，今天又少了这 161.34，已经点过钞的日子对不上
- 今天又送了第 2 单，收 161.34、当天交回。今天的对账：现金营业额 **161.34**，骑手收的 **161.34**，已交回 161.34 + 161.34 = **322.68**（其中昨天收的 **161.34**），未交回 **0**，钱箱应有 **322.68**
- 两天一起看：骑手收的 **322.68**，已交回 **322.68**（其中更早收的 0），未交回 **0**，钱箱应有 0 + 322.68 = **322.68**，等于两天分别相加
- 班次同理（S22 的三个班、含税门店，外卖一杯茶 82.45 + 69.00 = **151.45**）：10:00 早班收、18:00 中班交回。早班：营业额 82.45 + 151.45 = **233.90**，骑手收的 151.45、未交回 151.45，钱箱 **82.45**（不含这 151.45）；中班：已交回 151.45（其中之前收的 151.45），钱箱 167.45 + 151.45 = **318.90**；晚班 **41.50** 不变；全天钱箱 82.45 + 318.90 + 41.50 = **442.85**，各班相加等于全天

### S37 同一家店：商品订单和服务订单的活动互不串（真库测试 `TestPricingSampleS37_KindsNeverMix`，规则 K2、K3，docs/ORDER_KIND_DESIGN.md 第 11.3 节的 K-S1）

剪艺 Hair Studio 两样都卖，**含税 12%**，没有服务费、包装费。商品：洗发水 380.00、护发油 260.00；服务：染发 1,200.00、头皮护理 280.00。外卖活动“满 500 减 50”；服务活动“满 1,500 减 150”。外卖配送费 49.00。

- (a) **商品订单**（外卖）：洗发水 + 护发油，小计 **640.00** ≥ 500 → 外卖活动减 50.00（服务活动不看）。按 380 : 260 分：29.6875、20.3125 → 29.68 + 20.31 = 49.99 差 1 分，洗发水小数大 → **29.69 / 20.31**；净额 350.31 / 239.69，合计 590.00。税 = 590.00 × 12/112 = 63.214… → **63.21**（配送费不计税）；按净额分 37.5307…、25.6793… → 差 1 分，护发油小数大 → **37.53 / 25.68**。应付 590.00 + 49.00 = **639.00**（真库走一遍）
- (b) **服务订单**：染发 1,200.00 + 头皮护理 280.00，到店买一瓶洗发水 380.00（商品行），小计 **1,860.00** ≥ 1,500 → **服务活动**减 150.00（外卖活动不用）。按 1,200 : 280 : 380 分 96.7741…、22.5806…、30.6451… → 差 1 分，洗发水小数大 → **96.77 / 22.58 / 30.65**；净额合计 1,710.00。税 = 1,710.00 × 12/112 = 183.214… → **183.21**，分 118.2004…、27.5801…、37.4295… → 差 1 分，洗发水 → **118.20 / 27.58 / 37.43**。应付 **1,710.00**
- (c) (b) 不买洗发水：1,480.00 < 1,500 不减；税 158.571… → **158.57**，分 128.5703…、29.9997… → 差 1 分，护理补 → **128.57 / 30.00**；应付 **1,480.00**。说明服务订单里的商品行进服务活动的门槛
- (a)(b)(c) 的引擎部分都写进了 `TestPricingCheckSamples`；(b)(c) 的真库测试是 `TestPricingSampleS37_ServiceOrders`（服务第一批）：约染发和头皮护理，到店卖一瓶洗发水，每步 `checked`。三组数都另用独立的 Python 分数脚本复核过（先向下取整，差的几分按小数从大到小补，一样大先补前面的行；逢 5 进），一分不差

### S38 奶茶两杯：模板加价、口味和备注 0 元、备注不同分两行（真库测试 `TestPricingSampleS38_OptionTemplates`，规则 T1、T2、T4、T6，docs/OPTION_TEMPLATE_DESIGN.md 第 6.2 节的 T-S1）

样例门店**含税 12%**，没有服务费、包装费。珍珠奶茶 120.00；“杯型”模板（选规格，会加钱）中杯 +0、大杯 +20.00；“加料”模板（加东西，会加钱，一样可以选几份）珍珠 +15.00、椰果 +15.00；“甜度”“冰量”模板（选口味，不加钱）。

顾客点 2 杯：大杯、珍珠 ×2、椰果 ×1、少糖、去冰；其中一杯在商品备注里写“珍珠分开装”。

- 单价 = 120.00 + 20.00 + 15.00 × 2 + 15.00 = **185.00**
- 两杯备注不一样，是两行：**185.00 × 1**（备注“珍珠分开装”）、**185.00 × 1**；小计 **370.00**，和一行 × 2 一样
- 少糖、去冰、珍珠分开装：0 元，不进金额
- 税 = 370.00 × 12/112 = 39.642… → **39.64**；两行一样大，按 1 : 1 分 → **19.82 / 19.82**
- 应付 **370.00**
- 下单以后把珍珠改成 +20.00：这张单还是 185.00 × 2、应付 370.00（T4）
- 引擎部分（两行、一行 × 2）写进了 `TestPricingCheckSamples`；数字另用独立的 Python 分数脚本复核过，一分不差。设计文档里的整单备注“不要吸管”在选项模板第二批加，也是 0 元（`TestOrderNotesForTheWholeOrder`：同一单选不选整单备注，金额逐项一样）

### S39 单个商品改价 + 满减（真库测试 `TestPricingSampleS39_ItemPrice`，规则 T3、T4，docs/OPTION_TEMPLATE_DESIGN.md 第 6.2 节的 T-S2）

样例门店**含税 12%**，没有服务费、包装费。“杯型”模板（选规格，会加钱，必选一样）中杯 +0（默认选中）、大杯 +20.00；芝士奶盖 150.00 把大杯单独改成 +30.00；珍珠奶茶 120.00 跟模板。自取活动“满 300 减 30”。

顾客点：芝士奶盖 大杯 ×1，珍珠奶茶 中杯 ×1。

- 芝士奶盖 = 150.00 + 30.00 = **180.00**（不是 170.00）；珍珠奶茶 **120.00**；小计 **300.00**
- 300.00 ≥ 300 → 减 30.00，按 180 : 120 分：**18.00 / 12.00**（整除）
- 净额 **162.00 / 108.00**，合计 270.00
- 税 = 270.00 × 12/112 = 28.928… → **28.93**；按净额 162 : 108 分：17.358 / 11.572 → 17.35 + 11.57 = 28.92 差 1 分，小数大的芝士奶盖补 → **17.36 / 11.57**
- 应付 **270.00**
- 下单以后模板的大杯改成 +25.00：珍珠奶茶的大杯跟着变 +25.00，芝士奶盖还是 +30.00（T3）；这张单还是 270.00（T4）。芝士奶盖“恢复跟模板”后大杯变 +25.00
- 引擎部分写进了 `TestPricingCheckSamples`；数字另用独立的 Python 分数脚本复核过，一分不差

### S40 指定总监剪发 + 不指定染发 + 服务活动（真库测试 `TestPricingSampleS40_DirectorAndAnyone`，规则 BK1、BK2、BK4，docs/BOOKING_DESIGN.md 第 14.3 节的 BK-S1）

样例理发店**含税 12%**，没有服务费、包装费。男士剪发基础价 300.00，级别价 首席 380.00、总监 450.00；染发基础价 1,200.00，级别价 首席 1,500.00、总监 1,800.00。服务活动“满 1,000 减 150”。

顾客约：剪发**指定** Ken（总监）；染发**不指定**，店里排到 Mia（首席）。

- 剪发行 = 300.00 + 系统规格“总监”+150.00 = **450.00**；染发行按基础价 **1,200.00**（不指定，没有级别规格）；小计 1,650.00
- 满减 150.00 按 450 : 1,200 分：40.909…、109.0909… → 40.90 + 109.09 = 149.99 差 1 分，剪发小数大 → **40.91 / 109.09**；净额 **409.09 / 1,090.91**，合计 1,500.00
- 税 = 1,500.00 × 12/112 = 160.714… → **160.71**；按净额分 43.829…、116.880… → 160.70 差 1 分，剪发小数大 → **43.83 / 116.88**
- 应付 **1,500.00**。约好（预计）、到店、做完、结账四步金额一样，每步 `checked`

### S41 报价和到店现价取低，当场加头皮护理（真库测试 `TestPricingSampleS41_QuoteOrToday`，规则 K5、BK1，BK-S2）

12 月 1 日约剪发、不指定 → 报价 300.00。

- (a) 之后店里把剪发改成 350.00。到店：剪发行 = min(300.00, 350.00) = **300.00**；当场加头皮护理按现价 **280.00**；小计 580.00；税 = 580.00 × 12/112 = 62.142… → **62.14**，按 300 : 280 分 32.1413…、29.9986… → 62.13 差 1 分，护理小数大 → **32.14 / 30.00**；应付 **580.00**
- (b) 如果改成 260.00：剪发行 = min(300.00, 260.00) = **260.00**；小计 540.00；税 = 540.00 × 12/112 = 57.857… → **57.86**，分 27.8607…、29.9993… → 57.85 差 1 分，护理补 → **27.86 / 30.00**；应付 **540.00**

### S42 两位一张单：指定高级技师 + 时长档 + 点钟费 + 加钟 + 满减（真库测试 `TestPricingSampleS42_TwoGuestsAndMoreTime`，规则 G1–G4，docs/SERVICE_DESIGN.md 第 10.3 节的 G-S1）

样例按摩店**含税 12%**。全身推拿基础价 600.00（60 分钟），规格“90 分钟”+300.00；高级技师级别价 700.00（差价 +100.00）；点钟费 50.00；足底按摩 400.00；“加钟 30 分钟”250.00（只在店里卖）。服务活动“满 1,000 减 100”。

张女士指定 Lily（高级技师）推拿 90 分钟、服务中加钟 30 分钟；朋友足底按摩不指定（店里排到 Mei）；两位在双人房 A，一张单。

- 推拿行（第 1 位）= 600.00 + 300.00 + 100.00 + 50.00 = **1,050.00**；加钟行（第 1 位，Lily，算指定、不收点钟费）**250.00**；足底行（第 2 位）**400.00**；小计 1,700.00
- 满减 100.00 按 1,050 : 250 : 400 分：61.764…、14.705…、23.529… → 99.98 差 2 分，小数从大到小：足底 .94、加钟 .58 各补 1 分 → **61.76 / 14.71 / 23.53**；净额 **988.24 / 235.29 / 376.47**，合计 1,600.00
- 税 = 1,600.00 × 12/112 = 171.428… → **171.43**；按净额分 105.8837…、25.2099…、40.3364… → 171.41 差 2 分：加钟 .99、足底 .64 各补 1 分 → **105.88 / 25.21 / 40.34**
- 应付 **1,600.00**。约好时（没有加钟）1,450.00 − 100.00 = 1,350.00，加钟后按整单重新分摊

### S43 全身按摩 + 精油 + 独立房间房费 + 满减（真库测试 `TestPricingSampleS43_PrivateRoom`，规则 G1、G5、K5，G-S5）

全身按摩 600.00，“90 分钟”+300.00，加项“精油”+150.00（不加时间）；独立房间房费 100.00（104 房自己写的 200.00）；不指定技师。服务活动“满 1,000 减 100”。

- 服务行 = 600.00 + 300.00 + 150.00 = **1,050.00**；房费行“房费：独立房间”**100.00**；小计 **1,150.00**
- 满减 100.00 按 1,050 : 100 分：91.304…、8.695… → 99.99 差 1 分，房费小数大 → **91.30 / 8.70**；净额 **958.70 / 91.30**，合计 1,050.00
- 税 = 1,050.00 × 12/112 = **112.50**；按净额分 102.7178…、9.7821… → 112.49 差 1 分，服务行小数大 → **102.72 / 9.78**
- 应付 **1,050.00**
- 店里免费升级到 104（房费 200.00）：房费行仍按约时的 **100.00**（取低），应付 **1,050.00**
- 店里原因换到大厅（不收房费）：去掉房费行，小计 1,050.00 ≥ 1,000 → 减 100.00，应付 **950.00**，税 950.00 × 12/112 = 101.785… → **101.79**

### S44 约时的预计和到店核价：价钱取低、活动取省（真库测试 `TestPricingSampleS44_EstimateAndCheckIn`，规则 K5、K6，docs/ORDER_KIND_DESIGN.md 第 11.3 节的 K-S2）

全身按摩 600.00，“90 分钟”+300.00，“精油”+150.00；不指定。服务活动 A“满 1,000 减 100”（长期）、B“满 1,000 减 150”（只在服务那天能用）。

- 约那天的服务：服务行 **1,050.00**（快照）；预计按服务那天挑活动：A 减 100、B 减 150 → B → 预计 **900.00**，税 900.00 × 12/112 = 96.428… → **96.43**
- 之后店里把全身按摩改成 650.00、精油改成 180.00，并停了 B
- 到店核价：服务行 = min(1,050.00，650.00 + 300.00 + 180.00 = 1,130.00) = **1,050.00**；活动在“约时的 B（按存下的条款）减 150”和“现在能用的 A 减 100”里取更省的 → B → 应付 **900.00**，税 **96.43**；结账时 B 已经停了，仍按条款给（名额照查）
- 对照：顾客自己改约到别的日子：价钱仍是快照 **1,050.00**；活动清掉重选 → A → 应付 **950.00**，税 **101.79**
- 对照：店里改约：留 B → 应付 **900.00**

### S45 到店取号：轮钟派的人按不指定算，点名的按指定算（真库测试 `TestPricingSampleS45_RotationAndNumbers`，规则 BK2、G2、G4，服务第二批 R-S1）

样例按摩店**含税 12%**，全身推拿 600.00（必选规格“60 分钟”+0），高级技师级别价 700.00，点钟费 50.00。服务活动“满 1,000 减 100”。客人在门口扫码取号（到店服务），前台在排钟板上点“上钟”，系统按号开一张到店服务订单，价钱按**现价**（不是预约，没有报价）。

- (a) A001，全身推拿，**谁都行**。轮钟推荐 Lily（高级技师），前台确认上钟。人是**店里派的**，不是客人点的 → 按不指定：基础价 **600.00**，没有级别规格、没有点钟费；小计 600.00 < 1,000 没有满减；税 = 600.00 × 12/112 = 64.285… → **64.29**；应付 **600.00**
- (b) A002，两位：第 1 位**点名 Mei**（技师，没有级别价），第 2 位谁都行（店里派 Tom）
  - 第 1 位 = 600.00 + 点钟 50.00 = **650.00**；第 2 位 **600.00**；小计 1,250.00
  - 满减 100.00 按 650 : 600 分：52.00 / 48.00 正好；净额 **598.00 / 552.00**，合计 1,150.00
  - 税 = 1,150.00 × 12/112 = 123.214… → **123.21**；按净额分 64.0692…、59.1408… → 123.20 差 1 分，第 1 位小数大 → **64.07 / 59.14**
  - 应付 **1,150.00**
- 上钟、第 2 位上钟、结账每步 `checked`；排钟板上 Lily、Tom 各记一位“轮钟客”，Mei 记一位“点钟客”（点钟不占轮）

S40–S45 的引擎部分都写进了 `TestPricingCheckSamples`（S43、S44、S45 各两组）；每个数都另用独立的 Python 分数脚本复核过（先向下取整，差的几分按小数从大到小补，一样大先补前面的行；逢 5 进），一分不差。

### S46 次卡抵一次，指定总监补差价；退卡（真库测试 `TestPricingSampleS46_SessionCard`，规则 BK6、P5，docs/BOOKING_DESIGN.md 第 14.3 节的 BK-S3，也是 BALANCE_CHECK.md 的 B-S16）

理发店，含税 12%。次卡“剪发 10 次”售价 2,500.00，单次原价 300.00（剪发基础价）。

- 第 1 次：剪发指定 Ken（总监）= 300.00 + 规格“总监”+150.00 = **450.00**，含税 450 × 12/112 = 48.214… → **48.21**。次卡抵基础价 **300.00** = 本金 2,500.00 ÷ 10 = **250.00** + 次卡优惠 **50.00**；现金 **150.00**。订单应付仍 450.00、税仍 48.21
- 第 2–4 次：不指定剪发 300.00，次卡抵 300.00（250.00 + 50.00），现金 0，付款方式记 `credit`（P5：余额 0 + 次卡 300.00 = 应付）
- 4 次后剩余本金 2,500.00 − 4 × 250.00 = **1,500.00**；退卡：顾客原因退 2,500.00 − 4 × 300.00 = **1,300.00**（扣回 200.00），门店原因退 **1,500.00**
- 引擎部分（`TestPricingCheckSamplesStaffAndCards`）：`CardShare(2,500.00, 10)` = 250.00，`CardShare(2,250.00, 9)` = 250.00

### S47 除不尽的次卡（真库测试 `TestPricingSampleS47_CardShares`，规则 BK6，BK-S3 的后半，BALANCE_CHECK.md B-S17）

3 次卡 1,000.00、烫发 400.00：第 1 次 1,000.00 ÷ 3 = 333.333… 向上 → **333.34**（优惠 66.66）；第 2 次 666.66 ÷ 2 = **333.33**（优惠 66.67）；第 3 次剩下的 **333.33**（优惠 66.67）。本金合计 1,000.00，优惠合计 200.00。引擎部分：`CardShare(1,000.00, 3)` = 333.34，`CardShare(666.66, 2)` = 333.33，`CardShare(333.33, 1)` = 333.33。

### S48 次卡付的行退款，次数退回卡上（真库测试 `TestPricingSampleS48_RefundCardLine`，规则 BK7、D7、W5、W6，BALANCE_CHECK.md B-S18）

同 S46 的卡。剪发指定 Ken 450.00 + 头皮护理 280.00 = **730.00**；税 730 × 12/112 = 78.214… → **78.21**，按 450 : 280 分：48.2134…、29.9965… → 48.21 + 29.99 = 78.20 差 1 分，护理小数大 → **48.21 / 30.00**。次卡抵剪发基础价 300.00，现金 **430.00**。

- 退剪发（试算）：这一行 450.00，次卡那份 300.00 退回卡上（`pack_part`），建议退现金 450.00 − 300.00 = **150.00**；实收 430.00
- 退头皮护理：现金 **280.00**，次卡那份 0。合计退现金 430.00 = 实收，`checked` 每步都过
- 卡回到 2,500.00、10 次，再用一次照样 250.00 + 50.00

### S49 提成：改实收以后按实收、不含税算（真库测试 `TestPricingSampleS49_Commission`，规则 BK5，BK-S4）

接 S40（BK-S1：剪发指定 Ken 450.00 + 染发不指定 Mia 1,200.00，满 1,000 减 150，含税 12%），结账时改实收 **1,400.00**（抹去 100.00；税仍是 160.71）。剪发类 指定 30%、不指定 20%；烫染类 指定 20%、不指定 15%。

- 100.00 按净额 409.09 : 1,090.91 分：27.2726… / 72.7273… → 27.27 + 72.72 = 99.99 差 1 分，染发小数大 → **27.27 / 72.73**
- 基数：剪发 409.09 − 43.83 − 27.27 = **337.99**；染发 1,090.91 − 116.88 − 72.73 = **901.30**（合计 1,239.29 = 1,400.00 − 160.71）
- 提成：Ken 337.99 × 30% = 101.397 → **101.40**；Mia 901.30 × 15% = 135.195 → **135.20**（逢 5 进）；合计 **236.60**
- 染发退款：退款那天 Mia 扣回基数 901.30、提成 **135.20**，她这段时间的提成 = 0；Ken 不变
- 引擎部分：`StaffBases` 得 27.27 / 72.73 和 337.99 / 901.30；不含税价时税在价外不扣：净额 100.00 / 50.00、抹零 3.00 → 基数 **98.00 / 49.00**

### S50 小费不进订单金额（真库测试 `TestPricingSampleS50_Tips`，规则 G8、BK5，docs/SERVICE_DESIGN.md 第 10.3 节的 G-S4）

接 G-S1（S42 同一张单：应付 1,600.00，税 171.43，净额 988.24 / 235.29 / 376.47，税 105.88 / 25.21 / 40.34），顾客另给 Lily 小费 **100.00**。

- 刷卡：刷 1,700.00；订单应付、税不变 **1,600.00 / 171.43**；对账营业额 **1,600.00**，代收小费 **100.00**（刷卡），Lily 一笔
- 现金：递过来 1,700.00（少于 1,700.00 拒），账单收 1,600.00；钱箱应有 = 1,600.00 + 小费 100.00 = **1,700.00**
- 提成（一个分类，指定 30%、不指定 20%，小费不算）：Lily 推拿 882.36 × 30% = 264.708 → **264.71**、加钟 210.08 × 30% = 63.024 → **63.02**，合计 **327.73**；Mei 足底 336.13 × 20% = 67.226 → **67.23**。基数合计 1,428.57 = 1,600.00 − 171.43
- 整单按门店原因退款，小费不动；店里单独退小费（要写原因，只能退一次），退的那天出钱箱：对账代收小费退了 100.00，现金小费 0

### S51 台球计时：按块、宽限、跨高峰（真库测试 `TestPricingSampleS51_BilliardTable`、`TestPricingSampleS51_WithinGrace`，规则 G6，docs/SERVICE_DESIGN.md 第 10.3 节的 G-S3）

台球桌每块 30 分钟，平时 90.00 / 块，18:00 起高峰 120.00 / 块；宽限 5 分钟；最少 1 块。另点饮料 2 瓶 × 60.00。税 12%，含税价。

- 17:20 开台，19:04 结账（19:04:59 也一样，秒舍去），用时 **104 分钟**：块 ① 17:20（平时）② 17:50（平时）③ 18:20（高峰）④ 18:50 开始只用了 14 分钟，14 > 5 → 算一块（高峰）
- 行：台费（平时 30 分钟）2 × 90.00 = **180.00**；台费（高峰 30 分钟）2 × 120.00 = **240.00**；饮料 2 × 60.00 = **120.00**；应付 **540.00**
- 税 = 540.00 × 12/112 = 57.857… → **57.86**；按 180 : 240 : 120 分（单位分）：1928.67、2571.56、1285.78 → 1928 + 2571 + 1285 = 5784 差 2 分，小数从大到小：饮料 .78、平时 .67 各补 1 分 → **19.29 / 25.71 / 12.86**
- 18:54 结账：用时 94 分钟，第 4 块只用 4 分钟 ≤ 5 → 不收；台费平时 2 × 90.00 + 高峰 1 × 120.00 = 300.00，加饮料应付 **420.00**；税 = 420.00 × 12/112 = **45.00** 整，按 180 : 120 : 120 分：1928.57、1285.71、1285.71 → 1928 + 1285 + 1285 = 4498 差 2 分，两个 .71 各补 1 分 → **19.28 / 12.86 / 12.86**
- 边界（`TestPricingCheckSamplesTimed`，同一家店，周一到周五 18:00–02:00 高峰、周末全天高峰）：17:59–18:30 是 31 分钟，只有一块、17:59 开始按**平时**，后面 1 分钟在宽限内；15:00–15:04:59 是 4 分钟 ≤ 宽限、0 分钟，都**不收**；小包厢 1 小时一块（400.00 / 高峰 550.00，宽限 10 分钟）周四 01:00–03:30：01:00 还在周三的高峰里 → 高峰 1 块 550.00 + 平时 2 块 800.00（最后 30 分钟 > 10）；周六 10:00–11:15 → 高峰 2 块；大包厢最少 2 块（700.00 / 高峰 900.00）15:00–15:40 → 第 2 块接在后面 16:00 开始，平时 2 块 1,400.00；17:30–17:50 → 17:30 平时 700.00 + 18:30 高峰 900.00
- 最少块数只算一次（`TestTimedMinimumOnce`，30 分钟一块 90.00、最少 2 块、没有高峰）：开台 20 分钟暂停 → 2 块 180.00；继续 20 分钟换台 → 1 块 90.00；新台 20 分钟结账 → 1 块 90.00；应付 **360.00**

### S52 上门保洁：时长档 + 上门费 + 满减（真库测试 `TestPricingSampleS52_HomeCleaning`，规则 G7、K2、K6、D7，docs/SERVICE_DESIGN.md 第 10.3 节的 G-S2）

日常保洁基础价 800.00（2 小时），规格“3 小时”+350.00；上门费 100.00（地址所在配送区的配送费）；服务活动“满 900 减 80”；税 12%，含税价。

- (a) 约 3 小时：服务 1,150.00 ≥ 900 → 减 80.00，净额 **1,070.00**；税 = 1,070.00 × 12/112 = 114.642… → **114.64**（上门费不计税）；应付 = 1,150.00 + 100.00 − 80.00 = **1,170.00**
- (b) 约 2 小时：服务 800.00 < 900（门槛不算上门费，虽然 800 + 100 = 900）→ 不减；税 = 800.00 × 12/112 = 85.714… → **85.71**；应付 = 800.00 + 100.00 = **900.00**
- (c) 店里又开了“免上门费”（服务活动，免配送费）：一张单只取省得多的活动，100.00 > 80.00 → 免上门费，满减不减；服务 1,150.00，税 = 1,150.00 × 12/112 = 123.214… → **123.21**；应付 = 1,150.00 + 100.00 − 100.00 = **1,150.00**
- (d) 2 小时 + 免上门费：税 **85.71**（同 (b)）；应付 = 800.00 + 100.00 − 100.00 = **800.00**
- 同一家店到店做 3 小时：没有上门费，免上门费不参加挑选，满 900 减 80 → 应付 **1,070.00**，税 **114.64**
- (b) 是开免上门费之前约的（900.00），到店结账按 K6 在“已有的活动”和“这一天能用的活动”里取更省的 → 免上门费，结账应付 **800.00**，税 **85.71**
- (a) 结账 1,170.00 后整行退款：最后一行，连上门费一起退（D7）→ 建议退 **1,170.00**

### S53 瑜伽团课一个名额，课包付清（真库测试 `TestPricingSampleS53_ClassPack`，规则 G9、BK6、P5，docs/SERVICE_DESIGN.md 第 5.11 节；余额部分见 BALANCE_CHECK.md B-S20）

瑜伽馆，含税 12%。流瑜伽团课 **450.00**（60 分钟），课包“瑜伽 10 次”售价 4,000.00（单次 450.00）。

- 约上一个名额：服务订单一行，数量 1，单价 **450.00**；税 450 × 12/112 = 48.214… → **48.21**；应付 **450.00**
- 签到后“课包结账”：课包抵 450.00 = 本金 4,000.00 ÷ 10 = **400.00** + 课包优惠 **50.00**；还要收 0，付款方式记 `credit`（P5）；订单应付仍 450.00、税仍 48.21；卡剩 3,600.00、9 次
- 同一节课没有课包的另一位：“课包结账”跳过他，柜台收现金 **450.00**
- 门店账本：`store_pack_in` −4,000.00，`store_pack_sales` +450.00，`store_pack_discount` −50.00
- 引擎部分（`TestPricingCheckSamples`）：一行 450.00 含税 12% → 税 48.21；`CardShare(4,000.00, 10)` = 400.00；B-S20 的 `CardShare(1,000.00, 3)` = 333.34、`CardShare(666.66, 2)` = 333.33

### S54 空运普货一箱：加固、拍照、仓储超期、保价、集运券、自提（`TestPricingCheckSamplesParcel`、真库测试 `TestParcelFlow`，规则 JY1、JY3、JY6–JY8、JY10，docs/PARCEL_DESIGN.md 第 10.3 节的 JY-S1）

样例集运门店（S54–S57 同一家）：鹏程集运（马尼拉），币种 PHP，不设税；国内仓广州白云仓（北京时间）。线路：空运普货（首重 + 续重，除数 6000，进位 500 g，最低 1 kg；首重 1 kg ₱300.00，续重每 500 g ₱120.00；单箱超过 30 kg 或最长边超过 120 cm 每箱加 ₱500.00）；海运普货（阶梯单价，除数 6000，进位 500 g，最低 3 kg；到 10 kg ₱95.00/kg，到 30 kg ₱85.00/kg，30 kg 以上 ₱75.00/kg）；海运大件（按体积，进位 0.01 m³，最低 0.10 m³，每立方 ₱9,000.00）。增值服务：加固包装 ₱50.00/箱，开箱拍照 ₱20.00/包裹，木架 ₱300.00/箱。仓储：免费 30 天，超期 ₱5.00/包裹/天。保价：申报价值 × 2%，最低 ₱20.00；¥1 = ₱7.5。

- 包裹 A 在库 34 天、包裹 B 在库 15 天，申请打包，两个包裹都开箱拍照，申报价值 ¥800.00 = ₱6,000.00，保价。
- 合成一箱 40 × 30 × 25 cm，实重 4.32 kg：体积重 = 30,000 × 1000 ÷ 6000 = **5,000 g**；计费重量 max(4,320, 5,000) = **5,000 g**
- 运费 = 300.00 + (5,000 − 1,000) ÷ 500 × 120.00 = **1,260.00**；加固 1 箱 **50.00**；拍照 2 包裹 **40.00**；仓储 A 超 4 天 × 5.00 = **20.00**；保价 6,000.00 × 2% = **120.00**
- 合计 **1,490.00**；集运券“满 1,000 减 100”减 **100.00**，按各行金额分摊：10,000 分 × 各行 ÷ 149,000 = 8,456.37 / 335.57 / 268.46 / 134.23 / 805.37，先取整共 9,998，剩 2 分给余数最大的加固、拍照 → **84.56、3.36、2.69、1.34、8.05**
- 自提，上门费 0；**应付 1,390.00**。真库里再用储值 330.00 付一部分、GCash 转账 1,060.00，店员确认后已付

### S55 空运普货两箱：每箱进位、超长附加费、集运活动、到付送货上门（`TestPricingCheckSamplesParcel`、真库测试 `TestParcelCashOnDelivery`，规则 JY1、JY2、JY6、JY10、JY11，JY-S2）

- 箱 1：50 × 37 × 40 cm，实重 9.80 kg。体积重 ⌈74,000 × 1000 ÷ 6000⌉ = **12,334 g**，进位 **12,500 g**
- 箱 2：122 × 20 × 15 cm，实重 3.21 kg。体积重 36,600 × 1000 ÷ 6000 = 6,100 g，进位 **6,500 g**；最长边 122 > 120，**超长**
- 一票 12,500 + 6,500 = **19,000 g**（先加再进位会是 18,434 → 18,500 g，少收 120.00；按每箱进位，JY2）
- 运费 = 300.00 + 36 × 120.00 = **4,620.00**；超长附加费 1 箱 **500.00**
- 集运活动“满 5,000 减 200”：门槛按费用行 5,120.00，减 **200.00**；分摊 20,000 × 462,000 ÷ 512,000 = 18,046.875、× 50,000 ÷ 512,000 = 1,953.125，剩 1 分给运费 → **180.47、19.53**
- 送货上门，上门费 **150.00**（不进门槛、不计税）；**应付 5,070.00**，到付，骑手门口收现金

### S56 海运：最低计费重量、阶梯倒挂、按体积（`TestPricingCheckSamplesParcel`，规则 JY2、JY4、JY5，JY-S3）

- (a) 海运普货一箱 30 × 20 × 15 cm，实重 2.10 kg：体积重 1,500 g，取大 2,100 → 进位 2,500 → 不到最低 **3,000 g**；运费 3,000 × 95.00 ÷ 1000 = **285.00**
- (b) 海运普货一箱 60 × 50 × 45 cm，实重 30.40 kg：体积重 22,500 g，取大 30,400 → 进位 **30,500 g**，落在“30 kg 以上”：30,500 × 75.00 ÷ 1000 = **2,287.50**；同线路正好 30.0 kg 落在“到 30 kg”：**2,550.00**，比 30.5 kg 还贵（倒挂，后台试算提醒，不拦）
- (c) 海运大件两箱：576,000 + 270,000 = 846,000 cm³ → 进位 **0.85 m³**；运费 0.85 × 9,000.00 = **7,650.00**；木架 2 箱 600.00；合计 **8,250.00**

### S57 报价锁价、换线路、过期重新报价（`TestPricingCheckSamplesParcel`、真库测试 `TestParcelQuoteHolds`，规则 JY7、JY9，JY-S4，接 S54）

- 报价 1,390.00（S54）。之后商家把空运普货续重改成 ₱130.00，顾客付款仍按报价 **1,390.00**
- 改成海运普货：同一箱 5,000 g，落在“到 10 kg”：5,000 × 95.00 ÷ 1000 = **475.00**；加固、拍照、仓储（仍算到申请那天）、保价不变；合计 475 + 50 + 40 + 20 + 120 = **705.00**，不到 1,000 用不了券；**应付 705.00**
- 不付、报价过期，8 天后“重新报价”（空运普货）：运费按现价 300.00 + 8 × 130.00 = **1,340.00**；仓储算到那天：A 在库 42 天超 12 天，B 23 天不超，12 × 5.00 = **60.00**；合计 1,340 + 50 + 40 + 60 + 120 = **1,610.00**，券减 100.00，**应付 1,510.00**

### S58 理赔建议金额和退回卖家（`TestPricingCheckSamplesParcelAftersale`、真库测试 `TestParcelClaims`、`TestParcelReturn`，规则 JY6、JY7、JY12，接 S54）

S54 那一票：运费 **1,260.00**，两个包裹申报 ¥500.00、¥300.00，¥1 = ₱7.5，空运普货的赔付倍数 3。

- 申报价值换成比索：¥800.00 × 7.5 = **6,000.00**；¥300.00 × 7.5 = **2,250.00**
- (a) 保了价，两个都丢了：按申报价值 **6,000.00**
- (b) 没保价，两个都丢了：1,260.00 × 3 = 3,780.00，不到 6,000.00，**3,780.00**
- (c) 没保价，¥300.00 那个破了：3,780.00 超过它的申报 2,250.00，**2,250.00**
- (d) 没保价，没填申报价值：3,780.00，**不封顶**
- (e) 一个包裹退回卖家，门店退回费 ₱80.00/个，它在库 40 天、免费 30 天、超期 ₱5.00/天：80.00 + 10 × 5.00 = **130.00**，没有活动、券、上门费

S54–S57 的每个数都另用一个独立的小脚本（不调程序）复核过，一分不差。
S58 的每个数也另用一个独立的小脚本复核过，一分不差。

### S59 会员等级价（`TestPricingCheckSamplesParcelLevel`、真库测试 `TestParcelLevelPrice`，规则 JY1、JY4、JY13，样例集运门店，门店设 VIP 97%、SVIP 90%）

- (a) 海运普货一箱 40 × 30 × 30 cm，实重 10.30 kg：体积重 36,000 × 1000 ÷ 6000 = 6,000 g，取大 10,300 → 进位 **10,500 g**，落在“到 30 kg”：10,500 × 85.00 ÷ 1000 = **892.50**；VIP：892.50 × 9700 ÷ 10000 = 865.725 → 四舍五入 **865.73**（便宜 26.77）；运费行写“VIP 97折”
- 报价后会员升成 SVIP：报价不变，仍 **865.73**（JY9）
- 改成空运普货（这时是 SVIP）：同一箱 10,500 g，300.00 + (10,500 − 1,000) ÷ 500 × 120.00 = 300.00 + 19 × 120.00 = 2,580.00；SVIP 2,580.00 × 90% = **2,322.00**
- 门店删掉 SVIP 再改回海运普货：没有等级，按原价 **892.50**
- (b) S54 那一箱走空运普货，运费 1,260.00，SVIP：1,260.00 × 90% = **1,134.00**；加固 50.00、拍照 40.00、仓储 20.00、保价 120.00 都不打折；合计 1,134.00 + 50.00 + 40.00 + 20.00 + 120.00 = **1,364.00**
- (c) 比例 0（没等级）和 10000 就是原价；超过 10000 报错

S59 的每个数也另用一个独立的小脚本复核过，一分不差。

### S60 充值送的券用在集运单上；转账没收到，券、余额、活动退回，再付（`TestPricingCheckSamplesParcel`、真库测试 `TestBalanceSampleParcelTransferRefused`，规则 JY9、JY10、K3，docs/PARCEL_DESIGN.md 第 21 节；余额部分是 BALANCE_CHECK.md 的 B-S23）

样例集运门店（同 S54，这家店既卖商品又做集运），集运活动“满 1,200 减 50”。顾客充 1,000.00 送 200.00，档位还送两张 50.00 无门槛券：店铺卖商品又做集运，**这两张券给商品订单和集运单用**（改之前只给商品订单，集运单上不列）。

- 还是 S54 那一箱：运费 1,260.00、加固 50.00、拍照 40.00、仓储 20.00、保价 120.00，合计 **1,490.00**；活动满 1,200 减 **50.00**，报价 **1,440.00**
- 活动 50.00 先分：5,000 分 × 各行 ÷ 149,000 = 4,228.19 / 167.79 / 134.23 / 67.11 / 402.68，先取整共 4,998，剩 2 分给余数最大的加固（.79）、保价（.68）→ **42.28、1.68、1.34、0.67、4.03**；各行剩 1,217.72 / 48.32 / 38.66 / 19.33 / 115.97，共 1,440.00
- 无门槛券 50.00 再按剩下的分：5,000 × 各行剩下的 ÷ 144,000 = 4,228.19 / 167.78 / 134.24 / 67.12 / 402.67，取整共 4,998，剩 2 分给加固（.78）、保价（.67）→ **42.28、1.68、1.34、0.67、4.03**
- 每行合计优惠 **84.56、3.36、2.68、1.34、8.06**（S54 一张 100.00 的券是 84.56、3.36、2.69、1.34、8.05，分两次取整差在拍照和保价）；**应付 1,390.00**
- 余额全用：1,200.00（本金 1,000.00、赠送 ⌊120,000 × 20,000 ÷ 120,000⌋ = **200.00**），剩 **190.00** 转账
- 店员点“没收到”：券回到“未使用”、余额 1,200.00 全部退回、活动用的名额放回（订单仍是这个活动），按没有券重算：**应付 1,440.00**，用余额付的 0，没付
- 顾客再用同一张券、余额、转账付：又是 **1,390.00**、余额 1,200.00、转账 190.00；店员确认收到，收到 **190.00**，活动用了 1 次

S60 的每个数也另用一个独立的小脚本（不调程序，按同样的分摊规矩）复核过，一分不差。

S31、S34 的引擎部分（S31 下单和换活动、S34 两杯和三杯）也写进了 `TestPricingCheckSamples`；S31–S34 的每个数都另用一个独立的小脚本（不调程序，按同样的分摊规矩）复核过，一分不差。

### S61 员工的钱进交班点钞（真库测试 `TestPricingSampleS61_StaffCashInShifts`，规则 P7、SH1、SH2；docs/STAFF_REQUEST_DESIGN.md 第 16.4 节 YG-S2 只留员工那几项；余额部分见 BALANCE_CHECK.md 第 2 节 `staff_*` 和 W28–W32）

班次：早班 00:00–16:00、晚班 16:00–24:00；当天没有订单，只看员工的钱。

| 时间 | 事 | 钱箱 |
|---|---|---|
| 10:00 | 阿成借 500.00，钱箱付 | −500.00（早班） |
| 11:00 | 小林报销 120.00，钱箱付 | −120.00（早班） |
| 16:30 | 小林说没收到那 120.00，经理撤销 | **+120.00（晚班）**，早班那笔不变 |
| 17:00 | 阿成又借 500.00，钱箱付 | −500.00（晚班） |
| 18:00 | 小林报销 230.00，钱箱付 | −230.00（晚班） |
| 20:00 | 阿成交回 200.00 现金 | +200.00（晚班） |
| 21:00 | 阿成转账交回 100.00 | 不进钱箱 |

- 早班：−500.00 − 120.00 = **−620.00**；晚班：+120.00 − 500.00 − 230.00 + 200.00 = **−410.00**；全天 **−1,030.00** = −620.00 − 410.00（SH2）
- 全天“员工往来”：钱箱付出 1,350.00、撤销回来 120.00、现金交回 200.00、转账交回 100.00；对账页同一天和班次报表全天一列的钱箱、员工往来一分不差（SH3）
- 账本：阿成 −500.00 − 500.00 + 200.00 + 100.00 = −700.00；小林 +120.00 + 230.00 − 230.00 = +120.00（撤销的 120.00 店里又欠着他）；`store_staff_cash` +1,030.00（= 钱箱净付出），`store_staff_bank` −100.00，`store_staff_cost` −350.00，合计 +580.00 = −(−700.00 + 120.00)

### KC-S1 一杯奶茶扣什么、多少钱（`TestStockCheckSamples`、真库测试 `TestStockSampleKCS1_RecipeSale`，规则 KC4、KC7，docs/INVENTORY_DESIGN.md 第 20.5 节）

商品“鲜奶茶”：中杯 100.00、大杯 +20.00；加料“加珍珠”+15.00；甜度“少糖”（果糖 −50%）。熟珍珠是半成品、展开：1 批 2,000 g = 生珍珠 900 g + 黑糖 120 g。各库存品此刻的平均成本都正好是整数分：红茶叶 0.80 / g、鲜奶 0.095 / ml、果糖 0.06 / ml、大杯 3.20、中杯 2.80、杯盖 0.90、吸管 0.30、生珍珠 0.12 / g、黑糖 0.10 / g。

| 库存品 | 大杯 · 加珍珠 · 少糖 | 中杯 | 成本 |
|---|---|---|---|
| 红茶叶 | 10 g = 8.00 | 8 g = 6.40 | 14.40 |
| 鲜奶 | 120 ml = 11.40 | 80 ml = 7.60 | 19.00 |
| 果糖 | 30 × 50% = 15 ml = 0.90 | 20 ml = 1.20 | 2.10 |
| 杯子 | 大 3.20 | 中 2.80 | 6.00 |
| 杯盖、吸管 | 0.90 + 0.30 | 0.90 + 0.30 | 2.40 |
| 生珍珠 | 40 × 900 ÷ 2,000 = 18 g = 2.16 | — | 2.16 |
| 黑糖 | 40 × 120 ÷ 2,000 = 2.4 g = 0.24 | — | 0.24 |
| **这一行** | **27.10** | **19.20** | **46.30** |

- 配方页（“用料”标签）：大杯 25.60、中杯 19.20、加珍珠 2.40；大杯一行 = 25.60 − 0.90 + 2.40 = 27.10 ✓。
- 订单（门店不收税、不收服务费和包装费，满 200 减 20）：135.00 + 100.00 = 235.00 − 20.00 = **215.00**，计价引擎算，库存不碰（KC7）。
- 真库测试是自取单，配方里另有一行“外卖才扣”的袋子 0.15：两行各多扣一个袋子，**27.25、19.35**；鲜奶剩 9,800 ml、950.00 − 11.40 − 7.60 = **931.00**（平均仍是 0.095）。拒单后全部冲回，鲜奶回到 10,000 ml、950.00，这张单每样库存品净 0（KC6）。

### KC-S2 平均成本、四舍五入、出完清零（`TestStockCheckSamples`，规则 KC3、KC4）

| 动作 | 数量 | 金额 | 账面 | 库存金额 |
|---|---|---|---|---|
| 入库 12 盒 × 95.00 | +12,000 ml | +1,140.00 | 12,000 | 1,140.00 |
| 入库 6 盒 × 102.00 | +6,000 | +612.00 | 18,000 | 1,752.00 |
| 出库 320 ml | −320 | 320 × 1,752.00 ÷ 18,000 = 31.1467 → **−31.15** | 17,680 | 1,720.85 |
| 出库 1,000 ml | −1,000 | 1,000 × 1,720.85 ÷ 17,680 = 97.3331 → **−97.33** | 16,680 | 1,623.52 |
| 出库 180 ml | −180 | 180 × 1,623.52 ÷ 16,680 = 17.5200 → **−17.52** | 16,500 | 1,606.00 |
| 出完 | −16,500 | 剩下的全部 **−1,606.00** | 0 | 0.00 |

核对：1,752.00 = 31.15 + 97.33 + 17.52 + 1,606.00 ✓。

### KC-S3 账面不够照卖，再进货补差（`TestStockCheckSamples`、真库测试 `TestStockSampleKCS3_BelowZero`，规则 KC3、KC5）

吸管 0.30 / 个，卖完就停关着。账面 50 个、15.00；一天卖 80 杯：前 50 个带走 15.00，后 30 个按最近进价 0.30 = 9.00，出库 **24.00**，账面 **−30、−9.00**（= −30 × 0.30）。入库 500 个 175.00（0.35）：入库后 470 个应值 470 × 0.35 = **164.50**，−9.00 + 175.00 = 166.00，成本补差 **−1.50**。核对 15.00 + 175.00 = 24.00 + 1.50 + 164.50 = 190.00 ✓。这张单扣的 24.00 不因补差改变。

### KC-S4 退货：没做的退回，做了的记损耗，按原来扣的退（`TestStockCheckSamples`、真库测试 `TestStockSampleKCS4_Voids`，规则 KC4、KC6）

一杯用鲜奶 120 ml，鲜奶 10,000 ml、950.00（0.095）。

| 步骤 | 流水 | 这一行还扣着 |
|---|---|---|
| 下单 3 杯 | 出库 360 ml、**34.20** | 360 ml、34.20 |
| 还没做，顾客退 1 杯 | 冲回 360 × 1 ÷ 3 = 120 ml、34.20 × 1 ÷ 3 = **11.40** | 240 ml、22.80 |
| 进新鲜奶 12,000 ml、1,167.60（0.0973） | 不影响这一行 | 240 ml、22.80 |
| 做了，店里做错退 1 杯 | 冲回 240 × 1 ÷ 2 = 120 ml、22.80 × 1 ÷ 2 = **11.40**，再记退货损耗 120 ml、**11.40**（按原来那条，不按新的平均成本） | 120 ml、11.40 |
| 拒单 | 冲回最后的 120 ml、**11.40** | 0 |

结果：销售净出库 0、退货损耗 120 ml 11.40；鲜奶账面 10,000 + 12,000 − 120 = **21,880 ml**，金额 950.00 + 1,167.60 − 11.40 = **2,106.20**。

### KC-S5 盘点：营业中盘、盲盘、复盘、生效（真库测试 `TestStockSampleKCS5_Count`，规则 KC4、KC5、KC9；“理论 vs 实际”的报表跟第四批）

盘之前：

| 库存品 | 进货 | 卖掉 | 账面 | 金额 |
|---|---|---|---|---|
| 鸡腿（个） | 20 个 360.00 + 30 个 570.00 = 50 个 930.00（每个 18.60） | 36 份做好了 36 × 18.60 = 669.60；2 份下单还没做 2 × 18.60 = 37.20 | 12 | 930.00 − 669.60 − 37.20 = **223.20** |
| 红茶叶（g） | 1,000 g 120.00 | 300 g：300 × 12,000 ÷ 1,000 = 36.00 | 700 g | **84.00** |
| 鲜奶（ml） | 1,000 ml 95.00 + 1,000 ml 98.00 = 2,000 ml 193.00 | 333 ml：四舍五入(333 × 19,300 ÷ 2,000) = 四舍五入(3,213.45) = 32.13 | 1,667 ml | **160.87** |
| 杯盖（个） | 10 个 5.00（最近进价 0.50） | 20 个：前 10 个 5.00，超出的 10 个按最近进价 5.00 | −10 | **−5.00** |

盘点表“收档”（盲盘），营业中写下（鸡腿那 2 份还在冰箱里）：

| 库存品 | 那一刻账面 | 加回已下单未出餐 | 应有 | 实盘 | 差异 | 占应有 | 差异金额（那一刻的价值） | 超线（₱500 或 10%） |
|---|---|---|---|---|---|---|---|---|
| 鸡腿 | 12 | +2 | 14 | 11 | **−3** | −21.4% | −3 × 18.60 = **−55.80** | 是（10% 以上） |
| 红茶叶 | 700 g | 0 | 700 g | 750 g | **+50 g** | 7.1% | 50 × 8,400 ÷ 700 = **6.00** | 否 |
| 鲜奶 | 1,667 ml | 0 | 1,667 ml | 1,520 ml | **−147 ml** | −8.8% | 四舍五入(147 × 16,087 ÷ 1,667) = 四舍五入(1,418.59) = **−14.19** | 否 |
| 杯盖 | −10 | 0 | −10 | 20 | **+30** | 300% | 账面 ≤ 0 按最近进价 30 × 0.50 = **15.00** | 是 |

写下之后又卖了 2 份鸡腿（2 × 18.60 = 37.20）：鸡腿 10 个、186.00，**不算差异**。

交上后有 2 行超线；经理让另一个人复盘杯盖，再数还是 20（第一次的 20 留着）。确认生效：

| 库存品 | 生效前 | 这一条流水 | 生效后 |
|---|---|---|---|
| 鸡腿 | 10 个、186.00 | 盘亏 −3，按此刻平均 18.60：**−55.80** | **7 个、130.20** |
| 红茶叶 | 700 g、84.00 | 盘盈 +50 g，按此刻平均 0.12：**+6.00** | **750 g、90.00** |
| 鲜奶 | 1,667 ml、160.87 | 盘亏 −147 ml：**−14.19** | **1,520 ml、146.68** |
| 杯盖 | −10、−5.00 | 盘盈 +30，按最近进价：**+15.00** | **20、10.00**（= 20 × 0.50，不用补差） |

盘亏合计 −55.80 − 14.19 = **−69.99**，盘盈合计 6.00 + 15.00 = **21.00**。“交了就生效”的另一张表只盘红茶叶，实盘 740 g（差 −10 g，−1.3%，没超线）：交上就生效，盘亏 10 × 9,000 ÷ 750 = **−1.20**。25 小时前开始没交的盘点单作废，什么都不记。

ABC（最近 30 天出库金额：销售出库减冲回加退货损耗）：鸡腿 A（占前 80%），红茶叶、鲜奶 B，杯盖、米 C。

接口（`TestStockCountOverHTTP`）：糖 1,000 g、100.00（每 g 0.10），工作台盲盘写 900 g：差 −100 g、**−10.00**、−10%（正好 10%，超线）；让同一个人复盘写 950 g，第一次 900 g 留着；生效盘亏 −50 g、**−5.00**，账面 950 g、**95.00**。e2e：抹茶粉 1,000 g、500.00，写 1,200 g：+200 g、**+100.00**、20% 超线；复盘 1,050 g，生效盘盈 +50 g、**+25.00**。

### KC-S10 赠品不够就不送，订单金额不变（真库测试 `TestStockSampleKCS10_GiftShort`，规则 KC8、D16，接 S20）

S20 的“买茶送水”，水按件卖、卖完就停开着。账面 1 瓶时一行买 2 杯茶（要送 2 瓶）：不够 2 瓶，**这一行不送**；订单没有赠品行，金额就是 S20 的 **173.49**（2 杯茶 138.00、服务费 6.90、包装费 10.00、税 154.90 × 12% = 18.59，赠品本来就是 0 元行）；水还是 1 瓶。账面 2 瓶时照送，金额还是 173.49，水扣 2 瓶、剩 0、自动售罄。

### KC-S11 仍然卖，外卖单另扣一个袋子（真库测试 `TestStockSampleKCS11_ForceAndBag`，规则 KC3、KC4、KC6、KC7、KC8）

水按件卖、卖完就停开着，账面 1 瓶（进价 12.00）；每张外卖单另扣 1 个袋子（100 个 15.00，每个 0.15）。店铺税 12% 另加、服务费 5%、包装费 10.00。

| 步骤 | 订单金额 | 库存 |
|---|---|---|
| 顾客、店员（不点仍然卖）要 2 瓶 | 整单拒绝 `ITEM_UNAVAILABLE` | 什么都不扣 |
| 店员仍然卖 2 瓶（自取） | 60.00 + 服务费 3.00 + 包装费 10.00 = 73.00，税 **8.76**，合计 **81.76**（和不管库存时一样） | 这一行扣 2 瓶：1 瓶按平均 12.00 + 超出的 1 瓶按最近进价 12.00 = **24.00**，流水 `forced`；水 −1 瓶、−12.00；整单另扣 1 个袋子 **0.15**，袋子 99 个、14.85 |
| 加单 1 瓶，仍然卖 | 90.00 + 4.50 + 10.00 = 104.50，税 12.54，合计 **117.04** | 账面已 ≤ 0，整条按最近进价 **12.00**；不再扣袋子；水 −2、−24.00 |
| 另一张外卖单（茶） | — | 扣 1 个袋子 0.15：98 个、14.70 |
| 堂食一桌仍然卖 1 瓶 | — | 不扣袋子；水 −3、−36.00 |
| 取消第一张单 | — | 冲回 2 瓶 24.00、1 瓶 12.00、袋子 0.15：水 **0、0.00**，袋子 **99、14.85** |

### KC-S12 商品单独改选项用料（真库测试 `TestStockSampleKCS12_ItemOwnChoice`，规则 KC4、KC6、KC7）

进价同 KC-S1（茶 0.80 / g、鲜奶 0.095 / ml、果糖 0.06 / ml、中杯 2.80、杯盖 0.90、吸管 0.30、生珍珠 0.12 / g、黑糖 0.10 / g；熟珍珠一锅 2,000 g 用生珍珠 900 g + 黑糖 120 g）。选项模板：加珍珠 = 熟珍珠 +40 g，少糖 = 果糖 −50%。“奶绿”（茶 8 g、鲜奶 100 ml、果糖 20 ml、中杯 1 个）单独改了：加珍珠 = 熟珍珠 +60 g，少糖 = 不扣（它本来就不甜）。

| 一行 | 扣什么 | 成本 |
|---|---|---|
| 奶绿 · 加珍珠 · 少糖 | 茶 8 g **6.40** + 鲜奶 100 ml **9.50** + 果糖 20 ml（少糖不动）**1.20** + 中杯 **2.80** + 熟珍珠 60 g = 生珍珠 60 × 900 ÷ 2,000 = 27 g **3.24** + 黑糖 3.6 g **0.36** | **23.50** |
| 鲜奶茶 中杯 · 加珍珠 · 少糖（用模板的） | 茶 8 g 6.40 + 鲜奶 80 ml 7.60 + 果糖 10 ml 0.60 + 中杯 2.80 + 杯盖 0.90 + 吸管 0.30 + 熟珍珠 40 g = 生珍珠 18 g 2.16 + 黑糖 2.4 g 0.24 | **21.00** |

再存一次选项模板，奶绿自己的那几行不变；点“恢复模板”后奶绿的加珍珠一份成本回到 40 g 的 **2.40**。拒单全部冲回。订单金额照 S 规则算，库存不碰（KC7）。

### KC-S13 服务项目的耗材结账时扣（真库测试 `TestStockSampleKCS13_ServiceConsumables`，规则 KC3、KC4、KC6、KC8）

理发店“染发”用染发膏 60 g（卖完就停开着）和手套 2 只。进货：染发膏 100 g **120.00**（1.20 / g），手套 100 只 **50.00**。

| 步骤 | 库存 |
|---|---|
| 预约、到店 | 什么都不扣 |
| 第一位结账 | 染发膏 60 × 12,000 ÷ 100 = **72.00**，手套 2 × 5,000 ÷ 100 = **1.00**；染发膏剩 40 g、**48.00** |
| 还剩 40 g，不够一次：染发照样能预约（不自动售罄） | — |
| 第二位结账 | 要 60 g，只有 40 g：金额 = 48.00 −（−20 g × 1.20 = −24.00）= **72.00**；染发膏 **−20 g、−24.00**，流水不记 `forced` |
| 一个预约取消、一个爽约 | 什么都不扣 |

账单金额是服务自己的（K 规则），库存不碰（KC7）。

### KC-S14 Excel 期初和整张撤销（真库测试 `TestStockSampleKCS14_Opening`，规则 KC1、KC3、KC4、KC5）

一张有错的表（新库存品没写基本单位、种类写错、鲜奶写成 g、数量单位不存在、条码别人在用、包装单位写错、数量为负、同名两行）：8 行都标“有错”，金额 **0**，什么都不建、不记。

改好的表（鲜奶已有，账面 0）：

| 行 | 数量 | 单价 | 金额 |
|---|---|---|---|
| 鲜奶 24 盒（1 盒 = 1000 ml） | 24,000 ml | 95.00 / 盒 | 24 × 9,500 = **2,280.00** |
| 抹茶粉（新）3 罐（1 罐 = 500 g） | 1,500 g | 250.00 / 罐 | 3 × 25,000 = **750.00** |
| 可乐（新，成品）2 箱（1 箱 = 24） | 48 | 288.00 / 箱 | 2 × 28,800 = **576.00** |
| 手套（新）100 只 | 100 | 0.50 | 100 × 50 = **50.00** |
| 红茶叶（已有，没写数量） | — | — | 不记 |

期初单合计 2,280.00 + 750.00 + 576.00 + 50.00 = **3,656.00**；同一个键再导一次还是这张单。

再收鲜奶 10,000 ml **1,000.00**：鲜奶 34,000 ml、**3,280.00**。撤销期初单：鲜奶退出 24,000 ml，金额 = 四舍五入(24,000 × 328,000 ÷ 34,000) = 四舍五入(231,529.41) = **2,315.29**，剩 10,000 ml、3,280.00 − 2,315.29 = **964.71**；抹茶粉、可乐、手套都回到 **0、0.00**（整张退出，金额 = 原来的全部）。再撤一次 `DOC_UNDONE`；8 天前的期初单 `UNDO_TOO_LATE`；入库单不能当期初单撤（`NOT_FOUND`）。

工作台收货（`TestStockWorkbenchOverHTTP`）：牛奶 2,000 ml、单价 0.12 / ml，金额 2,000 × 12 = **240.00**，工作台上看不到这个数，店主在后台看得到。

### KC-S15 报损：按配方展开、待批、驳回、批准、撤销、报表（真库测试 `TestStockSampleKCS15_Waste`，规则 KC4、KC5、KC14）

进货同 KC-S1：红茶叶 1,000 g 800.00（每 g 0.80）、鲜奶 10,000 ml 950.00（每 ml 0.095）、果糖 1,000 ml 60.00、大杯 100 个 320.00、中杯 100 个 280.00、杯盖 100 个 90.00、吸管 100 根 30.00、生珍珠 1,000 g 120.00、黑糖 1,000 g 100.00、外卖袋 100 个 15.00，合计 **2,765.00**。店设的线 ₱500.00。

0. 一杯中杯自取，做了之后退货：退货损耗 = 中杯 19.20（KC-S1）+ 外卖袋 0.15 = **19.35**。红茶叶 992 g、793.60；鲜奶 9,920 ml、942.40。
1. 员工（工作台，不能管库存）报“做坏了”2 杯 **大杯 · 加珍珠**，按配方展开（不是外卖，不扣袋子）：红茶叶 20 g × 0.80 = 16.00、鲜奶 240 ml × 0.095 = 22.80、果糖 60 ml × 0.06 = 3.60、大杯 2 × 3.20 = 6.40、杯盖 2 × 0.90 = 1.80、吸管 2 × 0.30 = 0.60、熟珍珠 80 g = 生珍珠 36 g × 0.12 = 4.32 + 黑糖 4.8 g × 0.10 = 0.48，合计 **56.00** ≤ 500.00，马上生效。工作台的预览看不到金额。红茶叶 972 g、777.60；鲜奶 9,680 ml、919.60。
2. 员工报“变质”红茶叶 700 g：没拍照 `PHOTO_REQUIRED`；拍了照，估算 700 × 0.80 = **560.00** > 500.00，**待批**，账面不动，推给店主。
3. 员工报“过期”鲜奶 6,000 ml，估算 6,000 × 0.095 = **570.00**，待批；店主驳回“数量不对”（驳回不写原因 `VALIDATION`，驳回后不能再批 `WASTE_CLOSED`），账面不动；员工重报 2,000 ml = **190.00**，马上生效：鲜奶 7,680 ml、919.60 − 190.00 = **729.60**。
4. 红茶叶又进 1,000 g **900.00**：1,972 g、777.60 + 900.00 = 1,677.60。这时批准第 2 步：按批准那一刻的平均成本，四舍五入(700 × 167,760 ÷ 1,972) = 四舍五入(59,549.696) = **595.50**（不是写下时的 560.00）；红茶叶 1,272 g、1,677.60 − 595.50 = **1,082.10**。
5. 店主自己报“过期”鲜奶 6,000 ml：6,000 × 72,960 ÷ 7,680 = **570.00**，店主能管库存，超过线也马上生效：鲜奶 1,680 ml、**159.60**。
6. 店主撤销第 1 步：每行按原来的数量和金额退回：红茶叶 +20 g +16.00 → 1,292 g、**1,098.10**；鲜奶 +240 ml +22.80 → 1,920 ml、**182.40**；大杯回到 100 个 320.00，黑糖回到 1,000 g 100.00。再撤一次 `DOC_UNDONE`；8 天前生效的 `WASTE_TOO_LATE`；工作台不能撤销。

本周报表（店主）：

| 按原因 | 张数 | 金额 |
|---|---|---|
| 过期 | 2 | 190.00 + 570.00 = **760.00** |
| 变质 | 1 | **595.50** |
| 退货损耗（系统） | 1 份 | **19.35** |
| 做坏了 | 0（撤销了） | 56.00 − 56.00 = **0.00** |
| 合计 | | 760.00 + 595.50 + 19.35 = **1,374.85** |

本周进货 2,765.00 + 900.00 = **3,665.00**。按库存品前 5：鲜奶 2,000 + 6,000 + 80（退货损耗）= 8,080 ml、190.00 + 570.00 + 7.60 = **767.60**；红茶叶 700 + 8 = 708 g、595.50 + 6.40 = **601.90**；中杯 1 个 **2.80**；果糖 20 ml **1.20**；杯盖 1 个 **0.90**。按人：员工 2 张 595.50 + 190.00 = **785.50**，店主 1 张 **570.00**（退货损耗不算人）。工作台看报表没有金额。被驳回的、撤销的不算进合计，订单的金额前后不变（KC7）。

另见 `TestStockWasteRules`：中杯 · 少糖 1 份 = 红茶叶 8 g 6.40 + 鲜奶 80 ml 7.60 + 果糖 20 × 50% = 10 ml 0.60 + 中杯 2.80 + 杯盖 0.90 + 吸管 0.30 = **18.60**；直接写熟珍珠 1,000 g 展开成生珍珠 450 g 54.00 + 黑糖 60 g 6.00 = **60.00**；鲜奶 2 盒（1 盒 = 1,000 ml）= **190.00**；“其他”不写说明 `NOTE_REQUIRED`，写了说明的杯盖 3 个 = **2.70**；线设 ₱300.00 时大杯 100 个 **320.00** 待批，线设 0 都马上生效；不扣库存的商品 `WASTE_NO_STOCK`。`TestStockWasteOverHTTP`：牛奶 2,000 ml 每 ml 0.10，线 ₱50.00：报 500 ml = 50.00 正好等于线，马上生效；600 ml、700 ml 待批。

### KC-S16 入库单录错了，用掉一部分后更正（`TestStockCheckSamples`、真库测试 `TestStockSampleKCS16_Correction`，规则 KC3、KC5、KC12）

**价格录错**：鲜奶 RK 10 盒 × ₱95.00 = 10,000 ml、**950.00**（每 ml 0.095）。卖掉 4,000 ml：出库 4,000 × 0.095 = **380.00**，剩 6,000 ml、570.00。发现单价其实是 ₱98.00，7 天内更正：

1. 原单原样退回 10,000 ml、950.00：账面 6,000 − 10,000 = −4,000 ml，金额 570.00 − 950.00 = **−380.00**；KC3 要 −4,000 × 最近进价 0.095 = −380.00，正好，不用补差。
2. 按 ₱98.00 再入 10,000 ml、**980.00**：入库前账面 < 0，入库后金额应为 6,000 × 0.098 = **588.00**；−380.00 + 980.00 = 600.00，补差 588.00 − 600.00 = **−12.00**（卖掉的 4,000 ml 按 ₱98 算本该 392.00，当时记了 380.00，差的 12.00 记成本补差）。
3. 核对：980.00 = 380.00（已卖）+ 12.00（补差）+ 588.00（还在）✓。

**数量录错**：吸管 RK-1 500 根 × 0.30 = **150.00**，RK-2 500 根 × 0.35 = **175.00**，共 1,000 根 325.00（每根 0.325）；卖掉 800 根 **260.00**，剩 200 根、65.00。RK-1 其实只来了 300 根、90.00：

1. RK-1 原样退回 500 根、150.00：账面 −300 根，金额 65.00 − 150.00 = −85.00；KC3 要 −300 × 最近进价 0.35 = **−105.00**，补差 **−20.00**。
2. 按 300 根、90.00 再入：账面 0，金额应为 0；−105.00 + 90.00 = −15.00，补差 **+15.00**。
3. 两次补差合计 −20.00 + 15.00 = **−5.00**；核对：进货 90.00 + 175.00 = 265.00 = 已卖 260.00 + 补差 5.00 + 还在 0 ✓。

8 天前的入库单不能更正（`STOCK_FIX_LATE`），已更正过的不能再更正，订单金额前后不变（KC7）。欠款那一边（`supplier_reverse` + 新的 `supplier_bill`）见 BALANCE_CHECK.md 的 B-S33 第 4 步。

另见 `TestStockOrders`（第 9.2、9.3 节）：鲜奶账面 3,500 ml（₱95 一盒）、预警 5,000、标准量 20,000 → 建议 20,000 − 3,500 = 16,500 ml，向上取整 **17 盒**；果糖账面 0、只设预警 1,000 ml → 补到预警 **1,000 ml**；订货单发出后这 17 盒算在途，不再建议；第一次收 15 盒、每盒 ₱105.00（比 ₱95 贵 10 ÷ 95 = 10.53%，四舍五入标“贵了 +11%”），当场拒收 1 盒，订货单“部分到货”；第二次收鲜奶 2 盒，单价没填按订货单的 ₱95 = **190.00**，果糖没来、来的是大杯 100 个 **320.00**（标“替 果糖”），订货单“到齐”，再收就拒绝。鲜奶 20,500 ml、332.50 + 1,575.00 + 190.00 = **2,097.50**；欠乳业 1,575.00 + 190.00 + 320.00 = **2,085.00**。

KC-S1 到 KC-S5、KC-S10 到 KC-S16 的每个数都另用一个独立的小脚本（不调程序，按同样的四舍五入）复核过，一分不差。

## 5. 改动流程（每个涉及金额的 PR 都要做）

1. **先想清楚算法**：新规则落在第 2.1 节哪个阶段？谁出钱（店铺 / 平台）？和现有活动、券能不能叠加？退菜、退款、加单时怎么变？拿不准的业务规则先问 brian，不要自己定。
2. **只走一条路**：所有算钱的地方都是 `loadMoney → choosePromo → priceMoney → saveMoney`（`internal/app/money.go`），引擎是 `internal/pricing.Price`。新活动 = 规则表 `rules.go` 加一项，或引擎加一种 `Adjustment`；不要在别处再写一份“这张单该收多少”。
3. **只读快照**：改单只读订单自己存的费率、活动规则、券金额，不读门店或活动表“现在”的值。新规则要在 `order_discounts.rule` 或订单列上存下单时的快照。
4. **写手算样例**：在 `TestPricingCheckSamples` 加至少一个手算样例（数字手算，最好另用脚本复核），并把算法写进本文第 4 节。
5. **写场景测试**：按第 3 节找到对应格子，在 app 包里建真实订单，每一步调用 `checked(t, "步骤", orderID)`；新的改单路径要加进 `TestPricingCheckChain` 或另写一条链。如果引擎加了新阶段或新规则，同步更新 `pricing.Check`（C 规则）和本文第 2 节。
6. **前端预估要一致**：前端只显示后端算好的金额；唯一的例外是购物车预估（`web/src/dishPromo.ts`），改了后端算法就要同步改它和 `web/tests/dishpromo.test.mjs`。
7. **跑验算**：`make pricing-check` 全部通过；有真实数据时再跑 `make pricing-check-db`。
8. **PR 描述里写“金额验算”一节**：改了哪条规则、落在第 3 节哪几格、新增了哪些样例和测试、`make pricing-check` 的结果。
9. **验算发现现有算法本身有错（不是这次改动引起的）时，先停下告诉 brian**，说清楚哪张单、哪条规则、错多少钱，等 brian 决定再改。不要改断言去凑现有结果，也不要顺手“修”掉。

### 不允许

- 用浮点数算钱，或者在多个地方各自四舍五入再相加
- 绕开 `saveMoney` 直接 `UPDATE orders` 的金额列、`order_items` 的分摊列、`order_discounts`
- 修改或删除 `order_money_events`（只追加；更正用新的一条）
- 改单时读门店现在的税率、服务费率，或活动现在的类型、门槛、面额
- 为了让测试通过去改第 4 节样例的数字，或跳过、删掉验算测试

---

## 6. 已知的局限（改到这些地方时要特别小心）

- **币种小数位**：所有币种都按 1/100 存，日元、越南盾、韩元等会出现“半日元”（PRICING_REVIEW.md 问题 6，第 5 步，还没做）。做这一步时要给第 4 节加无小数币种的样例。
- **税的分摊**：包装费那一份税不落在任何一道菜上，所以 C7、D8 只能要求“各道菜税之和 ≤ 税”。按菜退款时这部分（连同包装费、配送费）在退最后一道菜时一起退（样例 S11）。
- **配送费**：店员改过的配送费没有单独记原区域运费；配送费不计税。
- **对账和账单**仍按订单和退款表汇总，流水用来核对；改对账逻辑时要同时跑 `TestReconciliation`、`TestPlatformReconciliation`、`TestBills` 和 D6。
