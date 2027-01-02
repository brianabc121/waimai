# 余额验算方法

版本 v1.0 · 2026-11-27 · brian 定的铁规则：**凡是新增或改动涉及余额的功能（店铺退款余额、储值“充值送”、平台余额和奖励金、账本本身），都必须按本文重新验算，验算全部通过才能合并。** 这条规则和 [PRICING_CHECK.md](PRICING_CHECK.md)（订单金额验算）一样，没有例外。

余额的架构评审和业内做法见 [BALANCE_REVIEW.md](BALANCE_REVIEW.md)；业务规则见 [REFUND_BALANCE_DESIGN.md](REFUND_BALANCE_DESIGN.md)（退款余额）、[STORED_VALUE_DESIGN.md](STORED_VALUE_DESIGN.md)（储值）。本文只讲两件事：**余额是怎么记的**，以及**怎么证明没记错**。

---

## 0. 什么时候必须验算

改动只要碰到下面任何一项，就要走完第 6 节的流程：

- 用余额付款、订单变小退回余额、退款退到余额、撤回、冻结、限额
- 储值：充值、撤销充值、储值付款、退回储值、退储值（提现）、赠送、充值送的券
- 次卡和课包（服务第三批）：卖卡、结账用卡、退款退回卡上、退卡、冷静期、国家开关和上限；课程迟取消和缺课扣课包、撤销缺课退回（服务第四批）
- 平台余额、平台奖励金、平台后台“调整钱包”
- 集运单（快递集运，docs/PARCEL_DESIGN.md 第 10.4 节）：用余额、储值付运费，发出前取消退回；以后的赔付进余额（第三批）
- 平台服务费（docs/PLATFORM_FEE_DESIGN.md）：商户的服务费账（`fee_due`、`fee_charged`）、订单完成时记、退款退回、费率表 `fee_rates`、`order_fees`、`order_fee_returns`；文件 `internal/app/platform_fee.go`、`platform_fee_views.go`、`web/src/fees.ts`。同时要走 PRICING_CHECK.md 第 2.3a 节（FW 规则）。**付服务费**（第二批）：商家提交的付款 `fee_payments`、平台确认和撤销、平台记收款、减免、更正、退预存、从商家余额转来充服务费的（`fee_offset`，见下一条商家余额）、收款账户 `fee_pay_accounts`、月账单；文件 `internal/app/platform_fee_pay.go`、`platform_fee_pay_check.go`、`platform_fee_notes.go`。**收尾**（第四批）不加账户、不加凭证：总部后台的平台服务费页和付款（`internal/app/platform_fee_hq.go`、`internal/httpapi/platform_fee_hq.go`）、明细 / 月账单 / 付款记录导出（`platform_fee_export.go`），读和提交的还是同一本账。**欠费停用**（第三批）不加账户、不加凭证，但它读 `fee_due` 决定商户能不能用，所以也算：上限 `fee_limits`、商户单独上限 `fee_merchant_limits`、每本账的状态 `fee_book_states`、临时放行、只读拦截；文件 `internal/app/platform_fee_lock.go`、`platform_fee_lock_views.go`、`platform_fee_alert.go`、`internal/httpapi/platform_fee_gate.go`（规则 W69，PRICING_CHECK.md 的 FW12–FW14）
- 商家余额（docs/PLATFORM_FEE_DESIGN.md 第 13.6、13.7 节，brian 2026-12-24 定）：顾客用平台券减掉的钱是平台欠商户的，**订单一完成**，这张单的平台券补贴就记进商户的**商家余额**（`mb_balance`、`mb_coupon`、`mb_back`、`mb_paid`、`mb_fee`；每月的平台券月结单只是当月的汇总，用来对账，不入账），平台管理员从里面打款给商户或手动转去充平台服务费，记错了撤销；**订单完成以后又按商品退款，平台券不再补的那部分跟着退款从余额收回**（第 13.8 节，brian 2026-12-24 定；`returnOrderSubsidy`，表 `order_subsidy_returns`，`internal/app/voids.go` 的 `Refund`）；表 `merchant_withdrawals`、订单上的 `subsidy_booked`、`subsidy_statement_id`、`platform_settlements.booked_at`（只有改成按订单入账以前整张入账的月结单有值）；文件 `internal/app/merchant_balance.go`、`merchant_balance_check.go`、订单完成的六处（都走 `booksOnCompletion`）、`bills.go` 里写月结单的地方、`internal/httpapi/bills.go`、`web/src/views/admin/AdminBills.vue`、`web/src/views/BillsView.vue`、`web/src/views/RefundSheet.vue`（规则 W66、W70、W71、W72）。**商家余额和平台服务费是两本独立的账：任何改动都不能让它们自动互抵，钱从这边到那边只有管理员手动转这一条路。**
- 推广金（docs/MALL_ADS_DESIGN.md 第 9 节，brian 2026-12-25 定“单独推广金”）：商户在商城竞价推广花的钱，是第三本账（`tg_balance`、`tg_paid`、`tg_from_mb`、`tg_spent`、`tg_out`；商家余额那边加 `mb_tg`），先充后用、永远不欠；进来只有线下转账（平台确认到账才记）和平台管理员手动从商家余额转，出去只有点击费（第二批：商城“附近的店”的广告，每个整点把上一小时的收费点击记一张）和退回；表 `tg_topups`、`tg_refunds`、`merchant_withdrawals` 里 `kind` = `tg` 的行、`tg_clicks`、`tg_day_spend`；文件 `internal/app/tg_wallet.go`、`tg_ads.go`、`tg_check.go`、`merchant_balance.go`、`internal/httpapi/tg.go`（规则 W70、W71、W73–W78）。**推广金、商家余额、平台服务费三本账之间没有任何自动抵扣；推广金和服务费之间连手动转的路都没有。**
- 个人推广金（docs/LISTING_ADS_DESIGN.md 第 8.2 节，广场竞价推广第二批）：个人在房屋、二手、黄页“推一推”自己的条目花的钱，是第四本账，挂在顾客身上（`tgc_balance`、`tgc_paid`、`tgc_spent`、`tgc_out`），先充后用、永远不欠；进来只有线下转账（平台确认到账才记），出去只有点击费和退回（只退回最近一次确认的充值付款的那个账户）；表 `tgc_topups`、`tgc_refunds`、`tgc_limits`；推一推（第二批上②）的表 `tg_boosts`、`tgc_clicks`、`tgc_day_spend`、`tgc_shows`、`tgc_appeals`、`tgc_blocks`、`tgc_tells`；文件 `internal/app/tgc_wallet.go`、`tg_boost.go`、`tg_boost_ads.go`、`tgc_check.go`、`internal/httpapi/tgc.go`（规则 W80–W84）。**和商家推广金、商家余额、服务费、店铺余额、储值、次卡之间没有任何凭证。**
- 进阶功能里动钱的开关（docs/MERCHANT_FEATURES_DESIGN.md 第 16、21.5 节）：充值送（F18）、次卡（F19）、退款和找零存店铺余额（F20，原来的 `branches.change_credit`）、竞价推广（F25）关掉以后只停新的，顾客和商户已有的钱照常付、退、看；关掉前查的（`internal/app/features_wallet.go`）和关着时留着的页面（登录的 `kept`）也算（样例 B-S111–B-S114）；申请审批和奖惩（F13）要等申请、待付款、奖惩都处理完、员工往来账都清了才关得掉，关着时不能新申请、不记账，往来账照常读（`internal/app/features_staff.go`，样例 B-S115）；连锁总部在设置下发里把这些功能锁定打开或关闭（docs/MERCHANT_FEATURES_DESIGN.md 21.7 节，`internal/app/features_hq.go`）走的是同一个开关，正在用的门店跳过，也算（样例 B-S116）；平台让某项“不开放”并“一起关掉”（docs/MERCHANT_FEATURES_DESIGN.md 21.8 节，`internal/app/features_platform.go`）也是替各店按这个开关关，正在用的跳过、下次保存再试，重新开放时平台关掉的店再打开，也算（样例 B-S117）；进阶页的“常用组合”一次打开几项（docs/MERCHANT_FEATURES_DESIGN.md 21.9 节，`internal/app/features_tips.go` 的 `TurnOnCombo`），里面有充值送、次卡，每项也走店主自己的开关，打开本身不记账，也算（样例 B-S118）
- 让 TA 帮忙付款（docs/PAY_FOR_ME_DESIGN.md，`internal/app/pay_asks.go`）：朋友用自己的余额或储值付别人的整张单，单子退回来的钱都进付款的人的余额（规则 W85、W86，样例 B-S119–B-S125）
- 账户种类、凭证种类、记账规则表 `wallet_journal_rules`
- 对账、账单里和余额、储值有关的数（钱箱里的储值现金、储值卡片）
- 文件：`internal/app/wallet*.go`、`day_range.go`（余额账本、对账、服务费“哪几笔算哪一天”）、`stored.go`、`service_packs*.go`（次卡）、`class_forfeits.go` 和 `classes.go`（课程扣课包）、`voids.go`（退款拆分）、`me.go`、`me_admin.go`（平台钱包）、`reconcile.go`、`bills.go` 里的余额部分，`web/src/walletLedger.ts`、`stored.ts`、`credit.ts`
- 开放接口用密钥动钱（`internal/app/open_money.go`、`internal/httpapi/open_money.go`、`open_stored.go`、`open_backoffice.go` 的动钱清单 `keyMoneyOpen`，迁移 00278 账本上的 `wallet.changed` 事件触发器）：退到余额、储值充值和撤销、退储值，和后台按钮同一个函数、同一种凭证，多了每天上限和接口幂等键（PRICING_CHECK.md 规则 KF6）；代客下单用顾客的店铺余额付款（稳定接口 `openManualOrder`、后台同款 `keyMoneyFields` 的 `credit`）也要密钥开着“动钱”（样例 KF-B4）；稳定接口的对账、账单汇总和它们的导出（`internal/httpapi/open_reports.go`、`internal/app/open_exports.go`，评估 96a6f25 第 7 批）读得到余额和储值的数（退到余额、用余额付的、储值），只读、不记凭证（样例 KF-B5）
- 任何碰 `wallet_*` 表、`order_refunds`、`topups`、`stored_cashouts`、`customer_packs`、`pack_uses`、`pack_forfeits`、`orders.credit_paid / stored_*_paid / pack_*_paid` 的迁移或 SQL

拿不准算不算，就当算。余额的改动几乎都同时碰订单金额，所以 **PRICING_CHECK.md 的流程也要一起走**。

---

## 1. 一键运行

```bash
# 需要本地 PostgreSQL；空库即可，测试会自己建表
export TEST_DATABASE_URL='postgres://USER:PASS@localhost:5432/waimai_test?sslmode=disable'
make balance-check      # = make pricing-check + 余额接口测试
```

没装 Go 和 PostgreSQL 的电脑（只有 Docker）可以这样跑，用的是只在内存里的临时数据库，和本机店铺的数据分开，结果在 `.check/last.log`：

```bash
docker compose -f docker-compose.check.yml run --rm check
docker compose -f docker-compose.check.yml down
```

app 包的测试分成几组同时跑，每组一个自己的临时数据库，每组最后都跑一遍总核对（`zz_*_test.go`），跑完清点有没有漏跑的测试（`scripts/check/parallel.mjs`）；把 `check` 换成 `check serial` 是原来一个一个跑的办法，用来对照。每组各自的日志是 `.check/part-*.log`。

它跑：

| 部分 | 文件 | 查什么 |
|---|---|---|
| 余额手算样例 | `internal/app/balance_check_test.go` | 第 4 节 B-S1 到 B-S4 在真库上逐分相等：每个账户的余额、每张单扣了多少、退款拆成几份、日终试算每一格 |
| 退款余额、储值的流程和算法 | `wallet_test.go`、`stored_test.go`、`wallet_hardening_test.go`、`voids_test.go` | 第 4 节 W-S、SV-S 样例；第 3 节每个场景；改坏数据能被检查抓到；数据库拒绝绕路改账 |
| 全账本检查 | `wallet_check.go` 的 `CheckWallet`，在 `zz_pricecheck_test.go` 最后跑 | app 包所有测试留下的整本账满足 W1–W20 |
| 逐单检查 | `money_check.go` 调 `checkOrderCredit` | 每个 `checked(t, …)` 都验这张单的 W3–W13 |
| 员工往来 | `internal/app/staff_money_test.go`、`staff_money2_test.go`、`discipline_money_test.go`、`codex_review_08d6ec0_test.go` | 第 4 节 B-S24–B-S32、B-S35、B-S36 逐分相等；改坏付款记录、报销金额、采购结清金额、月结已结、离职不记、罚款和奖金的凭证能被 W28–W36 抓到（`TestStaffMoneyCheckCatchesTampering`、`TestStaffMoney2CheckCatchesTampering`、`TestDisciplineMoneyCheckCatchesTampering`） |
| 欠供应商 | `internal/app/stock_purchase_test.go`、`supplier_pay_test.go` | 第 4 节 B-S33、B-S34 逐分相等；改坏入库单的欠款凭证、入库行、退回单认的金额能被 W37–W40 抓到（`TestSupplierChecksCatchTampering`）；改坏付款金额、付款方式、手动标撤销、勾别家的入库单能被 W37、W41–W43 抓到（`TestSupplierMoveChecksCatchTampering`）；`internal/app/stock_receive_check_test.go` B-S41、B-S42 逐分相等，店员从钱箱付的各种拒绝什么都不记（W53），接口 `TestStockReceiveCheckOverHTTP`；`internal/app/stock_notes_test.go` B-S46 逐分相等，同一张票据、同一个单号的各种拒绝什么都不记，改坏能被 W54 和 PRICING_CHECK.md KC17 抓到（`TestBalanceSampleNoteOnce`）；按订货单收货拍票据（PRICING_CHECK.md KC-S23，`TestStockNoteOrder`）欠 3,555.00 逐分相等、`walletClean` |
| 付款时优先用余额 | `internal/app/balance_first_test.go`、`internal/httpapi/table_credit_test.go` | 第 4 节 B-S65、B-S67 逐分相等（扫码分两次用余额买单、结账抹零退回；结算页用余额、加单再用、退货退回），B-S68 拒绝的什么都不记；店员凭验证码用余额给顾客发消息；改坏 `credit_customer_id`、删掉扫码顾客的到桌记录、改凭证的操作人能被 W57、W58 抓到（`TestBalanceFirstChecksCatchTampering`）；接口 `TestTableCreditOverHTTP`（没登录、没扫这桌的码、没带键都拒） |
| 付款时优先用余额 · 店员端 | `internal/app/balance_desk_test.go`、`internal/app/review_r11_money_test.go`、`internal/httpapi/desk_credit_test.go` | 第 4 节 B-S64、B-S70 逐分相等（外卖下单先发验证码、下单时一起扣、退货后骑手少收）；输错码、看到的金额不对、带了在线付款都不下单不扣，用过的码不能再用；“先下单，余额等顾客回码”的单在订单详情用同一个码扣；码过期、别家店的码不能用；店员查余额记审计；把验证码改成别的号码、改到 5 分钟以前、去掉订单能被 W55 抓到（`TestBalanceFirstDeskCheckCatchesTampering`）；接口 `TestDeskCreditOverHTTP`（没有接单/桌台/代客下单权限、开放接口的键都拒，扫码顾客按 `guest_id` 发码） |
| 付款时优先用余额 · 付款码和授权 | `internal/app/balance_consent_test.go`、`internal/httpapi/consent_test.go` | 第 4 节 B-S66 逐分相等（授权自动扣到每单上限、剩下的验证码补扣、顾客收到两条消息），B-S68 后两条（关了授权再按授权下单：照下、标余额待确认、不记；付款码过期、用过、输错都不记）；付款码一分钟一个、新的出来旧的作废、别家店的单不收、输错 5 次锁 10 分钟（`TestBalanceFirstPayCode`）；授权上限不超过门店最高、店主改低按低的扣、门店填 0 不接受、店员能帮关不能帮开（`TestBalanceFirstAutoSpendLimits`）；改授权记录的上限、时间、金额、消息，把付款码的用掉时间往前挪，都能被 W55、W56 抓到（`TestBalanceFirstConsentChecksCatchTampering`）；接口 `TestConsentOverHTTP`（没登录拒、超过门店最高拒、厨房不能关、开放接口的键不能调） |
| 审查 21f1e0c 第 2 批 | `internal/app/review_r11_b2_test.go`、`balance_limits_internal_test.go` | 第 4 节 B-S71、B-S72 逐分相等（桌台面板按钮上写多少就扣多少、付过的那位顾客由服务器说；借款以后的罚款不再从借款里重复扣）；顾客注销以后 W55 不误报；凭小票结清采购同一个键只记一次；限额默认值按币种（₱2,000.00 约等于 S$47、₫860,000、US$34、¥5,200） |
| 免找零：找零存进余额 | `internal/app/change_balance_test.go`、`balance_check_test.go`（`TestBalanceSampleChange*`、`TestBalanceChangeCheckCatchesTampering`）、`internal/httpapi/change_balance_test.go` | 第 4 节 ZL-S1–ZL-S7、ZL-S9 逐分相等（全存、找纸币、门口给的不一样、出发后改价、余额先付、存不了、全连锁钱包）；改坏核款记录的存入、给自取单记存入、改坏门店那边、凭证挂不到收过现金的单，能被 LQ13、LQ14、W59、W60、W62 抓到；规则表只让 `change_in` 动顾客储值本金和 `store_change` |
| 免找零第二批：核款前更正、门口顾客同意、商家替顾客选 | `internal/app/change_fix_test.go`（`TestBalanceSampleZLS8_*`、`TestChangeFixMoreAndWay`、`TestPricingSampleZLS10_StaffOrder`、`…ZLS11_AgreedAtTheDoor`、`TestChangeAgreedForANumberAlone`、`TestChangeWithAnOutsideCourier`）、`balance_check_test.go`（`TestBalanceChangeCheckCatchesTampering` 的 W61 部分）、`internal/httpapi/change_balance_test.go`（`TestChangeBalanceOverHTTPDesk`） | 第 4 节 ZL-S8 逐分相等（收回 500.00；顾客花掉 415.50 以后只收回 154.50、345.50 记骑手名下；连改四次）；没有更正记录的 `change_revoke`、更正记录和凭证金额对不上、最后一条更正和核款记录对不上、核款以后的更正、没有更正却有“收不回”，能被 W61 抓到；没同意就存得比顾客选的多能被 LQ14 抓到 |
| 平台服务费第一批：计费和记账 | `internal/app/platform_fee_test.go`、`balance_check_test.go`（`TestBalanceSamplePlatformFee`）、`internal/pricing/fee_test.go`、`internal/httpapi/platform_fee_test.go` | 第 4 节 B-S73 逐分相等（两张记、两张退回，每张凭证、每个账户、记完后欠多少）；PRICING_CHECK.md 的 FW-S1–FW-S6、FW-S10–FW-S14；改坏 `order_fees`、凭证挂错订单、账户余额对不上能被 FW3、FW5、FW6、FW7、W63、W64 抓到（`TestPlatformFeeChecksAndBoard`）；数据库拒绝改删服务费明细和凭证、别的凭证记到服务费账户、不平的凭证、别的商户的门店、改账本时区、改删费率（W68）；接口的权限、幂等键和各页的数（`TestPlatformFeeOverHTTP`） |
| 平台服务费第二批：付款 | `internal/app/balance_check_test.go`（`TestBalanceSampleFeePay`、`…FeePayTakenBack`、`…FeeChanges`）、`review_r12_b2_fees_test.go`（`TestBalanceSampleFeeCorrectedThenRefunded`，B-S89）、`platform_fee_pay_test.go`、`internal/httpapi/platform_fee_pay_test.go` | 第 4 节 B-S74–B-S76 逐分相等（每张凭证、五个账户、记完后欠多少；B-S77 月结款自动抵服务费已取消，换成下面商家余额的 B-S82）；提交、退回、撤回不记账；确认的金额可以和提交的不一样；同一个键再按一次不重记；减免、更正、退预存、撤销各自的上限（多一分就拒绝）；明细和月账单读的就是账本（`TestPlatformFeePayLinesAndStatement`）；涨价通知每个商户只发一次（`TestPlatformFeeRateNote`）；接口的权限（只有店主能提交和撤回）、幂等键（`TestPlatformFeePayOverHTTP`） |
| 商家余额：平台券补贴和服务费分开记 | `internal/app/balance_check_test.go`（`TestBalanceSampleMerchantBalance`、`…MerchantBalanceRevoke`）、`review_r13_b10_test.go`（`TestBalanceSampleSameTransferAgain`，B-S109）、`merchant_balance_test.go`（`TestBalanceSampleMerchantBalanceTwoStores`、`TestBalanceSampleMerchantBalanceFromBefore`、`TestMerchantBalanceChecks`、`TestMerchantBalanceRefusals`）、`merchant_balance_refund_test.go`（`TestBalanceSampleMerchantBalanceRefund`、`…RefundShort`、`TestMerchantBalanceRefundFromBefore`、`TestMerchantBalanceRefundChecks`）、`bill_test.go`、`internal/httpapi/merchant_balance_test.go`（`TestPlatformFeeBalanceOverHTTP`） | 第 4 节 B-S82–B-S87 逐分相等（每张凭证、商家余额的五个账户、服务费的账户、记完后的余额和欠的）；完成以后按商品退款，平台券不再补的部分在退款的同一个事务里从余额收回，券还抵得满剩下的商品时一分不收，退完全部收回，先试算不落库；余额已经打款、不够收回时记成负数，之后进来的补贴先补上，补平之前打款和转出都拒绝；以前完成没入账的订单退款时先入账再收回，以前整张入账的月结单后面的订单照样收回，以前整单退过、没收回的订单由后台一轮补收回一次；直接改坏（收回记录的数、链、记没记账、删掉记录、退完了还留着补贴、余额低于收回的总数、提现以后余额为负），BT1、W70–W72 都查得出来；订单完成那一刻补贴就在余额里，不动服务费账；写月结单不入账，再写一遍也不变；以前完成的订单由后台一轮补记一次，以前整张入账的月结单后面的订单不重记；打款和转去充服务费多一分就拒绝 `MB_SHORT`；转去充服务费两边各一张凭证、各带备注；撤销时两边一起回去，撤过的不能再撤；同一个键再按一次不重记，换了内容回 `IDEMPOTENCY_CONFLICT`；直接改坏任何一边（订单上记的数、订单的补贴、月结单标记、凭证），W66、W70、W71 都查得出来；只有平台管理员能动（没有平台登录的 401），商家端只能读（收银 403、别的商户 404）；原来的“标记已付款”接口没有了（404） |
| 推广金第一批：充值、商家余额转入、退回 | `internal/app/balance_check_test.go`（`TestBalanceSampleTgTopups`、`TestBalanceSampleMerchantBalanceToTg`）、`tg_wallet_test.go`（`TestTgRefusals`、`TestTgCheckCatches`）、`internal/httpapi/tg_test.go`（`TestTgWalletOverHTTP`） | 第 4 节 B-S92、B-S93 逐分相等（每张凭证、推广金的五个账户、商家余额的六个账户、服务费账一分不动）；提交、撤回、驳回、申请退回都不记账，平台确认、平台自己记收款、退回转出去以后才记；确认的金额可以和提交的不一样（必写原因）；一张截图在推广金充值和服务费付款里加起来只能用一次（`TG_PROOF_USED`）；撤销充值、撤销转入、退回多一分就拒绝（`TG_REVOKE_SHORT`、`TG_SHORT`），花掉、退掉的撤不回；一个商户一种币种同时只能有一笔等着的退回（`TG_REFUND_WAITING`）；转去充推广金两边各一张凭证、各带备注，撤销时两边一起回去；同一个键再按一次不重记；还有推广金的商户不能删（`TG_OPEN`）；给商户的平台消息和记账在同一个事务里入队，记一次只发一条，记录、充值、退回都能往前翻到底（审查 R13 第 4 批，`review_r13_b4_tg_test.go` 的 `TestR13TgNotesOnce`、`TestR13TgBookPages`）；直接改坏（确认了没记账、服务费付款用了充值的截图），W76 查得出来；撤回、驳回了的充值和付款，它的截图能再用（审查 R13 B50d-2，B-S108）；店铺“余额账本”页不列推广金；只有店主能提交、撤回和申请退回（`OWNER_ONLY`），能看账单的才能看（收银 403），别的商户 404，没登录 401，平台接口没有平台登录 401；开放接口的密钥动不了推广金 |
| 推广金第二批：附近的店的广告（点击费） | `internal/app/balance_check_test.go`（`TestBalanceSampleTgFeeStopped`、`TestBalanceSampleTgClicksBooked`）、`tg_ads_test.go`（`TestTgClicksThatDoNotCount`、`TestTgBudgetLastClick`、`TestTgClickBack`、`TestTgClickCheckCatches`、`TestTgOrderFromAd`、`TestTgAdsInTheMall`）、`internal/httpapi/tg_ads_test.go`（`TestTgAdsOverHTTP`） | 第 4 节 B-S94、B-S95 逐分相等（每张凭证、推广金的五个账户、可用和还没记账的、当天收的、服务费账）；收费的点击当场从当天预算和推广金可用里减，不记凭证，整点一张 `tg_charge` = 这一小时的收费点击之和，同一小时再跑不重记；退回还没记账的点击不记凭证，记了账的记一张 `tg_click_back`，一次点击只能退一次，退回不还当天的预算；不收钱的点击（同一个人 24 小时第二次、店铺自己的人、太快、同一个网络太多、一天 10 次、计划关了、平台暂停、国家关了、欠费停用、预算到了、推广金不够）只记一行、不动钱；当天收的永远不超过预算（TG-S5）；欠费停用时广告不出、展示过的卡再点不扣钱、两本账都没有新凭证，付清以后接着扣；订单金额和服务费不受广告影响（TG-S8）；直接改坏（收费点击一个多小时没记账、点击价和凭证对不上、当天收的和点击对不上、点击记的“之前已收”和前面的点击对不上），W74、W75 查得出来；接口：只有店主能开计划改出价（`OWNER_ONLY`），能看账单的看计划和点击明细（看不到是谁点的），平台暂停写原因、退回点击要幂等键 |
| 推广金第三批上：搜索和到店服务的广告（点击费照第二批） | `internal/app/tg_search_test.go`（`TestTgSearchAds`、`TestTgServiceAds`、`TestTgWords`、`TestTgRates`）、`internal/httpapi/tg_ads_test.go`（`TestTgWordsOverHTTP`） | 不加凭证种类、不改记账：搜索和到店服务的收费点击照附近的店那样当场减当天预算和推广金可用、整点合进同一张 `tg_charge`（W74、W75 照查）；`TestTgSearchAds` 点一次搜索广告 3.61、整点记账后推广金 100.00 − 3.61 = **96.39**，最后 `walletClean`；平台看词、不能买的词、点击率 C 都不动钱 |
| 推广金第三批下：申诉、禁投、推广数据和月账单 | `internal/app/balance_check_test.go`（`TestBalanceSampleTgAppeal`）、`tg_care_test.go`（`TestTgAppeals`、`TestTgBlocks`、`TestTgDataAndBill`、`TestTgForget`）、`internal/httpapi/tg_ads_test.go`（`TestTgAdsOverHTTP`） | 第 4 节 B-S97 逐分相等；不加凭证种类：申诉同意走平台退回点击那条路（`tg_click_back`，同一个键，一次点击最多一张，退回不还预算），驳回、举报、禁投都不动钱；禁投时广告不出、之前的卡点了不收钱（`off`）；月账单的实际花费 = 推广金的 `tg_spent`（PRICING_CHECK.md 的 TG-S16，推广金 91.49）；13 个月前的点击只去掉是谁点的，金额、凭证、当天收的不动，W74、W75 照查；最后都 `walletClean` |
| 推广金第三批下之三：总部品牌的计划 | `internal/app/balance_check_test.go`（`TestBalanceSampleTgChain`）、`tg_chain_test.go`（`TestTgChainPlan`）、`internal/httpapi/tg_hq_test.go`（`TestTgHQOverHTTP`） | 第 4 节 B-S98 逐分相等；不加凭证种类、不加账户：总部计划的点击记在各分店，整点和门店的一样合成商户那一本推广金的一张 `tg_charge`（键 `tg_charge:商户:币种:小时`，一小时一张，不按门店拆）；总部申诉同意走同一条 `tg_click_back`；总部的充值、退回申请就是商户那一本（只有总部老板能做），平台管理员进总部只读；门店页看不到总部计划的点击，推广金余额两边一样 |
| 个人推广金（广场竞价推广第二批上①）：充值、撤销、退回 | `internal/app/balance_check_test.go`（`TestBalanceSampleTgcTopups`、`TestBalanceSampleTgShotOnce`）、`tgc_wallet_test.go`（`TestTgcRefusals`、`TestTgcCloseAccount`、`TestTgcCheckCatches`）、`review_r13_b1_test.go`（`TestBalanceSampleTgcPayerGone`、`TestBalanceSampleTgShotAgain`）、`review_r14_b1_test.go`（`TestBalanceSampleTgcClosedTopupRevoked`）、`internal/httpapi/tgc_test.go`（`TestTgcWalletOverHTTP`） | 第 4 节 B-S103、B-S102、B-S107、B-S108、B-S110 逐分相等（每张凭证、个人推广金的四个账户、商家推广金不动）；提交、撤回、驳回、申请退回都不记账，平台确认、退回转出去以后才记；确认的金额可以和提交的不一样（必写原因）；撤销必写原因；一次 ₱100.00–₱5,000.00（`TGC_TOPUP_LIMIT`），存的加等着确认的最多 ₱20,000.00（`TGC_CAP`，告诉还能充多少）；付款的账户必填、存成密文，平台看一次记一行操作记录；一张截图在服务费付款、商家推广金、个人推广金里加起来只能用一次，**个人传的按图片内容比**（同一张图重新上传也拦，`TG_SHOT_USED`）；退回不超过可用的（`TG_SHORT`），一种币种同时只能等一笔（`TG_REFUND_WAITING`），退回记着最近一次确认的充值和它付款账户的末四位；同一个键再按一次不重记；有个人推广金、等着确认的充值或等着的退回不能注销账号；注销以后钱又回来的，平台当场代为申请退回、不能驳回（B-S107），再撤销一笔充值，申请的数跟着改成剩下的，没剩就作废（B-S110）；充值撤销时，等着转回它那个账户的退回一起驳回；到账金额比提交的多、或者会超过上限的，要再确认一次（`TGC_CONFIRM_MORE`，B-S108）；给本人的消息和记账在同一个事务里写，记一次只有一条（审查 R13 第 4 批）；直接改坏（确认了没记账、退回到别的账户、个人和商家用同一张截图），W83 查得出来；接口：只有本人看得到、提交和撤回（没验证手机 403、别人的截图 404），提交、确认、退回都要幂等键，付款的账户不在回答里，平台接口没有平台登录 401；最后都 `walletClean` |
| 推一推（广场竞价推广第二批上②）：点击费、退回无效点击和申诉、禁投 | `internal/app/balance_check_test.go`（`TestBalanceSampleTgcBoost`、`TestBalanceSampleTgcSpentStays`）、`tg_boost_test.go`（`TestTgBoostMarket`、`TestTgBoostHome`、`TestTgBoostShort`、`TestTgBoostRefusals`、`TestTgcClicksCheckCatches`）、`internal/httpapi/tgc_test.go`（`TestTgBoostsOverHTTP`） | 第 4 节 B-S99、B-S101 逐分相等（每张凭证、个人推广金的四个账户）；收费点击当时不记账，整点一张 `tgc_charge`，没记账的点击从“能花的”里先减掉；一天收到每天最多就停到第二天（TG-S21），一共不超过每天最多 × 天数；能花的不够一次出价就不参加竞价、不出广告、发一次平台消息（TG-S24）；本人自己点、同一个人 24 小时内再点同一条不收钱；申诉同意 = 退回那次点击（`tgc_click_back`），同一次点击只能申诉一次；申请退回个人推广金时所有推一推停下、不能新开；禁投时所有推一推停下，以前展示出去的广告卡点了也不收钱，个人推广金不动；花掉的撤销不了（`TG_REVOKE_SHORT`）；直接改坏（一天记的和点击对不上、点击的“之前收的”不对、记了账的点击从凭证上拿下来），W81、W82 查得出来；接口：只有本人看得到自己的推一推和点击，平台的列表、暂停、禁投、退回点击、申诉、二手分类只有管理员能用，开推一推要 `Idempotency-Key` |
| 招聘的广告（广场竞价推广第三批上）：门店的招聘计划、个人推一推职位 | `internal/app/balance_check_test.go`（`TestBalanceSampleTgJobs`）、`tg_jobs_test.go`（`TestTgJobsList`） | 第 4 节 B-S104 逐分相等；不加凭证种类、不加账户：门店招聘的收费点击挂在商户那一本推广金的整点 `tg_charge` 上（和商城、房屋、黄页合成一张），个人的挂在本人的整点 `tgc_charge` 上；两本账之间没有凭证（W84）；本人自己点、同一个人 24 小时内再点不收钱 |
| 订单详情里取消整桌（docs/ORDER_ACTIONS_DESIGN.md 第 12 节） | `internal/app/table_cancel_test.go`（`TestBalanceSampleZTS2_CancelTablePaidFromBalance`） | 第 4 节 ZT-S2 逐分相等；不加凭证种类：整桌退完应付 0，余额付的照“订单变小退回余额”退（`settleTenders`），一张凭证，再点一次不再记 |
| 个人的月账单（广场竞价推广第三批下）：一个人一个月的个人推广金 | `internal/app/balance_check_test.go`（`TestBalanceSampleTgcBill`）、`internal/httpapi/tgc_test.go`（`TestTgcWalletOverHTTP`） | 第 4 节 B-S105 逐分相等；只读、不记账、不加凭证种类和账户：月初的 `tgc_balance` + 这个月每张凭证（充值 +、撤销充值 −、整点点击费 −、退回点击 +、退回 −、撤销退回 +）= 月末的，逐张凭证对得上；点击按天 × 推一推分行（收的、退回的、实际花的），和商家的月账单一样；最后一小时的点击下个月记账，写在页面上；上个月和下个月都是空的、下个月的月初 = 现在的；只有本人看得到自己的，平台按人看；最后 `walletClean` |
| 平台服务费第三批：欠费停用 | `internal/app/balance_check_test.go`（`TestBalanceSampleFeeLock`）、`platform_fee_lock_test.go`、`platform_fee_alert_test.go`、`internal/httpapi/platform_fee_gate_internal_test.go`、`platform_fee_lock_test.go` | 第 4 节 B-S78、B-S88 逐分相等（每张凭证、每一步欠多少、哪一步提醒、停用、恢复；B-S88 在 `review_r12_b1_fees_test.go` 的 `TestBalanceSampleFeePaySentBeforeStopped`）；停用、放行、恢复都不记凭证，五个账户照旧相加 = 0；付一部分、减免一部分不恢复，付清和全部减免恢复；没设上限不停用、调低上限给 3 天、调高上限恢复、拖满天数停用（`TestPlatformFeeLimitAndStanding`）；正式站建平台管理员时写上限的初始值，那一刻已经欠到上限的不当场停用、给 3 天，已经有上限的站不动，不记凭证（`TestPlatformFeeLimitsBegin`，#653）；状态和账对不上、停用期间有新订单能被 W69 抓到（`TestPlatformFeeLockChecks`）；每一条写路由要么登记放行要么被拦（`TestFeeGateRoutes`、`TestPlatformFeeLockOverHTTP`）；停用和待确认的付款告诉平台、只说一次（`TestPlatformFeeTellsThePlatform`） |
| 平台服务费第四批：收尾（总部付款、导出） | `internal/app/balance_check_test.go`（`TestBalanceSampleFeeHeadOffice`）、`platform_fee_hq_test.go`、`internal/httpapi/platform_fee_hq_test.go` | 第 4 节 B-S79 逐分相等（两家门店各一单记在商户的一本账上，总部提交、平台确认，3 张凭证、每一步欠多少）；不加账户、不加凭证种类、不改记账：总部的付款走门店那一个函数（`SubmitFeePayment`），到账才记（W65）；只管得到一部分门店的总部角色读不到别的门店订单的服务费行，付款和平台改动的行都读得到；总部的非老板、平台只读、别的商户提交不了付款；停用期间总部的付款接口照常开；导出的 Excel 读的是页面读的同一份明细，金额不重新算 |
| 商家拼单（不成团、取消拼单） | `internal/app/balance_check_test.go`（`TestBalanceSampleGroupRun`）、`group_runs_test.go`（`TestGroupRunCancel`） | 第 4 节 B-S80 逐分相等：余额付的单下单记 `spend`、不成团拒单记 `return`，C 的余额 300.00 → 110.00 → 300.00；没用余额的单不记凭证；拼单不加新凭证种类；每步 `checked`、`walletClean` |
| 商家拼单必须先付款（余额够自动扣、截单没付取消、取消拼单） | `internal/app/balance_check_test.go`（`TestBalanceSampleGroupRunPayFirst`）、`group_runs_pay_test.go`（`TestGroupRunPayFirst`） | 第 4 节 B-S81 逐分相等：余额够付整张单的下单自动记 `spend`（E 300.00 → 110.00），不够的一分不扣（F 50.00 不动），取消后 `return`（E 回到 300.00）；转账付的不进账本，取消后照 P6 提示退给顾客；不加新凭证种类；每步 `checked`、`walletClean` |
| 按日期找凭证换了查法（docs/PERFORMANCE_DESIGN.md P10） | `internal/app/day_range_test.go`（`TestBalanceSampleBS90_TheStoresDay`、`TestOnDaysIsTheStoresDay`、`TestPricingSampleS79_FirstAndLastMomentOfADay`） | 第 4 节 B-S90 逐分相等：同一批凭证，店在基里巴斯、马尼拉、帕果帕果时分别只算在当地那一天，前后一天都是 0；不改记账，凭证和账户不变 |
| 核对换了查法：一次查一批订单（docs/RECOMPUTE_DESIGN.md CF7） | `internal/app/wallet_orders_check_test.go`（`TestBalanceSampleBS91_OrdersCheckedTogether`、`TestBooksLaneHoldsNothingBack`）、`zz_pricecheck_test.go`（`TestBooksTogetherAsAlone`） | 第 4 节 B-S91 逐字相等：一批里坏了两张，只说那两张；把 app 包所有测试留下的订单用 28 种办法弄坏，一张一张查和一起查，每张单报的问题必须一字不差，24 条逐单规则每条都要报到；核对卡住时别的后台任务照跑；不改记账，凭证和账户不变 |
| 过完月份的服务费月账单存下来，每小时核对从上次查到的地方接着算（docs/RECOMPUTE_DESIGN.md CF5、CF9、CF10） | `internal/app/fee_months_test.go`（`TestBalanceSampleBS96_FeeMonthsKept`、`TestFeeLinePages`、`TestHourlyCheckGoesOnFromBefore`、`TestFeeLineKindsAreTheBooks`）、`zz_pricecheck_test.go`（`TestFeeMonthsOverAll`） | 第 4 节 B-S96 逐分相等：三个月的月账单，存之前现算、存之后读存的，一字不差；改坏存的金额、笔数、多出一行都查得出，页面当场改回现算；所有测试留下的服务费账，存的每个月 = 账本现算，最近一个月的月底 = 现在欠的；店铺流水换了查法，150 家店的行和合计与按账户挑出来的一样；不改记账，凭证和账户不变 |
| 进阶功能里动钱的开关（docs/MERCHANT_FEATURES_DESIGN.md 第 21.5 节）：充值送、退款和找零存余额、次卡、竞价推广关掉 | `internal/app/balance_check_test.go`（`TestBalanceSampleStoredOff`、`TestBalanceSampleStoreCreditOff`、`TestBalanceSamplePacksOff`、`TestBalanceSampleTgOff`）、`internal/httpapi/features_test.go`（`TestFeatureOffOverHTTP`） | 第 4 节 B-S111–B-S114 逐分相等；有在进行的、在等付款的关不掉（`FEATURE_IN_USE`）；关着卖新的、存新的、开新计划回 `FEATURE_OFF`，什么都不记；顾客已有的储值、余额、卡、商户的推广金照常付、退、退回；钱还在时登录的 `kept` 带着这一项，退完就没有；最后都 `walletClean` |
| 进阶功能“申请审批和奖惩”关掉（docs/MERCHANT_FEATURES_DESIGN.md 第 21.6 节）：借钱、罚款、报销、还钱都清了才关 | `internal/app/balance_check_test.go`（`TestBalanceSampleRequestsOff`）、`internal/httpapi/features_test.go`（`TestFeatureOffOverHTTP`） | 第 4 节 B-S115 逐分相等；等人处理的申请、待付款、在走的奖惩、往来账不为 0 的人都让它关不掉（`FEATURE_IN_USE`，说出是哪张单、哪个人）；关着新申请、撤销请假、后台付钱收钱回 `FEATURE_OFF`，什么都不记；往来账照常读，和关前一样；每一步 `staffChecked`，最后 `walletClean` |
| 总部设置下发“进阶功能”（docs/MERCHANT_FEATURES_DESIGN.md 第 21.7 节）：“退款和找零存店铺余额”锁定关闭下发到连锁两家店 | `internal/app/balance_check_test.go`（`TestBalanceSampleHQStoreCreditOff`）、`internal/app/features_hq_test.go`（`TestHQFeatures`） | 第 4 节 B-S116 逐分相等；下发不记账；锁了店主打不开（`FEATURE_LOCKED`）；顾客已有的余额照常付，退进余额回 `FEATURE_OFF`、不记账；正在用的门店跳过（库存有盘点单、会员管理被定向发送用着）；每一步 `checked`，最后 `walletClean` |
| 平台“不开放”并“一起关掉”进阶功能（docs/MERCHANT_FEATURES_DESIGN.md 第 21.8 节）：充值送 | `internal/app/balance_check_test.go`（`TestBalanceSamplePlatformStoredOff`）、`internal/app/features_platform_test.go`（`TestPlatformFeatures`） | 第 4 节 B-S117 逐分相等；平台保存不记账；还有进行中活动的店跳过（`in_use`，说出是哪项），活动停了再保存就关；关着店主打不开（`FEATURE_CLOSED`）、卖新充值回 `FEATURE_OFF`；顾客已有的储值照常付、退回；重新开放时平台关掉的店再打开；每一步 `checked`，最后 `walletClean` |
| 进阶页“常用组合”一次打开（docs/MERCHANT_FEATURES_DESIGN.md 第 21.9 节）：“想多做回头客”里的充值送 | `internal/app/balance_check_test.go`（`TestBalanceSampleComboStoredOn`）、`internal/app/features_tips_test.go`（`TestFeatureCombos`） | 第 4 节 B-S118 逐分相等；关着卖充值回 `FEATURE_OFF`、不记账；一次打开后充值送开着、来源“常用组合”，打开不记账；之后的首充、用储值、退储值照常记；每一步 `checked`，最后 `walletClean` |
| 让 TA 帮忙付款（docs/PAY_FOR_ME_DESIGN.md）：朋友付整单 | `internal/app/pay_asks_test.go`（`TestBalanceSampleBS119`–`BS125`、`TestPayAskOnlyComesToLess`、`TestPayAskWhereverItLeaves`、`TestPayAskChecksCatchTampering`） | 第 4 节 B-S119–B-S125 逐分相等；付款只动付款的人的账户，下单的人用过的那部分同一刻退回；退货、改便宜的区、取消、拒单、送失败关闭、退款退进余额都回付款的人；两位朋友同时付只扣一位；不够、金额变了、自己付自己的什么都不记；改坏申请的金额、付款的人、账户的主人，W85、W86 各自报出来；每一步 `checked`，最后 `walletClean` |
| 接口 | `internal/httpapi/wallet_test.go`、`me_test.go`、`staff_money_test.go`、`staff_money2_test.go` | 流水、日终试算、权限、幂等键；员工付款收钱、往来账、收据照片；采购、付供应商、月结单、离职 |

CI 每个 PR 都跑 `go test ./...`，上面的 Go 部分都在里面。app 包在 CI 上分三份跑（2026-12-28 起，见 PRICING_CHECK.md 第 1 节末），全账本检查在每一份的最后各跑一遍；`make balance-check` 照旧整包跑。

查线上或本地真实数据（只读）：

```bash
DATABASE_URL='postgres://...' make pricing-check-db DAYS=0
```

最后一行 `balance books: 0 problems` 才算过。另外线上每小时自动查一次新记的账、每天查一次全部（第 5.4 节），结果在平台后台“余额账本”页。

---

## 2. 余额是怎么记的

### 2.1 复式记账，一句话

每一次余额变动是一张**凭证**（`wallet_journals`），凭证下面至少两行**明细**（`wallet_postings`），每行是某个**账户**（`wallet_accounts`）的增减，**一张凭证的明细相加必须 = 0**。钱不会凭空出现或消失：顾客多了多少，店铺那边就有一个账户记了相反的数。

- 金额一律是整数“分”（1/100），不用浮点数。
- 顾客的账户余额是正数（店里欠顾客的），店铺那边的账户合起来是负数，两边相加 = 0。
- 凭证和明细**只能追加**，改错了用一张新凭证冲回（`reverses` 指向原凭证）。
- 账户余额是缓存，只能由记账触发器改；每个账户的明细按 `seq` 从 1 编号，每行带哈希，接成一条链（第 5.2 节）。

### 2.2 账户

| 账户 | 属于 | 正负 | 意思 |
|---|---|---|---|
| `store_credit` | 顾客 × 门店 × 币种 | ≥ 0 | 退款余额（退款存进来的） |
| `stored_principal` | 顾客 × 门店 × 币种 | ≥ 0 | 储值本金（顾客真金白银充的） |
| `stored_bonus` | 顾客 × 门店 × 币种 | ≥ 0 | 储值赠送 |
| `store_refund` | 门店 × 币种 | ≤ 0 | 退款时**现金那份**存进余额的累计（新进来的钱） |
| `store_sales` | 门店 × 币种 | 任意 | 用退款余额付的累计，减去退回的 |
| `store_topup` | 门店 × 币种 | ≤ 0 | 收到的储值本金（充值，减撤销） |
| `store_bonus` | 门店 × 币种 | ≤ 0 | 送出的赠送 |
| `store_stored_sales` | 门店 × 币种 | 任意 | 用储值付的累计，减去退回的 |
| `store_cashout` | 门店 × 币种 | ≥ 0 | 退储值时真正退出去的钱 |
| `store_clawback` | 门店 × 币种 | ≥ 0 | 退储值时扣回的（顾客原因要扣掉已用的赠送） |
| `store_bonus_void` | 门店 × 币种 | ≥ 0 | 退储值时作废的剩余赠送 |
| `store_merge` | 门店 × 币种，或商户 × 币种 | 任意 | 合并钱包时搬过去的顾客余额（连锁店第五批上，W51）：门店账本上 = 从这家店搬走的合计（+），商户的全连锁钱包上 = 从各店搬进来的合计（−）。有了它每个账本照样加起来 = 0（W48） |
| `pack_principal` | 顾客 × 门店 × 币种 | ≥ 0 | 次卡本金：顾客在这家店所有次卡（课包）剩下的本金合计，每张卡各剩多少记在 `customer_packs.principal_left`（W21） |
| `store_pack_in` | 门店 × 币种 | ≤ 0 | 卖次卡收到的钱（售价） |
| `store_pack_sales` | 门店 × 币种 | 任意 | 用次卡付的累计（本金 + 次卡优惠），减去退款退回卡上的 |
| `store_pack_discount` | 门店 × 币种 | ≤ 0 | 次卡优惠：每次抵扣里本金以外的部分，是门店的营销成本 |
| `store_pack_cashout` | 门店 × 币种 | ≥ 0 | 退卡时真正退出去的钱 |
| `store_pack_clawback` | 门店 × 币种 | ≥ 0 | 退卡时扣回的（顾客原因要扣回已享的次卡优惠） |
| `store_pack_forfeit` | 门店 × 币种 | ≥ 0 | 课包违约收入：课程迟取消、缺课扣掉的那次课的本金（服务第四批，W25）；撤销缺课时退回 |
| `store_claim` | 门店 × 币种 | ≤ 0 | 集运理赔赔进顾客退款余额的累计，减去之后改成现金给的（快递集运第三批，W26、W27） |
| `store_change` | 门店 × 币种，或商户 × 币种 | ≤ 0 | 货到付款的找零存进顾客储值本金时收到的现金（免找零，docs/CHANGE_TO_BALANCE_DESIGN.md 第 4.6 节），减去核款前更正收回的（`change_revoke`，W61）。钱先在骑手手里，核款那天进钱箱（PRICING_CHECK.md LQ16）；不是营业额 |
| `fee_due` | 商户 × 币种 | 任意 | 商户欠平台的**平台服务费**（docs/PLATFORM_FEE_DESIGN.md 第 4.5 节）：正数 = 欠着，负数 = 预存（付的比欠的多，以后的服务费先从里面扣） |
| `fee_charged` | 商户 × 币种 | ≤ 0 | 记的平台服务费累计，减去退款退回的，加减平台的更正 `fee_adjust`（挂在订单上的和不挂的都算，W63） |
| `fee_received` | 商户 × 币种 | ≥ 0 | 平台确认收到的服务费付款累计，减去撤销的和退回给商户的预存（第二批，W65） |
| `fee_offset` | 商户 × 币种 | ≥ 0 | 平台管理员从商家余额转来充服务费的累计，减去撤销的（W66；页面上叫“商家余额充值”）。2026-12-24 以前是“平台券月结款自动抵掉的”，自动抵扣已取消 |
| `fee_waived` | 商户 × 币种 | ≥ 0 | 平台减免的服务费累计（W67） |
| `mb_balance` | 商户 × 币种 | 平时 ≥ 0；只有退款收回能让它 < 0，最多低到 −`mb_back`（W72） | **商家余额**（docs/PLATFORM_FEE_DESIGN.md 第 13.6 节）：平台欠商户的平台券补贴里，还没打款、也没转去充服务费的部分。是商户自己的钱，和服务费账互不相干（W70）。小于 0 是商户欠平台的：补贴已经打款或转走，后来订单退款要收回（第 13.8 节）；之后进来的补贴先把它补平，补平之前拿不出钱（W71） |
| `mb_coupon` | 商户 × 币种 | ≤ 0 | 记进商家余额的平台券补贴累计：每张已完成的订单记一次（W70）；改成按订单入账以前（迁移 00401 之前）整张入账的月结单各一次 |
| `mb_back` | 商户 × 币种 | ≥ 0 | 订单完成以后按商品退款，从商家余额收回的平台券补贴累计（W72，迁移 00402）：每次让补贴变少的退款记一次 |
| `mb_paid` | 商户 × 币种 | ≥ 0 | 平台从商家余额打款给商户的累计，减去撤销的（W71） |
| `mb_fee` | 商户 × 币种 | ≥ 0 | 平台管理员从商家余额转去充服务费的累计，减去撤销的（W66、W71）；和服务费账的 `fee_offset` 是同一个数 |
| `mb_tg` | 商户 × 币种 | ≥ 0 | 平台管理员从商家余额转去充推广金的累计，减去撤销的（W71、W77，推广金第一批加的）；和推广金账的 `tg_from_mb` 是同一个数（符号相反） |
| `tg_balance` | 商户 × 币种 | ≥ 0 | **推广金**（docs/MALL_ADS_DESIGN.md 第 9 节）：商户在商城竞价推广能花的钱，先充后用，任何时候都不小于 0（W73）。能花的（可用的）= 它减去已经收了钱、还没到整点记账的点击；第二批有点击以前两者相等 |
| `tg_paid` | 商户 × 币种 | ≤ 0 | 线下转账充进来、平台确认到账的累计，减去撤销的；平台自己记的收款（业务员收的现金之类）也在这里（W76） |
| `tg_from_mb` | 商户 × 币种 | ≤ 0 | 平台管理员从商家余额转来的累计，减去撤销的（W77） |
| `tg_spent` | 商户 × 币种 | ≥ 0 | 点击费累计（整点记的 `tg_charge`），减去退回的无效点击（`tg_click_back`）（W74） |
| `tg_out` | 商户 × 币种 | ≥ 0 | 平台线下退回给商户的累计，减去撤销的（W78） |
| `tgc_balance` | 顾客 × 币种（不属于门店和商户） | ≥ 0 | **个人推广金**（docs/LISTING_ADS_DESIGN.md 第 8.2 节）：个人推一推能花的钱，先充后用，任何时候都不小于 0（W80）。能花的（可用的）= 它减去已经收了钱、还没到整点记账的点击（第二批上②有点击以前两者相等） |
| `tgc_paid` | 顾客 × 币种 | ≤ 0 | 线下转账充进来、平台确认到账的累计，减去撤销的（W83）。这是唯一一种挂在顾客身上、可以小于 0 的账户（W2 对它例外） |
| `tgc_spent` | 顾客 × 币种 | ≥ 0 | 推一推的点击费累计（整点记的 `tgc_charge`），减去退回的无效点击（第二批上②，W81） |
| `tgc_out` | 顾客 × 币种 | ≥ 0 | 平台线下退回给本人的累计，减去撤销的（W83） |
| `staff_due` | 员工 × 门店 × 币种 | 任意 | 员工往来（docs/STAFF_REQUEST_DESIGN.md 第 7.5 节）：正 = 店里欠员工（报销还没付），负 = 员工欠店里（借钱没还）。账户带 `staff_user_id`，没有 `customer_id`；不算顾客账户，所以可以是负数（W28） |
| `store_staff_cash` | 门店 × 币种 | 任意 | 钱箱现金和员工之间：从钱箱付给员工 +，员工交回钱箱 −（W29；对账和交班点钞的“付给员工”“员工交回”，PRICING_CHECK.md 规则 P7） |
| `store_staff_bank` | 门店 × 币种 | 任意 | 钱箱以外（转账、店主自己掏钱付的）：付给员工 +，员工转账交回 −（W29） |
| `store_staff_cost` | 门店 × 币种 | ≤ 0 | 员工垫付后报销的店铺费用：批准的报销、结清的采购（W30） |
| `store_staff_payroll` | 门店 × 币种 | 任意 | 发工资时一起结的（月结单“已结”，员工申请第三批下）：从工资扣 −，随工资发 +（W33） |
| `store_staff_reward` | 门店 × 币种 | ≤ 0 | 给员工的奖金（奖励单“奖金”，员工申请第四批下）：生效时 −，撤销时冲回（W35） |
| `store_staff_fine` | 门店 × 币种 | ≥ 0 | 员工的罚款（罚款单，第四批下）：复核后生效时 +，撤销时冲回；“只记录”的罚款不进账（W35） |
| `supplier_due` | 供应商 × 门店 × 币种 | 任意 | 欠供应商（库存第三批，docs/INVENTORY_DESIGN.md 第 9.5、20.3 节）：正 = 店里欠供应商，负 = 供应商欠店里（退了货还没退钱、多付了）。账户带 `supplier_id`，没有 `customer_id`、`staff_user_id`；不算顾客账户，所以可以是负数（W37） |
| `store_purchase` | 门店 × 币种 | ≤ 0 | 门店从供应商进的货（含进货杂费），减去退回供应商的、供应商折让的（W37）。**库存金额本身不进账本**（东西不是钱），两边用 PRICING_CHECK.md 规则 KC12 对起来 |
| `store_supplier_cash` | 门店 × 币种 | 任意 | 钱箱现金和供应商之间（库存第三批下）：从钱箱付给供应商 +，供应商退现金进钱箱 −；撤销的反过来（W42）。按付钱、撤销那一刻进对账和交班点钞（PRICING_CHECK.md 规则 KC15） |
| `store_supplier_bank` | 门店 × 币种 | 任意 | 钱箱以外和供应商之间：转账（GCash、银行）、店主自己付 +，供应商转账退回 −（W42）；不进钱箱 |
| `platform_balance` | 顾客 × 币种（不属于门店） | ≥ 0 | 平台余额（已关闭，只剩老数据） |
| `platform_bonus` | 顾客 × 币种 | ≥ 0 | 平台奖励金（同上） |
| `platform_issued` | 平台 × 币种 | ≤ 0 | 平台发出去的余额和奖励金 |

门店的账户 `branch_id` 是门店；平台的三个账户 `branch_id` 为空。连锁店第五批上起还有第三种账本：商户的**全连锁钱包**，账户 `merchant_id` 是商户、`branch_id` 为空。数据库约束（`wallet_accounts_scope`）保证 `platform_` 开头的账户既没有门店也没有商户，其他的有门店或者有商户（只能有一个），有商户的只能是退款余额和储值那几种（`store_credit`、`stored_principal`、`stored_bonus`、`store_refund`、`store_sales`、`store_topup`、`store_bonus`、`store_stored_sales`、`store_cashout`、`store_clawback`、`store_bonus_void`、`store_merge`）。账户的 `scope_id`（生成列）就是它在哪个账本：门店 id、0 = 平台、−商户 id = 全连锁钱包。

**全连锁钱包**（连锁店第五批上，docs/CHAIN_DESIGN.md 第 9.2、24.17 节）：老板在总部“设置 → 钱包”按币种选“各店分开”（默认，和以前一样）或“全连锁通用”（`merchant_wallets.mode`，每次改动记在 `merchant_wallet_moves`）。全连锁通用时，这个商户这个币种的门店上，顾客的退款余额和储值记在商户的全连锁钱包里：账户是商户的（`merchant_id`），凭证还写办理的那家门店（`wallet_journals.branch_id`，钱箱、对账、班次按它算）并多写一个 `merchant_id` 标明记在哪个账本（W47）。凭证种类、每种凭证记哪几行都不变（第 2.3 节），只是“门店 × 币种”的那几个账户换成“商户 × 币种”的。次卡、员工往来、欠供应商、集运理赔照旧按门店记；有集运的门店这个币种不能全连锁通用（`WALLET_PARCEL`）。一张凭证记在哪个账本由写它的那一刻定（W49）：`walletBook` 先拿商户 + 币种的共享 advisory 锁再读模式，改模式（`HQSetWallet`）拿同一把锁的独占锁，所以改模式和记账不会交错。

**总部储值方案**（连锁店第五批中①，docs/CHAIN_DESIGN.md 第 9.2、24.18 节）：全连锁通用的币种，顾客只能按总部的储值方案充（`stored_campaigns` 里 `merchant_id` + `currency` 的那一行，没有门店），每家店都照着卖；门店自己的方案在改成全连锁通用时一起暂停，之后门店不能新建或继续（`HQ_STORED`）。充值的凭证还是 `topup`、记哪几行不变（第 2.3 节），记在全连锁钱包、写收钱的那家门店；档位是同一行，所以每人限充、总名额按全部门店算，“仅限首充”看这位顾客在这个商户这个币种任何一家店充过没有。等着确认的充值，方案和钱包对不上（改模式那一刻会一起取消；万一同时发生，确认时拒 `STORED_CAMPAIGN_GONE`），见 W52。开通条款按币种记在 `merchant_wallets.stored_terms_at`，只有老板能点。

**店间往来**（连锁店第五批中②，docs/CHAIN_DESIGN.md 第 9.3、24.19 节）：全连锁通用时顾客在一家店充、在另一家店用，钱在前一家店的钱箱、货是后一家店出的。总部“财务 → 店间往来”（`/hq/interstore`，权限“总部财务”）按凭证写的门店（`wallet_journals.branch_id`）读全连锁钱包的凭证，给每家店一段时间里的五个数：**收进的**（这家店收的储值本金，减撤销的充值；在这家店把钱退进余额的退款，减从余额退回的部分；合并钱包时从这家店自己的账本搬进来的本金和退款余额）、**用掉的**（顾客在这家店用掉的退款余额和本金，减退回来的）、**退出去的**（这家店退成现金的本金、改成现金退的退款余额）、**分给的扣回**（退储值时扣下的本金按各店用掉的赠送分，W14 的那部分）、**往来** = 用掉的 + 退出去的 + 分给的扣回 − 收进的（正数 = 别的店欠本店，负数 = 本店替别的店拿着）。不记新凭证、不搬钱（一个老板的店），老板可以把一个月标成“已结”（`interstore_settled`，只是记号，存下当时每家店的往来，之后数字变了页面提示“又有变动”）。各店往来加起来 + 顾客手里多出来的（全连锁钱包里顾客的本金和退款余额，期末 − 期初；赠送不算）= 0，见 W50。

**冻结整家门店**（平台后台“余额账本”，门店关了的时候用；迁移 00148 的 `branches.credit_frozen`，2026-12-01 审查 J5）：平台冻结一家门店的余额时，同时给门店打上这个标记。门店的顾客账户全部冻结，余额是 0 的也冻结；标记在的期间新开的顾客账户一开始就是冻结的；储值充值不能开始、柜台等着确认的也不能确认（`CREDIT_FROZEN`）。这只是开关，不加凭证种类、不改记账；解冻时标记和这家店的账户一起解开（样例 B-S15）。

**单独冻结一位顾客**（平台后台顾客页，账号被盗、有纠纷时用，`AdminFreezeCredit`）和整店冻结**分开记**（审查 5b80f72 B04-4，brian 2026-12-14 定“分开记”；迁移 00264 的 `wallet_accounts.frozen_own`）：单独冻结记在 `frozen_own` 上，原因写在 `frozen_note`；`frozen` 还是所有地方读的那一个标记，= 单独冻结 **或** 整店冻结（库约束 `wallet_accounts_frozen_own`：`frozen_own` 的账户一定 `frozen`）。所以：整店解冻只解开没有单独冻结的账户，单独冻结的照旧冻着、原因也不被整店的备注盖掉；整店冻结期间单独解冻，账户还冻着，等门店解冻才能用；这位顾客在这家店的退款余额、储值本金、赠送、次卡本金一起冻、一起解，单独冻结期间新开的那几种账户一开始就是冻结的，也不能开始充值（`CREDIT_FROZEN`）。以前两种冻结是同一个标记，门店一解冻，因为盗号冻结的余额也能花了（样例 B-S49）。次卡本金账户一起冻结：冻结期间不能卖卡（`CREDIT_FROZEN`），卡也不能付款（样例 B-S19）。**整店冻结的原因存在店铺上**（`branches.credit_frozen_note`，迁移 00345；审查 21f1e0c B02+B03+B04-8）：账户上的 `frozen_note` 写的是现在冻着它的那个原因，单独冻结时是单独的原因，单独解冻而门店还冻着时写回门店的原因（原来被清成空的，平台页面上一笔冻着的余额没有原因）；门店解冻时清掉。只是备注，不动任何余额。

**平台服务费账**（平台服务费第一批，docs/PLATFORM_FEE_DESIGN.md 第 4.5、9.2 节）：每个商户每种币种一本，记商户欠平台多少服务费，和顾客的钱没有关系。账户是商户的（`merchant_id`，账本号 `scope_id` = −商户号，和全连锁钱包同一个账本号），所以没有全连锁钱包的商户也会有商户账本；它只有自己的五个账户（第一批 `fee_due`、`fee_charged`，第二批加付款、商家余额充值、减免的 `fee_received`、`fee_offset`、`fee_waived`；五个相加 = 0，所以欠的 = 记的 − 收到的 − 从商家余额充进来的 − 减免的），只有 `fee_` 开头的凭证能动它们，钱包的凭证动不了（规则表），两边各自加起来 = 0（钱包 W48，服务费 W63），互不相干。凭证写订单所在的门店和订单的币种（W47 对服务费凭证只要求是这个商户的门店，见 W47）。**日结的时区**：商户账本以前只有全连锁钱包、用它的时区；现在第一次开服务费账户时把时区写进 `wallet_books`（有全连锁钱包用它的，没有用办理门店的），之后不变（数据库拦改），`wallet_book_tz`、`wallet_close_day`、日终试算都读它。商家后台“余额账本”页是顾客的钱，不列服务费账户；服务费在“财务 → 平台服务费”页。**欠费停用**（第三批，docs/PLATFORM_FEE_DESIGN.md 第 4.4、4.8–4.11、13.3 节）**不动这本账**：没有新账户、没有新凭证，规则表 `wallet_journal_rules` 不变。它只在每次动 `fee_due` 的那个事务最后（锁着 `fee_due` 那一行）把这本账的状态 `fee_book_states` 对一遍：提醒过第几次、是不是停用、为什么（PRICING_CHECK.md 的 FW12、FW14）；状态是从账上的数推出来的，W69 每小时反过来查两边对不对得上。

**商家余额账**（docs/PLATFORM_FEE_DESIGN.md 第 13.6、13.7 节，brian 2026-12-24 定）：顾客用平台券减掉的钱是平台欠商户的。每个商户每种币种一本，也在商户账本里（`scope_id` = −商户号），六个账户 `mb_balance`、`mb_coupon`、`mb_back`、`mb_paid`、`mb_fee`、`mb_tg`（最后一个是推广金第一批加的）相加 = 0，所以 余额 = 入账的 − 退款收回的 − 打款的 − 转去充服务费的 − 转去充推广金的；只有 `mb_` 开头的凭证能动它们（规则表）。**它和平台服务费账是两本独立的账**：写月结单、订单完成、付服务费、欠费停用，都不会让两边互相抵；商户欠着服务费、甚至因为欠费被停用着，余额里的钱也原样留着。唯一把钱从这边挪到那边的是平台管理员手动的“转去充服务费”：同一个事务里两边各记一张凭证、各带一条备注（商家余额这边默认“用于充值商家服务费”，服务费那边默认“商家余额充值”，都能改），转多少由管理员填，最多转完余额，比欠的多的部分在服务费账上算预存。**入账时间是订单完成那一刻**（brian 2026-12-24 定：“改为订单一完成就进入余额”，第 13.7 节）：订单完成的同一个事务里（六处完成点都走 `booksOnCompletion`，先记商家余额、再记服务费），把这张单的 `platform_subsidy` 记一张 `mb_coupon`，并在订单上记下 `subsidy_booked`。算哪些单和月结单一样（PRICING_CHECK.md 的 P8：已完成、不是外卖平台单）。**完成以后按商品退款，平台券不再补的部分跟着退款收回**（brian 2026-12-24 定，第 13.8 节）：退款本来就把订单按“去掉退掉的商品”重算一遍，重算后平台券还抵多少，平台就还补多少（PRICING_CHECK.md 的 BT1：只减不增，退到最后一件是 0）；比退款前少的那部分，在退款的同一个事务里记一张 `mb_coupon_back` 从余额拿出来，并在 `order_subsidy_returns` 记一行（哪笔退款、之前补多少、之后补多少）。订单自己的 `platform_subsidy` 和 `subsidy_booked` 不改（订单金额的快照、当初入账的数）。**余额不够收回**（钱已经打款或转去充了服务费）时照记，余额变成负数：这是商户欠平台的，之后的订单进来的补贴先把它补平；余额不大于 0 时打款和转去充服务费都拒绝。它仍然不和服务费互抵：服务费那边的退回是 `fee_return`，各记各的。月结单（每家门店每月每种币种一张，`MakeSettlements`）照旧每月写，只是当月的汇总，用来对账，**不入账**，也不一张张“标记已付款”；连锁店几家门店共一个余额。改成按订单入账以前已经整张入账的月结单（`booked_at` 不空）照旧算数，它后面的订单在迁移 00401 里打了标记 `subsidy_statement_id`，不再按单重复记；那以前完成、补贴还没进余额的订单，由后台任务的下一轮一次补完（`bookMerchantBalances`，和写月结单同一轮，在每小时的全账本检查之前）。每一笔从余额拿出去的钱是 `merchant_withdrawals` 的一行（`kind` = `payout` 打款 / `fee` 转去充服务费 / `tg` 转去充推广金），记错了由管理员撤销：加反向凭证，原来的不动。操作在平台后台“账单 → 商家余额”；商家后台“财务 → 账单 → 汇总”只读，显示余额和提现记录。凭证的门店：订单的那张用订单的门店（带 `order_id`），提现的用这个商户用这种币种的门店（和平台自己动服务费账的凭证一样）；W47 对 `mb_` 凭证也只要求是这个商户的门店。商家后台“余额账本”页是顾客的钱，不列这六个账户。

**推广金账**（docs/MALL_ADS_DESIGN.md 第 9 节，brian 2026-12-25 定“单独推广金”；推广金第一批，迁移 00435）：商户在商城竞价推广花的钱。每个商户每种币种一本，也在商户账本里（`scope_id` = −商户号；连锁店全连锁共用一本），五个账户 `tg_balance`、`tg_paid`、`tg_from_mb`、`tg_spent`、`tg_out` 相加 = 0，所以 推广金 = 转账充进来的 + 商家余额转来的 − 点击费 − 退回的；只有 `tg_` 开头的凭证能动它们，`tg_` 凭证也只能动它们（规则表，W78）。**先充后用、永远不欠**：每张凭证记完以后 `tg_balance` 都不小于 0（W73），所以撤销确认、撤销转入、退回都不能超过现在可用的（`TG_REVOKE_SHORT`、`TG_SHORT`）：花掉的、退掉的撤不回。钱进来只有两条路：① 商家在“推广金”页提交一笔线下转账（金额、收款账户、转账时间、单号末几位、截图；和付服务费同一套收款账户和截图上传），**平台确认到账才记** `tg_pay`，确认的金额可以和提交的不一样（必写原因），确认错了撤销；平台也可以直接记一笔自己收到的（`RecordTgReceipt`：业务员收的现金之类，必写原因，记成一行平台来源、已确认的充值）。一张截图在服务费付款和推广金充值里加起来只能用一次（提交时锁住截图那一行再查两边，`proofFree`，W76）。② 平台管理员在“账单 → 商家余额”手动“转去充推广金”（`merchant_withdrawals` 的 `kind` = `tg`）：同一个事务里商家余额记 `mb_to_tg`、推广金记 `tg_from_mb`，各带一条备注（商家余额这边默认“用于充值推广金”，推广金这边默认“商家余额转入”，存在提现的 `note`、`tg_note`），最多转完商家余额（`MB_SHORT`）；撤销时两边一起回去，推广金可用的不够就整笔拒绝。钱出去只有两条路：点击费和退回。**点击费**（推广金第二批，迁移 00441，docs/MALL_ADS_DESIGN.md 第 8、9.4 节）：顾客点了广告卡、店铺页打开了，收费的点击（`tg_clicks` 一行，`charged`）当场锁住计划当天那一行（`tg_day_spend`）和推广金账户，从当天预算和推广金“可用”里减掉，**这时不记凭证**；可用 = `tg_balance` − 还没记账的收费点击（`tgAvailable`），撤销、转出、退回、下一次点击都按可用算，所以记账之前也永远不会花超。每个整点过 5 分钟，后台任务（`tg_charge`）把上一小时的收费点击按商户 × 币种合成一张 `tg_charge`（固定幂等键 `tg_charge:商户id:币种:那个小时（UTC）`），点击上记下这张凭证。平台核实某次点击无效可以退回（写原因）：还没记账的就不记了，记了账的再记一张 `tg_click_back`，原来那张不动；退回不还当天的预算（那天的预算确实用掉了）。退回：店主申请（一个商户一种币种同时只能有一笔等着的 `TG_REFUND_WAITING`，不超过可用的），平台线下转回去、填付款日期和转账单号以后才记 `tg_refund`，金额可以比申请的少、不能多（`TG_REFUND_OVER`）；从商家余额转来的那部分也线下转回，不回到商家余额（免得两本账来回绕）。**推广金、商家余额、平台服务费三本账之间没有任何自动抵扣，推广金和服务费之间连手动的路都没有**（没有任何凭证同时动 `tg_` 账户和别的账户，W77）；欠着服务费、甚至停用着，推广金照样留着。第一版平台不送推广金。还有推广金的商户不能删（`TG_OPEN`）。凭证的门店：用这个商户用这种币种的门店（和平台自己动服务费账的凭证一样；W47 对 `tg_` 凭证也只要求是这个商户的门店）。表：`tg_topups`（一笔充值：`source` = `merchant` 商家提交 / `platform` 平台自己记的；`status` submitted → confirmed / rejected / withdrawn，confirmed → revoked）、`tg_refunds`（一笔退回：asked → paid / rejected / withdrawn，paid → revoked）。商家后台“余额账本”页、店铺对账、连锁店的店间往来都不碰推广金。

**推广金也付广场分类信息的点击**（docs/LISTING_ADS_DESIGN.md 第 8.1 节，广场竞价推广第一批）：商户在房屋、黄页频道推自己的条目，点击照样从这本推广金扣，**不加账户、不加凭证种类**：一个小时里所有频道（商城、房屋、黄页）的收费点击合成同一张 `tg_charge`（键还是 `tg_charge:商户:币种:UTC 小时`），点击记录多写一列频道（`tg_clicks.channel`）和条目；W73、W74、W75 照旧对所有频道一起成立（W75 的每日预算按计划算，一个频道一个计划）。个人的“推一推”是另一本账（第二批）。

**个人推广金账**（docs/LISTING_ADS_DESIGN.md 第 8.2 节 TG93–TG97，brian 2026-12-26 选“全部按推荐落实”；广场竞价推广第二批上①，迁移 00531）：个人（顾客）在房屋、二手、黄页推一推自己的条目花的钱。每人每种币种一本，挂在顾客身上（`customer_id`，门店、商户都是空，`scope_id` = 0，和以前的平台余额一样在平台账本里），四个账户 `tgc_balance`、`tgc_paid`、`tgc_spent`、`tgc_out` 相加 = 0，所以 个人推广金 = 转账充进来的 − 点击费 − 退回的；只有 `tgc_` 开头的凭证能动它们，`tgc_` 凭证也只能动它们、只动一个人的（规则表，W84），凭证不属于门店和商户。**先充后用、永远不欠**：每张凭证记完以后 `tgc_balance` 都不小于 0（W80），撤销确认、退回都不能超过现在可用的（`TG_REVOKE_SHORT`、`TG_SHORT`）。钱进来只有一条路：本人在“我的 → 我的推广”提交一笔线下转账（金额、平台的收款账户、转账时间、单号末几位、**付款的账户**、截图；收款账户和服务费、商家推广金是同一套），**平台确认到账才记** `tgc_pay`，确认的金额可以和提交的不一样（必写原因），确认错了撤销（必写原因）。一次 ₱100.00–₱5,000.00，存的加等着确认的最多 ₱20,000.00（表 `tgc_limits`，按币种，平台能改；只有菲律宾比索有默认的一行，别的币种没设就不能充）。付款的账户存成密文（`payer`，金库用途 `payer`），表上只留末四位，平台看全号记一行 `tgc.payer_read`。**一张截图只用一次**：服务费付款、商家推广金、个人推广金三本账加起来；个人传的截图存图片内容的 sha256，三本账里任何一张同样内容的都拦（`TG_SHOT_USED`）；商家传的照旧按上传的那一张拦，另外也不能和个人用过的同样内容（提交时先锁住这张图片内容，W83）。钱出去只有两条路：点击费（第二批上②）和退回。退回：本人申请（一种币种同时只能等一笔 `TG_REFUND_WAITING`，不超过可用的，0 = 全部），申请时记下最近一次确认、没撤销的充值和它付款账户的末四位，**平台只转回那个账户**，填付款日期和转账单号以后才记 `tgc_refund`，金额可以比申请的少、不能多（`TG_REFUND_OVER`）；转账被退回可以撤销（必写原因）。平台不送个人推广金（TG96）。还有个人推广金、有等着确认的充值或等着的退回，不能注销账号（`ACCOUNT_HAS_BALANCE`）；`tgc_paid`、`tgc_spent`、`tgc_out` 是累计数，不挡注销。表：`tgc_topups`（submitted → confirmed / rejected / withdrawn，confirmed → revoked）、`tgc_refunds`（asked → paid / rejected / withdrawn，paid → revoked）。“我的 → 店铺余额”不列个人推广金（TG97）。个人的月账单（第三批下，`internal/app/tgc_bill.go`）只读：月初的 `tgc_balance` 加上这个月它上面的每张凭证 = 月末的，不记账、不加凭证（B-S105）。

### 2.3 凭证（每种业务记哪几行）

`x` 是这次的金额（正数）。规则表 `wallet_journal_rules` 写死了每种凭证能动哪些账户，记账函数和检查都按它拦。

| 凭证 | 什么时候 | 明细 |
|---|---|---|
| `refund` | 退款退到退款余额 | 退款余额 +x；退款里原本用退款余额付的那份 s：`store_sales` −s；现金那份 x−s：`store_refund` −(x−s) |
| `revoke` | 撤回存进余额的现金那份（顾客还没用掉） | 退款余额 −y，`store_refund` +y |
| `spend` | 用退款余额付款（必须先付款的商家拼单，余额够付整张单时下单自动付，B-S81） | 退款余额 −x，`store_sales` +x |
| `return` | 订单变小，退款余额那份退回（外卖单下单后换到便宜的配送区也是，B-S54；开放接口的密钥换的一样，B-S57）；预付单多扣的余额在取餐或送达时退回（`returnOverpaid`，B-S11 的 F）；集运单店员点“没收到”转账，用的余额全部退回（`unpayParcel`，B-S23）；服务订单取消、顾客自己取消、爽约、店里拒绝预约、课程取消和缺课（都走 `cancelService`），用的余额全部退回（审查 5b80f72 B13-1，样例 B-S47）；送失败关闭的外卖单退回余额付的 − 扣下里余额那份（`CloseFailed`，扣 0 全退，B-S13、B-S63）；商家拼单不成团、整个拼单取消，每张单照拒单处理，余额付的全部退回（`closeOrder`，B-S80）；必须先付款的拼单截单时没付的单取消、店员没收到转账的单取消、取消整个拼单，余额付的也这样退回（B-S81） | 退款余额 +x，`store_sales` −x |
| `topup` | 储值充值到账 | 本金 +P、赠送 +B；`store_topup` −P、`store_bonus` −B |
| `topup_revoke` | 撤销充值（没用过）。“用过”只看消费和退储值：同一位顾客另一笔充值被撤销不算用过（审查 5b80f72 B04-6）；充值记在哪个账本就只能在哪个账本撤销，充值之后钱包合并或分开过的拒 `TOPUP_MOVED`（合并前在门店账本里花掉的，全连锁钱包里看不到，B04-7）；按钮带 `Idempotency-Key`，同一个键再点一次不重复、也不报错（B04-8，样例 B-S50） | 上面反过来 |
| `stored_spend` | 用储值付款 | 本金 −p、赠送 −b；`store_stored_sales` +(p+b) |
| `stored_return` | 订单变小退回储值；预付单多扣的储值在取餐或送达时退回（同 `return`）；集运单转账没收到，用的储值全部退回（B-S23）；服务订单取消、爽约，用的储值全部退回（B-S47） | 本金 +p、赠送 +b；`store_stored_sales` −(p+b) |
| `stored_refund` | 退款时储值那份回储值 | 同 `stored_return` |
| `stored_cashout` | 退储值 | 本金 −P、赠送 −B；`store_cashout` +退的钱、`store_clawback` +扣回、`store_bonus_void` +B |
| `pack_buy` | 卖次卡，店员确认收到钱（顾客念验证码） | 次卡本金 +售价，`store_pack_in` −售价 |
| `pack_use` | 结账时次卡抵一行服务（服务第三批，BK6） | 次卡本金 −p，`store_pack_discount` −d，`store_pack_sales` +(p+d)；p = 剩余本金 ÷ 剩余次数向上取整（最后一次扣完），p+d = 这一行的基础价部分 |
| `pack_return` | 次卡付的行退款，整次退回卡上（BK7） | 上面反过来：次卡本金 +p，`store_pack_discount` +d，`store_pack_sales` −(p+d) |
| `pack_cashout` | 退卡（顾客原因、门店原因、冷静期） | 次卡本金 −剩余本金，`store_pack_cashout` +退的钱，`store_pack_clawback` +扣回 |
| `pack_forfeit` | 课程迟取消、缺课扣一次课包（服务第四批，门店设了“扣课包”才扣，默认关；没有订单） | 次卡本金 −p，`store_pack_forfeit` +p；p 和 `pack_use` 的本金一样取整：剩余本金 ÷ 剩余次数向上取整，最后一次扣完；卡的次数 −1 |
| `pack_unforfeit` | 店里撤销缺课，扣的那次退回 | 上面反过来：次卡本金 +p，`store_pack_forfeit` −p；卡的次数 +1 |
| `claim_credit` | 集运理赔赔进顾客在这家店的退款余额（快递集运第三批，docs/PARCEL_DESIGN.md 第 5.7 节；固定幂等键 `claim_credit:赔付单号`，“赔付”按钮另带 `Idempotency-Key`） | 退款余额 +x，`store_claim` −x |
| `claim_revoke` | 赔进余额的那份，顾客要现金：从余额扣回，店里从钱箱付（对账“赔付支出”里的“余额改现金”，进钱箱应有的现金 `claims_out`）；“改成现金”按钮带 `Idempotency-Key` | 退款余额 −y，`store_claim` +y；y ≤ 赔付金额 − 已改现金的 |
| `staff_advance` | 借钱付给员工（员工申请第三批上），采购“店里先给钱”付给员工（第三批下，结清前最多付到预算）；固定幂等键 `staff_advance:付款记录号`，“付款”按钮另带 `Idempotency-Key` | `staff_due` −x；钱箱现金付的 `store_staff_cash` +x，转账或店主自己付的 `store_staff_bank` +x |
| `staff_expense` | 报销批准：批准的收据合计 x 算店里的费用，店里欠员工 x（幂等键 `staff_expense:申请号`；员工欠着店里钱时就是“冲借款”，不另开单）。采购结清也是它：实际花的（通过的收据合计）x，店里先给的钱就这样“多退少补”（第三批下；花了 0 不记账） | `staff_due` +x，`store_staff_cost` −x |
| `staff_pay` | 付给员工：报销款，或店里欠他的（不经过申请时最多付到 `staff_due`；按报销单付时最多付到批准金额 − 已付，员工欠着钱也可以选付现金）；现金发的奖金（第四批下，挂奖励单 `action_id`，最多付到奖金 − 已付，员工欠着钱也照付）；幂等键 `staff_pay:付款记录号` | `staff_due` −x；`store_staff_cash` 或 `store_staff_bank` +x |
| `staff_receive` | 员工交回（还借款）：最多交到他欠的；交现金的罚款（第四批下，挂罚款单 `action_id`，最多交到罚款 − 已交，店里欠着他钱也照收）；幂等键 `staff_receive:付款记录号` | `staff_due` +x；`store_staff_cash` 或 `store_staff_bank` −x |
| `staff_reverse` | 员工点“没收到”后，付款的人撤销那笔付款（`reverses` 指向原凭证，幂等键 `staff_reverse:move:付款记录号`）；钱箱现金在撤销那一刻回到钱箱。月结单“已结”记错了撤销（幂等键 `staff_reverse:payroll:已结记录号`）。生效了的罚款、奖金撤销（幂等键 `staff_reverse:action:单号`；已经交的、付的钱不动，往来上就是现在谁欠谁） | 原凭证反过来：`staff_due` ∓x，原来那一边 ±x |
| `staff_payroll` | 月结单“已结”（员工申请第三批下，docs/STAFF_REQUEST_DESIGN.md 第 7.6 节）：店主线下发完工资，记从工资扣了 d（最多扣到他欠的）或随工资发了 p（最多发到店里欠他的），两样只能有一样；都是 0 只记“已结”不记账；固定幂等键 `staff_payroll:已结记录号`，按钮另带 `Idempotency-Key`。第四批下起，月结单建议的数 = 借款约定本月扣的 + 本月生效的“从工资扣”的罚款 − 本月生效的“随工资发”的奖金，正的建议扣、负的建议发，再按上面的上限截 | `staff_due` +(d − p)，`store_staff_payroll` −(d − p) |
| `staff_fine` | 罚款生效（员工申请第四批下，docs/STAFF_REQUEST_DESIGN.md 第 8.3 节）：说明期过了或员工写了说明，复核“维持”或“减轻”（减轻改金额，0 < 新金额 < 原金额）以后；经理开的要店主（或有“员工往来”权限的人）确认后才生效。交现金、从工资扣的记这张，“只记录”的不记账；平台把这个国家的“罚款带金额”关了时只能“只记录”。固定幂等键 `staff_fine:单号` | `staff_due` −f，`store_staff_fine` +f |
| `staff_reward` | 奖金生效（第四批下，第 8.4 节）：发出就生效，经理发的要店主确认后才生效（确认前员工看不到）。现金发的、随工资发的都记这张。固定幂等键 `staff_reward:单号` | `staff_due` +b，`store_staff_reward` −b |
| `supplier_bill` | 来自供应商的入库单生效（库存第三批上：收货时选了供应商，包括“菜市场 / 零买”；只写名字的不记）；x = 各行入库金额 + 进货杂费，0 不记；固定幂等键 `stock_in:门店:入库单号`，“确认入库”按钮另带 `Idempotency-Key` | `supplier_due` +x；`store_purchase` −x |
| `supplier_return` | 退回供应商 `TG-`，x = 供应商认的金额（每行默认这件东西从这个供应商最近一次的进价 × 数量，可以改），0 不记；固定幂等键 `stock_back:门店:退回单号` | `supplier_due` −x；`store_purchase` +x |
| `supplier_reverse` | 7 天内更正入库单：原单的 `supplier_bill` 反过来（`reverses` 指向原凭证，固定幂等键 `stock_fix:门店:原入库单号`），再按更正后的单子记一张新的 `supplier_bill`；7 天内撤销一笔付款、退钱或折让（库存第三批下）：那张凭证反过来（`reverses` 指向它，固定幂等键 `supplier_reverse:move:记录号`） | 入库单：`supplier_due` −x；`store_purchase` +x。付款记录：原凭证反过来 |
| `supplier_pay` | 付给供应商（库存第三批下，`supplier_moves` 一条，docs/INVENTORY_DESIGN.md 第 9.5 节）：在供应商账本上点“付款”，可以勾付的是哪几张入库单、可以部分付；或者收货时“当场付”（先记这张单的 `supplier_bill` 再记付款，两张一起让欠款回到原来）。付款方式 钱箱现金 / 转账 / 店主自己付；可以多付（欠款变负 = 供应商欠店里）。固定幂等键 `supplier_pay:move:记录号`，按钮另带 `Idempotency-Key` | `supplier_due` −x；钱箱现金 `store_supplier_cash` +x，转账和店主自付 `store_supplier_bank` +x |
| `supplier_refund` | 供应商退钱给店里（多付了、退了货）：最多退到供应商欠店里的（−`supplier_due`），只能进钱箱或转账，不能是店主自付；退回供应商时可以“当场退钱”，不写金额 = 退回单认的金额。固定幂等键 `supplier_refund:move:记录号` | `supplier_due` +x；`store_supplier_cash` 或 `store_supplier_bank` −x |
| `supplier_discount` | 供应商折让（抹零、补偿）：最多到现在欠的，也最多到 −`store_purchase`。固定幂等键 `supplier_discount:move:记录号` | `supplier_due` −x；`store_purchase` +x |
| `merge_out` | 改成全连锁通用时（`HQSetWallet`），把一位顾客在一家门店自己账本里的余额搬走（连锁店第五批上；固定幂等键 `wallet_merge:改动号:门店:顾客:币种:out`，按钮另带 `Idempotency-Key`）。凭证在门店账本（`merchant_id` 为空） | 退款余额 −c、本金 −p、赠送 −b；门店的 `store_merge` +(c+p+b) |
| `merge_in` | 和 `merge_out` 成对：同一位顾客同样的数搬进全连锁钱包（键 `…:in`）。凭证写同一家门店、记在商户账本 | 全连锁钱包里 退款余额 +c、本金 +p、赠送 +b；商户的 `store_merge` −(c+p+b) |
| `change_in` | 外卖货到付款送达时，顾客给的钱比门口要收多、选了把找零存进余额（免找零第一批，`storeChange`；固定幂等键 `change_in:订单号`，骑手、店员重复确认只记一次）。x 按顾客**实际给的钱**算（PRICING_CHECK.md LQ13、LQ14）；全连锁通用的币种记在商户账本（W49），凭证的门店是送单的门店 | 顾客储值本金 +x，`store_change` −x。没有赠送，也不是充值（没有充值单，储值活动的首充、限充、名额都不算它） |
| `change_revoke` | 核款前更正（免找零第二批，`FixChange`，W61）：骑手把顾客给的钱或给法填错了、或者顾客说不是他同意的，店里在核款页改成实际的，**存多了的收回**。固定幂等键 `change_revoke:订单号:第几次更正`，按钮带 `Idempotency-Key`。y = min(多存的, 顾客这时还拿着的储值本金)：顾客已经花掉的收不回，那部分留在 `change_in` 里，核款记录记 `change_lost`，骑手照旧欠店里这笔现金。**存少了的补存**是第二张 `change_in`（键 `change_in:订单号:第几次更正`），照 W60 的规则和上限。每次更正在 `cash_change_fixes` 留一行（更正前后的给的、存的、找的、收不回的、给法，原因，谁改的，挂哪张凭证）；核过款的单不能再更正（钱已经进钱箱，要退给顾客走退储值） | 顾客储值本金 −y，`store_change` +y |
| `reclass` | 只在迁移 00085 用过：把老账按新科目重分类 | 只动门店自己的账户，顾客余额不变 |
| `platform_adjust` | 平台后台调整平台余额/奖励金 | 平台余额或奖励金 ±x，`platform_issued` ∓x |
| `fee_charge` | 订单完成时记这张单的平台服务费（平台服务费第一批，`chargeOrderFee`，PRICING_CHECK.md FW5、FW6；固定幂等键 `fee_charge:订单id`，一张单最多一张）。x = 计费金额 × 下单时存下的费率，四舍五入、封顶；x = 0 不记。凭证的门店是订单的门店，币种是订单的币种，操作人是系统 | `fee_due` +x，`fee_charged` −x |
| `fee_return` | 订单完成后按商品退款，服务费跟着少了（`refundOrderFee`，FW7；固定幂等键 `fee_return:订单id:退款id`，一次退款最多一张，挂在这次退款上）。x = 退款前的服务费 − 退款后的服务费；x = 0 不记。操作人是办退款的人 | `fee_due` −x，`fee_charged` +x |
| `fee_pay` | 平台确认一笔服务费付款到账（平台服务费第二批，`ConfirmFeePayment`、平台自己记的收款 `RecordFeeReceipt`；固定幂等键 `fee_pay:付款id`，一笔付款最多一张）。x = 确认到账的金额（可以和商家提交的不一样，不一样要写原因）。**商家提交、平台退回、商家撤回都不记账**（截图可以造假，到账才算）。连锁店的总部老板在总部后台提交的付款（第四批）是同一张付款单：经总部管得到的第一家门店办理，凭证写那家门店、记在商户账本，哪家门店的页面都看得到。x 比欠的多，多的就是预存。操作人是确认的管理员 | `fee_due` −x，`fee_received` +x |
| `fee_pay_revoke` | 确认错了，撤销（`RevokeFeePayment`；固定幂等键 `fee_pay_revoke:付款id`，`reverses` 指向那张 `fee_pay`，必写原因）。x = 当初确认的金额，全额撤；`fee_received` 不够 x（一部分后来退给商户了）就拒绝 `FEE_REVOKE_SHORT`。原来那张不动 | `fee_due` +x，`fee_received` −x |
| `fee_offset` | 平台管理员把商家余额转去充服务费时，服务费账这一边的那张（`WithdrawMerchantBalance`，`kind` = `fee`；固定幂等键 `fee_offset:w提现id`，一条提现恰好一张，W66）。x = 管理员填的金额（≤ 商家余额），可以比欠的多，多的变预存。备注是“服务费那边的备注”（默认“商家余额充值”），操作人是管理员。**没有任何自动抵扣**：2026-12-24 以前写月结单时自动抵的做法取消了（旧键 `fee_offset:月结单id` 只在老库带过来的记录里有） | `fee_due` −x，`fee_offset` +x |
| `fee_offset_revoke` | 撤销一笔“转去充服务费”时，服务费账这一边的那张（`RevokeMerchantWithdrawal`；固定幂等键 `fee_offset_revoke:提现id`，`reverses` 指向那张 `fee_offset`，必写原因）。全额撤；欠的变回来，到了上限照样停用（W69） | `fee_due` +x，`fee_offset` −x |
| `mb_coupon` | 订单完成时，这张单的平台券补贴记进商家余额（`bookOrderSubsidy`，订单完成的同一个事务；固定幂等键 `mb_coupon:o订单id`，带 `order_id`，一张订单恰好一张，W70）。x = 订单的 `platform_subsidy`（已完成、不是外卖平台单；是 0 的不记）。操作人是系统。不动服务费账。改成按订单入账以前，是月结单整张记一张（键 `mb_coupon:月结单id`，x = 月结单金额）：那些凭证留着，不再新记 | `mb_balance` +x，`mb_coupon` −x |
| `mb_coupon_back` | 订单完成以后按商品退款，平台券不再补的部分从商家余额收回（`returnOrderSubsidy`，退款的同一个事务，在动服务费账之前；固定幂等键 `mb_coupon_back:退款id`，带 `order_id`、`refund_id`，一笔退款最多一张，W72）。x = 退款前平台券补的 − 退款后还补的（PRICING_CHECK.md 的 BT1），是 0 的不记。操作人是办退款的人；以前整单退过、没收回的订单由后台补（`bookMerchantBalances`），操作人是系统。余额不够时照记，余额为负。订单还没进余额时（没完成）先只记 `order_subsidy_returns` 那一行，等订单的 `mb_coupon` 记进来，紧跟着记这张 | `mb_balance` −x，`mb_back` +x |
| `mb_payout` | 平台线下把钱转给商户以后，管理员记一笔打款（`WithdrawMerchantBalance`，`kind` = `payout`；固定幂等键 `mb_payout:提现id`）。要付款日期和转账单号；x ≤ 商家余额，多一分拒绝 `MB_SHORT`。不动服务费账 | `mb_balance` −x，`mb_paid` +x |
| `mb_to_fee` | 管理员把商家余额转去充服务费时，商家余额这一边的那张（固定幂等键 `mb_to_fee:提现id`）；和上面那张 `fee_offset` 在同一个事务里、金额相等（W66）。备注是“商家余额这边的备注”（默认“用于充值商家服务费”）。x ≤ 商家余额，多一分拒绝 `MB_SHORT` | `mb_balance` −x，`mb_fee` +x |
| `mb_payout_revoke`、`mb_to_fee_revoke` | 撤销一笔打款 / 转去充服务费（`RevokeMerchantWithdrawal`；固定幂等键 `种类:提现id`，`reverses` 指向原凭证，必写原因；撤过的不能再撤 `INVALID_STATE`）。钱回到商家余额；`mb_to_fee_revoke` 的同一个事务里，服务费那边记 `fee_offset_revoke` | `mb_balance` +x，`mb_paid` 或 `mb_fee` −x |
| `mb_to_tg` | 管理员把商家余额转去充推广金时，商家余额这一边的那张（`WithdrawMerchantBalance`，`kind` = `tg`；固定幂等键 `mb_to_tg:提现id`，备注 = 提现的 `note`，默认“用于充值推广金”）；和推广金那边的 `tg_from_mb` 在同一个事务里、金额相等（W77）。x ≤ 商家余额，多了 `MB_SHORT` | `mb_balance` −x，`mb_tg` +x |
| `mb_to_tg_revoke` | 撤销一笔转去充推广金（`RevokeMerchantWithdrawal`；固定幂等键 `mb_to_tg_revoke:提现id`，`reverses` 指向原凭证，必写原因）；同一个事务里推广金那边记 `tg_from_mb_revoke`，推广金可用的不够 x 就整笔拒绝 `TG_REVOKE_SHORT` | `mb_balance` +x，`mb_tg` −x |
| `tg_from_mb` | 转去充推广金时，推广金这一边的那张（固定幂等键 `tg_from_mb:提现id`，备注 = 提现的 `tg_note`，默认“商家余额转入”）。操作人是管理员 | `tg_balance` +x，`tg_from_mb` −x |
| `tg_from_mb_revoke` | 撤销转去充推广金时，推广金这一边的那张（固定幂等键 `tg_from_mb_revoke:提现id`，`reverses` 指向那张 `tg_from_mb`，备注 = 撤销原因） | `tg_balance` −x，`tg_from_mb` +x |
| `tg_pay` | 平台确认一笔推广金充值到账（`ConfirmTgTopup`），或平台自己记一笔收到的（`RecordTgReceipt`）；固定幂等键 `tg_pay:充值id`，一笔充值最多一张（W76）。x = 确认的金额：可以和提交的不一样，不一样要写原因（写进凭证备注）。操作人是管理员 | `tg_balance` +x，`tg_paid` −x |
| `tg_pay_revoke` | 确认错了，撤销（`RevokeTgTopup`；固定幂等键 `tg_pay_revoke:充值id`，`reverses` 指向那张 `tg_pay`，必写原因）。x = 当初确认的金额，全额撤；推广金可用的不够 x 就拒绝 `TG_REVOKE_SHORT` | `tg_balance` −x，`tg_paid` +x |
| `tg_refund` | 店主申请退回推广金，平台线下转回去以后记（`PayTgRefund`，要付款日期和转账单号，日期最早 90 天前、最晚今天（马尼拉，`MB_PAID_ON`，审查 R13 B50a-18）；固定幂等键 `tg_refund:退回id`，一笔退回最多一张）。x ≤ 申请的（`TG_REFUND_OVER`），x ≤ 可用的（`TG_SHORT`）；备注 = 管理员写的，没写就是转账单号 | `tg_balance` −x，`tg_out` +x |
| `tg_refund_revoke` | 退回记错了（比如转账被银行退回），撤销（`RevokeTgRefund`；固定幂等键 `tg_refund_revoke:退回id`，`reverses` 指向那张 `tg_refund`，必写原因）；钱回到推广金 | `tg_balance` +x，`tg_out` −x |
| `tg_charge` | 每个整点过 5 分钟，后台任务（`TgCharge`）把上一小时每个商户每种币种的收费点击（附近的店、搜索、到店服务的都一样，第三批起）合成一张（固定幂等键 `tg_charge:商户id:币种:小时`，小时按 UTC 写成 `2006-01-02T15`；操作人是系统，备注“n 次点击”）。x = 这一小时还没记账、没退回的收费点击之和，点击上记下这张凭证（`tg_clicks.journal_id`）。同一小时再跑一遍没有要记的；**那一小时记完以后才写进来的点击，再记一张，键后面加 `:2`、`:3`**（审查 R13 B50d-4：原来报错，以后每个整点都卡在这里，别人的也记不了）；一家记不了只报它的，别家照记（B-S106） | `tg_balance` −x，`tg_spent` +x |
| `tg_click_back` | 平台核实一次记了账的收费点击无效，退回（`BackTgClick`，必写原因；固定幂等键 `tg_click_back:点击id`，一次点击最多一张；按钮带 `Idempotency-Key`）。商家申诉、平台同意（`DecideTgAppeal`，第三批下，按钮带 `Idempotency-Key`，原因默认“申诉通过 / appeal let through: ”加商家写的理由）走同一条路、同一个键，不是新的凭证种类；驳回申诉不记凭证。x = 这次点击的价格。还没记账的点击退回不记凭证，只在点击上记下退回（之后的整点不记它） | `tg_balance` +x，`tg_spent` −x |
| `tgc_pay` | 平台确认一笔个人推广金充值到账（`ConfirmTgcTopup`）；固定幂等键 `tgc_pay:充值id`，一笔充值最多一张（W83）。x = 确认的金额：可以和提交的不一样，不一样要写原因（写进凭证备注，默认“转账到账”）。操作人是管理员，按钮带 `Idempotency-Key` | `tgc_balance` +x，`tgc_paid` −x |
| `tgc_pay_revoke` | 确认错了，撤销（`RevokeTgcTopup`；固定幂等键 `tgc_pay_revoke:充值id`，`reverses` 指向那张 `tgc_pay`，必写原因）。x ≤ 现在可用的，多了 `TG_REVOKE_SHORT`：花掉的、退掉的撤不回。**等着转回这笔充值那个账户的退回一起驳回**，写明“要转回去的那笔充值已经撤销，请重新申请”（审查 R13 B50d-3：原来还会转到那个账户） | `tgc_balance` −x，`tgc_paid` +x |
| `tgc_refund` | 本人申请退回，平台转回最近一次确认的充值付款的那个账户以后记（`PayTgcRefund`；固定幂等键 `tgc_refund:退回id`；要付款日期和转账单号，日期最早 90 天前、最晚今天（`MB_PAID_ON`），备注默认是转账单号）。x ≤ 申请的（`TG_REFUND_OVER`）、≤ 可用的（`TG_SHORT`） | `tgc_balance` −x，`tgc_out` +x |
| `tgc_refund_revoke` | 退回记错了（比如转账被退回），撤销（`RevokeTgcRefund`；固定幂等键 `tgc_refund_revoke:退回id`，`reverses` 指向那张 `tgc_refund`，必写原因）；钱回到个人推广金 | `tgc_balance` +x，`tgc_out` −x |
| `tgc_charge` | 推一推的点击费：每个整点把上一小时这个人这种币种的收费点击合成一张（键 `tgc_charge:顾客:币种:UTC 小时`；系统记；备注“N 次点击”；`tgcChargeUntil`，和商家的 `tg_charge` 同一个整点任务，晚到的点击同样记成 `:2`、`:3`） | `tgc_balance` −x，`tgc_spent` +x |
| `tgc_click_back` | 记了账的推一推点击被判无效、退回（平台“退回无效点击”或同意本人的申诉；必写原因；键 `tgc_click_back:点击id`，一次点击最多一张；还没记账就退回的点击不记凭证，整点也不再记它；`backTgcClick`） | `tgc_balance` +x，`tgc_spent` −x |
| `fee_waive` | 平台减免一部分欠费（`WaiveFee`，必写原因）。x ≤ 现在欠的，多了拒绝 `FEE_WAIVE_OVER`（减免不会减出预存）。幂等键 `fee_waive:商户id:按钮的键` | `fee_due` −x，`fee_waived` +x |
| `fee_adjust` | 平台更正记错的服务费（`AdjustFee`，必写原因）：x > 0 补收，x < 0 少收。**少收要指明是哪张订单**（凭证的 `order_id`，`order_fees.adjusted` 记下合计；PRICING_CHECK.md 的 FW15），最多减到这张单的服务费为 0；不指明订单的只能减掉以前不指明订单补收过的（没有就 `FEE_ADJUST_ORDER`），多了都是 `FEE_ADJUST_OVER`。补收可以指明订单也可以不指明。原来只看“记的服务费累计”，更正少收以后订单再退款，同一笔服务费退两次（审查 d70f746 B44-3，样例 B-S89）。幂等键 `fee_adjust:商户id:按钮的键` | `fee_due` +x，`fee_charged` −x |
| `fee_refund` | 平台把商户预存的钱退给商户（线下转回去以后记，`RefundFeePrepaid`，必写原因）。x ≤ min(预存的, `fee_received`)，多了拒绝 `FEE_REFUND_OVER`。幂等键 `fee_refund:商户id:按钮的键` | `fee_due` +x，`fee_received` −x |

每次合并另记一行 `wallet_merges`（搬了多少退款余额、本金、赠送，这家店上次退储值以后送过多少赠送 `bonus_given`、充过多少本金 `topped_up`，两张凭证号），只追加不能改。改回“各店分开”不搬钱：要全连锁钱包里顾客的钱都是 0 才能改（`WALLET_HELD`），所以没有反方向的凭证。

所以从账本上能直接读出：

- 顾客的钱 = 各自账户余额；
- 门店收进来多少新钱：`store_refund`（退款转存）+ `store_topup`（充值）；
- 在店里消费掉多少：`store_sales` + `store_stored_sales`；
- 退出去多少钱：`store_cashout`；扣回多少：`store_clawback`；作废多少赠送：`store_bonus_void`。
- 次卡：卖了多少 `store_pack_in`，用掉多少 `store_pack_sales`，其中次卡优惠 `store_pack_discount`，退卡退出去 `store_pack_cashout`、扣回 `store_pack_clawback`，迟取消和缺课扣掉的 `store_pack_forfeit`。
- 集运理赔：赔进余额、还没改成现金的 `store_claim`。线下赔的（现金、转账、其他）不进账本，只记在赔付单上，现金那份从钱箱出（对账 `claims_out`）。
- 找零存入：货到付款找零存进储值本金的累计 `store_change`（负数；减去更正的）。它的现金跟着骑手交回进钱箱（对账钱箱一节“找零存入”），不进营业额。
- 员工往来：员工那边 `staff_due`；门店那边钱箱付出收进 `store_staff_cash`、转账 `store_staff_bank`、报销和采购费用 `store_staff_cost`、工资里结的 `store_staff_payroll`、奖金 `store_staff_reward`、罚款 `store_staff_fine`。罚款、奖金只是“谁欠谁”：现金交的罚款、现金发的奖金另走 `staff_receive` / `staff_pay`（付款记录挂这张单 `action_id`，进钱箱，PRICING_CHECK.md P7），工资里扣的、发的走月结单的 `staff_payroll`。
- 平台服务费：商户现在欠平台多少 `fee_due`（商户账本，负数是预存）；记的减退回的 `fee_charged`；平台确认收到的 `fee_received`；从商家余额转来充的 `fee_offset`；减免的 `fee_waived`。商家提交了还没确认的付款不在账上，在 `fee_payments`（`status = submitted`）。
- 商家余额：平台现在欠商户多少平台券补贴 `mb_balance`（商户账本）；入账的 `mb_coupon`；退款收回的 `mb_back`；打款的 `mb_paid`；转去充服务费的 `mb_fee`；转去充推广金的 `mb_tg`。每一笔拿出去的在 `merchant_withdrawals`，每笔退款收回多少在 `order_subsidy_returns`，每张订单入了多少在订单的 `subsidy_booked`（以前整张入账的月结单在 `platform_settlements.booked_at`）。
- 推广金：商户现在有多少 `tg_balance`（商户账本）；线下转账充进来的 `tg_paid`；从商家余额转来的 `tg_from_mb`；点击费 `tg_spent`；退回的 `tg_out`。每一笔充值在 `tg_topups`，每一笔退回在 `tg_refunds`，从商家余额转来的在 `merchant_withdrawals`（`kind` = `tg`），每一次点击在 `tg_clicks`（收不收钱、为什么、价格、记在哪张凭证、退回了没有），每个计划每天收了多少在 `tg_day_spend`；还没记账的收费点击是“可用”和 `tg_balance` 之间的差。
- 进货：从供应商进了多少（含杂费、减退回和折让）`store_purchase`，现在欠每个供应商多少 `supplier_due`（后台“库存 → 进货 → 欠供应商”和每个供应商的账本、对账单），付给供应商的钱从钱箱出了多少 `store_supplier_cash`、从别处出了多少 `store_supplier_bank`。一家店一种币种：`store_purchase` + `store_supplier_cash` + `store_supplier_bank` + 各供应商 `supplier_due` = 0。员工采购“一并入库”的入库单不记欠供应商（钱在员工往来）。

**让 TA 帮忙付款不加新凭证种类**（docs/PAY_FOR_ME_DESIGN.md 第 10 节）。朋友用余额付整单，同一个事务里先后记：下单的人自己用过余额的，退回他的 `return` / `stored_return`（系统记，原账户 +x）；朋友的 `spend` / `stored_spend`（操作人是朋友本人，朋友账户 −应付，先退款余额后储值）。付好以后订单变小、取消、拒单还是 `return` / `stored_return`，按商品退款还是 `refund` / `stored_refund`，都进朋友的账户。朋友转账付的不进账本；转账付的单退款退进余额时记 `refund`，进朋友的账户。加锁的先后：订单 → 申请 → 两位顾客（按编号从小到大）→ 账户。同一下点两次用幂等键，只记一次。

### 2.4 唯一入口

应用代码只能调用数据库函数 `wallet_post_journal(...)` 记账（Go 里是 `postJournal` / `postNew`），一次写一张凭证和全部明细。它在数据库里：

1. 按幂等键（`idem_key`）查重：同一个键已经记过就直接返回原凭证，不重复记；
2. 找到或建好账户，**按账户 id 顺序加锁**；
3. 逐行插明细；触发器检查币种、门店、规则表、借贷平衡、顾客余额不小于 0，算出 `balance_after`、`seq`、哈希，更新账户余额。

加锁的先后（审查 5b80f72 B04-9）：要动顾客钱包的事务，**先拿钱包锁**（`walletBook`：商户 + 币种的 advisory 锁，改钱包模式拿同一把的独占锁），**再锁业务行**（充值单、顾客行）。确认充值（`ConfirmTopup`）和退储值（`StoredCashout`）以前先锁充值单或顾客行再拿钱包锁，正好和改钱包模式（先独占钱包锁、再改待确认的充值、锁顾客）反过来，几个收银台同时忙时会死锁报错。

任何一步不对整张凭证回滚。应用连接数据库用的是受限角色 `waimai_app`：只能读账本，不能直接 `INSERT/UPDATE/DELETE` 账本表，只能调这个函数（第 5.1 节）。

---

## 3. 规则（编号 W，必须永远成立）

W1–W15 原来写在 PRICING_CHECK.md 第 2.3 节，这里是全量；新增的是 W16–W20，次卡的 W21–W24（服务第三批），课包扣次的 W25（服务第四批），集运理赔的 W26–W27（快递集运第三批），员工往来的 W28–W32（员工申请第三批上）、月结和离职的 W33–W34（第三批下，W28、W30–W32 也跟着扩到采购和月结）、罚款和奖金的 W35–W36（第四批下，W28、W31 也跟着扩），欠供应商的 W37–W40（库存第三批上），付供应商的 W41–W43（库存第三批下，W37、W40 也跟着扩到付款、退钱和折让），员工往来不跨币种的 W44（codex 第三次审查 H05），店员收货时从钱箱付货款的 W53（出入库填表优化第一批），一张供应商票据只入一次的 W54（供应商票据识别第一批），全连锁钱包的 W47–W49、W51（连锁店第五批上），总部储值方案的 W52（连锁店第五批中①），店间往来的 W50（连锁店第五批中②），扫码买单和一张单一位顾客的 W57、W58（付款时优先用余额第一批，docs/BALANCE_FIRST_DESIGN.md 第 8.1 节），店员用余额要有顾客点头的 W55（第二批验证码，第三批加上付款码和授权）、按授权扣不超过上限的 W56（第三批），货到付款找零存进余额的 W59、W60、W62（免找零第一批，docs/CHANGE_TO_BALANCE_DESIGN.md 第 10.2 节；W61 留给第二批的核款前更正）。平台服务费账的 W63、W64、W68（平台服务费第一批，docs/PLATFORM_FEE_DESIGN.md 第 9.2 节；W65–W67 是第二批付款的，W69 是第三批欠费停用的），W47 跟着补了服务费凭证的门店怎么查。

| 编号 | 规则 | 谁查 |
|---|---|---|
| W1 | 每张凭证至少两行、相加 = 0；全部是凭证自己的账本（门店凭证是这家店的账户，全连锁钱包的凭证是这个商户的，平台凭证则全部是平台账户）和币种；每行的账户种类在规则表里允许 | 数据库拦 + `CheckWallet` |
| W2 | 每个账户：余额 = 明细之和 = 最后一行的 `balance_after`；明细编号 1…n 连续不缺；顾客账户不小于 0 | 数据库拦 + `CheckWallet` |
| W3 | 一张单动到的余额只能是本店、本币种的；全连锁通用时是本店所在商户这个币种的全连锁钱包（凭证还写本店） | 逐单 |
| W4 | 0 ≤ 用余额付的 ≤ 应付；取消、拒单后 = 0（配送失败后结束的订单也算取消，`CloseFailed` 退回余额、券和活动，样例 B-S13，2026-12-01 审查 J1）；**送失败关闭、顾客原因扣下 K 的单 = 扣下里余额那份 Kc = K − min(K, 预付的)**（先扣预付的再扣余额，`CloseFailed` 只少退这一份、不另记凭证；PRICING_CHECK.md 规则 SB3，样例 B-S63，docs/DELIVERY_FAIL_DESIGN.md 第 8.3 节）；集运单店员点“没收到”转账后也 = 0（退回待付款，样例 B-S23）；账本上这张单扣掉的 = `orders.credit_paid`。预付过的外卖、自取单，余额只付差额：余额付的 + 其他方式收到的 ≤ 应付（PRICING_CHECK.md 规则 P4、P5）；骑手已在门口收过钱的单不能再用余额（B-S11）。服务订单还可以用次卡：余额付的 + 次卡付的 ≤ 应付（先用卡，之前用的余额多出来的退回）。服务订单取消、爽约、被拒绝预约后也 = 0：`cancelService` 把用余额和储值付的全部退回（以前不退，钱扣在一张不会做的单上，这条规则会报；审查 5b80f72 B13-1，样例 B-S47） | 逐单 |
| W5 | 各种退款之和 ≤ 应付；有次卡付的单 ≤ 应付 − 次卡付的（次卡那份退回的是次数，W22） | 逐单 |
| W5a | 可退的上限是**实收**减已退：没付清的单（骑手少收或没收）实收 = 余额/储值付的 + 下单时预付的 + 骑手收到的现金；已付的单实收 = 应付 − 决定不收的差额（PRICING_CHECK.md 规则 P1、P2）。没收到的钱不能退成现金，也不能存进余额；退款拆现金、余额的比例按实收算（PRICING_CHECK.md 规则 D7b、样例 S14；`Refund` 里的 `orderReceived`） | `TestRefundOnlyWhatWasReceived` |
| W6 | 退款现金那份之和 ≤ 现金实付（应付 − 余额付的 − 次卡付的）；用余额付的那份一定回到余额 | 逐单 |
| W7 | 退款记录写的存进余额（减撤回）= 账本上这张单的 `refund`、`revoke` 凭证 | 逐单 |
| W8 | 每张充值单和账本一一对应；撤销的净额为 0 | 全账本 |
| W9 | 储值消费按比例拆本金、赠送；订单变小按这张单用掉的比例退回（第 4 节 SV-S1、SV-S2、SV-S7） | 样例 + 逐单 |
| W10 | 0 ≤ 储值付的 ≤ credit_paid ≤ 应付 | 逐单 |
| W11 | 订单记的储值本金、赠送 = 账本上这张单扣掉的，分开相等 | 逐单 |
| W12 | 退款按累计目标拆现金、退款余额、本金、赠送四份，全部退完各自正好退回（SV-S3、SV-S4） | 样例 + 逐单 |
| W13 | 储值那份只回储值，退款记录的两份 = 账本 | 逐单 |
| W14 | 退储值：顾客原因退 max(0, 剩余本金 − 已用赠送)，门店原因退剩余本金；**账本上** `store_cashout` = 退的钱、`store_clawback` = 扣回、`store_bonus_void` = 作废赠送，和退储值记录一致（B-S1、B-S2）。“已用赠送”是上次退储值以后送的赠送 − 现在剩的；全连锁钱包里：合并以后（和上次退储值以后）充进全连锁钱包送的 + 最近一次合并带过来的各店“上次退储值以后送的”（`wallet_merges.bonus_given`，合并在上次退储值之后的才算）；各店自己的账本只算最近一次改模式以后的（样例 B-S39、`TestChainWallet` 的 C 在 Ortigas 退） | 全账本 |
| W15 | 每家门店（和平台）每种币种，全部账户余额相加 = 0：顾客手里的 = 另一边的负数（全连锁钱包见 W48） | 全账本 |
| W16 | 每笔退款：账本上冲回的 `store_sales` = 退款里原本用退款余额付的那份；记进 `store_refund` 的 = 现金那份里顾客同意存进余额的（减撤回）。也就是 `store_refund` 只记**新进来的钱**（B-S3） | 全账本 |
| W17 | 平台余额只在平台账户之间流动：`platform_adjust` 只能动 `platform_*` 账户，门店凭证不能动平台账户；每种币种顾客平台余额 + 奖励金 = −`platform_issued`（B-S5） | 数据库拦 + W1、W15 |
| W18 | 哈希链：每个账户第 n 行的哈希 = sha256(第 n−1 行哈希、这一行、它的凭证)，账户的 `last_hash` = 最后一行的哈希；任何一行或凭证被改过、删过、插过，链就断 | `wallet_chain_breaks` |
| W19 | 日终：每个已关账的日子，每个账户 期末 = 期初 + 收 − 付，期初 = 前一天期末；每家门店（和每个全连锁钱包）每种币种期末之和 = 0；关账那天的期末 + 之后的明细 = 现在的余额（B-S4）。日子一天接一天关、过完了才关：`wallet_close_day` 自己拦（迁移 00264，审查 5b80f72 M1-6），没过完的日子、跳过一天、第一次关账却不是账本第一天的，一律报错（`TestWalletDaysCloseInOrder`） | 全账本 + 数据库拦 |
| W20 | 幂等：同一个幂等键只记一次。订单派生的凭证用固定键（`spend:单号:n` 等），重放不重复；充值确认、退储值、平台调整、代客下单凭验证码用余额付（`SpendCreditByCode`）、退进余额改成现金（`RevokeCreditRefund`）、平台单手加其他扣费和记录平台扣款、平台月结标记已付要带请求头 `Idempotency-Key`，同一个键重试返回第一次的结果，换了内容返回 409（后五种是 2026-12-01 审查 J4、J7、J24 加的，`TestBalanceButtonsReplay`、`TestPlatformChargesOncePerKey`）。审查 5b80f72 又加三处：付供应商、供应商退钱、折让（`MoveSupplierMoney`）不带键一律拒绝（`VALIDATION`；付款没有金额上限，不带键重发一次就多付一次，B05-5，`TestSupplierMoneyNeedsAKey`）；撤销充值带键（B04-8，样例 B-S50）；**同一个键必须是同一张凭证**：`wallet_post_journal` 碰到已经写过的键，会比对种类、门店、币种和每个账户的金额，不一样就报错，不再当成“已经记过”悄悄放过（迁移 00264，M1-9，`TestSameKeyAnotherJournalIsRefused`）。同一个键两次同时到（连点两下），付供应商（`supplierMoveTx`）后到的那次等到供应商账户的锁以后再查一次键，回第一次那条，不再撞唯一键报 500（审查 5b80f72 B05-7）；员工付款、按采购付供应商按**发来的样子**算请求的哈希，事务因死锁重试时改的是副本，同样的内容带同一个键重发不会被当成“换了内容”（B05-8）。扫码点单“用余额买单”（`PayTableFromCredit`，付款时优先用余额第一批）不带键一律拒绝（`VALIDATION`），同一个键重发回第一次的结果、不再扣（样例 B-S65）。外卖下单带验证码用余额（第二批）跟着下单走：`PlaceStaffOrder` 本来就要键，同一个键重发回第一张单，不再扣；码用掉就不能再用（`OTP_INVALID`，样例 B-S64）。第三批的付款码、授权自动扣也跟着下单或订单详情“用余额付”（`SpendCreditByCode`，要键）走；付款码用一次就没了；顾客的授权开关是“设成开 / 关、每单上限多少”，重发结果一样，不另要键（我定的，方案第 13.3 节）。员工往来和奖惩单的按钮也都带键（审查 5b80f72 F09b-18，样例 B-S53）：批准申请、确认/复核/撤销奖惩单带同一个键再发一次，回这张单现在的样子，不再回“已经处理过”；取消付款、取消供应商付款、撤销月结本来就是做过的再做一次回成功，凭证用固定键（`staff_reverse:…`），页面照样带键。凭小票结清一笔采购（`CheckPurchase`，记 `staff_expense`）也带键：同一个键再发一次回这笔采购现在的样子，不再回“已经处理过”（审查 21f1e0c F08+F09a+F09b-13，`TestReviewR11PurchaseSettledOncePerKey`） | 数据库唯一键 + 数据库拦 + 测试 |
| W21 | 次卡本金：每家店每位顾客的 `pack_principal` 余额 = 他在这家店还能用的和用完的卡（`customer_packs` 状态 active、used_up）剩余本金之和 | 全账本（`checkPacks`） |
| W22 | 每张单：订单记的次卡付的 `pack_paid`（= 本金 `pack_principal_paid` + 优惠 `pack_discount_paid`）= 这张单的抵扣记录 `pack_uses` 加起来，账本上这张单 `pack_use` 凭证扣的本金、记的优惠、记的销售分别相等；退款记录的 `pack_part` 之和 = 退回卡上的抵扣之和，账本上 `pack_return` 凭证分别相等；抵扣只落在本单数量为 1 的服务行，一行同时只有一次没退回的抵扣（数据库唯一索引也拦）。退款记录的 `pack_part` 和 `amount`、余额部分一样，写下以后数据库不让改（触发器 `order_refunds_kept`，迁移 00263；审查 5b80f72 M2-1：以前这一栏没拦，改了它退回卡上的数就对不上） | 逐单（`checkOrderPacks`） |
| W23 | 每张卖出的卡：售价 = 剩余本金 + 没退回的抵扣本金 + 没退回的扣次本金（`pack_forfeits`）+ 退卡时退的和扣回的；没退的卡剩余次数 + 没退回的抵扣次数 + 没退回的扣次次数 = 总次数；剩余次数是 0 就是“用完”、用完的剩余本金 = 0；卖卡凭证 `pack_buy` 记进本金的 = 售价 | 全账本 |
| W24 | 退了的卡：顾客原因退的钱 = max(0, 售价 − 没退回的各次抵扣金额 − 没退回的扣次本金)，门店原因和冷静期（卖出后几天内、一次没用）退剩余本金、扣回 0；退的钱 + 扣回 = 剩余本金 = 账本上 `pack_cashout` 扣的本金，`store_pack_cashout` = 退的钱，`store_pack_clawback` = 扣回 | 全账本 |
| W25 | 课包扣次：每次扣次的 `pack_forfeit` 凭证从这位顾客这家店的次卡本金扣的 = 记进 `store_pack_forfeit` 的 = 扣次记录的本金；退回的那次 `pack_unforfeit` 凭证反过来相等；没退回的扣次，它的名额现在是“迟取消”（扣次原因 `late_cancel`）或“缺课”（`no_show`）；每家店每个币种的 `store_pack_forfeit` 余额 = 没退回的扣次本金之和（`TestClassForfeitCheckCatchesTampering` 改坏数据能抓到） | 全账本（`checkPacks`） |
| W26 | 集运理赔：每张“赔进余额”的赔付单（`parcel_claims` 状态 paid、方式 balance）正好一张 `claim_credit` 凭证（幂等键 `claim_credit:赔付单号`），从这家店的 `store_claim` 记到这位顾客这家店的退款余额，金额 = 赔付金额；其他赔付单（线下赔、不赔、撤回、处理中）没有 `claim_credit`；每笔“改成现金”（`parcel_claim_revokes`）一张 `claim_revoke`，从余额扣的 = 记录的金额，合计 = 赔付单的“已改现金”且 ≤ 赔付金额；账本上没有挂不到赔付单的 `claim_credit`、`claim_revoke`。赔付不动订单的应付、费用行和退款记录（丢件另外按现有退款退钱） | 全账本（`checkClaims`） |
| W27 | 每家店每个币种 `store_claim` 余额 = −(赔进余额的 − 改成现金的)，和赔付单表对得上 | 全账本（`checkClaims`） |
| W28 | 员工往来：每个员工在每家店每种币种的 `staff_due` = 批准的报销之和 + 结清的采购实际花的（店里直接付供应商的不算）− 付给他的（借钱付出、采购先给、报销和采购付款，撤销了的不算）+ 他交回的 + 月结从工资扣的 − 随工资发的（撤销了的不算）+ 生效的奖金 − 生效的罚款（只记录的、撤销了的不算）；和申请表、付款记录表（`staff_money_moves`）、月结已结表（`staff_payroll_lines`）、奖惩表（`staff_actions`）对得上 | 全账本（`checkStaffMoney`） |
| W29 | 门店那一边：`store_staff_cash` = 钱箱现金付出的 − 现金交回的，`store_staff_bank` = 转账和店主自己付出的 − 转账交回的（都不含撤销了的） | 全账本（`checkStaffMoney`） |
| W30 | 每家店 `store_staff_cost` = −(批准的报销之和 + 结清的采购实际花的)，且 ≤ 0；每张批准的报销单金额 = 批准的收据之和，正好一张 `staff_expense`（幂等键 `staff_expense:申请号`），员工那一行 = 金额；结清的采购（不是店里直接付供应商的）实际花的 = 通过的收据之和，花了钱就正好一张 `staff_expense`、员工那一行 = 实际花的，花了 0 没有凭证；没批准的报销单、没结清的采购、直接付供应商的采购没有凭证 | 全账本（`checkStaffMoney`） |
| W31 | 每笔付款记录正好一张自己种类的凭证（`staff_advance` / `staff_pay` / `staff_receive`），员工那一行 = ∓金额、门店那一行在它的方式对应的账户上；撤销了的再有一张 `staff_reverse` 冲回原凭证；账本上没有挂不到付款记录、报销或采购单、月结已结记录、罚款或奖金的员工凭证；员工凭证里没有别的种类（不收利息、手续费） | 全账本（`checkStaffMoney`） |
| W32 | 按申请付的钱：只付给批准了的单、只付给申请人本人；借钱单只用 `staff_advance`、合计不超过借的；报销单只用 `staff_pay`、合计不超过批准的；采购“店里先给钱”的先给（`staff_advance`）不超过预算，结清后补给他的（`staff_pay`）不超过实际花的 − 先给的，“员工先垫”的只在结清后付、不超过实际花的，“店里直接付供应商”的不付给员工；交回不挂申请。付给供应商的钱（`staff_supplier_pays`，不进账本）只挂批准了的、直接付供应商的采购单 | 全账本（`checkStaffMoney`） |
| W33 | 月结已结：每家店每种币种 `store_staff_payroll` = Σ(随工资发的 − 从工资扣的)（撤销了的不算）；每条已结记录动了钱的正好一张自己的 `staff_payroll`（幂等键 `staff_payroll:记录号`），员工那一行 = 扣的 − 发的；撤销了的再有一张 `staff_reverse` 冲回；什么都没动的“已结”没有凭证 | 全账本（`checkStaffMoney`） |
| W34 | 离职：员工不在这家店了（没有岗位）而往来不是 0，一定有一张“离职未结”的记录（这家店这个人批准并执行了的离职单，记下的往来不是 0）；没有记录不能把人从店里拿掉（后台删人先拦、要店主点“记离职未结”） | 全账本（`checkStaffMoney`） |
| W35 | 罚款和奖金：每家店每种币种 `store_staff_fine` = 生效的带钱罚款之和（≥ 0），`store_staff_reward` = −生效的奖金之和（≤ 0）（撤销了的、只记录的不算）；生效的带钱罚款、奖金（金额 > 0、不是“只记录”）正好一张自己种类的凭证（`staff_fine` / `staff_reward`，幂等键 `种类:单号`），员工那一行 = −罚款 / +奖金；生效后撤销的再有一张 `staff_reverse` 冲回它；草稿、说明期、等复核、等店主确认、确认前就撤销了的、只记录的，没有凭证。平台按国家关掉“罚款带钱”以后，之前开出还没生效的带钱罚款也不再生效：记账那一刻再读一次国家的开关，关了就拒（`FINE_NO_MONEY`），复核的人只能撤销它、另开一张只记录的（审查 5b80f72 B05-13，`TestFineWithMoneyStoppedBeforeItTakesEffect`） | 全账本（`checkActionMoney`） |
| W36 | 挂在罚款、奖金上的钱（`staff_money_moves.action_id`）：只挂交现金的、已经生效记了凭证的单；罚款只能是本人交回（`receive`），奖金只能是付给本人（`pay`）；在生效以后；没撤销的合计不超过金额。从工资扣、随工资发的不挂单，走月结单 | 全账本（`checkActionMoney`） |
| W37 | 欠供应商：每个供应商在每家店每种币种的 `supplier_due` = 还算数的入库单（没被更正掉的）合计 + 杂费 − 退回单认的金额 − 没撤销的付款和折让 + 没撤销的退钱；每家店每种币种 `store_purchase` ≤ 0，且 = −（入库单合计 + 杂费 − 退回单认的金额 − 没撤销的折让） | 全账本（`checkSupplierBooks`） |
| W38 | 每张来自供应商、金额不是 0 的入库单正好一张 `supplier_bill`（自己的固定键），金额 = 这张单的合计 + 杂费（PRICING_CHECK.md KC12）；金额是 0 的没有凭证；被更正掉的那张，它的 `supplier_bill` 正好被一张 `supplier_reverse` 反过来，还算数的没有被反过来 | 全账本（`checkSupplierBooks`） |
| W39 | 每张退回单都有供应商；认的金额不是 0 的正好一张 `supplier_return`（自己的固定键），`supplier_due` 减的 = 各行认的金额之和；认的金额是 0 的没有凭证。不填认的金额时默认 = 数量 × 这家供应商最近一次**付钱买**的单价：供应商白送的那一行（`gift`，金额 0）不算进价（PRICING_CHECK.md 规则 KC16）；以前“买十送一”之后退货会取到送的那一行，认的金额变成 0，欠款一分不减（审查 5b80f72 B07-1，样例 B-S48） | 全账本（`checkSupplierBooks`） |
| W40 | 供应商的凭证（`supplier_*`）每张都来自一张入库单、退回单或一条付款记录（或它们的撤销），没有凭空的；`supplier_due`、`store_purchase`、`store_supplier_cash`、`store_supplier_bank` 上没有别的种类的凭证（不产生利息、手续费） | 全账本（`checkSupplierBooks`） |
| W41 | 每条付款记录（付款、退钱、折让）正好一张自己种类、自己固定键、同一家店的凭证，两行：供应商那行付款和折让 −金额、退钱 +金额，门店那行反过来，记在钱箱现金（现金）、钱箱以外（转账、店主自付）或进货（折让）上；撤销了的有一张 `supplier_reverse`（键 `supplier_reverse:move:记录号`）把它反过来，没撤销的没有 | 全账本（`checkSupplierMoves`） |
| W42 | 每家店每种币种 `store_supplier_cash` = 没撤销的现金付款 − 没撤销的现金退钱；`store_supplier_bank` = 没撤销的转账和店主自付 − 没撤销的转账退钱 | 全账本（`checkSupplierMoves`） |
| W43 | 付款记录的供应商是这家店的商户的、币种是这家店的；挂着入库单的（当场付）是那张入库单的供应商，挂着退回单的（当场退钱）是那张退回单的供应商；勾的入库单都是这个供应商在这家店的入库单 | 全账本（`checkSupplierMoves`） |
| W44 | 员工往来的币种：按申请付的钱（`staff_money_moves` 挂着申请单的）币种 = 申请单的币种，挂着罚款、奖金的（`action_id`）币种 = 那张罚款、奖金的币种，都不跟着门店现在的币种走；同一家店同一个员工的往来不会在两种币种上都不是 0。门店有没结清的员工往来（任一员工 `staff_due` 不是 0、借钱/报销/采购还在等批或打回、批准了还有没付完的；带钱的罚款、奖金发出了还没生效或撤销（说明期、等复核、等店主确认），或者生效了的现金罚款、奖金还没交完、付完的，第四批下补；草稿不算，草稿发出时按门店当时的币种写）时，改店铺位置换了国家（`SaveLocation`）或平台后台改门店币种（`UpdateBranch`）会换币种的，一律拒（`STAFF_MONEY_OPEN`），先结清再改（2026-12-11 codex 审查 H05，样例 B-S35；罚款和奖金 B-S36） | 全账本（`checkStaffMoney`）+ 运行时拦 |
| W45 | 关店不留顾客的钱（连锁店第一批下①，docs/CHAIN_DESIGN.md 第 6.4 节）：总部“关店”（`HQCloseStore`）前这家店顾客的余额（`store_credit`、`stored_principal`、`stored_bonus`、`pack_principal`）合计是 0、员工往来结清（`staffMoneyOpen`）、欠供应商（`supplier_due`）**每个账户**都是 0、没有没做完的订单，任一不满足一律拒（`CLOSE_BLOCKED`，列出各项）；平台删门店照旧按顾客余额拦（`CREDIT_OWED`）。供应商往来分开数：欠供应商的（正数账户之和，`supplier`）和供应商那里多付、预付的（负数账户之和，`supplier_over`）各算各的，不互相抵，欠甲 500.00、乙那里多付 500.00 不是“结清了”（审查 5b80f72 B10-13）。平台**删商户**（`DeleteMerchant`）也按这四种账户数顾客的钱，门店账本和全连锁钱包都算（以前只数退款余额，顾客还有储值的商户能被删掉，B12b-1）；平台集运监控页“顾客持有金额”也是这四种、只算门店现在的币种（B15b-11）。样例 B-S51。关店、拒绝关店都不记凭证、不改任何账户（样例 B-S37） | 运行时拦 |
| W46 | 调店照离职的规矩（连锁店第一批下②，docs/CHAIN_DESIGN.md 第 11.1 节）：总部“加到别的店”勾了“从哪家店移走”（`HQAddToStore` 的 `move_from`）时，从老店拿掉这个人走和门店删人同一段代码（`removeStaffTx`）：这个人和老店的员工往来（`staff_due`）不是 0 一律拒（`STAFF_UNSETTLED`），整笔不生效，新店也不加；结清了才调。往来按门店记，调店不搬账、不记凭证，新店从 0 开始；只加到别的店（不移走）也不记凭证（样例 B-S38） | 运行时拦 + 全账本（`checkStaffMoney`） |
| W47 | 全连锁钱包的凭证（`merchant_id` 不为空）写的门店（`branch_id`）是这个商户的、币种和凭证一样的门店；明细全部是这个商户这个币种的账户（W1）。门店不是这个商户的、币种不对的，`wallet_post_journal` 直接拒；合并的 `merge_out` 在门店账本、`merge_in` 在商户账本。**平台服务费的凭证（`fee_` 开头）只要求门店是这个商户的**：服务费跟订单的币种走，门店后来搬了国家、换了币种，旧币种的订单照样记在商户旧币种的服务费账上、写订单所在的门店（PRICING_CHECK.md FW6、样例 FW-S12）；别的凭证照旧两样都查 | 数据库拦 + 全账本（`checkWalletBooks`） |
| W48 | 每个全连锁钱包（商户 × 币种）全部账户余额相加 = 0，和 W15 一样按账本 `scope_id` 分组查：顾客手里的 = 另一边（`store_topup`、`store_bonus`、`store_refund`、`store_sales`、`store_stored_sales`、`store_cashout`、`store_clawback`、`store_bonus_void`、`store_merge`）的负数 | 全账本 |
| W49 | 每张动到退款余额或储值的凭证（合并的两种除外）记在写它那一刻门店的余额所在的账本：这个商户这个币种最近一次改模式（`merchant_wallet_moves.after_journal` 小于凭证号的最后一条）是“全连锁通用”就在全连锁钱包，没有改过或是“各店分开”就在门店自己的账本 | 全账本（`checkWalletBooks`） |
| W50 | 店间往来（连锁店第五批中②）：全连锁钱包里动到顾客本金或退款余额的凭证只有报表认得的那几种（`topup`、`topup_revoke`、`refund`、`revoke`、`spend`、`return`、`stored_spend`、`stored_return`、`stored_refund`、`stored_cashout`、`merge_in`），多出一种报表就漏算；每次退储值扣下的本金（`store_clawback`）分到各店的合计 = 扣下的；全部日子各店的往来加起来 + 顾客现在手里的本金和退款余额 = 0（样例 B-S44） | 全账本（`checkInterstore`，24 小时那次） |
| W51 | 合并钱包：每行 `wallet_merges` 正好一对凭证，`merge_out` 在那家门店的账本、`merge_in` 在商户账本，都写那家门店、都在这次改动之后；两张的退款余额、本金、赠送和记录一样（出 −、进 +），`store_merge` 是合计（出 +、进 −），出完以后这位顾客在这家店剩 0；没有不成对的合并凭证；“全连锁通用”的币种各门店自己账本里顾客的钱都是 0，“各店分开”的全连锁钱包里顾客的钱是 0；`merchant_wallets.mode` = 最后一条改动的模式。同一个键再点一次不再搬（样例 B-S40） | 全账本（`checkWalletMerges`，24 小时那次） |
| W52 | 每笔充值按它要进的那个钱包的储值方案：全连锁通用时是总部的方案（`stored_campaigns.merchant_id` = 凭证的商户、币种一样），各店分开时是收钱那家店自己的方案（`branch_id` = 充值的门店）；充值、凭证、方案三者的门店和币种一致。改模式时取消对不上的等着确认的充值（`storedModeChanged`），确认时再查一次（`STORED_CAMPAIGN_GONE`）；全连锁通用时门店不能新建或继续自己的方案（`HQ_STORED`），总部方案只在全连锁通用的币种上能写（`HQ_STORED_MODE`）。档位的限制按档位数，总部档位天然按全部门店算（样例 B-S43） | 运行时拦 + 全账本（`checkWalletBooks`） |
| W53 | 店员收货时从钱箱付（出入库填表优化第一批，docs/INVENTORY_FORM_DESIGN.md 第 6 节；Q3）：工作台登录的人只有是店员（`staff`）、勾了“收货”（`stock_daily`）、店主给了“收货时从钱箱付现结货款”上限（`user_branch_roles.stock_pay_limit`，只有店主能给和改、经理改是 `OWNER_ONLY`，取消“收货”勾选时一起清掉）才能在收货时当场付，否则 `FORBIDDEN`；只能付**现金**（从钱箱）、只能付**现结**的供应商、一次付清这张单（合计 + 杂费，`PAY_NOT_TOTAL`）、不超过上限（`PAY_OVER_LIMIT`）、要拍收据（`PAY_PHOTO`），拒绝的什么都不记；付了就是一条普通的现金付款记录（付款人是这个店员、收据照片挂在记录上），凭证、钱箱和对账和后台付的一样（W41–W43，PRICING_CHECK.md KC15），同一个键只付一次。送的行金额 0，不进欠款（W38） | 运行时拦（付了以后的记录由 W41–W43 全账本查） |
| W54 | 一张供应商票据只入一次（供应商票据识别第一批，docs/INVOICE_SCAN_DESIGN.md 第 7.4 节；Q5）：拍的票据（`stock_notes`）最多变成**一张生效的入库单**（库唯一索引 `stock_docs_note`：同一个 `note_id` 只能有一张 `posted` 的入库单；更正时旧单冲掉、新单接着带这张票据），票据入了库就是 `used`，再拿它入库报 `NOTE_USED`；入库单收货的那一下同一个幂等键只入一次（KC12）。**同一家供应商、同一个票据单号**（去掉空格和符号、不分大小写，`note_key`）已经有生效的入库单时，再入库报 `NOTE_DUPLICATE`（`details` 给那张单的单号、时间、谁入的、合计、能不能继续），只有店主、经理带 `dup_ok` 才能继续，记下是谁点的（`dup_by`）；店员带 `dup_ok` 照样拒绝。拒绝的什么都不记（没有 `supplier_bill`、没有流水）。全账本查（`checkSupplierBooks`）：生效的、带票据的入库单（不是更正单的）它的票据必须是 `used`，一张票据只有一张生效的入库单；同一家同一个单号的生效入库单，没被店主、经理点过“不是同一张”的最多一张，否则报 W54 | `stock_docs_note` 唯一索引；`TestBalanceSampleNoteOnce` 改坏两处能被抓到 |
| W55 | 店员替顾客用余额要有顾客点头（付款时优先用余额第二、三批，docs/BALANCE_FIRST_DESIGN.md 第 4.6、4.7 节；Q3、Q7、Q8）：不是顾客本人发起的 `spend`、`stored_spend`（操作人不是顾客：外卖下单、堂食结账、订单详情“用余额付”）每张都挂着下面一种，时间在凭证之前 5 分钟内：① 用掉的验证码，同一张单（下单前发的码挂门店和号码，下单时用掉补上这张单）、发到被扣那位顾客的号码（`purpose` 是 `spend` 或 `desk_spend`）；② 用掉的余额付款码（`wallet_pay_codes`），同一张单、被扣的那位顾客；③ 按授权扣的记录（`wallet_auto_uses`），同一张单、同一位顾客。运行时：验证码只能用在发码那家店的单上，5 分钟有效、输错 5 次作废、用一次就没了（`OTP_INVALID`）；付款码 60 秒、用一次、顾客打开新的旧的就作废、只认顾客余额所在的钱包（门店或全连锁通用的商户）、这位顾客 10 分钟内输错 5 次锁 10 分钟（`PAY_CODE_LOCKED`）；**输错几次是在办事之前单独核对、加着锁数的**（`codeGate`，审查 21f1e0c 第 3 批 B02+B03+B04-2、-4）：同一位顾客的付款码、同一个验证码一次只核一个，输错当场记下，一起发多少个也只有 5 个被拿去比，其余回 `PAY_CODE_LOCKED` / `OTP_INVALID`，余额不动（`TestReviewR11B3PayCodeGuessedTogether`、`TestReviewR11B3TextedCodeGuessedTogether`）；授权没开、门店最高是 0 回 `CREDIT_NO_CONSENT`；看到的余额和要扣的不一样回 `CREDIT_CHANGED`，带了在线付款回 `VALIDATION`，都不扣；查余额、发码、开关授权都记审计（`wallet.balance_viewed`、`wallet.desk_code`、`wallet.auto_on` / `auto_off` / `auto_closed`）。**验证码是哪位顾客的，按顾客编号对**（`wallet_verifications.customer_id`，用掉时记下，迁移 00342），账号还在的同时要求码是发到这位顾客现在的号码；账号注销了（`closed_at` 有值、号码被改写）只对顾客编号：原来只按号码对，顾客注销以后，以前凭验证码付的单就被报成“没有顾客点头”（审查 21f1e0c B02+B03+B04-3，`TestReviewR11W55AfterAccountClosed`）。**桌台收款面板上店员代付带金额**（`SpendCreditByCode` 的 `expect`、`due`，F02-3，样例 B-S71）：面板按钮写了“用余额付 ₱X”的带 `expect` = X，正好扣 X，扣不了这么多就回 `CREDIT_CHANGED`（带现在能扣多少）、一分不扣、码还能用；面板还不知道余额的那个入口带 `due`（面板上还要收多少），最多扣这么多；订单详情页不带，照旧按订单应付和余额取小的扣 | 逐单（`checkOrderPayer`）+ 运行时拦 |
| W56 | 按授权扣不超过上限（付款时优先用余额第三批，第 4.7 节；Q8）：每条按授权扣的记录（`wallet_auto_uses`）记下扣了多少、这张单当时的上限（顾客设的，不超过门店的 `branches.auto_spend_max`）和发给顾客的消息。逐单查：这张单按授权扣的累计不超过当时的上限；记录在授权开着的时候（`opened_at` ≤ 记录 < `closed_at`）、授权是这位顾客的；消息是发给这位顾客的“用你的余额付了”（`store_credit_spent`）；记录的金额 = 同一时刻（同一个事务）店员发起的、扣这位顾客的 `spend` + `stored_spend` 合计。运行时：只有顾客本人能开（`PUT /customer/store-credits/:bid/auto`），上限超过门店最高回 `AUTO_OVER_MAX`，门店最高是 0 回 `AUTO_OFF_AT_STORE`；店员只能帮关（`POST /merchant/branches/:bid/customer-auto/close`）；改上限是关掉旧的开一条新的；授权按钱包（门店，或全连锁通用时整个商户），换了模式旧的对不上，要顾客重新打开；这张单已经扣到上限再按授权扣回 `CREDIT_AUTO_USED`；顾客关了授权以后按授权下单：照下、标余额待确认、不记凭证（样例 B-S68） | 逐单（`checkOrderPayer`）+ 运行时拦 |
| W57 | 扫码买单（付款时优先用余额第一批，docs/BALANCE_FIRST_DESIGN.md 第 4.4 节；Q4、Q5）：顾客本人发起的 `spend`、`stored_spend`（操作人是顾客，结算页、加单、扫码买单）只动这位顾客自己的账户；堂食单上顾客本人发起的，凭证那一刻这桌还开着（会话 `closed_at` 为空或晚于凭证），而且顾客在这桌发过单或扫码用过余额（`table_guests` 有这桌这位顾客、`first_at` 不晚于凭证）。运行时：要同时有顾客登录和这桌的扫码凭证（桌上平板 `FORBIDDEN`），只能付这桌开着的这张单（关了 `TABLE_SESSION_CLOSED`），看到的金额和要扣的不一样回 `CREDIT_CHANGED`、没有能付的回 `CREDIT_NONE`，都不记凭证 | 逐单（`checkOrderPayer`）+ 运行时拦 |
| W58 | 一张单一位顾客（付款时优先用余额第一批，Q5）：一张单可以分几次用余额，都是同一位顾客的；`credit_paid` > 0 ⇔ `credit_customer_id` 有值（退回到 0 时清掉）；按顾客分，账本上这张单顾客账户的净额（扣的 − 退回的）只有 `credit_customer_id` 这一位不是 0。别的顾客再用回 `CREDIT_OTHER_CUSTOMER`，不记凭证（样例 B-S68）。桌台面板上“谁的余额付过”由服务器说（`TableCreditGuests` 的 `payer`，按 `credit_customer_id`，号码打码），不管这位是扫码顾客还是店员查出来的号码；面板只给这一位留“接着付”的按钮（审查 21f1e0c F02-5，样例 B-S71）。分几次扣的合计 − 退回的 = `credit_paid` 照旧由 W4、W11 查 | 逐单（`checkOrderPayer`）+ 运行时拦 |
| W59 | 找零存入和账本对得上（免找零第一批，docs/CHANGE_TO_BALANCE_DESIGN.md 第 10.2 节；`checkOrderChange` 逐单、`checkChangeBooks` 全账本）：每条核款记录的 `change_in`（存的）= 账本上这张单 `change_in` − `change_revoke` 凭证记给顾客储值本金的净额，门店那边 `store_change` 是它的负数；凭证的门店是订单的门店、币种是订单的币种、顾客是订单的顾客（`orders.customer_id`）；没收过门口现金的单没有这两种凭证；每张这两种凭证都挂着一张收过门口现金的单；核款记录写了存入的一定有凭证 |
| W60 | 能存才存（运行时拦 + 逐单查）：记凭证那一刻按规则算（`changeRuleOf`、`ChangeRule.plan`）：国家开了储值和免找零（现金表没核对也能全存，“找纸币、零头存”要核对过；brian 2026-12-28）、门店币种是这个国家的、不在新店期、门店和顾客的账户都没冻结（店铺开关只管新的选择），每单存的 ≤ 每单最多存、存完不超过储值上限，否则整个送达回错、什么都不记（`CHANGE_OFF`、`CHANGE_TOO_BIG`、`STORED_CAP`）。逐单查：只有**外卖、不是外卖平台的、有顾客账号**的单存找零；存的（去掉更正时收不回的 `change_lost`）≤ 核款记录上记下的那一刻的每单上限（`change_cap`）；门口的给法是找现金的存 0、全存的找 0（PRICING_CHECK.md LQ14）；存得比顾客下单时选的多，只能是顾客在门口同意过（`change_agreed`）或店里更正过（第二批） |
| W61 | 核款前更正对得上（免找零第二批，docs/CHANGE_TO_BALANCE_DESIGN.md 第 4.10 节；`checkOrderFixes` 逐单、`checkChangeBooks` 全账本，数据库约束也拦）：每条更正记录（`cash_change_fixes`）存的变了就挂一张凭证、没变就不挂；凭证是这张单的，存多了收回是 `change_revoke`、存少了补存是 `change_in`，金额 = 更正后存的 − 更正前存的；每条都满足 **给的 + 收不回的 = 门口要收 + 存的 + 找的**；一张单的更正一条接一条（后一条的“更正前”= 前一条的“更正后”），最后一条 = 核款记录现在的给的、存的、找的、给法；更正都在核款之前；核款记录上有“收不回”（`change_lost`）的一定更正过，收不回的 ≤ 存的；每张 `change_revoke`、每张不是送达那一刻记的 `change_in`（键不是 `change_in:订单号`）都挂在一条更正记录上 |
| W62 | 每个账本（门店、全连锁钱包）每种币种：`store_change` 的余额 = −（`change_in`、`change_revoke` 凭证记给顾客储值本金的合计）。W15、W48 照旧加起来 = 0；店间往来（W50）把这两种凭证和充值一样算“收进”（办理门店是送单的门店） |
| W63 | **平台服务费账加起来 = 0，并且和订单对得上**（平台服务费第一、二批）：每个商户每种币种，`fee_due` + `fee_charged` + `fee_received` + `fee_offset` + `fee_waived` = 0，也就是 欠的 = 记的 − 收到的 − 从商家余额充进来的 − 减免的；`fee_charged` ≤ 0，后三个 ≥ 0；记的服务费累计（−`fee_charged`）= 这个商户这种币种所有订单现在的服务费之和（`order_fees.fee`，挂在订单上的更正已经算在里面）+ 不挂订单的更正合计（没有 `order_id` 的 `fee_adjust` 记在 `fee_due` 上的数相加，一定 ≥ 0）。W69（停用状态）见下面 | 全账本（`checkFeeBooks`） |
| W64 | **每张单的服务费和凭证一一对上**：订单记了服务费且不是 0（`order_fees.charged` > 0）⇔ 恰好一张 `fee_charge`，金额 = `charged`；每次退回恰好一张 `fee_return`，挂在那次退款上（`order_fee_returns` 有同一个退款的一行），金额之和 = `returned`；现在的服务费 `fee` = `charged` − `returned`（数据库约束）；没完成、没记服务费的订单没有服务费凭证；服务费凭证都挂在有 `order_fees` 的订单上 | 逐单（`checkOrderFee`，每个 `checked`）+ 全账本（`checkFeeBooks`）+ 数据库约束 |
| W65 | **付款到账才记，一笔只记一次**（平台服务费第二批）：`fee_payments` 里状态是已确认或已撤销的，恰好一张 `fee_pay`（键 `fee_pay:付款id`），记在这个商户这种币种的 `fee_received` 上的数 = 确认的金额 `confirmed`，平台操作记录里有一条（`fee.pay_confirmed` 或 `fee.receipt`）；已撤销的另有恰好一张 `fee_pay_revoke`（键 `fee_pay_revoke:付款id`），金额 = −`confirmed`，`reverses` 指向那张 `fee_pay`；待确认、已退回、已撤回的没有任何凭证；`fee_pay`、`fee_pay_revoke` 都挂在某一笔付款上。**一张转账截图只能用在一笔付款上**（撤回、驳回了的付款不算，截图能再用，审查 R13 B50d-2，做法我定；唯一索引 `fee_payments_proof`；两笔同时提交时先锁住截图再查，审查 d70f746 B44-15）。表上的约束：有 `confirmed` ⇔ 已确认或已撤销，平台记的收款不会是待确认 | 全账本（`checkFeePayBooks`）+ 数据库约束 |
| W66 | **商家余额转去充服务费：两边相等，而且只有这一条路**（brian 2026-12-24 定：平台券补贴是商家的余额，不能自动抵服务费；原来的“月结款自动抵服务费”取消）。每条 `fee` 提现在服务费账恰好一张 `fee_offset`（键记在提现的 `fee_key` 上），金额 = 提现金额，备注不空；撤销了的恰好再有一张 `fee_offset_revoke` 指着它、金额相等，没撤销的没有；没有不属于任何提现的 `fee_offset` / `fee_offset_revoke`（所以服务费账上不会有系统自己抵出来的数）；每个商户每种币种 `fee_offset` 账户的余额 = 没撤销的 `fee` 提现金额之和（商家余额那边的 `mb_fee` 由 W71 保证是同一个数） | 全账本（`checkMerchantBalances`，在 `checkFeePayBooks` 里）+ 数据库约束 |
| W67 | **平台自己动商户的服务费账，每一笔都有原因、有人、有记录**：`fee_waive`、`fee_adjust`、`fee_refund` 的凭证备注不空、操作人是管理员，平台操作记录里恰好一条（`fee.waive`、`fee.adjust`、`fee.refund`，指向这张凭证、同一个管理员）。上限在记之前拦：减免 ≤ 现在欠的，少收 ≤ 那张订单现在的服务费（不挂订单的 ≤ 以前不挂订单补收的），退预存 ≤ min(预存的, 收到的)，撤销付款时 `fee_received` 要够（所以五个账户都不会越过 0，W63） | 全账本（`checkFeePayBooks`）+ 记账前（`TestBalanceSampleFeeChanges`） |
| W68 | **平台服务费账只追加**：凭证和明细不能改、不能删（和钱包一样的触发器、哈希链 W18）；`fee_charge`、`fee_return`、`fee_adjust` 只能动 `fee_due`、`fee_charged`，`fee_pay`、`fee_pay_revoke`、`fee_refund` 只能动 `fee_due`、`fee_received`，`fee_offset`、`fee_offset_revoke`、`fee_waive` 只能动 `fee_due` 和各自的账户，钱包的凭证动不了服务费的五个账户（规则表）；商家余额一样：`mb_` 开头的凭证只能动 `mb_balance` 和各自的账户，`fee_` 和钱包的凭证动不了商家余额的四个账户；`order_fees` 的金额自己要对得上（`fee = charged − returned + adjusted`，没记的各项是 0，没有费率的不能有金额）；费率表 `fee_rates` 只追加（只许在开始前标取消）；账本的时区 `wallet_books` 写下就不能改。记错了只能加新凭证更正 | 数据库拦（`TestBalanceSamplePlatformFee`） |
| W69 | **谁被停用跟着服务费账走**（平台服务费第三批；PRICING_CHECK.md 的 FW12–FW14）：① 停用着的账（`fee_book_states.locked_at` 不空）欠的一定 > 0：付清了当场恢复，不会留着；② 欠的 ≥ 上限（`fee_limit_of`）的账一定停用着，除非上限刚变低（平台调低了，或者商户单独放宽的那个到期了，审查 d70f746 B44-1）、还在 3 天宽限里，或者单独的上限刚到期不到 2 小时（等 `fee_watch` 那一轮）；③ 最早一笔没付清的服务费拖过 `overdue_days` + 1 天（误确认的付款撤销、充服务费撤销以后重新欠的，天数照原来那几笔服务费算，不从撤销那天重新数；撤销的当场就看，审查 d70f746 B44-6、M3-2）、欠的 > `small_amount` 的账一定停用着（多给的一天也是等 `fee_watch`）；④ 停用的商户在停用 1 分钟以后没有新订单（最近 2 天的；平台临时放行的时段除外。1 分钟留给停用那一刻正好在提交的订单）。停用、恢复、放行都不记凭证，所以 W63–W68 照旧 | 全账本（`checkFeeLocks`）+ `TestPlatformFeeLockChecks`。**停用以前提交的付款只算部分付款**（FW14 的“确认的金额 ≥ 提交那一刻欠的”只给停用以后才提交的；看付款的提交时间 `fee_payments.created_at` 和 `locked_at`；审查 d70f746 B44-12，样例 B-S88）：记账不变，只是不恢复 |
| W70 | **商家余额账加起来 = 0，并且和订单对得上**（docs/PLATFORM_FEE_DESIGN.md 第 13.6、13.7 节）：每个商户每种币种，`mb_balance` + `mb_coupon` + `mb_back` + `mb_paid` + `mb_fee` + `mb_tg` = 0，也就是 余额 = 入账的 − 退款收回的 − 打款的 − 转去充服务费的 − 转去充推广金的（`mb_tg` 是推广金第一批加的，W77）；`mb_balance` ≥ −`mb_back`（余额小于 0 只能是退款收回造成的，W72），`mb_coupon` ≤ 0，后四个 ≥ 0。**每张已完成、不是外卖平台单、用了平台券的订单恰好一张 `mb_coupon` 凭证**（键 `mb_coupon:o订单id`），金额 = 订单的 `platform_subsidy` = 订单上记的 `subsidy_booked`；没完成的、没用平台券的、外卖平台单没有。每个商户每种币种，`mb_coupon` 账户记的 = 这些订单的 `subsidy_booked` 之和 + 以前整张入账的月结单金额之和。以前整张入账的月结单（`booked_at` 不空）恰好一张 `mb_coupon` 凭证（键 `mb_coupon:月结单id`）、记整张的金额；它后面的订单带着 `subsidy_statement_id`，没有自己的凭证，标记只能指向自己门店、同一种币种、整张入了账的月结单；没入账的月结单没有凭证。没有既不属于订单、也不属于月结单的 `mb_coupon`。月结单的金额自己对不对是金额那边的事（PRICING_CHECK.md 的 P8、S12） | 逐单（`checkOrderSubsidy`，每一步 `checked` 都查）+ 全账本（`checkMerchantBalances`） |
| W71 | **从商家余额拿钱，每一笔都是管理员做的、对得上凭证、留得下记录**：每条提现（`merchant_withdrawals`）恰好一张自己种类的凭证（`mb_payout` / `mb_to_fee` / `mb_to_tg`，键 `种类:提现id`），记在对应的账户上、金额相等；撤销了的恰好再有一张反向凭证指着原来那张，没撤销的没有；管理员记的提现操作人是管理员、平台操作记录里有一行 `mb.withdrawn`，打款有付款日期和转账单号，转去充服务费、转去充推广金的两条备注都不空；撤销有原因（`revoke_note` 不空）、撤销凭证的操作人是管理员、备注不空，有一行 `mb.revoked`；同一个商户同一种币种，一个转账单号只能记一笔没撤销的打款（`MB_REF_USED`，审查 d70f746 B45-7；数据库唯一索引 `merchant_withdrawals_ref_once` 也拦，全账本也查，审查 R13 B45-6）；打款日期最晚是马尼拉的今天；转去充推广金只能是商户用得上的币种；没有不属于任何提现的 `mb_payout`、`mb_to_fee`、`mb_to_tg` 和它们的撤销凭证。**拿不出比余额多的钱**：每张 `mb_payout`、`mb_to_fee`、`mb_to_tg` 记完以后，商家余额不小于 0（账本每行记着记完后的余额 `balance_after`）；余额不大于 0 时 `MB_SHORT`。老库带过来的提现（`carried`）没有操作人和操作记录，别的一样要对上 | 全账本（`checkMerchantBalances`）+ 数据库约束 |
| W72 | **订单完成以后退款，平台券不再补的部分从商家余额收回，一笔退款恰好一次**（docs/PLATFORM_FEE_DESIGN.md 第 13.8 节，brian 2026-12-24 定）：每张用了平台券的订单，`order_subsidy_returns` 的行按退款先后连成一条只减不增的链：第一行从订单的 `platform_subsidy` 开始，每行从上一行的“之后”开始，“之后” < “之前”，最后一行的“之后”就是平台券现在还补的（PRICING_CHECK.md 的 BT1；商品全部退完的订单必须是 0）；行里的退款是这张订单自己的；没用平台券的订单、外卖平台单没有行。补贴在余额里的订单（已入账），每一行恰好一张 `mb_coupon_back` 凭证（键 `mb_coupon_back:退款id`），`mb_balance` 减的 = `mb_back` 加的 = 这一行的“之前 − 之后”，行上记着记账时间；补贴还没进余额的订单（没完成），行先等着、没有凭证，订单入账时紧跟着记。每个商户每种币种，`mb_back` 账户记的 = 已记账的行加起来。没有不属于任何行的 `mb_coupon_back`。余额因此小于 0 时不拦（W70 的下限是 −`mb_back`），但也不和服务费互抵（W66） | 逐单（`checkOrderSubsidy`，每一步 `checked` 都查）+ 全账本（`checkMerchantBalances`） |
| W73 | **推广金账加起来 = 0，永远不欠**（docs/MALL_ADS_DESIGN.md 第 9 节，brian 2026-12-25 定“单独推广金”）：每个商户每种币种，`tg_balance` + `tg_paid` + `tg_from_mb` + `tg_spent` + `tg_out` = 0，也就是 推广金 = 转账充进来的 + 商家余额转来的 − 点击费 − 退回的；`tg_balance` ≥ 0，而且不只是现在：账本里推广金的每一行记完后的余额（`balance_after`）都 ≥ 0（先充后用）；`tg_paid`、`tg_from_mb` ≤ 0，`tg_spent`、`tg_out` ≥ 0 | 全账本（`checkTgBooks`）+ 数据库约束（账户种类、只能在商户账本） |
| W74 | **点击费和点击记录对得上**（docs/MALL_ADS_DESIGN.md 第 9.4 节，推广金第二批）：每次收费、没退回的点击，在它那个小时过完一个小时以后一定记在一张 `tg_charge` 上（一个小时可以不止一张：键 `:2`、`:3` 是晚到的）；每张 `tg_charge` 的金额 = 挂在它上面的点击之和，这些点击都是这个商户、这种币种、凭证键里那个小时的；退回了的点击：记账以后退的恰好一张 `tg_click_back`（键 `tg_click_back:点击id`）、金额 = 点击价，记账以前退的没有；没有不属于任何点击的 `tg_click_back`；每个商户每种币种 `tg_spent` = 记了账的收费点击之和 − 退回的；`tg_balance` ≥ 还没记账的收费点击之和（可用不为负） | 全账本（`checkTgClicks`）+ 数据库约束（收费才有凭证和退回、退回要原因） |
| W75 | **一个计划一天收的不超过每日预算，每次不超过出价、不低于底价**（PRICING_CHECK.md 的 TG26、TG40 在账上的那一半）：每个计划每天（门店时区）`tg_day_spend` 记的收了多少、几次 = 那天收费点击的价格之和、个数；每次收费的点击记着当时的预算和“之前已收”，“之前已收” = 同一个计划同一天在它前面的收费点击之和，之前已收 + 这次 ≤ 当时的预算；价格 ≤ 出价、≥ 底价 | 全账本（`checkTgClicks`）+ 数据库约束（价格、预算三条在表上也拦） |
| W76 | **推广金充值到账才记、一笔只记一次，一张截图只用一次**（同服务费付款的 W65）：每笔平台确认了的充值（`tg_topups.status` = confirmed 或 revoked）恰好一张 `tg_pay`（键 `tg_pay:充值id`），金额 = 确认的金额，平台操作记录里有一行 `tg.topup_confirmed`（平台自己记的是 `tg.receipt`）；撤销了的恰好再有一张 `tg_pay_revoke` 指着那张、金额相等，有一行 `tg.topup_revoked`；提交着、驳回、撤回的没有凭证。截图是这个商户自己传的，两笔充值不能用同一张，充值和服务费付款（`fee_payments.proof_file`）也不能用同一张；**只算等着看的、确认了的、确认后撤销的**，本人撤回或平台驳回的不算，截图能再用（brian 2026-12-28 定，审查 R13 B50d-2）。每个商户每种币种 `tg_paid` 账户记的 = 没撤销的充值确认金额之和 | 全账本（`checkTgBooks`）+ 数据库约束（一张截图一笔充值的唯一索引；提交时锁住截图那一行再查两边） |
| W77 | **商家余额转推广金：两边相等，只有管理员手动这一条路；推广金和别的账之间没有别的路**（同 W66）：每条 `kind` = `tg` 的提现在推广金账恰好一张 `tg_from_mb`（键 `tg_from_mb:提现id`），金额 = 提现金额 = 商家余额那边 `mb_to_tg` 的金额（W71）；撤销了的恰好再有一张 `tg_from_mb_revoke` 指着它、金额相等，没撤销的没有；没有不属于任何提现的 `tg_from_mb` / `tg_from_mb_revoke`；每个商户每种币种 `tg_from_mb` 账户的余额 = −(没撤销的 `tg` 提现之和) = −`mb_tg`。**没有任何凭证同时动推广金的账户和别的账户**（服务费的、商家余额的、顾客的）：转一笔是两本账各一张凭证 | 全账本（`checkTgBooks`） |
| W78 | **只追加、按规则表；平台动推广金的每一笔都有人、有原因、有记录**：规则表里 `tg_` 凭证只能动推广金的五个账户，`mb_to_tg`、`mb_to_tg_revoke` 只能动 `mb_balance`、`mb_tg`；推广金的每张凭证操作人是管理员（整点的点击费 `tg_charge` 是系统），平台退回点击的 `tg_click_back` 有原因、有一行 `tg.click_back`，撤销的凭证备注不空、`reverses` 指着原来那张；每笔退回了的（`tg_refunds.status` = paid 或 revoked）恰好一张 `tg_refund`（键 `tg_refund:退回id`），金额 = 退回的金额，有付款日期和转账单号、一行 `tg.refund_paid`；撤销了的恰好再有一张 `tg_refund_revoke` 指着它、金额相等，有一行 `tg.refund_revoked`；申请着、驳回、撤回的没有凭证；没有不属于任何充值或退回的 `tg_pay`、`tg_refund` 和它们的撤销凭证；`tg_out` 账户记的 = 没撤销的退回之和 | 全账本（`checkTgBooks`）+ 数据库约束（一个商户一种币种只有一笔等着的退回） |
| W79 | **过完的月份存下来的服务费 = 账本从第一笔加起来的**（docs/RECOMPUTE_DESIGN.md CF9）：每本服务费账（`fee_due`）存到哪个月记在 `fee_months_closed`，那个月和以前的每个月，按凭证种类和订单来源（只有 `fee_charge` 分来源），笔数和金额和账本现算的一样，不多一行也不少一行。每晚验算（`stored_check`：昨天新存的，加三十分之一的账本，30 天一遍）；对不上的记进 `stored_faults`、发告警，这本账的月账单**当场改回从第一笔现算**，存的数等平台管理员看过、点“按现算的重算”才重写。欠多少、停用、付款都不看存的这份，只看账户余额 |
| W80 | **个人推广金加起来 = 0，永远不欠**（docs/LISTING_ADS_DESIGN.md 第 8.2 节）：每个人每种币种，`tgc_balance` + `tgc_paid` + `tgc_spent` + `tgc_out` = 0；`tgc_balance` ≥ 0，而且账本里它的每一行记完后的余额都 ≥ 0；`tgc_paid` ≤ 0，`tgc_spent`、`tgc_out` ≥ 0；这四种账户只挂在顾客身上，不属于门店和商户 | 全账本（`checkTgcBooks`）+ 数据库约束（账户种类、只能挂顾客、`tgc_balance` 不小于 0） |
| W81 | **推一推的点击费和点击记录对得上**（同 W74，docs/LISTING_ADS_DESIGN.md 第 8.2 节）：每次收费、没退回的推一推点击（`tgc_clicks`），在它那个小时过完一个小时以后一定记在一张 `tgc_charge` 上；每张 `tgc_charge` 是一个人、一种币种、一个 UTC 小时（它的键，晚到的加 `:2`、`:3`），金额 = 挂在它上面的点击加起来，挂的都是这个人这个小时的收费点击；记了账以后退回的点击恰好一张 `tgc_click_back`（键 `tgc_click_back:点击id`），金额 = 那次点击的价钱，没记账就退回的没有；没有不属于任何点击的 `tgc_click_back`；每个人每种币种 `tgc_spent` = 记了账的点击 − 退回的，没记账的收费点击加起来不超过 `tgc_balance` | 全账本（`checkTgcClicks`） |
| W82 | **推一推一天收的不超过每天最多，一共不超过每天最多 × 天数，每次不超过出价、不低于底价**（同 W75；PRICING_CHECK.md 的 TG89 在账上的那一半）：每个推一推每天（条目所在地时区）`tgc_day_spend` 记的金额和次数 = 那天它的收费点击加起来；每次收费点击：价钱 ≤ 推广码里的出价、≥ 底价，那天它之前收的（`spent_before`）= 那天在它前面的收费点击加起来、加上它不超过当时的每天最多（`budget`），整个推一推它之前收的（`total_before`）= 在它前面的收费点击加起来、加上它不超过当时的一共最多（`total` = 每天最多 × 天数）；点击记的人、条目、币种都是它那个推一推的 | 全账本（`checkTgcClicks`）+ 数据库约束（`tgc_clicks_price`） |
| W83 | **个人推广金充值到账才记、一笔只记一次，一张截图只用一次，退回只回付款的账户**（同 W76、W78）：每笔确认了的充值（confirmed 或 revoked）恰好一张 `tgc_pay`（键 `tgc_pay:充值id`），金额 = 确认的金额，有一行 `tgc.topup_confirmed`；撤销了的恰好再有一张 `tgc_pay_revoke` 指着它、金额相等，有一行 `tgc.topup_revoked`；提交着、驳回、撤回的没有凭证。截图是这个人自己传的；它不能是服务费付款、商家推广金充值、另一笔个人推广金充值的那一张，**图片内容也不能一样**（sha256）；撤回、驳回了的不算（同 W76）。每笔退回了的（paid 或 revoked）恰好一张 `tgc_refund`，金额 = 退回的金额，有一行 `tgc.refund_paid`；撤销了的恰好再有一张 `tgc_refund_revoke` 指着它，有一行 `tgc.refund_revoked`；每笔退回记的充值和末四位 = 申请那一刻这个人最近一次确认、没撤销的那笔充值的；等着的、转了的退回，指着的充值不能在那之前已经撤销；**已注销的账号，推广金 = 等着退回的**（审查 R13 B50d-3、B50d-5；撤销充值时不管撤的是哪一笔都重算，审查 1184f67 B50a…-2）。没有不属于任何充值或退回的这几种凭证；每个人每种币种 `tgc_paid` = −(没撤销的确认金额之和)，`tgc_out` = 没撤销的退回之和 | 全账本（`checkTgcBooks`）+ 数据库约束（一张截图一笔充值；一个人一种币种只有一笔等着的退回；状态和金额、谁、什么时候一起填） |
| W84 | **个人推广金和任何别的账之间没有凭证；只追加、按规则表；平台动它的每一笔都有人、有原因**：规则表里 `tgc_` 凭证只能动这四个账户；动到个人推广金的每张凭证只动一个人的这几个账户，不动商家推广金、商家余额、服务费、店铺余额、储值、次卡，凭证不属于门店和商户；平台记的（确认、撤销、退回和它的撤销）操作人是管理员，撤销的备注不空、`reverses` 指着原来那张；`tgc_click_back` 有原因；`tgc_charge` 是系统记的 | 全账本（`checkTgcBooks`）+ 数据库约束（规则表、凭证不属于门店） |
| W85 | **别人只能付被请付的那张单，付的正好是申请上的金额**（让 TA 帮忙付款，docs/PAY_FOR_ME_DESIGN.md DF6、DF7）：外卖、自取单上，顾客本人发起的 `spend`、`stored_spend`，操作的人不是下单的人（`orders.customer_id`）时，这张单必须有一张他付好的申请（`pay_asks.paid_by` 是他、`paid_how = 'credit'`），他扣的合计 = 申请上付的金额（`paid_amount`），一分不差。W57（只动自己的账户）、W58（一张单一位付款的顾客）照旧成立 | 逐单（`checkOrdersPayer`） |
| W86 | **朋友付好的单，只动付款的人的钱**（DF9、DF12）：`orders.payer_customer_id` 不空的单，除他以外任何一位顾客的退款余额、储值本金、赠送，在这张单的全部凭证上加起来 = 0：下单的人先用过的已经退回，以后退回来的钱没有一分进别人的账户 | 逐单（`checkOrdersPayer`） |

逐单的规则每个 `checked` 都验；全账本的由 `CheckWallet` 查（测试最后、`make pricing-check-db`、线上每小时/每天）。

次卡（服务第三批，docs/BOOKING_DESIGN.md 第 11 节、PRICING_CHECK.md BK6、BK7）和储值一样是**付款方式**：订单金额、活动、税不动，`orders.pack_paid` 记次卡付了多少，不算进 `credit_paid`。凭证用固定幂等键（`pack_buy:卡号`、`pack_use:抵扣号`、`pack_return:抵扣号`、`pack_cashout:卡号`）；卖卡确认收款、退卡这两个按钮带 `Idempotency-Key`（W20）。退卡的请求带上店员屏幕上看到的应退金额（`expect`）：服务端按提交的原因现算，和屏幕上的不一样就回 `PACK_QUOTE_CHANGED`，不退（审查 5b80f72 F03-4，样例 B-S52）。卖卡和储值一样按国家开关，一位顾客在一家店的储值和次卡**合起来**不超过国家上限（充值和卖卡都按合计查，`STORED_CAP`），新店期不能卖，超过门店设的金额（默认 5,000.00）要经理；国家后来关了次卡，已经卖出的卡照样能用。

课包扣次（服务第四批，docs/SERVICE_DESIGN.md 第 5.11 节、PRICING_CHECK.md G9）：门店在“预约设置”里打开“迟取消和缺课扣课包”（默认关）后，顾客在开课前 `class_late_min`（默认 240 分钟）以内自己取消名额（或店员替顾客取消时选“顾客要求”）记“迟取消”，开课 15 分钟后还没签到的记“缺课”，各从这位顾客能付这节课的卡里扣一次：先到期的卡先扣（和结账给的卡一样，`packChoices` 的顺序），卡被冻结、没有卡就不扣。扣次没有订单，是一张 `pack_forfeit` 凭证（固定幂等键 `pack_forfeit:扣次号`），扣次记录 `pack_forfeits` 记卡、名额、本金、原因；一个名额同时只有一次没退回的扣次（数据库唯一索引）。店里撤销缺课时整次退回（`pack_unforfeit:扣次号`）；卡已经退了的不能再撤销这次扣次（`PACK_REFUNDED`，退卡时扣次已经按“用过”算了）。店里取消整节课、顾客按时取消，都不扣。

---

## 4. 手算样例

数字全部手算（另用计算器复核），**不许照着程序输出抄**。真库测试见各样例括号里的测试名。

### 已有的样例（不重复抄）

- **W-S1、W-S2、W-S3**：退款余额付的单按菜退款，现金那份 = ⌊退款 × 现金实付 ÷ 应付⌋，零头落在余额那份。见 PRICING_CHECK.md 第 4 节。
- **SV-S1 到 SV-S7**：储值消费拆本金/赠送、退款四份拆分、退储值金额、订单变小按比例退回。见 PRICING_CHECK.md 第 4 节。

下面是记账的样例：每一步每个账户该是多少。测试门店去掉了税、服务费、包装费，所以订单应付就是菜价：鸡 169.00 × 2 = 338.00，茶 69.00，水 30.00。

### B-S7 没付清的单退款：余额那份原样回余额（`TestBalanceSampleUnderpaidRefund`，规则 W5a）

（这一个样例用普通测试门店，有税、服务费、包装费和配送费。）外卖一杯茶应付 161.34：店铺余额付 50.00（`spend`：退款余额 −50.00，`store_sales` +50.00），还要收 111.34，骑手只收到 100.00。实收 150.00。

- 全部退回 150.00：现金那份 ⌊15000 × 10000 ÷ 15000⌋ = **100.00**（系统外退给顾客，不记账本），余额那份 **50.00**
- 凭证 `refund`：退款余额 **+50.00**，`store_sales` **−50.00**（x = s = 50.00，现金那份没有存进余额，`store_refund` 不动）
- 之后顾客余额 = 50.00，和下单前一样；门店 `store_sales` 这张单净额 0；W7、W16 成立
- 改之前（按应付 161.34 拆）：现金 ⌊15000 × 11134 ÷ 16134⌋ = 103.51，比骑手收到的 100.00 还多 3.51，余额只回 46.49

### B-S11 预付单加菜，差额用余额付（`TestBalanceSamplePrepaidAddonFromBalance`，规则 W4、W9，codex 第二次审查 H3、N1；也是 PRICING_CHECK.md 的 S23）

（这一个样例用普通测试门店，同 S16。）顾客充 1,000.00 送 200.00（现金）：本金 +1,000.00、赠送 +200.00；`store_topup` −1,000.00、`store_bonus` −200.00。没有新凭证种类，只用 `stored_spend` 和 `stored_return`。

| 单 | 凭证 | 本金 | 赠送 | `store_stored_sales` |
|---|---|---|---|---|
| A 外卖预付 161.34，加水差 35.28，用余额 | `stored_spend` 35.28：赠送 ⌊3528 × 20000 ÷ 120000⌋ = 5.88，本金 29.40 | 970.60 | 194.12 | 35.28 |
| B 同 A | `stored_spend` 35.28（⌊3528 × 19412 ÷ 116472⌋ = 5.88） | 941.20 | 188.24 | 70.56 |
| B 退掉水 | `stored_return` 35.28：按这张单用掉的比例，本金 ⌊3528 × 2940 ÷ 3528⌋ = 29.40，赠送 5.88 | 970.60 | 194.12 | 35.28 |
| C 自取预付 92.34，加水差 35.28，用余额 | `stored_spend` 35.28 | 941.20 | 188.24 | 70.56 |
| D 骑手门口收了 20.00 | 不发验证码（`CREDIT_AT_DOOR`），不记账 | 941.20 | 188.24 | 70.56 |
| E 老代码留成未付的 A | `stored_spend` 35.28（⌊3528 × 18824 ÷ 112944⌋ = 5.88） | 911.80 | 182.36 | 105.84 |
| F 老代码扣了整单 127.62 | `stored_spend` 127.62：赠送 ⌊12762 × 18236 ÷ 109416⌋ = 21.27，本金 106.35 | 805.45 | 161.09 | 233.46 |
| F 取餐时退回多扣的 92.34 | `stored_return` 92.34：本金 ⌊9234 × 10635 ÷ 12762⌋ = 76.95，赠送 15.39 | 882.40 | 176.48 | 141.12 |

- 最后：顾客 882.40 + 176.48 = **1,058.88** = 1,200.00 − 141.12；门店 −1,000.00 − 200.00 + 141.12 = **−1,058.88**（W15）
- 每张单记的本金、赠送 = 账本上这张单扣掉的（W11）：A、C、E、F 都是 29.40 + 5.88，B、D 都是 0
- 改之前：A 会扣 196.62（本金 163.85、赠送 32.77），B 退了水不退余额

### B-S12 预付单加菜用余额付，然后取消（`TestBalanceSamplePrepaidCancelledBalanceBack`，PRICING_CHECK.md 规则 P6、样例 S28，codex 第二次审查 N3）

（普通测试门店，同 S16。）顾客充 1,000.00 送 200.00。没有新凭证种类：多收的钱退给顾客记在 `order_overpaid_refunds`，不动余额账本。

| 步骤 | 凭证 | 本金 | 赠送 | `store_stored_sales` | 还要按原方式退 |
|---|---|---|---|---|---|
| 自取茶 GCash 预付 92.34，加水到 127.62，差 35.28 用余额 | `stored_spend` 35.28：赠送 ⌊3528 × 20000 ÷ 120000⌋ = 5.88，本金 29.40 | 970.60 | 194.12 | 35.28 | 0（92.34 + 35.28 − 127.62） |
| 取消 | `stored_return` 35.28：本金 ⌊3528 × 2940 ÷ 3528⌋ = 29.40，赠送 5.88 | 1,000.00 | 200.00 | 0 | 92.34 + 0 − 0 = **92.34** |
| 店员按 GCash 退 92.34 | 不记账 | 1,000.00 | 200.00 | 0 | 0 |

- 余额那份取消时自己回到顾客手里，多收只算预付的 92.34，不是 127.62；当天对账营业额 0，储值行 0，多收 92.34、已退 92.34
- 门店：`store_topup` −1,000.00、`store_bonus` −200.00，`store_stored_sales` 0（W15）

### B-S1 退储值，顾客原因：钱去了哪（`TestBalanceSampleCashout/customer`）

1. 充 1,000.00 送 200.00（这一档送两张 50.00 券）：本金 +1,000.00、赠送 +200.00；`store_topup` −1,000.00、`store_bonus` −200.00。
2. 两份鸡 338.00，用掉一张 50.00 券，应付 288.00，全部用储值：赠送 ⌊28800 × 20000 ÷ 120000⌋ = ⌊4800⌋ = **48.00**，本金 288.00 − 48.00 = **240.00**；`store_stored_sales` **+288.00**。剩本金 **760.00**、赠送 **152.00**。
3. 顾客原因退储值：退钱 = max(0, 760.00 − 48.00) = **712.00**，扣回 760.00 − 712.00 = **48.00**，作废赠送 **152.00**。凭证：本金 −760.00、赠送 −152.00、`store_cashout` +712.00、`store_clawback` +48.00、`store_bonus_void` +152.00，相加 −912.00 + 912.00 = 0。
4. 之后顾客两个账户都是 0；门店那边：−1,000.00 − 200.00 + 288.00 + 712.00 + 48.00 + 152.00 = **0**（W15）。

### B-S2 退储值，门店原因（`TestBalanceSampleCashout/store`）

前两步同 B-S1。门店原因退全部剩余本金：退钱 **760.00**，扣回 **0**，作废赠送 **152.00**。门店那边：−1,000.00 − 200.00 + 288.00 + 760.00 + 152.00 = **0**。

（M2 修之前，退储值只记“本金 −、`store_topup` +”，看不出退了多少钱、扣回多少；现在三个去向各有账户。）

### B-S3 退款时余额那份冲回消费，不算新钱（`TestBalanceSampleRefundShare`）

| 步骤 | 计算 | 退款余额 | `store_refund` | `store_sales` |
|---|---|---|---|---|
| A 单 338.00 付现金，退一份鸡 169.00 存进余额 | 全部是现金那份 | 169.00 | −169.00 | 0 |
| B 单 茶 + 水 = 99.00，全部用余额 | spend 99.00 | 70.00 | −169.00 | 99.00 |
| 退 B 单的茶 69.00（选退钱） | B 单全是余额付的：现金那份 ⌊6900 × 0 ÷ 9900⌋ = 0，余额那份 69.00 回余额，冲回消费 | 139.00 | −169.00 | 30.00 |
| C 单 338.00 = 余额 139.00 + 现金 199.00 | spend 139.00 | 0 | −169.00 | 169.00 |
| 退 C 单一份鸡 169.00，顾客同意全部存余额 | 现金那份 ⌊16900 × 19900 ÷ 33800⌋ = ⌊9950⌋ = **99.50**，余额那份 **69.50** | 169.00 | −268.50 | 99.50 |

最后：门店那边 −268.50 + 99.50 = −169.00 = 顾客手里 169.00 的负数（W15）。`store_refund` 268.50 = 169.00 + 99.50，正好是两次退款里真正的现金存进来的部分（W16）。修之前第三步会记 `store_refund` −69.00，把顾客自己的余额绕一圈当成新钱。

### B-S8 只有储值的顾客，代客下单凭验证码用余额（`TestBalanceSampleStoredValueByCode`）

顾客只有储值：本金 1,000.00、赠送 200.00，没有退款余额。店员代客下单自取两份鸡（微辣），不用券，应付 **338.00**。

- 发验证码时显示可用余额 = 1,000.00 + 200.00 = **1,200.00**（和下单扣款同一个算法：退款余额 + 本金 + 赠送，不含冻结的账户）。改之前只查退款余额，这位顾客得到“没有余额”
- 验证后扣款（规则 W9）：赠送 ⌊33800 × 20000 ÷ 120000⌋ = ⌊5633.33⌋ = **56.33**，本金 338.00 − 56.33 = **281.67**，柜台不用再收钱
- 之后本金 1,000.00 − 281.67 = **718.33**，赠送 200.00 − 56.33 = **143.67**
- 账户冻结时不发码（`CREDIT_NONE`）

### B-S4 日终试算（`TestBalanceSampleTrialBalance`）

B-S1 的第 1、2 步发生在同一天，当天关账后：

| 账户 | 期初 | 收 | 付 | 期末 |
|---|---|---|---|---|
| 本金 | 0 | 1,000.00 | 240.00 | 760.00 |
| 赠送 | 0 | 200.00 | 48.00 | 152.00 |
| `store_topup` | 0 | 0 | 1,000.00 | −1,000.00 |
| `store_bonus` | 0 | 0 | 200.00 | −200.00 |
| `store_stored_sales` | 0 | 288.00 | 0 | 288.00 |
| 合计 | | | | 760 + 152 − 1,000 − 200 + 288 = **0** |

“收”= 当天正数明细之和，“付”= 负数明细绝对值之和（W19）。

### B-S5 平台调整（`TestPlatformWalletBooks`）

调 +500.00 余额（幂等键重试一次，仍是 500.00），+30.00 奖励金，−600.00 余额被拒（不够，`WALLET_SHORT`），−200.00 余额：平台余额 **300.00**、奖励金 **30.00**，`platform_issued` 这一位顾客那部分 = −330.00；流水两行 −200.00、+500.00。

### B-S6 幂等（`TestCashoutBooksWhereItWent`、`TestPlatformWalletBooks`）

同一个 `Idempotency-Key` 提交两次退储值：只有 1 张退储值单、1 张凭证，第二次返回的金额和第一次一模一样。

---

### B-S9 班次报表只读账本（`TestBalanceSampleShiftReport`，docs/SHIFT_DESIGN.md 第 6 节）

班次报表不记账、不加凭证种类（交班点钞也一样，只是 `cash_counts` 里的一条记录，`TestShiftStaffAndCount` 最后 `walletClean`）：储值那一块就是对账页的查询，按班次的时间取数。两个班都从 00:00 排起（班次日 = 自然日）的店，不含税价、税 12%、服务费 5%、包装费 10.00：

- 充 1,000.00 现金，送 200.00 和两张 50.00 的券；另一位顾客充 300.00 现金送 30.00，随后撤销（现金退回）
- 第一位顾客自取一杯茶和一瓶水，用了一张券：99.00 − 50.00 = 49.00；服务费 2.45；包装费 10.00；税 (49.00 + 10.00 + 2.45) × 12% = 7.374 → 7.37；应付 **68.82**，全部用储值付，本金和赠送 5:1：本金 **57.35**、赠送 **11.47**
- 班次报表全天：储值充值 2 笔 **1,300.00**（送 230.00），撤销 300.00；收款只有“储值” **68.82** 一行；钱箱应有 = 1,300.00 − 300.00 = **1,000.00**
- 这些数和对账页同一天一分不差；各班相加 = 全天；`CheckWallet` 全过（报表没有动账本）

### B-S10 新店期不能卖储值（`TestBalanceSampleNewStoreStored`，docs/MERCHANT_SIGNUP_DESIGN.md 第 8.2 节）

新店期的限制只是功能开关，不加凭证种类、不改记账。自助注册的新店（菲律宾，储值已开通、已同意储值条款）：

- 新店期：建“充 500 送 50”活动、顾客自己充 500.00、店员给会员充 500.00，三处都拒（`NEW_STORE_LIMIT`）；`topups` 0 行、验证码 0 条，这家店的账户全部是 **0**
- 平台点“看过没问题”后：建同一个活动，顾客选“充 500.00 送 50.00”档，店员按现金确认：店铺“储值收款” **−500.00**、店铺“赠送金” **−50.00**；顾客在这家店的储值本金 **500.00**、赠送 **50.00**
- 最后 `walletClean` 全过

### B-S13 配送失败后结束订单：余额、储值、券都退回（`TestBalanceSampleFailedDeliveryGivesBack`，规则 W4，2026-12-01 审查 J1）

储值门店（“充 1000 送 200”档，送两张 50.00 无门槛券），去掉税、服务费、包装费，配送费 69.00。

| 步骤 | 店铺“退款转存” | 店铺“储值收款” | 店铺“赠送金” | 店铺“余额消费” | 店铺“储值消费” | 顾客退款余额 | 顾客本金 | 顾客赠送 |
|---|---|---|---|---|---|---|---|---|
| 自取鸡一份，取走后按菜退 169.00 全部存进余额 | −169.00 | 0 | 0 | 0 | 0 | 169.00 | 0 | 0 |
| 充 1,000.00 送 200.00 | −169.00 | −1,000.00 | −200.00 | 0 | 0 | 169.00 | 1,000.00 | 200.00 |
| 外卖鸡两份：338.00 − 券 50.00 + 配送费 69.00 = **357.00**，全部用余额付：先退款余额 169.00，再储值 188.00（赠送 ⌊18,800 × 20,000 ÷ 120,000⌋ = ⌊3,133.33⌋ = **31.33**，本金 **156.67**） | −169.00 | −1,000.00 | −200.00 | 169.00 | 188.00 | 0 | **843.33** | **168.67** |
| 骑手送不到，店员“结束订单”：`return` 169.00、`stored_return` 156.67 + 31.33 | −169.00 | −1,000.00 | −200.00 | **0** | **0** | **169.00** | **1,000.00** | **200.00** |

- 结束后订单用余额付的、本金、赠送都是 **0**，那张 50.00 券回到“未使用”
- 改之前：`CloseFailed` 只把订单改成取消，余额那 357.00 留在订单上，顾客的钱没了（W4 会报“取消的单仍用余额付了 357.00”）；券也不退
- 最后 `walletClean` 全过。注意：线上如果有改之前就这样结束的单，每小时检查会报 W4，要告诉 brian 再决定怎么补（只能加新凭证）

### B-S14 退进余额又改成现金，仍算进当天的额度（`TestBalanceSampleRevokedStillCounts`，2026-12-01 brian 定，审查 D3）

含税门店，店主把“每人每天退进余额”的额度设成 **30.00**（单笔超过 1,000.00 才要经理）。一位店员（不是店主）：

- 第一单自取鸡，取走后退 20.00 进余额，顾客又要现金，改成现金：顾客余额 **0**，当天已退进余额按 **20.00** 算
- 第二单同样退 20.00 进余额：20.00 + 20.00 = 40.00 > 30.00，拒（`CREDIT_DAILY_LIMIT`），要店主批；店主批了以后进账，顾客余额 **20.00**
- “下单后马上退进余额”的提醒：两单各显示 **20.00**（第一单改成现金了也照样显示）
- 改之前：改成现金后当天已退算成 0，第二笔 20.00 不用店主批就进了；第一单的提醒也不见了
- 最后 `walletClean` 全过

### B-S15 冻结了的门店不能卖储值（`TestBalanceSampleFrozenStoreTakesNoTopup`，2026-12-01 审查 J5）

储值门店，去掉税、服务费、包装费。三位顾客：甲在柜台等着确认“充 1000 送 200”；乙从没在这家店有过账户；丙充过“首充 300 送 30”又全部退了（门店原因，退 300.00，作废赠送 30.00），账户还在但是 0。

- 平台冻结这家门店：有钱的账户 **0** 个（三位都没有钱），但门店打上了冻结标记
- 确认甲那笔、乙开始充值、丙再充值：三处都拒（`CREDIT_FROZEN`）
- 冻结期间账本不动：店铺“储值收款” **−300.00**、“赠送金” **−30.00**、“退储值” **300.00**、“作废赠送” **30.00**（都是丙那一来一回）
- 解冻后确认甲那笔：甲本金 **1,000.00**、赠送 **200.00**
- 改之前：只冻结有钱的账户，乙、丙这样没钱的顾客照样能在关了的店充值
- 最后 `walletClean` 全过

### B-S16 次卡卖、用、退卡（`TestPricingSampleS46_SessionCard`，规则 W21–W24；PRICING_CHECK.md 样例 S46，也是 docs/BOOKING_DESIGN.md 的 BK-S3）

理发店，含税 12%。次卡“剪发 10 次”售价 **2,500.00**，单次原价 300.00（剪发的基础价）。顾客念验证码，店员收现金确认。

- 卖卡：`pack_buy`，顾客次卡本金 **+2,500.00**，`store_pack_in` **−2,500.00**；钱箱多 2,500.00（对账“次卡收的现金”）
- 第 1 次：剪发指定 Ken（总监）450.00，次卡抵基础价 300.00：`pack_use` 本金 **−250.00**（2,500.00 ÷ 10）、`store_pack_discount` **−50.00**、`store_pack_sales` **+300.00**；现金收 150.00，订单应付仍是 450.00
- 第 2–4 次：不指定剪发 300.00，全部次卡付（付款方式记“店铺余额” `credit`，PRICING_CHECK.md P5），每次同上
- 4 次以后：本金 2,500.00 − 4 × 250.00 = **1,500.00**，剩 6 次；`store_pack_sales` **1,200.00**，`store_pack_discount` **−200.00**。当天对账：卖卡 1 张 2,500.00，次卡付了 4 单 1,200.00（本金 1,000.00 + 优惠 200.00），营业额 = 现金 150.00 + 次卡 1,200.00 = **1,350.00**
- 退卡（店员点了要经理授权，`STORED_NEEDS_APPROVAL`；店主退）：
  - 顾客原因：退 2,500.00 − 4 × 300.00 = **1,300.00**，扣回已享的优惠 4 × 50.00 = **200.00**。`pack_cashout`：本金 −1,500.00，`store_pack_cashout` +1,300.00，`store_pack_clawback` +200.00
  - 门店原因：退剩余本金 **1,500.00**，扣回 0
  - 对账：退卡退的钱记在当天，钱箱少这么多
- 同一个幂等键再点一次退卡不重复记；退了的卡不能再付（`PACK_USED_UP`）
- 账本相加：顾客 0；门店 −2,500.00 + 1,200.00 − 200.00 + 1,300.00 + 200.00 = **0**（门店原因 −2,500.00 + 1,200.00 − 200.00 + 1,500.00 = **0**）。最后 `walletClean` 全过

### B-S17 除不尽的次卡（`TestPricingSampleS47_CardShares`，规则 W23；PRICING_CHECK.md 样例 S47）

次卡“烫发 3 次”售价 1,000.00，烫发 400.00（基础价，次卡每次抵 400.00）。

- 第 1 次：本金 1,000.00 ÷ 3 = 333.333… 向上 → **333.34**，优惠 **66.66**
- 第 2 次：666.66 ÷ 2 = **333.33**，优惠 **66.67**
- 第 3 次：扣完剩下的 **333.33**，优惠 **66.67**
- 本金合计 1,000.00、优惠合计 200.00；卡“用完”，剩余本金 0、0 次。门店：`store_pack_in` −1,000.00，`store_pack_sales` +1,200.00，`store_pack_discount` −200.00，相加 0

### B-S18 次卡付的行退款，次数退回卡上（`TestPricingSampleS48_RefundCardLine`，规则 W5、W6、W22；PRICING_CHECK.md 规则 BK7、样例 S48）

同 B-S16 的卡（新卖一张）。剪发指定 Ken 450.00 + 头皮护理 280.00 = **730.00**（含税 78.21）；次卡抵剪发的基础价 300.00（本金 250.00 + 优惠 50.00），现金 **430.00**。

- 退剪发：`pack_return`：本金 **+250.00**、`store_pack_discount` **+50.00**、`store_pack_sales` **−300.00**，卡回到 2,500.00、10 次；退现金 450.00 − 300.00 = **150.00**；退款记录 `amount` 150.00、`pack_part` 300.00
- 退头皮护理：现金 **280.00**。一共退现金 430.00 = 收到的现金
- 门店账本回到只卖了卡：`store_pack_in` −2,500.00，其他次卡账户都是 0；卡再用一次照样 250.00 + 50.00

### B-S19 次卡的门槛（`TestBalanceSamplePackLimits`，规则 W20–W24）

同 B-S16 的理发店，国家上限设 **3,000.00**（储值和次卡合起来），冷静期 **7 天**，门店把“卖卡超过多少要经理”设成 **2,000.00**。

- 新店期（自助开店、平台还没看过）不能卖卡（`NEW_STORE_LIMIT`）；国家没开次卡不能卖（`PACKS_OFF`）
- 甲买“剪发 10 次” 2,500.00：持有 **2,500.00**
- 甲再买“剪发 4 次” 1,000.00：2,500.00 + 1,000.00 = 3,500.00 > 3,000.00，拒（`STORED_CAP`）；甲充值“充 500 送 50”：2,500.00 + 500.00 + 50.00 = 3,050.00 > 3,000.00，也拒
- 甲买“头皮护理 2 次” 400.00：2,900.00 ≤ 3,000.00，卖出
- 收银员给乙卖“剪发 10 次” 2,500.00 > 2,000.00，要经理（`STORED_NEEDS_APPROVAL`），店主授权后卖出
- 冷静期内：甲的剪发卡用过一次（250.00 + 50.00），不能按冷静期全退（`PACK_NOT_COOLING`）；头皮护理卡没用过，全退 **400.00**、扣回 0
- 平台冻结这家店：丙买卡确认时拒（`CREDIT_FROZEN`），乙的卡付不了（`CREDIT_FROZEN`）；解冻后乙的卡付一次剪发
- 国家关了次卡：甲已经买的卡照样能付一次剪发
- 账本：卖卡 2,500.00 + 400.00 + 2,500.00 = `store_pack_in` **−5,400.00**；三次抵扣 `store_pack_sales` **+900.00**（本金 750.00 + 优惠 150.00）、`store_pack_discount` **−150.00**；退卡 `store_pack_cashout` **+400.00**。顾客的卡：甲 2,500.00 − 2 × 250.00 = 2,000.00，乙 2,500.00 − 250.00 = 2,250.00，合计 **4,250.00** = 5,400.00 − 750.00 − 400.00，和门店那边相加 0。最后 `walletClean` 全过

### B-S20 课程迟取消、缺课扣课包，撤销缺课退回（`TestBalanceSampleClassForfeit`，规则 W23–W25；PRICING_CHECK.md 规则 G9）

瑜伽馆（含税 12%），流瑜伽团课 450.00，门店打开“扣课包”，迟取消线 4 小时。课包“瑜伽 3 次”售价 **1,000.00**（单次 450.00）。

- 卖卡：`pack_buy`，次卡本金 **+1,000.00**，`store_pack_in` **−1,000.00**
- 开课前 3 小时顾客自己取消（< 4 小时，迟取消）：`pack_forfeit` 本金 **−333.34**（1,000.00 ÷ 3 = 333.333… 向上），`store_pack_forfeit` **+333.34**；卡剩 666.66、2 次。另约一节、按时取消，再约一节、店里取消整节课：都不扣
- 开课 30 分钟了没签到，“没来的都记缺课”：`pack_forfeit` 本金 **−333.33**（666.66 ÷ 2），`store_pack_forfeit` 累计 **666.67**；卡剩 333.33、1 次
- 顾客其实来了，店里撤销缺课：`pack_unforfeit` 本金 **+333.33**，`store_pack_forfeit` 回到 **333.34**；卡回到 666.66、2 次
- 签到后“课包结账”：`pack_use` 本金 **−333.33**（666.66 ÷ 2）、`store_pack_discount` **−116.67**、`store_pack_sales` **+450.00**；订单应付 450.00 全由课包付，还要收 0；卡剩 333.33、1 次。当天对账：扣次 2 次 666.67、退回 1 次 333.33
- 顾客原因退卡：已用 = 上过的一节 450.00 + 没退回的扣次本金 333.34 = **783.34**；退 1,000.00 − 783.34 = **216.66**；剩余本金 333.33，扣回 333.33 − 216.66 = **116.67**。`pack_cashout`：本金 −333.33，`store_pack_cashout` **+216.66**，`store_pack_clawback` **+116.67**
- 门店账本：`store_pack_in` −1,000.00 + `store_pack_forfeit` 333.34 + `store_pack_sales` 450.00 + `store_pack_discount` −116.67 + `store_pack_cashout` 216.66 + `store_pack_clawback` 116.67 = **0**，顾客次卡本金 0。最后 `walletClean` 全过

### B-S21 集运单用储值付，发出前取消，换线路再付（`TestBalanceSampleParcelStored`，规则 W4、W11、W15；PRICING_CHECK.md 第 2.2f 节 JY 规则，docs/PARCEL_DESIGN.md 第 10.4 节）

鹏程集运（同 PRICING_CHECK.md S54 的门店，不设税）。顾客充 1,000.00 送 200.00：本金 +1,000.00、赠送 +200.00；`store_topup` −1,000.00、`store_bonus` −200.00。**没有新凭证种类**：集运单付款和普通订单一样只用 `stored_spend`、`stored_return`。

| 步骤 | 凭证 | 本金 | 赠送 | `store_stored_sales` |
|---|---|---|---|---|
| 空运普货一箱 1,500 g：300.00 + 120.00 = 420.00，拍照 20.00，报价 440.00，全用余额 | `stored_spend` 440.00：赠送 ⌊44000 × 20000 ÷ 120000⌋ = 73.33，本金 366.67 | 633.33 | 126.67 | 440.00 |
| 发出前门店取消 | `stored_return` 440.00：本金 ⌊44000 × 36667 ÷ 44000⌋ = 366.67，赠送 73.33；包裹回到在库，没有别的要退 | 1,000.00 | 200.00 | 0 |
| 同一个包裹改海运普货：最低 3,000 g × 95.00 = 285.00，拍照 20.00，报价 305.00，全用余额 | `stored_spend` 305.00：赠送 ⌊30500 × 20000 ÷ 120000⌋ = 50.83，本金 254.17 | 745.83 | 149.17 | 305.00 |
| 出批次、到自提点、凭取件码取走 | 不记账；付款方式记“店铺余额” | 745.83 | 149.17 | 305.00 |

- 最后：顾客 745.83 + 149.17 = **895.00** = 1,200.00 − 305.00；门店 −1,000.00 − 200.00 + 305.00 = **−895.00**（W15）
- 每张单记的本金、赠送 = 账本上这张单扣掉的（W11）：取消的那张 0，海运那张 254.17 + 50.83

### B-S22 丢件理赔赔进余额，退运费进余额，用掉一部分，再把一部分改成现金（`TestBalanceSampleParcelClaim`，规则 W15、W26、W27；PRICING_CHECK.md 规则 JY12、样例 S58，docs/PARCEL_DESIGN.md 第 10.4、18 节）

鹏程集运（同 S54 的门店：空运普货首重 1 kg ₱300.00、续重每 500 g ₱120.00；海运普货最低 3 kg、到 10 kg ₱95.00/kg；¥1 = ₱7.5；空运普货的赔付倍数 3）。顾客在这家店原来没有余额。

| 步骤 | 凭证 | 顾客退款余额 | `store_claim` | `store_refund` | `store_sales` |
|---|---|---|---|---|---|
| 包裹 1,500 g、申报 ¥200.00，不保价；一箱 20 × 20 × 20 cm：体积重 ⌈8,000 × 1000 ÷ 6000⌉ = 1,334 g，取大 1,500 g，运费 300.00 + 1 × 120.00 = **420.00**，在店里付现金；出库后丢了 | 不记账 | 0 | 0 | 0 | 0 |
| 顾客申请“整票丢失”：没保价，建议 = 420.00 × 3 = 1,260.00，申报 ¥200.00 × 7.5 = 1,500.00 不封顶，**1,260.00**；店主按建议赔进余额 | `claim_credit` 1,260.00 | 1,260.00 | −1,260.00 | 0 | 0 |
| 店里把这票的运费行按商品退款 420.00，顾客同意退进余额（付的是现金，现金那份全部进余额） | `refund` 420.00 | 1,680.00 | −1,260.00 | −420.00 | 0 |
| 另一个包裹 2,000 g 走海运普货：取大 2,000 g，不到最低 3,000 g，3,000 × 95.00 ÷ 1000 = **285.00**，全用余额付 | `spend` 285.00 | 1,395.00 | −1,260.00 | −420.00 | 285.00 |
| 顾客要现金：赔付里的 500.00 改成现金，店里从钱箱付 | `claim_revoke` 500.00 | **895.00** | **−760.00** | −420.00 | 285.00 |
| 再改 800.00：只剩 1,260.00 − 500.00 = 760.00 能改，拒绝 `REVOKE_TOO_MUCH` | 不记账 | 895.00 | −760.00 | −420.00 | 285.00 |

- 门店 −760.00 − 420.00 + 285.00 = **−895.00** = −顾客的 895.00（W15）；`store_claim` −760.00 = −(1,260.00 − 500.00)（W27）；一张 `claim_credit`、一张 `claim_revoke`，和赔付单、改现金记录对得上（W26）
- 当天对账“赔付支出”：1 笔，赔进余额 1,260.00，线下 0，余额改现金 500.00；钱箱应有的现金少 **500.00**（`claims_out`）；退款 420.00 全进了余额，不出钱箱。最后 `walletClean` 全过

### B-S23 集运单用充值送的券和储值，转账没收到全部退回，再付（`TestBalanceSampleParcelTransferRefused`，规则 W4、W11、W15；PRICING_CHECK.md 样例 S60，docs/PARCEL_DESIGN.md 第 21 节）

鹏程集运（同 B-S21 的门店，卖商品又做集运；集运活动“满 1,200 减 50”）。**没有新凭证种类**：付款用 `stored_spend`，退回用现有的 `stored_return`。

| 步骤 | 凭证 | 本金 | 赠送 | `store_topup` | `store_bonus` | `store_stored_sales` |
|---|---|---|---|---|---|---|
| 充 1,000.00 送 200.00（送两张 50.00 无门槛券，给商品订单和集运单） | `topup` | 1,000.00 | 200.00 | −1,000.00 | −200.00 | 0 |
| S54 那一箱报价 1,490.00 − 活动 50.00 = 1,440.00；用一张券 50.00，应付 1,390.00；余额全用 | `stored_spend` 1,200.00：赠送 ⌊120,000 × 20,000 ÷ 120,000⌋ = 200.00，本金 1,000.00 | 0 | 0 | −1,000.00 | −200.00 | 1,200.00 |
| 剩下 190.00 转账；店员点“没收到” | `stored_return` 1,200.00：本金 1,000.00、赠送 200.00 | **1,000.00** | **200.00** | −1,000.00 | −200.00 | **0** |
| 顾客重新付：同一张券、余额全用、190.00 转账，店员确认收到 | `stored_spend` 1,200.00：赠送 200.00，本金 1,000.00 | 0 | 0 | −1,000.00 | −200.00 | 1,200.00 |

- 点“没收到”后：这张单用余额付的、本金、赠送都是 **0**（W4、W11），应付回到 **1,440.00**，那张券回到“未使用”，活动的名额放回（用过 0 次）；改之前券和余额都留在这张没付的单上，顾客再付会被拒“已经付过”，店员的收款区也不显示
- 最后：顾客 0；门店 −1,000.00 − 200.00 + 1,200.00 = **0**（W15）；另一张 50.00 券还在顾客手里。最后 `walletClean` 全过

### B-S24 小林借钱、报销冲借款、交回现金（`TestBalanceSampleStaffAdvance`，规则 W15、W28–W31；PRICING_CHECK.md 规则 P7；docs/STAFF_REQUEST_DESIGN.md 第 16.4 节 YG-S1 去掉罚款和月结，那两样在后面的批次）

店主设“每人最多同时欠 2,500.00”。小林借 2,000.00，店主批（经理批不了）；经理从钱箱付。

| 步骤 | 凭证 | 小林 `staff_due` | `store_staff_cash` | `store_staff_cost` |
|---|---|---|---|---|
| 借钱付出（同一个 `Idempotency-Key` 点两次只记一次；再付 0.01 拒“超过要付的”） | `staff_advance` 2,000.00 | −2,000.00 | +2,000.00 | 0 |
| 再借 600.00：欠的 2,000.00 + 600.00 = 2,600.00 > 2,500.00，拒（`ADVANCE_CAP`） | — | −2,000.00 | +2,000.00 | 0 |
| 报销 230.00 + 120.00（照片没传齐不能批），经理批 | `staff_expense` 350.00 | **−1,650.00** | +2,000.00 | −350.00 |
| 交回 1,700.00 拒（他只欠 1,650.00）；交回 850.00 现金 | `staff_receive` 850.00 | **−800.00** | **+1,150.00** | −350.00 |

- 报销单“待付”0（冲借款，不用付现金），“最多可付”350.00；往来账：小林欠 800.00，店里一共被欠 800.00
- 门店 1,150.00 − 350.00 = **800.00** = −小林（W15）；当天对账：付给员工 2,000.00、员工交回 850.00，钱箱应有少 **1,150.00**
- 小林自己的往来：三笔，最新一笔交回后余额 −800.00，最早一笔是借钱单号；最后 `walletClean` 全过

### B-S25 阿成报销三张收据、超金额线店主再批、没收到撤销、改转账（`TestBalanceSampleStaffClaim`，规则 W28–W32）

报销金额线默认 1,000.00。阿成报销 800.00 + 450.00 + 300.00 = 1,550.00；300.00 那张和小林早先一张同金额、同日期、同店（店名大小写不同）、同照片，单子上标“可能重复”。

| 步骤 | 凭证 | 阿成 `staff_due` | `store_staff_cash` | `store_staff_bank` | `store_staff_cost` |
|---|---|---|---|---|---|
| 经理驳回 300.00 那张（要写原因）、批 1,250.00：超 1,000.00，转给店主，**不记账** | — | 0 | 0 | 0 | 0 |
| 店主批 | `staff_expense` 1,250.00 | +1,250.00 | 0 | 0 | −1,250.00 |
| 经理从钱箱付 1,250.00 | `staff_pay` 1,250.00 | 0 | +1,250.00 | 0 | −1,250.00 |
| 阿成点“没收到”，经理撤销（阿成自己撤不了；撤两次只记一次） | `staff_reverse` 1,250.00 | +1,250.00 | **0** | 0 | −1,250.00 |
| 转账付 1,250.00，阿成点“收到了” | `staff_pay` 1,250.00 | **0** | 0 | **+1,250.00** | **−1,250.00** |

- 门店 0 + 1,250.00 − 1,250.00 = 0 = −阿成；小林那张 300.00 还在等批，不记账
- 当天对账“员工往来”：2 笔，钱箱付出 1,250.00、撤销回到钱箱 1,250.00、转账付出 1,250.00；钱箱应有不变（付给员工净额 0）

### B-S26 欠着钱也付现金、批了没付的借钱撤销（`TestBalanceSampleStaffClaimPaidAnyway`，规则 W28–W32）

| 步骤 | 凭证 | 小林 `staff_due` | `store_staff_bank` | `store_staff_cash` | `store_staff_cost` |
|---|---|---|---|---|---|
| 借 1,000.00，店主自己掏钱付 | `staff_advance` 1,000.00 | −1,000.00 | +1,000.00 | 0 | 0 |
| 报销 200.00 批准（待付 0，最多可付 200.00） | `staff_expense` 200.00 | −800.00 | +1,000.00 | 0 | −200.00 |
| 不挂单子付 200.00：拒（店里不欠他） | — | −800.00 | | | |
| 按报销单从钱箱付 200.00（批的人选“付现金”） | `staff_pay` 200.00 | **−1,000.00** | +1,000.00 | **+200.00** | −200.00 |
| 再借 500.00 店主批了没付，撤销：没有凭证；已付过的那张借钱单撤销被拒 | — | −1,000.00 | | | |

- 门店 1,000.00 + 200.00 − 200.00 = **1,000.00** = −小林

### B-S27 采购先给钱、多退少补（`TestBalanceSamplePurchaseAdvance`，规则 W28–W32；docs/STAFF_REQUEST_DESIGN.md 第 16.4 节 YG-S3）

采购金额线和报销一样默认 1,000.00，超出预算 10% 以内不用再批（1,500.00 的线是 1,650.00）。阿成要买鸡蛋和油，预算 1,500.00、“店里先给钱”：经理批了转给店主（超 1,000.00），店主批。

| 步骤 | 凭证 | 阿成 | 小林 | `store_staff_cash` | `store_staff_cost` |
|---|---|---|---|---|---|
| 先给 1,500.01 拒；钱箱付阿成 1,500.00（付过钱就不能撤销采购） | `staff_advance` 1,500.00 | −1,500.00 | 0 | +1,500.00 | 0 |
| 阿成交收据 700.00 + 480.00 = 1,180.00（没传照片不能交），线以内直接结清 | `staff_expense` 1,180.00 | **−320.00** | 0 | +1,500.00 | −1,180.00 |
| 阿成交回 320.00 现金 | `staff_receive` 320.00 | **0** | 0 | +1,180.00 | −1,180.00 |
| 小林买冻虾，预算 1,500.00，店主批，钱箱付 1,500.00 | `staff_advance` 1,500.00 | 0 | −1,500.00 | +2,680.00 | −1,180.00 |
| 小林交收据 1,620.00（超 8%，没超 10%），直接结清；待付 120.00，进“待付款” | `staff_expense` 1,620.00 | 0 | **+120.00** | +2,680.00 | −2,800.00 |
| 补给小林 120.01 拒；钱箱补 120.00 | `staff_pay` 120.00 | 0 | **0** | **+2,800.00** | **−2,800.00** |

- 门店 2,800.00 − 2,800.00 = 0 = −(阿成 + 小林)；当天钱箱：付给员工 3,120.00、员工交回 320.00，应有少 **2,800.00** = 两人实际花的

### B-S28 超预算等批的人看、店里直接付供应商（`TestBalanceSamplePurchaseCheckAndSupplier`，规则 W28–W32；PRICING_CHECK.md P7）

小林买清洁剂，预算 500.00、“员工先垫”（线 550.00），经理批。没有先给的钱（按单子付拒“现在不能付”），不交收据结不了。

| 步骤 | 凭证 | 小林 `staff_due` | `store_staff_bank` | `store_staff_cost` |
|---|---|---|---|---|
| 交 450.00 + 150.00 = 600.00 > 550.00：等经理看，**不记账**，经理“待处理”里有它 | — | 0 | 0 | 0 |
| 经理退回（写原因），小林原样再交一次，又等经理看 | — | 0 | 0 | 0 |
| 小林自己看不了；经理驳回 150.00 那张（“不是这次要买的”），按 450.00 结清 | `staff_expense` 450.00 | **+450.00** | 0 | −450.00 |
| 转账付 450.00 | `staff_pay` 450.00 | **0** | **+450.00** | **−450.00** |

阿成要订外卖盒，预算 3,000.00、“店里直接付供应商”（线 3,300.00），店主批：按单子付给阿成拒；付给供应商钱箱 2,000.00（同一个 `Idempotency-Key` 两次只记一次）、转账 1,200.00；再付 200.00 拒（只剩 100.00）；转账那笔记错了撤销（撤两次只记一次），重新转账 1,300.00；再付 0.01 拒。阿成点“到了”结清：付给供应商一共 **3,300.00**，**不进账本**，阿成往来 0。另一张一次性手套的采购批了、什么都没动，撤销了。

- 门店 −450.00 + 450.00 = 0 = −小林；当天对账：付给供应商 3 笔，钱箱 2,000.00、转账 2,500.00（含撤销的 1,200.00），钱箱应有少 **2,000.00**

### B-S29 月结单从工资扣、撤销重结、随工资发（`TestBalanceSamplePayroll`，规则 W28、W33；docs/STAFF_REQUEST_DESIGN.md 第 16.4 节 YG-S1 去掉第四批的罚款）

小林借 2,000.00，约定每月从工资扣 1,000.00，店主批、钱箱付；报销 230.00 + 120.00 冲借款；交回 650.00 现金。阿成报销 300.00 批准（店里欠他）。

| 步骤 | 凭证 | 小林 | 阿成 | `store_staff_cash` | `store_staff_cost` | `store_staff_payroll` |
|---|---|---|---|---|---|---|
| 借钱、报销、交回以后 | | −1,000.00 | +300.00 | +1,350.00 | −650.00 | 0 |
| 本月月结单（经理看不了；下个月的还没有）：小林建议从工资扣 **1,000.00**，月底往来 −1,000.00；阿成建议扣 0、现在往来 +300.00 | — | | | | | |
| 扣 1,000.01 拒；店主记从工资扣 1,000.00（同一个键两次只记一次；再结一次拒“已结”） | `staff_payroll` 1,000.00 | **0** | +300.00 | +1,350.00 | −650.00 | −1,000.00 |
| 记错了，撤销（撤两次只记一次） | `staff_reverse` 1,000.00 | −1,000.00 | +300.00 | | | 0 |
| 重新结：从工资扣 600.00 | `staff_payroll` 600.00 | **−400.00** | +300.00 | | | −600.00 |
| 阿成：扣 1.00 拒（他不欠店里）、随工资发 300.01 拒；随工资发 300.00 | `staff_payroll` −300.00 | −400.00 | **0** | **+1,350.00** | **−650.00** | **−300.00** |

- 门店 1,350.00 − 650.00 − 300.00 = **400.00** = −(小林 −400.00 + 阿成 0)；月结单：已结 2 人，扣 600.00、随工资发 300.00；小林“我的往来”最新一笔是“工资里结”，备注月份

### B-S30 离职：欠着钱走、店里欠着他走（`TestBalanceSampleLeaving`，规则 W28、W34）

| 步骤 | 凭证 | 阿成 | 小林 | `store_staff_cash` | `store_staff_bank` | `store_staff_cost` |
|---|---|---|---|---|---|---|
| 阿成借 300.00，钱箱付；排班上今天和三天后各一个班 | `staff_advance` 300.00 | −300.00 | 0 | +300.00 | 0 | 0 |
| 阿成提离职，最后一天今天（单子上显示往来 −300.00、之后 1 个班；再提一张拒；经理批不了），店主批。当天不执行 | — | −300.00 | | | | |
| 第二天：阿成离开这家店（没有岗位），三天后的班空出来给同岗位，今天的班不动；离职单记“离职未结 −300.00”，推送给店主；往来账还列着他（已离职） | — | −300.00 | | | | |
| 他交回 300.00 现金（人不在店里了也能收） | `staff_receive` 300.00 | **0** | | **0** | | |
| 小林报销 200.00 批准；店主在员工页删小林：拒（`STAFF_UNSETTLED`）；点“记离职未结”再删：自动记一张执行了的离职单，未结 +200.00 | `staff_expense` 200.00 | 0 | +200.00 | 0 | 0 | −200.00 |
| 转账付给小林 200.00；再付 0.01 拒（人不在、往来是 0） | `staff_pay` 200.00 | 0 | **0** | 0 | **+200.00** | **−200.00** |

- 门店 0 + 200.00 − 200.00 = 0 = −(阿成 + 小林)

### B-S31 罚款：说明、复核减轻、交现金、撤销、退回（`TestBalanceSampleFine`，规则 W28、W29、W35、W36；docs/STAFF_REQUEST_DESIGN.md 第 8.3 节）

店主按店规“收钱当面点清”给阿成开罚款 500.00，交现金。门店在菲律宾，说明期 5 天。

| 步骤 | 凭证 | 阿成 `staff_due` | `store_staff_fine` | `store_staff_cash` |
|---|---|---|---|---|
| 发出：在说明期里（阿成收到推送，写着 500.00 和 5 天）；这时按这张罚款收他的钱拒（还没生效） | — | 0 | 0 | 0 |
| 阿成写说明，等复核；减轻成 500.00 拒（要比原来少）、减轻成 0 拒；减轻成 200.00（记下原来 500.00），生效 | `staff_fine` 200.00 | **−200.00** | +200.00 | 0 |
| 收 200.01 拒；收 200.00 现金挂这张罚款（同一个键两次只收一次）；再收 0.01 拒 | `staff_receive` 200.00 | **0** | +200.00 | −200.00 |
| 店主撤销（写原因；再撤一次拒：已经撤销了）；交了的钱不动 | `staff_reverse` 200.00 | **+200.00** | **0** | −200.00 |
| 钱箱退给阿成 200.00（普通付款，最多付到店里欠他的）；再付 0.01 拒 | `staff_pay` 200.00 | **0** | 0 | **0** |

- 每一步门店那边 = −阿成：200.00 + 0 = −(−200.00)；200.00 − 200.00 = 0；0 − 200.00 = −(+200.00)；0 + 0 = 0
- 当天钱箱：员工交回 200.00、付给员工 200.00（对账 P7），应有的现金不变

### B-S32 经理发的奖金和罚款要店主确认，月结单扣罚款、发奖金（`TestBalanceSampleBonusAndPayroll`，规则 W28、W33、W35、W36；第 8.3、8.4、7.6 节）

老王是经理，没有“员工往来”权限。

| 步骤 | 凭证 | 小林 | 阿成 | `store_staff_reward` | `store_staff_fine` | `store_staff_cash` | `store_staff_payroll` |
|---|---|---|---|---|---|---|---|
| 老王给小林发奖金 300.00 现金：等店主确认（店主收到推送，角标 +1），小林看不到、没有推送 | — | 0 | 0 | 0 | 0 | 0 | 0 |
| 店主确认，小林收到“奖金 300.00” | `staff_reward` 300.00 | +300.00 | 0 | −300.00 | 0 | 0 | 0 |
| 付 300.01 拒；钱箱付 300.00 挂这笔奖金 | `staff_pay` 300.00 | **0** | 0 | −300.00 | 0 | +300.00 | 0 |
| 老王给阿成开罚款 150.00 从工资扣；阿成写说明；老王维持：等店主确认；店主不同意（不写原因拒，写了原因）：撤销，阿成收到“已撤销” | — | 0 | 0 | −300.00 | 0 | +300.00 | 0 |
| 店主给阿成开罚款 120.00 从工资扣；阿成签收（没什么要说的），店主维持 | `staff_fine` 120.00 | 0 | **−120.00** | −300.00 | +120.00 | +300.00 | 0 |
| 店主给小林发奖金 80.00 随工资发 | `staff_reward` 80.00 | **+80.00** | −120.00 | **−380.00** | +120.00 | +300.00 | 0 |
| 本月月结单：阿成罚款 120.00，建议从工资扣 **120.00**；小林奖金 80.00，建议随工资发 **80.00**（现金发的 300.00 不在单上） | — | | | | | | |
| 结阿成：从工资扣 120.00 | `staff_payroll` 120.00 | +80.00 | **0** | −380.00 | +120.00 | +300.00 | −120.00 |
| 结小林：随工资发 80.00 | `staff_payroll` −80.00 | **0** | 0 | −380.00 | +120.00 | +300.00 | **−40.00** |

- 门店 −380.00 + 120.00 + 300.00 − 40.00 = **0** = −(小林 0 + 阿成 0)
- 被店主拒了的 150.00 罚款从头到尾没有凭证，也不在月结单上

### B-S33 月结的乳业：收货、退回、更正、退回差价，菜市场的杂费（`TestBalanceSampleSupplierBooks`，规则 W37–W40；PRICING_CHECK.md 规则 KC12，docs/INVENTORY_DESIGN.md 第 20.3 节 KC-S8 的前三步，付款和折让在库存第三批下）

鲜奶 1 盒 = 1,000 ml，开始账面 0。供应商“马尼拉乳业”月结 30 天。

| 步骤 | 单子 | 凭证 | 欠乳业 `supplier_due` | 鲜奶账面 |
|---|---|---|---|---|
| 1 | RK 收 24 盒 × ₱95.00 = 24 × 9,500 = **2,280.00** | `supplier_bill` 2,280.00 | **2,280.00** | 24,000 ml、2,280.00 |
| 2 | TG 退 2 盒（坏了），认的金额默认最近一次付给乳业的 ₱95.00 × 2 = **190.00**；出库按平均成本 2,000 × 228,000 ÷ 24,000 = **190.00**，没有退回差价 | `supplier_return` 190.00 | 2,280.00 − 190.00 = **2,090.00** | 22,000 ml、2,090.00 |
| 3 | RK 收 24 盒 × ₱98.00 = **2,352.00** | `supplier_bill` 2,352.00 | 2,090.00 + 2,352.00 = **4,442.00** | 46,000 ml、4,442.00 |
| 4 | 第 3 步更正成 ₱97.50：24 × 9,750 = **2,340.00**；原单反冲 2,352.00，新单再记 | `supplier_reverse` 2,352.00 + `supplier_bill` 2,340.00 | 4,442.00 − 2,352.00 + 2,340.00 = **4,430.00** | 46,000 ml、4,442.00 − 2,352.00 + 2,340.00 = **4,430.00** |
| 5 | TG 退 1 盒，乳业只认 **90.00**；出库按平均成本 四舍五入(1,000 × 443,000 ÷ 46,000) = 四舍五入(9,630.43) = **96.30**，退回差价 90.00 − 96.30 = **−6.30**（店里多亏 6.30，第四批的成本报表里看） | `supplier_return` 90.00 | 4,430.00 − 90.00 = **4,340.00** | 45,000 ml、4,430.00 − 96.30 = **4,333.70** |
| 6 | “菜市场 / 零买”收大米 10 kg 600.00、进货杂费（三轮车）**20.00**；杂费不摊进单价：大米 10,000 g、600.00 | 菜市场 `supplier_bill` 620.00 | 乳业不变；菜市场 **620.00** | 不变 |

门店那一边：`store_purchase` = −2,280.00 + 190.00 − 2,352.00 + 2,352.00 − 2,340.00 + 90.00 − 620.00 = **−4,960.00** = −(4,340.00 + 620.00) ✓（W37）。乳业的账本从新到旧：退回 90.00、收货 2,340.00、更正冲回 2,352.00、收货 2,352.00、退回 190.00、收货 2,280.00，最后一行余额 4,340.00。还欠着钱的供应商不能停用（`SUPPLIER_OWED`）。

### B-S34 月结乳业对账、折让、付错撤销、转账付清、多付退回（`TestBalanceSampleSupplierPay`，规则 W37、W41–W43；docs/INVENTORY_DESIGN.md 第 20.3 节 KC-S8 的后两步，加上付错和多付）

鲜奶 1 盒 = 1,000 ml，乳业月结 30 天。

| 步骤 | 做了什么 | 凭证 | 欠乳业 `supplier_due` | `store_purchase` | 钱箱 `store_supplier_cash` | 钱箱以外 `store_supplier_bank` |
|---|---|---|---|---|---|---|
| 1 | RK 收 24 盒 × ₱95.00 = **2,280.00** | `supplier_bill` 2,280.00 | 2,280.00 | −2,280.00 | 0 | 0 |
| 2 | TG 退 2 盒，认 ₱95.00 × 2 = **190.00** | `supplier_return` 190.00 | 2,090.00 | −2,090.00 | 0 | 0 |
| 3 | RK 收 24 盒 × ₱98.00 = **2,352.00**。没付清的：第二张 2,352.00 全部，第一张 4,442.00 − 2,352.00 = **2,090.00**（欠款先算到最新的单上）；第一张 30 天后到期 | `supplier_bill` 2,352.00 | **4,442.00** | −4,442.00 | 0 | 0 |
| 4 | 折让 4,500.00 超过欠的，拒绝；对账单 4,442.00，乳业同意抹掉 **42.00** | `supplier_discount` 42.00 | 4,400.00 | −2,280.00 + 190.00 − 2,352.00 + 42.00 = **−4,400.00** | 0 | 0 |
| 5 | 勾第一张，从钱箱付了 **4,000.00**（付错了） | `supplier_pay` 4,000.00（cash） | 400.00 | −4,400.00 | **4,000.00** | 0 |
| 6 | 撤销第 5 步；再撤销一次不行 | `supplier_reverse` 4,000.00 | 4,400.00 | −4,400.00 | 0 | 0 |
| 7 | 两张都勾，转账付 **4,400.00**（GCash 0917）；同一个键再点一次还是这一笔 | `supplier_pay` 4,400.00（bank） | **0** | −4,400.00 | 0 | 4,400.00 |
| 8 | 又从钱箱多付了 **100.00**：欠 −100.00（乳业欠店里）；乳业转账退回 100.01 超过它欠的，拒绝；店主自付不能用来退钱；退回 **100.00** 转账；再退 1.00 拒绝 | `supplier_pay` 100.00（cash）+ `supplier_refund` 100.00（bank） | 0 | −4,400.00 | **100.00** | 4,400.00 − 100.00 = **4,300.00** |

门店：`store_purchase` −4,400.00 + 钱箱 100.00 + 钱箱以外 4,300.00 + 欠乳业 0 = **0** ✓。这个月的对账单（期初 0）：进货 2,280.00 + 2,352.00 = **4,632.00**，退回 **190.00**，折让 **42.00**，付 4,000.00 − 4,000.00 + 4,400.00 + 100.00 − 100.00 = **4,400.00**，期末 4,632.00 − 190.00 − 42.00 − 4,400.00 = **0**，9 行（两张收货、退回、折让、付、撤销、付、付、退钱）。8 天前的付款不能再撤销（`SUPPLIER_UNDO_LATE`）；工作台登录不能付（`FORBIDDEN`）。

另一个小样例（`TestStockReturnMoneyBackAll`）：现结的干货收 10 盒 × ₱95.00 = 950.00，收货时当场从钱箱付 950.00：欠 0、钱箱 950.00；退回 1 盒认 95.00 并“当场退钱”进钱箱，不写金额 = 认的金额：欠 −95.00 + 95.00 = 0，钱箱 950.00 − 95.00 = **855.00**，`store_purchase` −950.00 + 95.00 = **−855.00** ✓。

### B-S35 有员工往来不让换币种、按申请的币种付（`TestBalanceSampleStaffCurrencyHeld`，规则 W28、W29、W44；2026-12-11 codex 审查 H05）

门店在马尼拉（PHP）。以前的毛病：报销单按 PHP 批了、记在 `staff_due` PHP 上，店铺改到泰国以后付款按门店现在的 THB 记，结果 PHP +500.00 / THB −500.00 两边挂着，W28 也报不出来。现在：

| 步骤 | 凭证 | 阿成 PHP | 小林 | `store_staff_cost` | `store_staff_cash` PHP | `store_staff_bank` THB |
|---|---|---|---|---|---|---|
| 阿成报销 500.00 PHP，经理批 | `staff_expense` 500.00 PHP | **+500.00** | 0 | PHP −500.00 | 0 | 0 |
| 小林提了一张报销 120.00（还在等批） | — | +500.00 | 0 | | | |
| 店铺位置改到曼谷：拒 `STAFF_MONEY_OPEN`，门店还是 PHP | — | | | | | |
| 钱箱付阿成 500.00（PHP） | `staff_pay` 500.00 PHP | **0** | 0 | PHP −500.00 | **+500.00** | 0 |
| 再改：还是拒（小林那张在等批）；驳回小林那张，再改：门店变 THB | — | 0 | 0 | | | |
| 阿成报销 300.00（单子是 THB），经理批；转账付 300.00 | `staff_expense` 300.00 THB、`staff_pay` 300.00 THB | 0（THB 也 0） | 0 | THB −300.00 | +500.00 | **+300.00** |

- PHP：门店 −500.00 + 500.00 = 0 = −阿成；THB：−300.00 + 300.00 = 0 = −阿成
- 老代码留下的情况（测试里直接把门店币种改回 PHP）：小林一张批准了的 200.00 THB 报销，门店现在是 PHP。单子上“要付”显示 **THB 200.00**；钱箱付 200.00 记在 **THB** 上，小林 THB 0、PHP 上什么都没有；单子已付 200.00、还要付 0。W44 不报

### B-S36 罚款和奖金也不跨币种（`TestBalanceSampleFineCurrencyHeld`，规则 W28、W35、W36、W44；员工申请第四批下，接 B-S35）

门店在马尼拉（PHP）。店主按店规给阿成开罚款 200.00 交现金（发出，进说明期）；给小林写了一张奖金 100.00 现金的草稿（没发）。

| 步骤 | 凭证 | 阿成 PHP | 小林 THB | `store_staff_fine` PHP | `store_staff_cash` PHP | `store_staff_reward` THB | `store_staff_cash` THB |
|---|---|---|---|---|---|---|---|
| 店铺位置改到曼谷：拒 `STAFF_MONEY_OPEN`（罚款发出了还没生效），门店还是 PHP | — | 0 | — | 0 | 0 | — | — |
| 阿成签收，店主维持：生效 | `staff_fine` 200.00 PHP | **−200.00** | — | +200.00 | 0 | — | — |
| 再改：拒（阿成欠着、现金罚款没交） | — | −200.00 | — | +200.00 | 0 | — | — |
| 阿成交 200.00 现金 | `staff_receive` 200.00 PHP | **0** | — | +200.00 | −200.00 | — | — |
| 再改：通过，门店变 THB（草稿不拦） | — | 0 | — | +200.00 | −200.00 | — | — |
| 店主把草稿发出：店主发的奖金马上生效，币种按门店现在的 **THB** | `staff_reward` 100.00 THB | 0 | **+100.00** | +200.00 | −200.00 | −100.00 | 0 |
| 钱箱付 100.00 现金挂这笔奖金 | `staff_pay` 100.00 THB | 0 | **0** | +200.00 | −200.00 | −100.00 | +100.00 |

- PHP：门店 +200.00 − 200.00 = 0 = −阿成 0；THB：门店 −100.00 + 100.00 = 0 = −小林 0
- 老代码留下的情况（测试里直接把门店币种改回 PHP）：店主再给小林发奖金 50.00（THB，生效），门店现在是 PHP。付 50.00 挂这笔奖金记在 **THB** 上：小林 THB +50.00 → 0，PHP 上什么都没有；门店 THB `store_staff_reward` −150.00、`store_staff_cash` +150.00。W44 不报；把罚款的币种改成别的（付款记录还是 PHP），W44 报出来（`TestDisciplineMoneyCheckCatchesTampering`）

### B-S37 门店还有顾客的钱，不能关（`TestBalanceSampleChainCloseHeld`，规则 W45；连锁店第一批下①）

一个商户两家店，第一家卖储值“充 1,000.00 送 200.00”，一位顾客充了一档。

| 步骤 | 凭证 | 顾客 `stored_principal` | 顾客 `stored_bonus` | 关店检查“顾客余额” |
|---|---|---|---|---|
| 充 1,000.00 送 200.00 | `topup`（照旧） | +1,000.00 | +200.00 | 1,000.00 + 200.00 = **1,200.00** |
| 老板在总部点“关店”：拒 `CLOSE_BLOCKED` | — | +1,000.00 | +200.00 | 1,200.00 |

- 拒绝前后 `wallet_postings` 行数一样，门店没关；最后 `walletClean` 全账本无问题。

---

### B-S38 和老店的往来没结清，不能调店（`TestBalanceSampleChainMoveHeld`，规则 W28–W32、W46；连锁店第一批下②）

一个商户两家店。小林在第一家店自己垫钱买了 200.00 的东西，报销经理批了、还没付。老板在总部把小林“加到”第二家店并勾“从第一家店移走”。

| 步骤 | 凭证 | 小林 `staff_due`（第一家店） | `store_staff_cash`（第一家店） | `store_staff_cost`（第一家店） | 小林在哪 |
|---|---|---|---|---|---|
| 经理批报销 200.00 | `staff_expense` 200.00 | +200.00 | 0 | −200.00 | 第一家店 |
| 总部调店：拒 `STAFF_UNSETTLED` | — | +200.00 | 0 | −200.00 | 第一家店（第二家店也没加） |
| 店主从钱箱付 200.00 | `staff_pay` 200.00 | **0** | +200.00 | −200.00 | 第一家店 |
| 再调店：成功 | — | 0 | +200.00 | −200.00 | **第二家店**（打包岗位），第一家店没有了 |

- 第一家店 +200.00 − 200.00 = 0 = −小林；拒绝前后 `wallet_postings` 行数一样；调店本身不记凭证，第二家店没有小林的往来
- 每步 `staffChecked` 过（W34：小林离开第一家店时往来是 0，不需要“离职未结”记录）；最后 `walletClean` 全账本无问题。

### B-S39 全连锁通用：马卡蒂充、BGC 用、Ortigas 退（`TestBalanceSampleChainWallet`，规则 W9、W14、W47–W49；连锁店第五批上）

一个商户三家店（马卡蒂、BGC、Ortigas），都在菲律宾、PHP、不收税。老板先在总部把钱包改成“全连锁通用”（这时没人有钱：合并 0 位顾客、0.00），再定总部储值方案“充 1,000.00 送 100.00”（W52，第五批中①起全连锁通用只能按总部的方案充）。商品 W01 330.00。

| 步骤 | 办理门店 | 凭证 | 顾客 本金 | 顾客 赠送 | 全连锁钱包另一边 |
|---|---|---|---|---|---|
| 马卡蒂按总部方案充 1,000.00 送 100.00 | 马卡蒂 | `topup`（记在商户账本） | +1,000.00 | +100.00 | `store_topup` −1,000.00，`store_bonus` −100.00 |
| BGC 买 W01 330.00，全用储值：本金 330.00 × 1,000 ÷ 1,100 = **300.00**，赠送 **30.00**（W9） | BGC | `stored_spend` | 700.00 | 70.00 | `store_stored_sales` +330.00 |
| Ortigas 退储值，顾客原因（W14）：已用赠送 100.00 − 70.00 = 30.00；退 700.00 − 30.00 = **670.00**、扣回 **30.00**、作废 **70.00** | Ortigas | `stored_cashout` | **0** | **0** | `store_cashout` +670.00，`store_clawback` +30.00，`store_bonus_void` +70.00 |

- 全连锁钱包：−1,000.00 − 100.00 + 330.00 + 670.00 + 30.00 + 70.00 = **0** ✓（W48）
- 三张凭证的 `merchant_id` 都是这个商户、`branch_id` 分别是马卡蒂、BGC、Ortigas（W47）；三家店自己的账本一行都没有，顾客在三家店自己的账本里也没有余额
- 充值的现金进马卡蒂的钱箱，退的 670.00 从 Ortigas 的钱箱出（按凭证的门店进对账和交班点钞）；最后 `walletClean` 全账本无问题

### B-S40 合并钱包（`TestBalanceSampleChainMerge`，规则 W48、W51；连锁店第五批上）

同样三家店，“各店分开”时一位顾客：在马卡蒂现金买了 W01，退一件 50.00 退进余额；又在马卡蒂充 200.00 送 20.00，在 BGC 自定义充 100.00（BGC 不送）。

| 时点 | 马卡蒂自己账本 | BGC 自己账本 | 全连锁钱包 |
|---|---|---|---|
| 合并前，顾客 | 退款余额 50.00、本金 200.00、赠送 20.00 | 本金 100.00 | — |
| 合并前，另一边 | `store_refund` −50.00、`store_topup` −200.00、`store_bonus` −20.00 | `store_topup` −100.00 | — |
| 马卡蒂 `merge_out` / `merge_in` | 退款余额 −50.00、本金 −200.00、赠送 −20.00，`store_merge` **+270.00** | | 退款余额 +50.00、本金 +200.00、赠送 +20.00，`store_merge` **−270.00** |
| BGC `merge_out` / `merge_in` | | 本金 −100.00，`store_merge` **+100.00** | 本金 +100.00，`store_merge` **−100.00** |
| 合并后，顾客 | 0 | 0 | 退款余额 **50.00**、本金 **300.00**、赠送 **20.00** |
| 合并后，另一边 | −50.00 − 200.00 − 20.00 + 270.00 = **0** ✓ | −100.00 + 100.00 = **0** ✓ | `store_merge` −270.00 − 100.00 = **−370.00**；顾客 50.00 + 300.00 + 20.00 = 370.00 ✓ |

- 这次改动：合并 **1 位**顾客（他在两家店都有钱，只算一次）、合计 **370.00**；正好 4 张凭证（两对），Ortigas 没钱不记
- 同一个 `Idempotency-Key` 再点一次：返回同一条改动，凭证还是 4 张
- 最后 `walletClean`（W51 全查）无问题

### B-S41 送的不进欠款（`TestBalanceSampleStaffPaysOnTheSpot` 前半，规则 W37、W38；PRICING_CHECK.md KC12、KC16）

供应商 Dairy 月结 30 天。后台店主收货：珍珠 2 袋 × ₱120.00、白糖 1,000 g 金额写 ₱115.00、吸管 100 个勾“送的”。

| 行 | 手算 | 金额 |
|---|---|---|
| 珍珠 | 2 × 120.00 | 240.00 |
| 白糖 | 写的金额 | 115.00 |
| 吸管（送的） | 0 | **0.00** |
| 合计 | 240.00 + 115.00 + 0 | **355.00** |

凭证 `supplier_bill` 355.00：欠 Dairy `supplier_due` **+355.00**，`store_purchase` **−355.00**；吸管账面 100 个、0.00（送的不进欠款、不改最近进价）。

### B-S42 店员收货时从钱箱付现结的货款（`TestBalanceSampleStaffPaysOnTheSpot` 后半，规则 W41–W43、W53；PRICING_CHECK.md KC15）

同一家店开着早晚班。供应商“鸿发干货”现结。店主给店员阿明的上限 ₱2,000.00、给小王 ₱300.00，另一个店员没给上限。同样三行（合计 **355.00**），都在工作台登录。

| 步骤 | 结果 | 欠鸿发 | `store_supplier_cash` | `store_purchase` 变化 |
|---|---|---|---|---|
| 没给上限的店员付现金 355.00 | `FORBIDDEN` | 0 | 0 | 0 |
| 阿明付现金 355.00、没拍收据 | `PAY_PHOTO` | 0 | 0 | 0 |
| 阿明付转账 | `VALIDATION`（只能现金） | 0 | 0 | 0 |
| 阿明付现金 300.00 | `PAY_NOT_TOTAL`（total 355.00） | 0 | 0 | 0 |
| 阿明在月结的 Dairy 收货时付 | `VALIDATION`（只能现结的） | 0 | 0 | 0 |
| 小王付 355.00 | `PAY_OVER_LIMIT`（limit 300.00） | 0 | 0 | 0 |
| 阿明付现金 355.00、拍了收据；同一个键再点一次还是这一张 | `supplier_bill` 355.00 + `supplier_pay` 355.00（cash） | 355.00 − 355.00 = **0** | **355.00** | **−355.00** |

入库单“已付 355.00”；付款记录付款人是阿明、方式现金、1 张收据照片。当班对账：进货付款现金 **355.00**，钱箱“付供应商” **355.00**（KC15）。门店 −355.00 + 355.00 + 0 = 0 ✓；最后全账本无问题。

### B-S43 总部储值方案三家店一起卖，限制按全部门店算（`TestBalanceSampleHQStored`，规则 W47、W48、W52；连锁店第五批中①）

同样三家店，钱包先改成“全连锁通用”（没人有钱）。老板同意开通，总部定一个方案两档：X “充 1,000.00 送 100.00”，总名额 2、每人限 1 次；Y “充 500.00 送 30.00”，仅限首充。A、B、C 三位顾客之前都没充过。

| 步骤 | 办理门店 | 结果 | 顾客 本金 / 赠送 | 全连锁钱包另一边 |
|---|---|---|---|---|
| A 在马卡蒂充 X | 马卡蒂 | `topup`（商户账本） | A 1,000.00 / 100.00 | `store_topup` −1,000.00，`store_bonus` −100.00 |
| B 在 BGC 充 X | BGC | `topup`（商户账本） | B 1,000.00 / 100.00 | `store_topup` −1,000.00，`store_bonus` −100.00 |
| C 在 Ortigas 要 X | — | `STORED_TIER_CLOSED`，quota（2 个名额马卡蒂和 BGC 各用了 1 个） | — | — |
| A 在 BGC 要 Y | — | `STORED_TIER_CLOSED`，first_only（A 在马卡蒂充过） | — | — |
| A 在 Ortigas 要 X | — | `STORED_TIER_CLOSED`，per_customer（A 充过 1 次） | — | — |
| C 在 Ortigas 充 Y | Ortigas | `topup`（商户账本） | C 500.00 / 30.00 | `store_topup` −500.00，`store_bonus` −30.00 |

- 全连锁钱包另一边：`store_topup` −1,000.00 − 1,000.00 − 500.00 = **−2,500.00**，`store_bonus` −100.00 − 100.00 − 30.00 = **−230.00**；顾客手里 1,100.00 + 1,100.00 + 530.00 = **2,730.00** = 2,500.00 + 230.00 ✓（W48）
- 三张凭证都是这个商户的、分别写马卡蒂、BGC、Ortigas（W47），充值都按总部方案（W52）；三家店自己的账本一行都没有
- 总部“储值方案”页：这个方案已充 **3** 笔、实收 **2,500.00**、送出 **230.00**；各店卖出：马卡蒂 1 笔 1,000.00 / 100.00，BGC 1 笔 1,000.00 / 100.00，Ortigas 1 笔 500.00 / 30.00；最后 `walletClean` 无问题

### B-S44 店间往来：三家店收、用、退，扣回按用掉的赠送分（`TestBalanceSampleInterStore`，规则 W14、W50；连锁店第五批中②）

同样三家店，商品 W01 330.00。先各店分开：B 在马卡蒂现金买一份、退 50.00 进余额（马卡蒂自己的账本）；B 在 BGC 充 100.00（不送，BGC 自己的账本）。然后改成“全连锁通用”：合并搬进来马卡蒂的退款余额 50.00、BGC 的本金 100.00。总部储值方案：“充 300.00 送 100.00”，也可以 100.00 起自定金额不送。

| 步骤 | 办理门店 | 顾客 本金 / 赠送 | 这家店 |
|---|---|---|---|
| 合并：B 在马卡蒂的退款余额 50.00、在 BGC 的本金 100.00 | 马卡蒂、BGC | B 退款余额 50.00、本金 100.00 | 马卡蒂收进 50.00，BGC 收进 100.00 |
| A 在马卡蒂充 300.00 送 100.00 | 马卡蒂 | A 300.00 / 100.00 | 马卡蒂收进 300.00 |
| A 在 BGC 用余额买 330.00：赠送 ⌊33,000 × 10,000 ÷ 40,000⌋ = 82.50，本金 247.50（W9） | BGC | A 52.50 / 17.50 | BGC 用掉 247.50 |
| A 在 Ortigas 自定充 300.00 | Ortigas | A 352.50 / 17.50 | Ortigas 收进 300.00 |
| A 在 Ortigas 用余额买 330.00：赠送 ⌊33,000 × 1,750 ÷ 37,000⌋ = ⌊1,560.81⌋ = 15.60，本金 314.40 | Ortigas | A 38.10 / 1.90 | Ortigas 用掉 314.40 |
| B 在 Ortigas 现金买、退 80.00 进余额，店里再改成现金退（`revoke`） | Ortigas | B 退款余额 50.00 → 130.00 → 50.00 | Ortigas 收进 80.00、退出去 80.00 |
| B 在 BGC 用余额：退款余额 50.00 + 本金 100.00（剩下 180.00 现金） | BGC | B 0 | BGC 用掉 150.00 |

- 这时的报表：马卡蒂 收进 350.00、往来 **−350.00**；BGC 收进 100.00、用掉 397.50、往来 **+297.50**；Ortigas 收进 380.00、用掉 314.40、退出去 80.00、往来 **+14.40**；合计 −350.00 + 297.50 + 14.40 = **−38.10**，顾客手里 38.10（A 的本金，赠送不算）：−38.10 + 38.10 = 0 ✓（W50）
- A 在马卡蒂退储值（顾客原因）：送了 100.00、剩 1.90，用掉 98.10；退 max(0, 38.10 − 98.10) = **0**，扣下 **38.10**，作废赠送 1.90（W14）
- 扣下的 38.10 按用掉的赠送分：BGC ⌊3,810 × 8,250 ÷ 9,810⌋ = ⌊3,204.13⌋ = 32.04，Ortigas ⌊3,810 × 1,560 ÷ 9,810⌋ = ⌊605.87⌋ = 6.05，剩的 1 分给用得最多的 BGC：**32.05 + 6.05** = 38.10 ✓
- 之后的报表：马卡蒂 **−350.00**；BGC 397.50 + 32.05 − 100.00 = **+329.55**；Ortigas 314.40 + 80.00 + 6.05 − 380.00 = **+20.45**；合计 −350.00 + 329.55 + 20.45 = **0**，顾客手里 0 ✓；最后 `walletClean`（含 W50）无问题

### B-S45 店员申请退货：申请不记账，确认退回按那张入库单的单价认（`TestBalanceSampleReturnAsk`，规则 W37–W40；PRICING_CHECK.md KC4、KC12；库存填表第五批下）

鲜奶行月结，牛奶按“盒”（1,000 ml）进。阿明在工作台勾了“申请退货”；李经理是经理（默认有“确认店员的退货申请”，没有“进货和付款”，看不到成本）。

| 步骤 | 凭证 | 欠鲜奶行 | 牛奶账面 |
|---|---|---|---|
| RK1 10 盒 × 95.00 | `supplier_bill` 950.00 | **950.00** | 10,000 ml 950.00 |
| 阿明申请 RK1 的 3 盒退回（坏了、拍照）；再要 8 盒报 `RETURN_ASK_MORE`（只剩 7）；又申请 2 盒（质量不好） | 无 | 950.00 | 10,000 ml 950.00 |
| RK2 10 盒 × 98.00 | `supplier_bill` 980.00 | **1,930.00** | 20,000 ml 1,930.00 |
| 李经理确认第一张：TG 3 盒，认的金额默认按 RK1 的单价 3 × 95.00 = **285.00**（不是最近进价 3 × 98.00 = 294.00）；按平均成本出库 3,000 × 1,930.00 ÷ 20,000 = **289.50**，差 4.50 进本期成本（KC12） | `supplier_return` 285.00 | 1,930.00 − 285.00 = **1,645.00** | 17,000 ml 1,640.50 |
| 同一张再确认、改记报损、驳回 | `RETURN_ASK_CLOSED`，无 | 1,645.00 | 17,000 ml 1,640.50 |
| 第二张不退，记报损（变质，申请里的照片带过去）：2,000 × 1,640.50 ÷ 17,000 = **193.00** | 无（报损不动欠款） | 1,645.00 | 15,000 ml 1,447.50 |
| 第三张（1 盒，发错了）驳回，写了原因 | 无 | 1,645.00 | 15,000 ml 1,447.50 |

- 李经理不能“当场退钱”（要“进货和付款”）：带 `refund` 确认会整笔回滚，欠款和账面都不变
- RK1 那一行还能申请 10 − 3（退回）− 2（报损）= **5** 盒，驳回的 1 盒还回去
- 两个人同时处理同一张（一个确认退回、一个记报损）：只有一张单据写成，另一个报 `RETURN_ASK_CLOSED`（`TestStockReturnAskOnce`）；每一步 `walletClean` 和库存检查无问题

### B-S46 一张供应商票据只入一次（`TestBalanceSampleNoteOnce`，规则 W37、W38、W54；PRICING_CHECK.md KC12、KC17、样例 KC-S22；供应商票据识别第一批）

鸿发干货月结。店主拍送货单 HF-1203（生珍珠 240.00、黑糖 115.00、椰果 400.00，运费 50.00，整单优惠 −20.00，合计 785.00）。阿明是店员，不是经理。

| 步骤 | 凭证 | 欠鸿发干货 | `store_purchase` |
|---|---|---|---|
| 1. 照票据入库：三行摊完 233.64 + 111.95 + 389.41 = 735.00（KC-S22），杂费 50.00 | `supplier_bill` 785.00：`supplier_due` +785.00、`store_purchase` −785.00 | **785.00** | −785.00 |
| 同一个键再点一次 | 无（还是那张入库单） | 785.00 | −785.00 |
| 2. 换个键拿这张票据再入 | `NOTE_USED`，无 | 785.00 | −785.00 |
| 阿明拍了另一张印着“hf 1203”的（折叠后和 HF-1203 一样）：认好的票据上就说“已经入过库”、不能继续（`may` = false）；他带 `dup_ok` 也拒绝 | `NOTE_DUPLICATE`，无 | 785.00 | −785.00 |
| 店主不带 `dup_ok` 入这张 | `NOTE_DUPLICATE`，无 | 785.00 | −785.00 |
| 3. 店主说“不是同一张，继续”：黑糖 115.00，记下 `dup_by` = 店主 | `supplier_bill` 115.00 | **900.00** | −900.00 |
| 4. HF-1204，黑糖整行拒收：生珍珠 232.50、椰果 387.50（摊 −750、−1250），杂费 50.00 | `supplier_bill` 670.00 | **1,570.00** | −1,570.00 |
| 5. 优惠比各行还多（`NOTE_ADJUST`）、没拍票据带 `adjust`（`VALIDATION`） | 无 | 1,570.00 | −1,570.00 |
| 6. 更正第 1 步那张（各行照摊好的金额、杂费 50.00）：旧单冲掉、新单带着这张票据 | `supplier_reverse` 785.00，`supplier_bill` 785.00 | 1,570.00 | −1,570.00 |

- 每一步 `walletClean`，欠款 = −`store_purchase`
- 改坏的：把第 3 步的 `dup_by` 清掉（同一个单号两张都没人说过“不是同一张”）、把 HF-1204 的票据改回 `ready`（入了库的票据不是 `used`），`CheckWallet` 都报 W54

### B-S47 服务订单取消、顾客自己取消、爽约：用储值付的全部退回（`TestServiceOrderNotHappeningGivesTheBalanceBack`，规则 W4；审查 5b80f72 B13-1）

理发店（含税价，剪发 300.00）。顾客充 1,000.00 送 200.00。约一次剪发，店员凭验证码用储值付 300.00：本金 300.00 × 1,000 ÷ 1,200 = **250.00**，赠送 **50.00**。

| 步骤 | 凭证 | 本金 | 赠送 | `store_stored_sales` | 订单 `credit_paid` |
|---|---|---|---|---|---|
| 充值 | `topup`：本金 +1,000.00、赠送 +200.00 | 1,000.00 | 200.00 | 0 | |
| 约剪发，用储值付 | `stored_spend` 300.00：本金 −250.00、赠送 −50.00、`store_stored_sales` +300.00 | **750.00** | **150.00** | 300.00 | 300.00 |
| 店里取消 | `stored_return` 300.00：本金 +250.00、赠送 +50.00、`store_stored_sales` −300.00 | **1,000.00** | **200.00** | 0 | **0** |
| 再约、再付 300.00，顾客用自己的链接取消 | `stored_spend`，然后 `stored_return` | 1,000.00 | 200.00 | 0 | 0 |
| 再约、再付 300.00，过了 15 分钟没来，标爽约 | `stored_spend`，然后 `stored_return` | 1,000.00 | 200.00 | 0 | 0 |

- 每次付完、每次取消后都 `checked`（W4：取消的单 `credit_paid` = 0，账本上这张单扣掉的 = 0），最后 `walletClean`
- 修之前：取消后本金 750.00、赠送 150.00、`credit_paid` 300.00，顾客少了 300.00，W4 报“closed order still paid 30000 from the balance”

### B-S48 买十送一以后退货：按付钱买的单价认（`TestReturnAfterAGiftIsAtThePricePaid`，规则 W37–W39；PRICING_CHECK.md 规则 KC4、KC16；审查 5b80f72 B07-1）

马尼拉乳业月结。牛奶 10 盒 × ₱95.00 = 950.00，另送 1 盒（勾“送的”，金额 0）。

| 步骤 | 凭证 | 欠马尼拉乳业 | `store_purchase` | 牛奶账面 |
|---|---|---|---|---|
| 入库 10 盒 + 送 1 盒 | `supplier_bill` 950.00：`supplier_due` +950.00、`store_purchase` −950.00 | **950.00** | −950.00 | 11,000 ml，950.00 |
| 退 2 盒，认的金额不填：2 × 95.00 = **190.00**（最近一次付钱买的单价，不是送的那一行的 0） | `supplier_return` 190.00：`supplier_due` −190.00、`store_purchase` +190.00 | **760.00** | −760.00 | 9,000 ml，777.27 |

- 库存那一边没变：2 盒按平均成本出库 950.00 × 2 ÷ 11 = 172.73，剩 950.00 − 172.73 = 777.27；认的 190.00 和出库的 172.73 差 17.27 是退回差价
- 供应商页这件东西的“上次进价”是 95.00，不是 0
- 修之前：认的金额 0.00，不记 `supplier_return`，欠款还是 950.00，店里多欠 190.00

### B-S49 单独冻结和整店冻结分开记（`TestStoreFreedKeepsABalanceFrozenOnItsOwn`，第 2.2 节；审查 5b80f72 B04-4，brian 定“分开记”）

X 的退款余额 50.00（一份鸡退了 50.00 进余额），Y 充 1,000.00 送 200.00。水 30.00。

| 步骤 | X 的账户（`frozen` / `frozen_own` / 原因） | Y 的账户 | 能不能用 |
|---|---|---|---|
| 平台单独冻结 X，原因“账号被盗” | 冻结 / 是 / 账号被盗 | 没冻结 | X 不能 |
| 整店冻结，备注“盘账”：有钱的账户 3 个（X 的退款余额、Y 的本金和赠送） | 冻结 / 是 / **账号被盗** | 冻结 / 否 / 盘账 | 都不能（`CREDIT_FROZEN`） |
| 整店解冻 | **冻结 / 是 / 账号被盗** | 没冻结 | Y 能用储值付款；X 不能，余额 50.00 还在；X 也不能充值 |
| 再整店冻结，然后单独解冻 X | 冻结 / 否 / 空 | 冻结 | X 还不能（门店冻着） |
| 整店解冻 | 没冻结 | 没冻结 | X 用余额付一瓶水 30.00，剩 **20.00** |

- 冻结和解冻都不记凭证，`walletClean`
- 修之前：第三步 X 的账户也解冻了、原因被清空，被盗的 50.00 可以花

### B-S50 撤销充值：别的充值撤销不算用过、同一个键只撤一次、合并钱包以后不能撤（`TestEarlierTopupUndoneAfterALaterOne`、`TestTopupUndoneTwiceWithOneKey`、`TestTopupBeforeTheMergeIsNotUndoneAfter`，凭证 `topup_revoke`、规则 W20、W49；审查 5b80f72 B04-6、B04-7、B04-8）

(a) 同一天给同一位顾客记了两笔 1,000.00 + 200.00（记错人）：本金 2,000.00、赠送 400.00。先撤后一笔（本金 1,000.00、赠送 200.00），再撤前一笔：**也成功**，本金 0、赠送 0。之后再充一笔、花掉一部分、再充一笔并撤销：花过的那一笔照旧不能撤（`TOPUP_SPENT`）。修之前：撤过后一笔以后，前一笔被当成“用过”，撤不了。

(b) 一笔 1,000.00 + 200.00，撤销按钮带同一个键点两次：只有一张 `topup_revoke`，本金 0、赠送 0，第二次不报错。换一个键再点：`TOPUP_NOT_REVOCABLE`；同一个键换了原因：`IDEMPOTENCY_CONFLICT`。

(c) 三家店各店分开。顾客在马卡蒂充 1,000.00 + 100.00，用储值付 330.00（本金 330.00 × 1,000 ÷ 1,100 = 300.00，赠送 30.00），再充 1,000.00 + 100.00；当天老板改成全连锁通用，搬进全连锁钱包：本金 2,000.00 − 300.00 = **1,700.00**，赠送 200.00 − 30.00 = **170.00**。两笔充值都不能撤销（`TOPUP_MOVED`），全连锁钱包还是 1,700.00 + 170.00。修之前：第一笔在全连锁钱包里看不到花过的 330.00，会被整笔撤销。

### B-S51 数顾客的钱和供应商往来：删商户、关店检查、集运监控（`TestMerchantOwingStoredValueIsNotDeleted`、`TestCloseCheckCountsSuppliersApart`、`TestParcelWatchCountsCards`，规则 W45；审查 5b80f72 B12b-1、B10-13、B15b-11）

(a) 顾客充 1,000.00 送 200.00，没有退款余额。平台停用商户再删除：欠顾客 1,000.00 + 200.00 = **1,200.00**，拒 `CREDIT_OWED`（`owed` = 1,200.00）；门店原因退储值以后才能删。修之前：只数退款余额，算出来是 0，删除放行。

(b) 从甲收牛奶 5 盒 × 100.00 = 500.00（欠甲 500.00），转账预付乙 500.00（乙那里多付 500.00，账户 −500.00）。关店检查：欠供应商 **500.00**、供应商那里多付 **500.00**，关店拒 `CLOSE_BLOCKED`。修之前：500.00 − 500.00 = 0，当成结清。

(c) 顾客只有一张 2,500.00 的次卡。门店加上“集运”后，平台集运监控页这家店“顾客持有金额” = **2,500.00**（修之前是 0）；门店币种换成 USD 时，比索的 2,500.00 不算进 USD 的数里。

- 三个都只是数数、拦操作，不记凭证，`walletClean`

### B-S52 退卡按屏幕上的金额退（`TestPackGivenBackForTheAmountShown`，凭证 `pack_cashout`、规则 W24；审查 5b80f72 F03-4）

次卡“剪发 10 次”2,500.00，每次抵 300.00，用了 1 次（本金 2,500.00 ÷ 10 = 250.00 + 次卡优惠 50.00），剩余本金 2,250.00：

- 顾客原因：退 2,500.00 − 1 × 300.00 = **2,200.00**，扣回 **50.00**；门店原因：退 **2,250.00**，扣回 0
- 屏幕上还是顾客原因的 2,200.00，提交的原因已经是门店原因（`expect` = 2,200.00）：拒 `PACK_QUOTE_CHANGED`（`paid` = 2,250.00、`shown` = 2,200.00），卡没退，本金还是 2,250.00，账本不动
- 屏幕上是 2,250.00、原因是门店原因：退 2,250.00。`pack_cashout`：本金 −2,250.00，`store_pack_cashout` **+2,250.00**
- 修之前：服务端按提交的原因直接退 2,250.00，店员照屏幕给顾客 2,200.00，差 50.00。`walletClean`

### B-S53 奖惩单和申请的按钮带同一个键再按一次（`TestLetterButtonsPressedAgainWithTheSameKey`、`TestRequestApprovedAgainWithTheSameKey`，规则 W20、W35、W36；审查 5b80f72 F09b-18）

- 经理给小林奖励 300.00（现金），店主确认：小林 **+300.00**，`store_staff_reward` **−300.00**。回应丢了，同一个键再确认一次：回这张单现在的样子（已生效），小林还是 +300.00，只通知一次。同一个键换成“不同意”：`IDEMPOTENCY_CONFLICT`；不带键或换一个键再确认：`INVALID_STATE`（和以前一样）
- 店主罚阿成 500.00，复核减到 200.00：阿成 **−200.00**，`store_staff_fine` **+200.00**；同一个键再复核一次，还是 −200.00。撤销：阿成 **0.00**，`store_staff_fine` 0.00；同一个键再撤销一次，还是 0.00
- 小林借 1,000.00，店主批准；同一个键再批一次：还是“已批准”，记录里只有一条批准，只通知一次。钱没付以前小林的往来是 0.00
- 每一步 `staffChecked`

### KF-B1 用接口充值、撤销充值、退储值（`TestOpenStoredMoves`，凭证 `topup`、`topup_revoke`、`stored_cashout`，规则 W8、W14、W20；PRICING_CHECK.md 规则 KF6；开放接口第四批下，docs/OPEN_API_DESIGN.md 第 13.3 节）

菲律宾门店，储值方案“充 1,000 送 100”，可以自定金额（最少 100.00），充值超过 2,000.00 要经理批、退储值超过 2,000.00 要店主批。密钥 K 开了“动钱”，每天上限 ₱5,000.00，当天还没动过钱；K 一开始只勾了“储值充值”。

- 会员甲在收银机上付现金 1,000.00，K 调“开始充值”（选“充 1,000 送 100”那一档）再调“确认收款”，幂等键 `open:K:7f3a`：凭证 `topup`：甲的储值本金 **+1,000.00**、赠送 **+100.00**；`store_topup` **−1,000.00**、`store_bonus` **−100.00**，借贷相加 = 0；K 当天动钱 1,000.00；发事件 `wallet.changed`，`previous` 是这次的变动：种类 `topup`、本金 1,000.00、赠送 100.00、退款余额 0（不带手机号）
- 网络断了，同一个键再确认一次：回第一次那张充值单，**不再记凭证**，甲还是本金 1,000.00、赠送 100.00，K 还是 1,000.00；同一个键、付款方式改成刷卡再发：`IDEMPOTENCY_CONFLICT`，不记
- 乙自定 3,500.00：超过门店 2,000.00 的批准线，K 没勾“退储值”（相当于店员没有经理批）：`STORED_NEEDS_APPROVAL`，不记；给 K 勾上“退储值”后再确认：`store_topup` **−4,500.00**，K 当天 1,000.00 + 3,500.00 = **4,500.00**
- 丙选“充 1,000 送 100”：4,500.00 + 1,000.00 = 5,500.00 > 5,000.00，403 `API_MONEY_CAP`，**这笔不记凭证**，丙的储值还是 0；店主在后台点确认照样可以，不算 K 的：`store_topup` **−5,500.00**、`store_bonus` **−200.00**，K 还是 4,500.00
- 店主把 K 的上限改成 20,000.00。K 撤销乙那 3,500.00（同一个键发两次）：凭证 `topup_revoke` 只记一张：乙本金 −3,500.00，`store_topup` **−2,000.00**；K 当天 4,500.00 + 3,500.00 = **8,000.00**（撤销也是动钱）
- 乙又在店主那里充了 3,000.00（`store_topup` **−5,000.00**）。K 给乙退储值，`expect` = 3,000.00、幂等键 `open:K:p1`：超过店主 2,000.00 那条线，密钥不受这条线管、由每天上限管：凭证 `stored_cashout`：乙本金 −3,000.00，`store_cashout` **+3,000.00**，实退 3,000.00、扣回赠送 0；同一个键再发回同一张退储值单（同一个号），不再记；K 当天 8,000.00 + 3,000.00 = **11,000.00** ≤ 20,000.00
- 有人把甲那笔充值的接口记数改成 1,000.01：检查报一条 `KF6`（接口记的数不是这张充值单的金额）；改回来就干净
- K 的“动钱”关掉后撤销丙的充值：`KEY_NOT_ALLOWED`，不记
- 最后账本：`store_topup` **−5,000.00**、`store_bonus` **−200.00**、`store_cashout` **+3,000.00**，合计 −2,200.00 = 甲 1,100.00 + 丙 1,100.00 + 乙 0；每一步 `walletClean`
- httpapi `TestOpenStoredWrites` 走同样几步的稳定接口（`/open/v1/stores/{store}/topups`、`/topups/{topup}/confirm`、`/revoke`、`/customers/{customer}/stored-cashout`）和后台同款接口，回应逐字重放，最后 `CheckWallet` 干净

### KF-B2 用接口退款到店铺余额（`TestOpenMoneyMoves`、`TestOpenKeyRefundIntoBalanceByItsCap`，凭证 `refund`、规则 W7；PRICING_CHECK.md 规则 KF6；开放接口第四批上，docs/OPEN_API_DESIGN.md 第 13.3 节）

门店不含税、没有服务费和包装费。茶 120.00、水 180.00，自取单 A 应付 **300.00**，在柜台付了、没用余额。密钥 K 开了“动钱”，每天上限 ₱5,000.00，当天还没动过钱。

- 顾客原因退茶 1 份到店铺余额，按 D7a 算 **120.00**。K 带 `expect` = 180.00：409 `QUOTE_CHANGED`，不退、不记凭证、不记数
- 带 `expect` = 120.00、幂等键 `open:K:7f3a`：凭证 `refund`：退款余额 **+120.00**；原本用余额付的那份 s = 0，`store_sales` 不动；现金那份 `store_refund` **−120.00**；K 当天动钱 120.00 ≤ 5,000.00；发事件 `order.refunded`（120.00）
- 同一个键再发：回第一次那笔退款（同一个退款号），不再记凭证，余额还是 **120.00**，K 还是 120.00；订单退款合计 120.00 ≤ 应付 300.00（D7）
- 同一个测试的 B 单：K 退掉水（少付 180.00）、改实收 100.00（抹零 20.00），K 当天 120.00 + 180.00 + 20.00 = **320.00**；同样的优惠再给一次不再记。上限改成 400.00 后 K 再退 B 的茶 100.00：320.00 + 100.00 = 420.00 > 400.00，403 `API_MONEY_CAP`，**没有退款、没有凭证**，还是 320.00；店员自己退 B 的茶（现金）照常、不算 K 的；K 的“动钱”关掉后再退：`KEY_NOT_ALLOWED`
- 最后账本只有 A 那张：`store_refund` **−120.00**（B 退的是现金，不进账本），`walletClean`
- 另一个测试 `TestOpenKeyRefundIntoBalanceByItsCap`：门店设“一笔超过 10.00 要经理批、一人一天 30.00”，含税自取单 4 份鸡。店员退 20.00 到余额：`CREDIT_NEEDS_APPROVAL`。密钥（每天上限 100.00）退 20.00、再退 15.00：都记 `refund`，余额 **35.00**，`store_refund` **−35.00**（密钥拿不到经理授权，门店这两条换成它自己的上限）；再退 70.00：35.00 + 70.00 = 105.00 > 100.00，`API_MONEY_CAP`，余额还是 35.00。`walletClean`

---

### KF-B3 接口读一个顾客的店铺余额（httpapi `TestReviewA8647bBalanceOfOne`，只读、不记凭证；审查 a8647ba B-6，docs/OPEN_API_DESIGN.md 第 14.1 节）

一家店 501 个顾客各有退款余额 **100.00**（每人一张平的 `refund` 凭证：`store_refund` −100.00、顾客退款余额 +100.00），顾客甲 **69.00**。

- `GET …/balances?customer_id=甲`：只回甲一行，**69.00**（手机号打码）。改之前：先按余额从大到小取前 500 名再挑甲，甲排第 502，回 0 行
- 门店欠顾客的合计（`balance_owed`）= 501 × 100.00 + 69.00 = **5,016.90**，不受这次改动影响
- 没有余额的顾客：0 行
- 甲的 `wallet.changed` 事件（读的时候现算）：余额 **69.00**。改之前一样排不进前 500，报 **0**
- 只读接口，没有凭证、余额不动，最后 `CheckWallet` 干净

### KF-B4 密钥代客下单用顾客的店铺余额付款，要开“动钱”（httpapi `TestEvalKeyManualOrderBalanceNeedsMoney`，凭证 `refund`、`spend`，规则 W4、W20；评估 96a6f25 第 2 批，docs/OPEN_API_DESIGN.md 第 14.1 节）

不加新凭证种类、不改记账，只改谁能做：稳定接口 `POST /open/v1/stores/{store}/manual-orders` 带 `credit`（用顾客的店铺余额付）以前不查密钥的“动钱”开关，后台同款那条路（`keyMoneyFields`）一直查；现在两条路一样。门店不含税、没有服务费和包装费，茶 **69.00**。顾客甲有退款余额 **50.00**（店主把甲一张送达的现金单退了 50.00 到余额：`refund`，`store_refund` −50.00、甲 +50.00），甲打开了“店员代我下单时自动用余额”，每单上限 1,000.00。密钥 A 没开“动钱”，密钥 B 开了（每天上限 10,000.00），两个都有代客下单权限。

| 步骤 | 凭证 | 甲的余额 | 订单 |
|---|---|---|---|
| A 代甲下自取单 1 杯茶，带 `credit: {auto: true}` | 不记（403 `KEY_NOT_ALLOWED`，`why: "money_off"`） | **50.00** | 没有下单 |
| A 下同一张单，不带 `credit`（柜台付） | 不记 | **50.00** | 应付 69.00，余额付 0 |
| B 下同一张单，带 `credit: {auto: true}`：min(69.00, 50.00, 1,000.00) = 50.00 | `spend` 50.00：甲 −50.00，`store_sales` +50.00 | **0** | 应付 **69.00**，余额付 **50.00**，柜台还要收 69.00 − 50.00 = **19.00** |

- 改之前第一步就下了单、记了 `spend` 50.00：没开“动钱”的密钥花掉了顾客的余额
- 余额付款不算进密钥每天的上限（PRICING_CHECK.md 规则 KF6 管的是退款、退货、结账优惠、储值），和后台同款那条路一样
- 最后 `CheckWallet` 干净，两张单 `CheckOrderMoney` 干净

### KF-B5 对账和账单从稳定接口读、导出，余额的数对得上，账本不动（httpapi `TestEvalOpenMoneyReports`，只读、不记凭证；凭证 `refund`、`spend` 是场景里现有的动作记的，规则 W4、W7、W20；评估 96a6f25 第 7 批，docs/OPEN_API_DESIGN.md 第 14.1 节；金额那一半是 PRICING_CHECK.md 的 KF-S8）

不加新凭证种类、不加账户、不改记账：对账、账单汇总进了稳定接口，还能导出，里面有余额的数，都是读出来的。门店不含税、没有服务费和包装费，茶 **69.00**，配送费 50.00。

| 步骤 | 凭证 | 甲的余额 | 报表里应该读到 |
|---|---|---|---|
| 甲的外卖单 O1（2 杯茶 188.00）送达、现金交回后，店主退 1 杯茶到甲的店铺余额 | `refund` 69.00：`store_refund` −69.00，甲 +69.00 | **69.00** | 对账：退款 69.00，其中退到余额 **69.00**、退现金 0；汇总：退到余额 **69.00** |
| 密钥（开了“动钱”）代甲下自取单 O3（2 杯茶 138.00），用余额：min(138.00, 69.00) = 69.00 | `spend` 69.00：甲 −69.00，`store_sales` +69.00 | **0** | 对账：付款方式“店铺余额”1 张 **69.00**，现金那一行少这 69.00；汇总：用余额付的 **69.00** |
| 读五个报表；要三份导出（账单、对账一整年、班次），做好，下载；一份导出过期、一份做不成 | 不记 | **0** | 门店欠顾客的余额合计（`GET …/balances`）**0**：进 69.00、出 69.00 |

- 读报表和导出前数一遍这家店的凭证（`wallet_journals`），全部做完再数一遍，**一张没多**
- 最后 `CheckWallet` 干净，三张单 `CheckOrderMoney` 干净
- 导出的文件是那一刻读出来的数，存 24 小时；它不是账，过期删掉不影响账本

### B-S54 外卖单换到便宜的配送区，余额退回（`TestBalanceSampleGZS4_CheaperAreaGivesBack`，凭证 `refund`、`spend`、`return`，规则 W4、W6、W20；PRICING_CHECK.md 规则 GZ7、P4、样例 GZ-S4；改资料第二批上，docs/ORDER_EDIT_DESIGN.md 第 12.3 节）

不加新凭证种类：换区后订单变小，余额那份照现有“订单变小退回余额”记 `return`（固定幂等键，和退货、加单后退掉一样）。门店不含税、没有包装费，满 300 减 30；配送费 马卡蒂 CBD 49.00、萨尔塞多村 69.00。

| 步骤 | 凭证 | 顾客退款余额 | `store_refund` | `store_sales` |
|---|---|---|---|---|
| 顾客先在店里自取一单、付现金，店里按商品退 500.00 进余额（顾客同意） | `refund` 500.00（现金那份） | **500.00** | −500.00 | 0 |
| 萨尔塞多村外卖：380 − 30 + 69 = 419.00，全用余额付 | `spend` 419.00 | **81.00** | −500.00 | 419.00 |
| 店员接单后把地址改到马卡蒂 CBD：应付 380 − 30 + 49 = 399.00，多付的 20.00 退回 | `return` 20.00 | **101.00** | −500.00 | **399.00** |

- 订单：余额付的 **399.00** = 应付（W4），门口收 **0**；报价先写“余额退回 20.00、门口收 0”
- 这张单的凭证：`spend` 419.00、`return` 20.00，相加 399.00 = 订单记的余额付款
- 借贷：顾客 101.00 + `store_refund` −500.00 + `store_sales` 399.00 = 0；每一步 `checked`，最后 `walletClean`
- 换到贵的区（应付变多）不动余额：余额只付下单时付的，多出来的在门口收（P4）；骑手已经在门口收过钱的单不能再换区（`COLLECTED`）

### B-S55 顾客自己改地址，余额照 B-S54（`TestBalanceSampleGZS9b_CustomerChangeBalance`，凭证 `refund`、`spend`、`return`，规则 W4、W6、W20；PRICING_CHECK.md 规则 GZ10、GZ7、P4；改资料第二批中，docs/ORDER_EDIT_DESIGN.md 第 7 节）

不加新凭证种类：顾客自己改（商家接单前直接改、接单后申请被同意）和店员改走同一段代码，余额照 B-S54。门店、配送费同 B-S54。

| 步骤 | 凭证 | 顾客退款余额 | `store_refund` | `store_sales` |
|---|---|---|---|---|
| 顾客先在店里自取一单、付现金，店里按商品退 500.00 进余额 | `refund` 500.00 | **500.00** | −500.00 | 0 |
| 送到萨尔塞多村：380 − 30 + 69 = 419.00，全用余额付 | `spend` 419.00 | **81.00** | −500.00 | 419.00 |
| 商家接单前，顾客自己改到马卡蒂 CBD：399.00，多付的 20.00 退回 | `return` 20.00 | **101.00** | −500.00 | **399.00** |
| 商家接单后，顾客申请改回萨尔塞多村，店员同意：应付 419.00 | 无 | **101.00** | −500.00 | 399.00 |

- 最后：余额付的 **399.00**，门口收 **20.00**（P4：余额只付已经付的，多出来的在门口收），399.00 + 20.00 = 应付 419.00
- 这张单的凭证：`spend` 419.00、`return` 20.00；每一步 `checked`，两次 `walletClean`

### B-S56 集运单用储值付，顾客自己改到便宜的区，按用掉的比例退回（`TestBalanceSampleGZS10b_ParcelStoredBalance`，凭证 `topup`、`stored_spend`、`stored_return`，规则 W4、W9、W11、W15；PRICING_CHECK.md 规则 GZ11、P4、样例 GZ-S10；改资料第二批下，docs/ORDER_EDIT_DESIGN.md 第 9 节）

不加新凭证种类：集运单换到便宜的区后订单变小，储值那份照现有“订单变小按这张单用掉的比例退回”记 `stored_return`（SV-S7 的算法）。门店同 B-S21（鹏程集运，不设税），上门费 Makati 200.00、Quezon 150.00；空运普货一箱 2,000 g 运费 540.00（GZ-S10）。

| 步骤 | 凭证 | 本金 | 赠送 | `store_topup` | `store_bonus` | `store_stored_sales` |
|---|---|---|---|---|---|---|
| 充 1,000.00 送 200.00 | `topup` | 1,000.00 | 200.00 | −1,000.00 | −200.00 | 0 |
| 顾客申请送到地址簿里的 Makati 地址，报价 540 + 200 = 740.00，全用余额 | `stored_spend` 740.00：赠送 ⌊74,000 × 20,000 ÷ 120,000⌋ = ⌊12,333.33⌋ = 123.33，本金 616.67 | **383.33** | **76.67** | −1,000.00 | −200.00 | 740.00 |
| 顾客自己改到地址簿里的 Quezon 地址（直接生效）：540 + 150 = 690.00，多付 50.00 退回 | `stored_return` 50.00：本金 ⌊5,000 × 61,667 ÷ 74,000⌋ = ⌊4,166.69⌋ = 41.66，赠送 50.00 − 41.66 = 8.34 | **424.99** | **85.01** | −1,000.00 | −200.00 | **690.00** |

- 订单：余额付的 **690.00** = 应付（W4），本金 616.67 − 41.66 = **575.01**、赠送 123.33 − 8.34 = **114.99**（W11），门口收 **0**；报价先写“余额退回 50.00”
- 最后：顾客 424.99 + 85.01 = **510.00** = 1,200.00 − 690.00；门店 −1,000.00 − 200.00 + 690.00 = **−510.00**（W15）；每一步 `checked`，最后 `walletClean`
- 换到贵的区（应付变多）不动余额：多出来的派送时门口收（P4）；派送出门后地址不能改（GZ11）

### B-S57 开放接口的密钥换区，余额照 B-S54，超了上限什么都不留（`TestPricingSampleGZS12_KeyMovesArea`，凭证 `refund`、`spend`、`return`，规则 W4、W6、W20；PRICING_CHECK.md 规则 GZ13、KF6、P4、样例 GZ-S12；改资料第二批下，docs/ORDER_EDIT_DESIGN.md 第 10 节）

不加新凭证种类：密钥改资料和店员改走同一段代码（`editDetails`），余额照 B-S54；密钥的每天上限在同一个事务最后算（KF6），超了整个事务回滚，`return` 凭证也不留。门店不设税、没有活动；配送费 马卡蒂 CBD 49.00、萨尔塞多村 69.00；密钥每天 25.00。

| 步骤 | 凭证 | 顾客退款余额 | `store_refund` | `store_sales` |
|---|---|---|---|---|
| 顾客先在店里自取一单、付现金，店里按商品退 500.00 进余额 | `refund` 500.00 | **500.00** | −500.00 | 0 |
| 萨尔塞多村外卖：380 + 69 = 449.00，全用余额付 | `spend` 449.00 | **51.00** | −500.00 | 449.00 |
| 没开“动钱”的密钥换到马卡蒂 CBD → `KEY_NOT_ALLOWED` | 无 | **51.00** | −500.00 | 449.00 |
| (a) 开了“动钱”的密钥换到马卡蒂 CBD：429.00，多付的 20.00 退回，密钥记 20.00 | `return` 20.00 | **71.00** | −500.00 | **429.00** |
| (b) 密钥换回萨尔塞多村：449.00，余额不动，门口收 20.00，密钥记 0 | 无 | **71.00** | −500.00 | 429.00 |
| (c) 密钥再换到马卡蒂 CBD：20.00 + 20.00 > 25.00 → `API_MONEY_CAP`，回滚 | 无（没有第二张 `return`） | **71.00** | −500.00 | 429.00 |
| (d) 店员同样改到马卡蒂 CBD：429.00，余额付的就是 429.00，不再退 | 无 | **71.00** | −500.00 | 429.00 |

- 最后：余额付的 **429.00** = 应付（W4），门口收 **0**；这张单的凭证：`spend` 449.00、`return` 20.00
- 借贷：顾客 71.00 + `store_refund` −500.00 + `store_sales` 429.00 = 0；每一步 `checked`，最后 `walletClean`

### B-S58 余额全付的外卖单，骑手出发后改实收，余额退回（`TestBalanceSampleLQS8_PaidThenLowerOnTheWay`，凭证 `refund`、`spend`、`return`，规则 W4、W6、W20；PRICING_CHECK.md 规则 LQ11、P4、样例 LQ-S8；零钱方案第一批，docs/CASH_CHANGE_DESIGN.md 第 11.3 节）

不加新凭证种类：骑手出发后改结账优惠让订单变小，余额那份照现有“订单变小退回余额”记 `return`（`settleTenders`，固定幂等键，和 B-S54 换到便宜的区一样）。门店不含税、没有包装费，满 300 减 30；马卡蒂 CBD 配送费 49.00。

| 步骤 | 凭证 | 顾客退款余额 | `store_refund` | `store_sales` |
|---|---|---|---|---|
| 顾客先在店里自取两份套餐、付现金，店里按商品退 500.00 进余额（顾客同意） | `refund` 500.00 | **500.00** | −500.00 | 0 |
| 外卖一份套餐：380 − 30 + 49 = 399.00，全用余额付 | `spend` 399.00 | **101.00** | −500.00 | 399.00 |
| 骑手出发后，店员改实收 350.00（原因“顾客投诉”）：多付的 49.00 退回 | `return` 49.00 | **150.00** | −500.00 | **350.00** |
| 骑手送达，带门口要收 0 | 无 | **150.00** | −500.00 | 350.00 |

- 订单：余额付的 **350.00** = 应付（W4），门口收 **0**，不记核款；改价面板先写“余额退回 49.00、门口要收 0 → 0”
- 这张单的凭证：`spend` 399.00、`return` 49.00，相加 350.00 = 订单记的余额付款；顾客收到站内消息“应付 ₱399 → ₱350”
- 借贷：顾客 150.00 + `store_refund` −500.00 + `store_sales` 350.00 = 0；每一步 `checked`，改价后和送达后各 `walletClean` 一次
- 出发后只能改低（LQ1 `AMOUNT_UP`），所以出发后改价不会让余额多付；代客记了已付（GCash）的同一单不动余额，多收的 49.00 按 P6 送达后退

### B-S59 店员替骑手确认送达，预付单多扣的余额照样退回（`TestBalanceSampleBS59_DeskDeliversForRider`，凭证 `stored_spend`、`stored_return`，规则 W4、W9、W11；PRICING_CHECK.md 规则 PS2、P4、样例 S23 的 F；配送调度第二批上，docs/DISPATCH_DESIGN.md 第 13.3 节）

不加新凭证种类：店员替骑手确认送达（“骑手回来了”）和骑手自己点送达走同一段代码（`deliverTx`），里面的 `returnOverpaid` 照样退回老代码多扣的余额。S16 的店（税 12% 另加、服务费 5%、包装 10.00、配送 69.00）：一杯茶送到 161.34，加一瓶水 196.62。顾客充 1,000.00 送 200.00。老代码的样子（同 B-S11 的 F，换成外卖）：整单 196.62 都从余额扣了，茶的 161.34 又记成下单时在线付了，订单“未付”。

| 步骤 | 凭证 | 本金 | 赠送 | `store_stored_sales` |
|---|---|---|---|---|
| 充值 | `topup` | 1,000.00 | 200.00 | 0 |
| H1 余额付 196.62 | `stored_spend` 196.62：赠送 ⌊19,662 × 20,000 ÷ 120,000⌋ = 32.77，本金 163.85 | 836.15 | 167.23 | 196.62 |
| H1 骑手自己点送达：退回多扣的 196.62 + 161.34 − 196.62 = 161.34 | `stored_return` 161.34：本金 ⌊16,134 × 16,385 ÷ 19,662⌋ = 134.45，赠送 26.89 | **970.60** | **194.12** | 35.28 |
| H2 同样，余额付 196.62 | `stored_spend` 196.62：赠送 ⌊19,662 × 19,412 ÷ 116,472⌋ = 32.77，本金 163.85 | 806.75 | 161.35 | 231.90 |
| H2 骑手回到店里，店员替骑手确认送达 | `stored_return` 161.34：本金 134.45，赠送 26.89（同 H1） | **941.20** | **188.24** | **70.56** |

- 两单最后一样：已付，余额付的 **35.28** = 本金 29.40 + 赠送 5.88，在线 **161.34**，门口收 **0**，不记现金，骑手手里 **0**
- 最后：顾客 941.20 + 188.24 = **1,129.44** = 1,200.00 − 70.56；`store_topup` −1,000.00、`store_bonus` −200.00、`store_stored_sales` 70.56；每一步 `checked`，最后 `walletClean`

### B-S60 余额全付的外卖单交外部跑腿，送达不动余额（`TestBalanceSampleBS60_CourierBalancePaid`，凭证 `refund`、`spend`，规则 W4、W6；PRICING_CHECK.md 规则 PS5、PS6；配送调度第二批下，docs/DISPATCH_DESIGN.md 第 20 节）

不加新凭证种类：外部跑腿送达走 `deliverTx`，和骑手点送达同一段代码，不记现金。PS-S1 的店（马卡蒂 CBD 配送费 49.00，不设税、服务费、包装费）。

| 步骤 | 凭证 | 顾客店铺余额 | `store_refund` | `store_sales` |
|---|---|---|---|---|
| 前一单退 300.00 进店铺余额 | `refund` 300.00 | 300.00 | −300.00 | 0 |
| C 199.50 + 49.00 = 248.50，全用余额付 | `spend` 248.50 | 300.00 − 248.50 = **51.50** | −300.00 | 248.50 |
| C 打包好了：门口要收 248.50 − 248.50 = **0** → 能交跑腿（PS5），交 Lalamove 跑腿费 70.00 | 不记 | 51.50 | −300.00 | 248.50 |
| 跑腿送到了，店员点“已送达” | 不记 | **51.50** | **−300.00** | **248.50** |

- C 送达后已付，付款方式“余额”，余额付的 **248.50**，现金 **0**（没有 `cash_collections`）；跑腿费 70.00 只在 `courier_jobs`
- 最后：−300.00 + 248.50 + 51.50 = **0**；每一步 `checked`，最后 `walletClean`

### B-S61 按单备零钱、撤回派单收回，余额不动（`TestPricingSamplePSS12_ChangeTakenBack`，凭证 `refund`、`spend`，规则 W4、W6；PRICING_CHECK.md 规则 PS8、PS9，样例 PS-S12；docs/RIDER_FINISH_DESIGN.md 第 8.3 节）

不加新凭证种类：备零钱、收回零钱只动钱箱（`rider_floats`），不写余额凭证。PS-S12 的 J 单（马卡蒂 CBD 配送费 49.00）。

| 步骤 | 凭证 | 顾客店铺余额 | `store_refund` | `store_sales` |
|---|---|---|---|---|
| 前一单退 100.00 进店铺余额 | `refund` 100.00 | 100.00 | −100.00 | 0 |
| J 306.00 + 49.00 = 355.00，用余额付 100.00，门口 255.00（顾客说用 ₱300） | `spend` 100.00 | 100.00 − 100.00 = **0** | −100.00 | 100.00 |
| 派给 Rommel，备零钱 45.00（钱箱 −45.00） | 不记 | 0 | −100.00 | 100.00 |
| 撤回 J，零钱 45.00 收回（钱箱 +45.00） | 不记 | 0 | −100.00 | 100.00 |
| 改派给 Juan，再备 45.00 | 不记 | **0** | **−100.00** | **100.00** |

- 最后：−100.00 + 100.00 + 0 = **0**；每一步 `checked`，最后 `walletClean`
- 配送中“完成”（PRICING_CHECK.md 样例 PS-S9、PS-S10、PS-S11）同一个 J：送到收齐、没送到、实交对不上，备零钱交回、收的钱核款都只动钱箱，顾客店铺余额一直 **0**（`TestPricingSamplePSS9_FinishAll`、`TestPricingSamplePSS10_FinishOneFailed`、`TestPricingSamplePSS11_FinishDiff` 每步 `checked`，最后 `walletClean`）

### B-S62 余额付一部分的外卖单交外部跑腿，跑腿出发先交剩下的，余额不动（`TestBalanceSampleBS62_CourierPartBalance`，凭证 `refund`、`spend`，规则 W4、W6；PRICING_CHECK.md 规则 PS5、PS6，样例 PS-S13、PS-S14；docs/DISPATCH_DESIGN.md 第 26 节）

不加新凭证种类：跑腿出发先交的钱是现金，只进当天钱箱（柜台现金），不写余额凭证；取消退给跑腿也只动现金，余额付的那部分一直留在订单上。PS-S1 的店（马卡蒂 CBD 配送费 49.00，不设税、服务费、包装费）。

| 步骤 | 凭证 | 顾客店铺余额 | `store_refund` | `store_sales` |
|---|---|---|---|---|
| 前一单退 100.00 进店铺余额 | `refund` 100.00 | 100.00 | −100.00 | 0 |
| C 199.50 + 49.00 = 248.50，用余额付 100.00，门口要收 248.50 − 100.00 = **148.50** | `spend` 100.00 | 100.00 − 100.00 = **0** | −100.00 | 100.00 |
| 交给跑腿 Rico（跑腿费 70.00），跑腿出发先交 148.50：订单已付、付款方式现金，柜台现金 +148.50 | 不记 | 0 | −100.00 | 100.00 |
| 跑腿取消，148.50 退给跑腿：订单变回未付，门口要收还是 148.50，柜台现金 −148.50 | 不记 | 0 | −100.00 | 100.00 |
| 再交给 Rico，先交 148.50；跑腿送到，店员点“跑腿已送达” | 不记 | **0** | **−100.00** | **100.00** |

- C 送达后已付，余额付的 **100.00**，现金 **148.50** 记在柜台现金（没有 `cash_collections`，不是骑手交回的）；对账“店铺余额”一行 +100.00，柜台现金 +148.50
- 最后：−100.00 + 100.00 + 0 = **0**；每一步 `checked`，最后 `walletClean`

### B-S63 余额付的外卖单送失败，顾客原因关闭扣下一部分（`TestBalanceSampleBS63_BalanceKeepsSome`，凭证 `refund`、`spend`、`return`，规则 W4；PRICING_CHECK.md 规则 SB3、SB4，样例 SB-S3、SB-S4；docs/DELIVERY_FAIL_DESIGN.md 第 8.3 节）

不加新凭证种类：扣下的那份下单时已经 `spend` 进了店铺销售，关闭时只是少退一部分（`return` 退回余额付的 − Kc）。GZ-S1 的店（马卡蒂 CBD 配送费 49.00，不设税、服务费、包装费，没有活动）。

| 步骤 | 凭证 | 顾客店铺余额 | `store_refund` | `store_sales` |
|---|---|---|---|---|
| 前一单退 380.00 进店铺余额 | `refund` 380.00 | 380.00 | −380.00 | 0 |
| 外卖两杯珍珠奶茶 165.50 × 2 + 49.00 = **380.00**，全部用余额付（送达前订单仍未付） | `spend` 380.00 | 380.00 − 380.00 = **0** | −380.00 | 380.00 |
| 骑手地址找不到，送失败：不动余额 | 不记 | 0 | −380.00 | 380.00 |
| 关闭，顾客原因扣下 **100.00**：预付 0，Kp = **0**，Kc = **100.00**；退回 380.00 − 100.00 = **280.00** | `return` 280.00 | **280.00** | −380.00 | 380.00 − 280.00 = **100.00** |

- 关闭后订单 `credit_paid` = **100.00** = Kc，记已付、付款方式“店铺余额”（P5 按 K 算）；对账“店铺余额”一行 +100.00，营业额 +100.00（关闭那天）
- 账本上这张单：`spend` −380.00、`return` +280.00，净 **−100.00** = `credit_paid`（W4）；店铺销售净 **+100.00**
- 最后：−380.00 + 280.00 + 100.00 = **0**；每一步 `checked`，最后 `walletClean`
- 预付和余额都有的单（SB-S4：GCash 280.00 + 余额 100.00，扣 200.00）先扣预付：Kp = 200.00、Kc = **0**，余额那 100.00 全部 `return`，和 B-S13 一样

### B-S69 余额付一部分的单交跑腿，跑腿送失败带回，顾客原因关闭扣下一部分（`TestBalanceSampleBS69_CourierFailedClosed`，凭证 `refund`、`spend`、`return`，规则 W4；PRICING_CHECK.md 规则 SB1、SB3、PS5、PS6，样例 SB-S7、PS-S14；docs/DELIVERY_FAIL_DESIGN.md 第 4.5 节）

编号跳过 B-S64–B-S68：“付款时优先用余额”方案（PR #584，docs/BALANCE_FIRST_DESIGN.md 第 8.2 节）已经预留。不加新凭证种类：跑腿先交的钱是现金，进出都不碰余额（同 B-S62）；关闭时照 B-S63 少退一部分。PS 的店（马卡蒂 CBD 配送费 49.00）。

| 步骤 | 凭证 | 顾客店铺余额 | `store_refund` | `store_sales` |
|---|---|---|---|---|
| 前一单退 100.00 进店铺余额 | `refund` 100.00 | 100.00 | −100.00 | 0 |
| C 199.50 + 49.00 = **248.50**，余额付 100.00，门口 **148.50** | `spend` 100.00 | **0** | −100.00 | 100.00 |
| 交 Lalamove：跑腿先交现金 148.50，订单已付 | 不记 | 0 | −100.00 | 100.00 |
| 跑腿拒收带回：148.50 退还给跑腿，订单未付，余额付的仍 100.00 | 不记 | 0 | −100.00 | 100.00 |
| 关闭，顾客原因扣下 **50.00**：预付 0，Kp = **0**，Kc = **50.00**；退回 100.00 − 50.00 = **50.00** | `return` 50.00 | **50.00** | −100.00 | 100.00 − 50.00 = **50.00** |

- 关闭后订单 `credit_paid` = **50.00** = Kc；对账“店铺余额”一行 +50.00、营业额 +50.00、“其中送失败扣下” +50.00，柜台现金不变（跑腿的 148.50 进了又退）
- 账本上这张单：`spend` −100.00、`return` +50.00，净 **−50.00** = `credit_paid`（W4）
- 最后：−100.00 + 50.00 + 50.00 = **0**；每一步 `checked`，最后 `walletClean`

### B-S64 外卖下单先发验证码再下单，余额不够，骑手收剩下的，出发前退一样（`TestBalanceSampleDeskCodeBeforeOrder`，凭证 `refund`、`topup`、`spend`、`stored_spend`，规则 W4、W11、W20、W55；docs/BALANCE_FIRST_DESIGN.md 第 4.6 节）

付款时优先用余额第二批。不加新凭证种类：扣还是 `spend`（退款余额，先扣）和 `stored_spend`（储值），键 `spend:单号:n`、`sspend:单号:n`。赠送那份 = ⌊扣的 × 赠送 ÷ (本金 + 赠送)⌋（`storedTake`）。不设税、服务费、包装费，没有活动；配送费 69.00。

| 步骤 | 凭证 | 顾客退款余额 | 顾客本金 | 顾客赠送 | 订单 `credit_paid` | 骑手收 |
|---|---|---|---|---|---|---|
| 前一单退 30.00 进店铺余额，再充 200.00 送 40.00 | `refund` 30.00、`topup` | 30.00 | 200.00 | 40.00 | — | — |
| 店员输手机号查余额：270.00（现金 230.00 · 赠送 40.00），记一条审计；发验证码（挂门店和号码，不挂订单） | 不记 | 30.00 | 200.00 | 40.00 | — | — |
| 饭 281.00 + 汤 65.50 + 配送 69.00 = **415.50**；输错码 `OTP_INVALID`、看到的 260.00 不对 `CREDIT_CHANGED`、带了在线付款 `VALIDATION`：都不下单 | 不记 | 30.00 | 200.00 | 40.00 | — | — |
| 填对码下单：先扣退款余额 min(415.50, 30.00) = **30.00**；储值 min(385.50, 240.00) = 240.00：赠送 ⌊24000 × 4000 ÷ 24000⌋ = **40.00**，本金 **200.00** | `spend` 30.00、`stored_spend` 240.00 | **0** | **0** | **0** | **270.00** | 415.50 − 270.00 = **145.50** |
| 顾客说用 ₱200 付：找 200.00 − 145.50 = **54.50**；同一个码再用 `OTP_INVALID` | 不记 | 0 | 0 | 0 | 270.00 | 145.50 |
| 骑手出发前退掉汤（顾客原因）：281.00 + 69.00 = **350.00**；余额付的 270.00 ≤ 350.00 不退，现金先减 | 不记 | 0 | 0 | 0 | 270.00 | 350.00 − 270.00 = **80.00** |
| 派骑手、取餐、送达，门口收 80.00 | 不记 | 0 | 0 | 0 | 270.00 | 收了 **80.00** |

- 顾客收到一条消息：用你的余额付了 **₱270**，余额剩 **₱0**
- 门店账户：`store_refund` −30.00、`store_sales` +30.00、`store_topup` −200.00、`store_bonus` −40.00、`store_stored_sales` +240.00
- 账本上这张单：`spend` −30.00、`stored_spend` −240.00，净 **−270.00** = `credit_paid`（W4），本金、赠送分开相等（W11）；两张凭证的操作人是店员，都挂着这张单、这个号码、下单那一刻用掉的验证码（W55）；每一步 `checked`，最后 `walletClean`
- “先下单，余额等顾客回码”（`TestBalanceFirstDeskCreditLater`）：自取饭 **281.00**，顾客本金 200.00、赠送 40.00；下单不扣，订单记“余额待确认” `credit_wanted` = min(240.00, 281.00) = **240.00**；顾客回了码，订单详情用同一个码扣：赠送 ⌊24000 × 4000 ÷ 24000⌋ = **40.00**、本金 **200.00**，`credit_paid` = 240.00，`credit_wanted` 清 0，到店付 281.00 − 240.00 = **41.00**；号码没有余额的“先下单”回 `CREDIT_NONE`

### B-S65 扫码顾客分两次用余额买单，结账抹零，多的退回余额（`TestBalanceSampleTablePaysTwice`，凭证 `stored_spend`、`stored_return`，规则 W4、W11、W20、W57、W58；docs/BALANCE_FIRST_DESIGN.md 第 4.4 节）

付款时优先用余额第一批。不加新凭证种类：扣还是 `stored_spend`（键 `sspend:单号:n`），退回还是 `stored_return`。赠送那份 = ⌊扣的 × 赠送 ÷ (本金 + 赠送)⌋，本金拿剩下的（`storedTake`）；退回时本金那份 = ⌊退的 × 本单本金 ÷ 本单合计⌋，赠送拿剩下的（`creditGiveBack`）。不设税、服务费，没有活动；顾客没有退款余额。

| 步骤 | 凭证 | 顾客本金 | 顾客赠送 | 订单 `credit_paid`（本金 + 赠送） |
|---|---|---|---|---|
| 充值 1,000.00 送 200.00 | `topup` | 1,000.00 | 200.00 | — |
| 08 桌扫码，登录的手机送第一轮：盐酥鸡 204.00 + 卤肉饭 159.00 + 冰柠檬茶 69.00 + 白饭 24.00 = **456.00**；送厨不扣 | 不记 | 1,000.00 | 200.00 | 0 |
| 顾客点“用余额买单 ₱456.00”：赠送 ⌊45600 × 20000 ÷ 120000⌋ = **76.00**，本金 456.00 − 76.00 = **380.00** | `stored_spend` 456.00 | **620.00** | **124.00** | 456.00（380.00 + 76.00） |
| 同一个键再点一次：回第一次的结果 | 不记 | 620.00 | 124.00 | 456.00 |
| 还没有要付的再点（应付都付了）：`CREDIT_NONE` | 不记 | 620.00 | 124.00 | 456.00 |
| 第二轮芒果冰沙 99.00 + 白饭 24.00 = **123.00**，应付 **579.00**；看到的金额写错（120.00）`CREDIT_CHANGED` 不记；点“用余额付剩下的 ₱123.00”：赠送 ⌊12300 × 12400 ÷ 74400⌋ = **20.50**，本金 **102.50** | `stored_spend` 123.00 | **517.50** | **103.50** | 579.00（482.50 + 96.50） |
| 结账抹零 4.00（579.00 → **575.00**），多付的 4.00 退回：本金 ⌊400 × 48250 ÷ 57900⌋ = ⌊333.3⌋ = **3.33**，赠送 4.00 − 3.33 = **0.67** | `stored_return` 4.00 | **520.83** | **104.17** | **575.00**（479.17 + 95.83） |

- 结账：还要收 **0**，付款方式“店铺余额”（`pay_type` = `credit`）；顾客剩 520.83 + 104.17 = 625.00 = 1,200.00 − 575.00
- 关台以后再点“用余额买单”：`TABLE_SESSION_CLOSED`，不记
- 账本上这张单：`stored_spend` −579.00、`stored_return` +4.00，净 **−575.00** = `credit_paid`（W4），本金、赠送分开相等（W11）；每一步 `checked`，最后 `walletClean`

### B-S66 顾客授权自动用余额，每单上限 1,000.00，超过的用验证码补扣（`TestBalanceSampleAutoSpend`，凭证 `topup`、`stored_spend`，规则 W4、W11、W55、W56；docs/BALANCE_FIRST_DESIGN.md 第 4.7 节）

付款时优先用余额第三批。不加新凭证种类：扣还是 `stored_spend`（键 `sspend:单号:n`）。赠送那份 = ⌊扣的 × 赠送 ÷ (本金 + 赠送)⌋（`storedTake`）。不设税、服务费、包装费，没有活动；配送费 69.00；顾客没有退款余额。

| 步骤 | 凭证 | 顾客本金 | 顾客赠送 | 订单 `credit_paid`（本金 + 赠送） | 骑手收 |
|---|---|---|---|---|---|
| 充值 1,500.00 送 300.00 | `topup` | 1,500.00 | 300.00 | — | — |
| 顾客打开“店员代我下单时自动用余额”：填 2,500.00 超过门店最高 2,000.00 回 `AUTO_OVER_MAX`；填 1,000.00 打开；店员查余额看到 1,800.00（赠送 300.00）、“每单最多 1,000.00” | 不记 | 1,500.00 | 300.00 | — | — |
| 外卖下单 套餐 1,211.00 + 配送 69.00 = **1,280.00**，按授权；店员以为能付 1,280.00 回 `CREDIT_CHANGED`，不下单 | 不记 | 1,500.00 | 300.00 | — | — |
| 按授权扣到上限 min(1,280.00, 1,000.00) = **1,000.00**：赠送 ⌊100000 × 30000 ÷ 180000⌋ = ⌊16666.67⌋ = **166.66**，本金 1,000.00 − 166.66 = **833.34** | `stored_spend` 1,000.00 | **666.66** | **133.34** | 1,000.00（833.34 + 166.66） | 1,280.00 − 1,000.00 = **280.00** |
| 订单详情再按授权扣：已经到上限，`CREDIT_AUTO_USED` | 不记 | 666.66 | 133.34 | 1,000.00 | 280.00 |
| 顾客回了验证码，扣剩下的 **280.00**：赠送 ⌊28000 × 13334 ÷ 80000⌋ = ⌊4666.9⌋ = **46.66**，本金 280.00 − 46.66 = **233.34** | `stored_spend` 280.00 | **433.32** | **86.68** | **1,280.00**（1,066.68 + 213.32） | **0** |

- 顾客收到两条消息：用你的余额付了 **₱1000**、余额剩 **₱800**；用你的余额付了 **₱280**、余额剩 **₱520**（520.00 = 1,800.00 − 1,280.00）
- 顾客的“店铺余额”页“不用验证码扣的记录”一条：这张单 −1,000.00
- 门店账户：`store_topup` −1,500.00、`store_bonus` −300.00、`store_stored_sales` +1,280.00
- 账本上这张单：两张 `stored_spend` −1,000.00、−280.00，净 **−1,280.00** = `credit_paid`（W4），本金、赠送分开相等（W11）；第一张挂按授权扣的记录（W56：1,000.00 ≤ 上限 1,000.00，消息有），第二张挂验证码（W55）；每一步 `checked`，最后 `walletClean`
- 店主把门店最高改成 100.00（`TestBalanceFirstAutoSpendLimits`，顾客本金 200.00、赠送 40.00、授权 150.00）：自取饭 281.00 按 100.00 扣：赠送 ⌊10000 × 4000 ÷ 24000⌋ = ⌊1666.7⌋ = **16.66**、本金 **83.34**；门店最高改成 0：按授权下单照下、标余额待确认、不扣，顾客也打不开（`AUTO_OFF_AT_STORE`）

### B-S67 顾客自己下单用余额，取餐前加单，加的部分也先用余额，再退掉加的（`TestBalanceSampleAddonFromBalance`，凭证 `stored_spend`、`stored_return`，规则 W4、W11、W57、W58；docs/BALANCE_FIRST_DESIGN.md 第 4.2、4.3 节）

自取单（方案里写的是外卖，算法一样；自取没有配送费，数字不变）。充值 500.00 送 50.00，没有退款余额、没有活动。

| 步骤 | 凭证 | 顾客本金 | 顾客赠送 | 订单 `credit_paid`（本金 + 赠送） |
|---|---|---|---|---|
| 结算页便当 **260.00**，默认用余额：赠送 ⌊26000 × 5000 ÷ 55000⌋ = ⌊2363.6⌋ = **23.63**，本金 **236.37** | `stored_spend` 260.00 | **263.63** | **26.37** | 260.00（236.37 + 23.63） |
| 店里接单后顾客加单奶茶 **85.00**，加单页默认用余额，等店里确认；别的顾客看这张单的加单页余额是 0；看到的金额不对 `CREDIT_CHANGED`、没登录 `PHONE_NOT_VERIFIED` | 不记 | 263.63 | 26.37 | 260.00 |
| 店里确认加单，应付 **345.00**：赠送 ⌊8500 × 2637 ÷ 29000⌋ = ⌊772.9⌋ = **7.72**，本金 85.00 − 7.72 = **77.28** | `stored_spend` 85.00 | **186.35** | **18.65** | 345.00（313.65 + 31.35） |
| 店里做不了奶茶，退货（店铺原因）85.00：本金 ⌊8500 × 31365 ÷ 34500⌋ = ⌊7727.4⌋ = **77.27**，赠送 85.00 − 77.27 = **7.73** | `stored_return` 85.00 | **263.62** | **26.38** | **260.00**（236.38 + 23.62） |

- 加单后取餐时付 **0**；退货后仍是 0
- 顾客最后 263.62 + 26.38 = 290.00 = 550.00 − 260.00
- 账本上这张单：扣 345.00、退 85.00，净 **−260.00** = `credit_paid`；每一步 `checked`，最后 `walletClean`
- 还没接单的单加单立刻生效，余额当场付加出来的部分（`TestBalanceFirstAddonAtOnce`：85.00 = 本金 77.28 + 赠送 7.72）；店员替顾客加单不用余额

### B-S68 拒绝的什么都不记（规则 W55、W56、W58；第一条在 `TestBalanceSampleTablePaysTwice` 后半，第二条接着 B-S66，第三条 `TestBalanceFirstPayCode`）

- 扫码同一桌，另一位顾客（充 300.00 送 30.00）在 B-S65 的顾客用了余额以后打开账单：看到“这桌已用 ……的余额付款”（手机号打码，看不到全号），点“用余额买单”回 `CREDIT_OTHER_CUSTOMER`，不记凭证，两位顾客的余额都不变
- 顾客关了授权以后（B-S66 接着）店员再按授权下单 1,280.00：给 `CREDIT_NO_CONSENT` 的提示，订单照下、标“余额待确认” `credit_wanted` = min(520.00, 1,280.00) = **520.00**，不记凭证（第三批）
- 付款码（第三批）：第一位顾客（本金 200.00、赠送 40.00）输错回 `OTP_INVALID`，用对的付自取饭 281.00：赠送 ⌊24000 × 4000 ÷ 24000⌋ = **40.00**、本金 **200.00**，到店付 **41.00**；同一个码再用回 `OTP_INVALID`，余额用完再要码回 `CREDIT_NONE`。第二位顾客（本金 200.00、赠送 40.00）：换了新码以后的旧码、过期的码、别家店的单都回 `OTP_INVALID`；10 分钟内输错 5 次以后对的也回 `PAY_CODE_LOCKED`，也拿不到新码；余额不变（本金 200.00、赠送 40.00）
- 每一步后 `walletClean`，账本上没有多出来的凭证

### B-S70 外卖下单页显示的“余额付多少、还要收多少”是后端算的（`TestBalanceSampleBS70_DeskQuoteSaysWhatTheBalancePays`，凭证 `refund`、`spend`，规则 W4、W56；docs/BALANCE_FIRST_DESIGN.md 第 4.6 节，PRICING_CHECK.md 第 5 节第 6 点，审查 21f1e0c F02-16）

不加新凭证种类，不改记账。外卖下单页原来自己拿“应付 − 余额”算给店员看、印给顾客；现在报价（`StaffQuote`）带一份 `desk`（`DeskMoney`）：请求里的 `credit_plan` 说店员打算怎么用余额（`now` 验证码或付款码、`auto` 长期同意、`later` 余额待确认）和查余额时看到的余额、每单上限，后端用 `pricing.DeskCredit` 算，页面只显示。报价不记账、不再查一次余额（每次查都进审计）。

SB-S1 的店（马卡蒂 CBD 配送费 49.00，不设税、服务费、包装费，没有活动），现金向下凑到 ₱1；顾客前一单退了 **100.00** 进店铺余额（`refund`）。珍珠奶茶 165.50 + 49.00 = **214.50**。

| 店员怎么选 | 余额现在付 | 等确认再付 | 还要收 | 骑手收现金 |
|---|---|---|---|---|
| 不用余额 | 0 | 0 | **214.50** | 向下凑到 ₱1：**214.00** |
| 验证码（看到余额 100.00） | min(214.50, 100.00) = **100.00** | 0 | 214.50 − 100.00 = **114.50** | **114.00** |
| 长期同意，每单上限 80.00 | min(100.00, 80.00) = **80.00** | 0 | 214.50 − 80.00 = **134.50** | **134.00** |
| 余额待确认 | 0 | **100.00** | **214.50**（码来以前） | **214.00** |
| 验证码，余额 500.00 | min(214.50, 500.00) = **214.50** | 0 | 0 | 0 |
| GCash 预付 | 0 | 0 | 0 | 0 |

- `how` 写别的回 `VALIDATION`
- 顾客打开长期同意、每单上限 80.00；店员查余额看到 100.00、上限 80.00，照报价下单（`credit_expected` = 报价的 80.00）：`spend` **80.00**，订单 `credit_paid` = **80.00**、门口要收 **134.50**、收现金 **134.00**，和报价一样；顾客余额 100.00 − 80.00 = **20.00**
- 账本上这张单：`spend` −80.00 = `credit_paid`（W4），按授权扣的不超过上限（W56）；`checked`，最后 `walletClean`

### B-S71 桌台收款面板：按钮上写用余额付多少就扣多少，谁付过由服务器说（`TestBalanceSampleBS71_TableBalancePaysWhatThePanelSays`，凭证 `topup`、`stored_spend`，规则 W4、W11、W20、W55、W58；docs/BALANCE_FIRST_DESIGN.md 第 4.5 节，审查 21f1e0c F02-3、F02-5）

不加新凭证种类，不改记账。原来店员在桌台面板上选了折扣（结账时才保存），余额按钮写的是打折后的数，服务器按没打折的整张单扣，折扣也丢了。现在按钮上的数跟着请求走（`expect`），服务器正好扣这么多；扣完折扣留着，结账时一起保存。

不设税、服务费、包装费、活动的店，储值“充 1,000 送 200”。顾客甲充了一次：本金 **1,000.00**、赠送 **200.00**；顾客乙另有 300.00 + 30.00。06 桌店员点了双人套餐 2 × 500.00 = **1,000.00**。

| 步骤 | 记账 | 订单 | 甲的余额（本金 / 赠送） |
|---|---|---|---|
| 收银员选 9 折（只预览，不保存）：1,000.00 × 90% = **900.00** | 无 | 应付还是 1,000.00（已保存的） | 1,000.00 / 200.00 |
| 查甲的号码，面板写“用余额付 ₱900.00”；甲出示付款码，请求带 `expect` 900.00 | `stored_spend` 900.00：赠送 ⌊900.00 × 200.00 ÷ 1,200.00⌋ = **150.00**，本金 **750.00** | 已用余额付 **900.00** | **250.00 / 50.00** |
| 面板问“谁的余额付过”：甲不是扫码顾客，照样说出来 | 无 | `payer` = 甲（号码打码），付了 900.00 | |
| 乙的余额再付这张单 | 拒 `CREDIT_OTHER_CUSTOMER`，不记 | | 乙 300.00 / 30.00 不动 |
| 另一台电脑的面板还写着“用余额付 ₱900.00”（其实只差 100.00 了），带 `expect` 900.00 | 拒 `CREDIT_CHANGED`，回现在能扣 **100.00**，不记；`expect` 写 0 拒 `VALIDATION` | | 250.00 / 50.00 |
| 带着 9 折结账，页面上的应付 900.00 | 无新凭证（900.00 已经付过） | 应付 **900.00** = 余额付 900.00，付款方式“余额” | 250.00 / 50.00 |

07 桌走面板上不写金额的那个入口（余额要等顾客的码来了才知道），请求带 `due`：小食拼盘 **200.00**，9 折预览 **180.00**，甲出示付款码。

| 步骤 | 记账 | 订单 | 甲的余额 |
|---|---|---|---|
| `due` 写 0 | 拒 `VALIDATION` | | 250.00 / 50.00 |
| `due` 180.00：min(应付 200.00, 180.00, 余额 300.00) = **180.00**（原来扣 200.00） | `stored_spend` 180.00：赠送 ⌊180.00 × 50.00 ÷ 300.00⌋ = **30.00**，本金 **150.00** | 已用余额付 180.00 | **100.00 / 20.00** |
| 带着 9 折结账 | 无新凭证 | 应付 **180.00** = 余额付 180.00 | 100.00 / 20.00 |

- 两张单各自：`stored_spend` 的净额 = `credit_paid`（W4），本金、赠送分开相等（W11）；操作人是店员，每张都挂着同一张单、甲用掉的付款码（W55）；只有甲的账户动过（W58）；每一步 `checked`，最后 `walletClean`

### B-S72 借了钱以后又被罚款：罚款跟当月工资扣一次，以后每月照借款约定扣（`TestBalanceSampleBS72_LoanThenFineOnThePayroll`，凭证 `staff_advance`、`staff_fine`、`staff_payroll`，规则 W28、W33、W35；docs/STAFF_REQUEST_DESIGN.md 第 7.6 节，审查 21f1e0c B05+B06+B07+B08-1）

不加新凭证种类，不改记账，改的是月结单“建议从工资扣多少”怎么算。往来账是一个余额，建议扣款把“现在欠的”从最新的欠款往回对；罚款是在借款之后记的，所以每个月都先被当成“还欠着的罚款”，把它的 100.00 从借款能扣的数里挤掉。现在选了“工资里扣”的罚款只在它生效的那个月算一次（月结单的“罚款”那一栏），过了那个月就不再占欠款。

小林借 **1,000.00**，约定每月从工资扣 **500.00**，店主批、钱箱付；之后店主开了一张 **100.00** 的罚款单（工资里扣），小林说明、店主复核维持。阿成反过来：先被罚 100.00，再借 1,000.00。两人都欠 **1,100.00**。

| 月结单 | 建议从工资扣 | 结了以后还欠 | 改之前 |
|---|---|---|---|
| 当月 | 借款 500.00 + 当月罚款 100.00 = **600.00** | 1,100.00 − 600.00 = **500.00** | 600.00（一样） |
| 下个月 | 借款还欠 500.00，约定 500.00：**500.00** | **0** | 小林 **400.00**（罚款又占了 100.00），还欠 100.00 |
| 再下个月 | 不欠了：**0** | 0 | 小林 0：那 100.00 一直欠着，月结单再也不提 |

阿成（先罚后借）改之前就是 600.00、500.00、0，现在也是；小林和他一样了。

- 每次“已结”一张 `staff_payroll`：员工那一行 +扣的数，`store_staff_payroll` −扣的数（W33）；两个月合计 600.00 + 500.00 = **1,100.00** = 借的 1,000.00 + 罚的 100.00
- 每个月结完 `staffChecked`（W28、W33、W35），最后 `walletClean`

### ZL-S1、ZL-S2 找零存进储值本金，下一单用掉，剩下的退现金（`TestPricingSampleZLS1_ChangeStored`，凭证 `change_in`、`stored_spend`、`stored_cashout`，规则 W9、W14、W59、W60、W62；PRICING_CHECK.md 规则 LQ13–LQ16、同名样例）

免找零样例的店（菲律宾，每单最多存 999.00，储值上限 50,000.00）。顾客一开始余额 0。

| 步骤 | 顾客储值本金 | `store_change` | `store_stored_sales` | `store_cashout` |
|---|---|---|---|---|
| 430.00 的单说用 ₱1,000、全存，送达给 1,000.00：`change_in` 1,000.00 − 430.00 = **570.00** | 570.00 | −570.00 | | |
| 同一单再确认一次：同一个键，不再记 | 570.00 | −570.00 | | |
| 下一单 415.50 全用本金付（`stored_spend`） | 154.50 | −570.00 | +415.50 | |
| 到店退储值，顾客原因（`stored_cashout`）：从没送过赠送，扣回 0，退 **154.50** | 0 | −570.00 | +415.50 | +154.50 |

- 每一步门店那边加起来 = 顾客那边的负数；最后 −570.00 + 415.50 + 154.50 = **0**
- 找零存入不是充值：对账储值一节“充值”0、“找零存入”570.00（1 张）；没有赠送，所以退储值没有可扣回的（W14）
- 钱箱：骑手交回 1,000.00（订单现金 430.00 + 找零存入 570.00），退储值 −154.50，应有 **845.50**

### ZL-S6 余额先付，门口剩下的找零再存（`TestBalanceSampleChangeAfterBalance`，凭证 `refund`、`spend`、`change_in`，规则 W9、W59、W62）

同一家店。

- 自取单 381.00 现金付，退 120.00 进余额：退款余额 +120.00，`store_refund` −120.00
- 外卖单 430.00：余额先付 120.00（`spend`：退款余额 −120.00，`store_sales` +120.00），门口要收 **310.00**；说用 ₱500、全存；备零钱 0
- 送达给 500.00：收 310.00，`change_in` 500.00 − 310.00 = **190.00**：储值本金 +190.00，`store_change` −190.00。订单付清 430.00，其中余额 120.00
- 顾客：退款余额 0、储值本金 **190.00**。门店：`store_refund` −120.00 + `store_sales` +120.00 + `store_change` −190.00 = **−190.00**
- 骑手交回 310.00 + 190.00 = **500.00**；钱箱应有 = 柜台 381.00 + 订单现金 310.00 + 找零存入 190.00 = **881.00**（退进余额的 120.00 没出钱箱）

### ZL-S7 存不了的什么都不记（`TestPricingSampleZLS7_Limits`，规则 W60；数字见 PRICING_CHECK.md 同名样例）

超过每单上限（`CHANGE_TOO_BIG`）、超过储值上限（`STORED_CAP`）、店铺关了开关后新选的、顾客账户冻结、国家没开（`CHANGE_OFF`）：下单的没有订单，送达的没送达、没收款、没凭证。骑手改成找纸币或找现金以后才记：80.00 给 2,000.00 找纸币 → `change_in` **20.00**；冻结的 → 不记。最后全账本检查通过。

### ZL-S12 国家现金表没核对也能存（`TestPricingSampleZLS12_TableNotChecked`，凭证 `change_in`，规则 W59、W60、W62；步骤见 PRICING_CHECK.md 同名样例）

430.00 的单，店员填 434.50、全存。顾客储值本金 0 → **4.50**，门店 `store_change` 0 → **−4.50**，合计 0；1 张 `change_in`。填 2,000.00（要存 1,570.00 > 999.00）、选“找纸币、零头存”都拒绝，什么都不记。

### ZL-S9 全连锁通用：马卡蒂存的找零在 BGC 用（`TestBalanceSampleChangeChain`，凭证 `change_in`、`stored_spend`，规则 W47、W49、W50、W59、W62）

B-S39 那样的连锁（比索全连锁通用）。马卡蒂店没有税、服务费、包装费。

- 马卡蒂外卖单 330.00 + 配送费 69.00 = **399.00**，说用 ₱500、全存：送达给 500.00，`change_in` 500.00 − 399.00 = **101.00** 记在**商户账本**：全连锁钱包的储值本金 +101.00，商户的 `store_change` −101.00，凭证的门店是马卡蒂；马卡蒂自己的账本没有东西。消息写“全部门店都能用”
- BGC 自取单 330.00：钱包付 **101.00**（`stored_spend` 本金 −101.00，`store_stored_sales` +101.00），还要付 229.00
- 店间往来：马卡蒂收进 101.00（往来 **−101.00**），BGC 用掉 101.00（往来 **+101.00**），合计 0；顾客手里 0

### ZL-S8 核款前更正：骑手把 ₱500 填成了 ₱1,000（`TestBalanceSampleZLS8_FixBeforeCount`、`TestBalanceSampleZLS8_SpentMeanwhile`、`TestChangeFixMoreAndWay`，凭证 `change_in`、`change_revoke`，规则 W59–W62；PRICING_CHECK.md LQ13、LQ16）

ZL-S1 的店和单（430.00，顾客选了全存）。顾客实际给的是 ₱500，骑手填成了 ₱1,000。

**一、顾客还没用这笔余额**

| 步骤 | 核款记录：给的 / 存的 / 找的 | 顾客储值本金 | `store_change` | 骑手应交回 |
|---|---|---|---|---|
| 送达，骑手填 1,000.00：`change_in` 1,000.00 − 430.00 = **570.00** | 1,000.00 / 570.00 / 0 | 570.00 | −570.00 | 430.00 + 570.00 = 1,000.00 |
| 先看结果（不落库）：该存 500.00 − 430.00 = 70.00，收回 570.00 − 70.00 = 500.00 | 不变 | 570.00 | −570.00 | 1,000.00 |
| 确认更正成 500.00、全存：`change_revoke` **500.00** | 500.00 / 70.00 / 0 | **70.00** | **−70.00** | 430.00 + 70.00 = **500.00** |
| 同一次请求重发、和现在一样的再改（`CHANGE_FIX_SAME`）：什么都不记 | 不变 | 70.00 | −70.00 | 500.00 |
| 骑手交回 500.00，核款通过；之后再更正回 `CHANGE_FIX_CLOSED` | 不变 | 70.00 | −70.00 | 0 |

- 更正要写原因（其他要写说明）；给的少于门口要收回 422；顾客收到消息：存入改为 70.00（原来记的 570.00），现在余额 70.00
- 更正记录 1 条：存的 570.00 → 70.00，挂那张 `change_revoke`

**二、顾客已经用掉一部分**：更正前顾客下了第二单 366.50 + 49.00 = **415.50**，全用余额付（`stored_spend`），本金剩 570.00 − 415.50 = **154.50**。

| 步骤 | 核款记录：给的 / 存的 / 找的 / 收不回 | 顾客储值本金 | `store_change` | `store_stored_sales` |
|---|---|---|---|---|
| 更正前 | 1,000.00 / 570.00 / 0 / 0 | 154.50 | −570.00 | +415.50 |
| 更正成 500.00：该收回 500.00，顾客只剩 154.50，`change_revoke` **154.50** | 500.00 / **415.50** / 0 / **345.50** | **0** | **−415.50** | +415.50 |

- 存的 570.00 − 154.50 = **415.50**，其中该存的只有 70.00，**345.50** 收不回（顾客已经花在第二单上）
- LQ13：给的 500.00 + 收不回的 345.50 = 收的 430.00 + 存的 415.50 + 找的 0
- 门店那边：`store_change` −415.50 + `store_stored_sales` +415.50 = 0 = 顾客那边 0 的负数
- 骑手应交回 430.00 + 415.50 = **845.50**，手里只有顾客给的 500.00：交回 500.00 核款记“有差异”，差 **345.50** 是骑手填错造成的，记在骑手名下

**三、同一张单连着更正**（`TestChangeFixMoreAndWay`）：骑手填的是 ₱500、全存（存 70.00）。

| 第几次 | 改成 | 存的 | 凭证 | 顾客储值本金 |
|---|---|---|---|---|
| 送达 | 给 500.00、全存 | 70.00 | `change_in` 70.00 | 70.00 |
| 1 | 其实给了 1,000.00、全存 | 570.00 | 第二张 `change_in` **500.00** | 570.00 |
| 2 | 找的是纸币：找 550.00、存 20.00 | 20.00 | `change_revoke` **550.00** | 20.00 |
| 3 | 全找了现金 | 0 | `change_revoke` **20.00** | 0 |
| 4 | 其实给的刚好 430.00，没有找零 | 0 | 不记凭证 | 0 |

- 4 条更正记录，一条接一条；改成给 ₱2,000、全存（1,570.00 超过每单 999.00）回 `CHANGE_TOO_BIG`，什么都不记；最后骑手应交回 **430.00**

### 改坏了能抓到（`TestBalanceChangeCheckCatchesTampering`，规则 LQ13、LQ14、W59–W62）

ZL-S4 找纸币那张（430.00 给 500.00，找 50.00、存 20.00）：

- 数据库约束直接拒绝：存的多于给的、有找零却没写给了多少、存的超过记下的每单上限、存了却没写给法、给法写找现金却有存入、写全存却有找回；订单上有给法却没有面额、不认识的给法
- 把核款记录的存入改成 19.00、找回改成 51.00：W59（账本是 20.00）
- 把这张单改成自取：W60
- 把门店的 `store_change` 余额改掉 1.00：W62
- 让这张单的核款记录消失（凭证挂在没收过门口现金的单上）：W59
- 规则表：拿充值凭证（`topup`）往 `store_change` 记，数据库拒绝；同样两个账户之间只有 `change_in`、`change_revoke` 记得进去。多记一张 1.00 的 `change_in`（核款记录还是 20.00）：W59；用 `change_revoke` 冲掉以后 W59、W62 通过，但这两张凭证没有更正记录：**W61**（逐单和全账本都报）；补上两条更正记录（存的 20.00 → 21.00 → 20.00）以后全部通过
- 顾客选的是找现金、门口却存了 20.00，没有“门口同意”的记号：LQ14；记了“同意”可给法并不比顾客选的存得多：LQ14
- 更正记录写的金额比它的凭证多、最后一条更正和核款记录对不上、更正记录自己加不起来、核款记录有“收不回”却没有更正、更正记在核款之后：都是 W61
- 数据库约束直接拒绝：收不回的多于存的、存的变了却不挂凭证的更正记录、不认识的更正原因

### B-S73 平台服务费账：两张记、两张退回（`TestBalanceSamplePlatformFee`，凭证 `fee_charge`、`fee_return`，规则 W47、W63、W64、W68；PRICING_CHECK.md FW5–FW8、样例 FW-S1、FW-S2、FW-S6）

样例门店“马卡蒂小馆”（包装费 10.00、配送费 49.00，没有税）：饭 120.00 + 面 130.00 × 2 = 380.00，应付 439.00，计费金额 390.00。默认费率商城单 5%、店铺链接单 0.5%。

| 步骤 | 凭证 | `fee_due` | `fee_charged` | 相加 | 记完后欠 |
|---|---|---|---|---|---|
| 商城单送达：390.00 × 5% | `fee_charge` | +19.50 | −19.50 | 0 | **19.50** |
| 店铺链接单送达：390.00 × 0.5% | `fee_charge` | +1.95 | −1.95 | 0 | **21.45** |
| 商城单退饭 120.00：270.00 × 5% = 13.50，退回 19.50 − 13.50 | `fee_return` | −6.00 | +6.00 | 0 | **15.45** |
| 商城单剩下的全退：服务费 0，再退回 | `fee_return` | −13.50 | +13.50 | 0 | **1.95** |

- 最后 `fee_due` = **+1.95**，`fee_charged` = **−1.95**，相加 0（W63）；商城单现在的服务费 0 = 19.50 − 6.00 − 13.50，店铺链接单 1.95，两张单之和 1.95 = 欠的（W63、W64）
- 幂等键：`fee_charge:订单id`、`fee_return:订单id:退款id`；四张凭证都写这家门店、记在商户账本（`merchant_id`，账本号 −商户号）、币种 PHP；两张 `fee_return` 各挂自己的那次退款
- 账本的时区 = 门店的时区（这个商户没有全连锁钱包，第一次开服务费账户时写下）
- 顾客的钱、门店的钱包账户一分没动：两张订单的应付还是 439.00，退款照旧按 PRICING_CHECK.md 的规则退给顾客
- 数据库直接拒绝（W68）：改、删服务费的明细，删凭证，不记凭证直接改 `fee_due` 的余额；拿充值凭证（`topup`）往服务费账户记；两行加起来不是 0 的 `fee_charge`；写别的商户的门店；改账本的时区；把 `order_fees.fee` 改得和 `charged − returned` 对不上；改、删已有的费率

### B-S74 付服务费：付一部分、多付预存、预存抵下一单（`TestBalanceSampleFeePay`，凭证 `fee_charge`、`fee_pay`，规则 W63–W65；docs/PLATFORM_FEE_DESIGN.md 第 10 节 FW-S8）

样例门店同 B-S73（商城自取单 390.00 × 5% = 19.50）。

| 步骤 | 凭证 | `fee_due` | `fee_charged` | `fee_received` | 记完后欠 |
|---|---|---|---|---|---|
| 两张商城单取走：19.50 × 2 | `fee_charge` × 2 | +39.00 | −39.00 | | **39.00** |
| 店主提交“转了 30.00” | 不记 | | | | 39.00（1 笔待确认） |
| 平台确认到账 30.00：39.00 − 30.00 | `fee_pay` | −30.00 | | +30.00 | **9.00** |
| 再提交 1,009.00，平台确认：9.00 − 1,009.00 | `fee_pay` | −1,009.00 | | +1,009.00 | **−1,000.00**（预存 1,000.00） |
| 第三张商城单取走：−1,000.00 + 19.50 | `fee_charge` | +19.50 | −19.50 | | **−980.50**（预存 980.50） |

- 最后 `fee_due` = **−980.50**，`fee_charged` = **−58.50**，`fee_received` = **+1,039.00**，相加 0（W63）；三张单的服务费 19.50 × 3 = 58.50 = 记的累计
- 提交的那一刻只记下“当时欠 39.00”（第二笔是 9.00），账上一分没动；确认以后页面上“上次付款”是 1,009.00、没有待确认
- 同一个键再点一次确认不重记；换一个键再点回 `FEE_PAY_DECIDED`；不带键回参数错误
- 幂等键 `fee_pay:付款id`，凭证写提交付款的那家门店、记在商户账本

### B-S75 到账金额和提交的不一样、确认错了撤销、退回、撤回（`TestBalanceSampleFeePayTakenBack`，凭证 `fee_pay`、`fee_pay_revoke`，规则 W63、W65）

| 步骤 | 凭证 | `fee_due` | `fee_received` | 记完后欠 |
|---|---|---|---|---|
| 两张商城单取走 | `fee_charge` × 2 | +39.00 | | **39.00** |
| 店主提交 39.00，实际到账 35.00，平台按 35.00 确认并写原因：39.00 − 35.00 | `fee_pay` | −35.00 | +35.00 | **4.00** |
| 发现是别的商户的转账，撤销：4.00 + 35.00 | `fee_pay_revoke` | +35.00 | −35.00 | **39.00** |
| 店主又提交一笔，平台查不到这笔转账，退回并写原因 | 不记 | | | 39.00 |
| 店主再提交一笔，自己撤回 | 不记 | | | 39.00 |

- 最后 `fee_due` = **+39.00**，`fee_charged` = **−39.00**，`fee_received` = **0**
- 确认的金额和提交的不一样，不写原因不让确认；撤销、退回也必须写原因；撤销是另记一张反方向的凭证，原来那张不动，`reverses` 指向它
- 已确认的不能退回、不能撤回；已撤销的不能再撤销；别的门店（别的商户）的店主撤不了这笔

### B-S76 平台减免、更正、记收款、退预存，各自的上限（`TestBalanceSampleFeeChanges`，凭证 `fee_waive`、`fee_adjust`、`fee_pay`、`fee_refund`，规则 W63、W65、W67）

| 步骤 | 凭证 | `fee_due` | `fee_charged` | `fee_received` | `fee_waived` | 记完后欠 |
|---|---|---|---|---|---|---|
| 两张商城单取走 | `fee_charge` × 2 | +39.00 | −39.00 | | | **39.00** |
| 减免 9.00：39.00 − 9.00 | `fee_waive` | −9.00 | | | +9.00 | **30.00** |
| 少记了 5.00，更正补收：30.00 + 5.00 | `fee_adjust` | +5.00 | −5.00 | | | **35.00** |
| 第二张单多记了 10.00，更正少收：35.00 − 10.00（这张单剩 19.50 − 10.00 = 9.50） | `fee_adjust` | −10.00 | +10.00 | | | **25.00** |
| 商户当面给了 125.00 现金，平台记收款：25.00 − 125.00 | `fee_pay` | −125.00 | | +125.00 | | **−100.00**（预存 100.00） |
| 退给商户 60.00：−100.00 + 60.00 | `fee_refund` | +60.00 | | −60.00 | | **−40.00**（预存 40.00） |

- 最后 `fee_due` = **−40.00**，`fee_charged` = **−34.00**（39.00 + 5.00 − 10.00），`fee_received` = **+65.00**（125.00 − 60.00），`fee_waived` = **+9.00**，相加 0（W63）；两张订单现在的服务费 19.50 + 9.50 = 29.00，加上不挂订单的更正 5.00 = 34.00 = 记的累计
- 上限（多一分就拒绝，错误里带最多能做多少）：欠 30.00 时减免 31.00 → `FEE_WAIVE_OVER`，最多 30.00；第二张单剩 9.50 时再少收 9.51 → `FEE_ADJUST_OVER`，最多 9.50；不写订单、少收 5.01 → `FEE_ADJUST_OVER`，最多 5.00（以前不写订单补收过 5.00）；预存 40.00 时退 40.01 → `FEE_REFUND_OVER`，最多 40.00
- 每一笔都要写原因（2 到 200 个字），凭证的备注就是原因，平台操作记录里各有一条（W67）；同一个键再按一次不重记
- 平台记的收款直接是“已确认”，和商家提交再确认的记法一样（`fee_pay`）
- 2026-12-25 规则改了（FW15，审查 d70f746 B44-3）：少收要指明订单。这个样例的 10.00 原来不写是哪张单、上限是记的累计 34.00，现在写明是第二张单，上限是那张单的 9.50 和不写订单的 5.00；每张凭证、五个账户的数没有变

### B-S77 （已作废）平台券月结款自动抵服务费

2026-12-24 brian 改了规则：顾客用平台券减掉的钱是**商家的余额**，不能自动抵拖欠的服务费，只能由平台管理员手动转（两边各记一笔、各带备注）。这个样例验的“写月结单时自动抵、全抵自动结清、标记已付款”三件事都不存在了，测试 `TestBalanceSampleFeeOffset` 换成了 B-S82、B-S83；编号留着不再用。这不是原来的算法算错了：当时是照方案 Q14 写的，现在规则变了。

### B-S78 欠到上限停用、付一部分不恢复、付清恢复（`TestBalanceSampleFeeLock`，凭证 `fee_charge`、`fee_pay`，规则 W63、W65、W69；PRICING_CHECK.md 的 FW12–FW14、样例 FW-S7；docs/PLATFORM_FEE_DESIGN.md 第 9.3 节）

一家菲律宾的店，商城单 5%。平台给这个商户单独设了上限 **50.00**（提醒线 70% = 35.00、90% = 45.00；测试里不用整个货币的上限，免得碰到别的测试的店）。都是商城自取单：商品 390.00 的服务费 390.00 × 5% = **19.50**，商品 130.00 的 130.00 × 5% = **6.50**。单 5、单 6 在停用前就下了，先不交付。

| 步骤 | 凭证 | `fee_due` | `fee_charged` | `fee_received` | 记完后欠 | 占上限 | 状态 |
|---|---|---|---|---|---|---|---|
| 单 1（390.00）取走 | `fee_charge` | +19.50 | −19.50 | | **19.50** | 39% | 不提醒 |
| 单 2（390.00）取走：19.50 + 19.50 | `fee_charge` | +19.50 | −19.50 | | **39.00** | 78% ≥ 70% | 第一次提醒（`warn1`） |
| 单 3（130.00）取走：39.00 + 6.50 | `fee_charge` | +6.50 | −6.50 | | **45.50** | 91% ≥ 90% | 第二次提醒（`warn2`） |
| 单 4（390.00）取走：45.50 + 19.50 | `fee_charge` | +19.50 | −19.50 | | **65.00** | 65.00 ≥ 50.00 | **停用**（`locked`，原因 `limit`，存下欠 65.00、上限 50.00） |
| 单 5（停用前下的）取走：65.00 + 19.50 | `fee_charge` | +19.50 | −19.50 | | **84.50** | | 停用 |
| 店主提交 60.00，平台确认：84.50 − 60.00 | `fee_pay` | −60.00 | | +60.00 | **24.50** | 49% | **仍停用**（只付了一部分） |
| 店主提交 24.50（这一刻欠的，`due_then` = 24.50） | 不记 | | | | 24.50 | | 停用 |
| 单 6（停用前下的）取走：24.50 + 19.50 | `fee_charge` | +19.50 | −19.50 | | **44.00** | | 停用 |
| 平台确认 24.50：44.00 − 24.50；24.50 ≥ 提交时欠的 24.50，剩下的 19.50 < 50.00 | `fee_pay` | −24.50 | | +24.50 | **19.50** | 39% | **恢复**（`unlocked`，原因 `paid`） |

- 最后 `fee_due` = **+19.50**，`fee_charged` = **−104.00**（19.50 × 5 + 6.50），`fee_received` = **+84.50**（60.00 + 24.50），相加 0（W63）。一共 8 张凭证：6 张 `fee_charge`、2 张 `fee_pay`；提醒、停用、恢复都**不记凭证**
- 停用期间顾客再来报价：`STORE_CLOSED`（不说原因）；恢复以后同一个报价通过（FW13）
- 停用期间交付的单 5、单 6 照常记服务费，订单的应付、分摊、流水不变（每单 `checked`，FW9）
- 商户收到的事件依次是 `warn1`、`warn2`、`locked:limit`、`unlocked:paid`，各一次；恢复后欠 19.50（39%），提示条什么都不写
- 最后全账本检查通过（`walletClean`，含 W69：停用着的账一定欠着、欠到上限的一定停用着）

### B-S79 连锁店：两家门店一本账，总部付服务费（`TestBalanceSampleFeeHeadOffice`，凭证 `fee_charge`、`fee_pay`，规则 W63–W65；docs/PLATFORM_FEE_DESIGN.md 第 13.4 节）

一个菲律宾的商户，两家门店：总店、二店。商城单 5%，店铺链接单 0.5%。服务费账是商户的一本，不分门店。

| 步骤 | 凭证 | 写在哪家门店 | `fee_due` | `fee_charged` | `fee_received` | 记完后欠 |
|---|---|---|---|---|---|---|
| 总店：商城自取单 200.00 取走，200.00 × 5% | `fee_charge` | 总店 | +10.00 | −10.00 | | **10.00** |
| 二店：店铺链接自取单 300.00 取走，300.00 × 0.5%；10.00 + 1.50 | `fee_charge` | 二店 | +1.50 | −1.50 | | **11.50** |
| 总部老板在总部后台提交 11.50（经总店办理） | 不记 | | | | | 11.50（1 笔等确认） |
| 平台确认 11.50：11.50 − 11.50 | `fee_pay` | 总店 | −11.50 | | +11.50 | **0** |

- 最后 `fee_due` = **0**，`fee_charged` = **−11.50**（10.00 + 1.50），`fee_received` = **+11.50**，相加 0（W63）。一共 3 张凭证：2 张 `fee_charge`（键 `fee_charge:订单id`）、1 张 `fee_pay`（键 `fee_pay:付款id`）
- 经总店读、经二店读，都是这一本：2 家门店、欠 11.50；付款单在总店和二店的“付款记录”里都是同一张
- 总部管全部门店的人读到 3 行（新的在前）：付款 −11.50（之后欠 0）、二店的 1.50（之后欠 11.50）、总店的 10.00（之后欠 10.00）；选“二店”只有二店的 1.50 和付款
- 只管得到二店的人：读到二店的 1.50 和付款两行，读不到总店的 10.00；指名要总店的明细回 404；“记完后欠”是商户那一刻的欠费（11.50），不是二店自己的
- 两张订单 `checked`，最后全账本检查通过（`walletClean`）
### B-S80 商家拼单不成团，余额付的单拒单退回（`TestBalanceSampleGroupRun`，凭证 `spend`、`return`，规则 W1、W4；PRICING_CHECK.md 的 SJ37、样例 SJ-S3；docs/MERCHANT_GROUP_ORDER_DESIGN.md 第 12 节）

一家菲律宾的店，不含税，没有包装费和服务费。顾客 C 先在这家店有退款余额 **300.00**（另一张自取单 360.00 退了 300.00 进余额）。商家发起拼单“送到 Ayala Tower One”，每人配送费 10.00，要 5 单成团。C 在拼单里点牛肉面 180.00，应付 180.00 + 10.00 = **190.00**，全部用余额付。

| 步骤 | 凭证 | C 的退款余额 | `store_sales` | 记完后 C 的余额 |
|---|---|---|---|---|
| C 下单，余额付 190.00 | `spend` | −190.00 | +190.00 | 300.00 − 190.00 = **110.00** |
| 截单只有 3 单（A 100.00、B 270.00 货到付款，C 190.00），不成团，三张单都拒单；C 的单退回余额付的 190.00 | `return` | +190.00 | −190.00 | 110.00 + 190.00 = **300.00** |

- C 的这张单一共 2 张凭证，余额净变化 −190.00 + 190.00 = **0**；A、B 没用余额，不记凭证。拒单以后这张单用余额付的 = 0（W4）
- 拼单本身不记任何凭证：每张单是普通订单，余额照现有的 `spend`、`return` 记，不加新凭证种类
- 每一步订单 `checked`，下单后和拒单后各跑一次全账本检查（`walletClean`）

### B-S81 必须先付款的商家拼单：余额够的自动扣，取消后退回（`TestBalanceSampleGroupRunPayFirst`，凭证 `spend`、`return`，规则 W1、W4；PRICING_CHECK.md 的 SJ44–SJ47、样例 SJ-S5；docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ42–SJ47）

同一家店（不含税，没有包装费和服务费）。顾客 E 先有退款余额 **300.00**（自取单 360.00 退了 300.00 进余额），F 有 **50.00**（自取单 90.00 退了 50.00 进余额）。商家发起拼单“送到 Ayala Tower One”，每人配送费 10.00，**必须先付款**，店铺传了 GCash 收款码。

| 步骤 | 凭证 | E 的退款余额 | F 的退款余额 | `store_sales` | 记完后 |
|---|---|---|---|---|---|
| E 牛肉面 180.00 + 10.00 = 190.00；余额 300.00 够付整张单，没勾也自动付 | `spend` | −190.00 | | +190.00 | E 300.00 − 190.00 = **110.00** |
| F 奶茶 90.00 + 10.00 = 100.00；余额 50.00 不够，不扣；F 没勾、也没转账 | 无 | | 0 | | F 还是 **50.00** |
| D 卤肉饭 ×2 满 300 减 30，280.00，转 GCash、店员点已收款 | 无（转账不进账本，订单记预付 280.00） | | | | |
| 截单：D、E 接单；F 没付，取消，没用过余额 | 无 | | 0 | | F **50.00** |
| 商家取消整个拼单（“厨房停电”），E 的单退回余额付的 190.00 | `return` | +190.00 | | −190.00 | E 110.00 + 190.00 = **300.00** |

- E 的单一共 2 张凭证，余额净变化 −190.00 + 190.00 = **0**；D、F、G（截图店员没收到、取消）的单没有凭证。
- D 的 280.00 是转账，不在余额账本里：取消后订单显示“要退给顾客 280.00”，店员退了照 P6 记（不是余额，不记凭证）。
- 拼单不加新凭证种类；每一步订单 `checked`，自动扣以后、截单以后、取消以后都跑全账本检查（`walletClean`）。

### B-S82 订单一完成，平台券补贴就进商家余额；管理员手动提 500.00 充服务费（`TestBalanceSampleMerchantBalance`，凭证 `mb_coupon`、`mb_to_fee`、`fee_offset`、`mb_payout`，规则 W63、W66、W70、W71；docs/PLATFORM_FEE_DESIGN.md 第 13.6、13.7 节、第 10 节 FW-S9）

brian 2026-12-24 举的例子：商家提现余额 500 元，备注“用于充值商家服务费”；商家服务费这边入账 500 元，备注“商家余额充值”。同一天又定：平台券补贴“改为订单一完成就进入余额”（原来是每月写月结单时整张入账）。

一家菲律宾的店，商城单 5%。四张商城自取单，每张商品 3,900.00，第一张用了平台出的 600.00 券（平台券算进计费金额，FW2）：每张服务费 3,900.00 × 5% = **195.00**，四张 195.00 × 4 = **780.00**。

| 步骤 | 凭证 | `mb_balance` | 另一边 | 商家余额 | `fee_due` | `fee_offset` | 欠服务费 |
|---|---|---|---|---|---|---|---|
| 第一张单取走 | `fee_charge` + `mb_coupon`（键 `mb_coupon:o订单id`） | +600.00 | `mb_coupon` −600.00 | **600.00**（取走那一刻就在） | +195.00 | | **195.00** |
| 另外三张取走 | `fee_charge` × 3 | | | 600.00 | +585.00 | | 195.00 × 4 = **780.00**（一分没抵） |
| 这个月过完，写月结单：1 单 600.00 | 没有新凭证（月结单只汇总，不入账） | | | 600.00（不是 1,200.00） | 不动 | | 780.00 |
| 再写一遍月结单 | 没有新凭证 | | | 600.00 | | | 780.00 |
| 管理员提 500.00 充服务费 | `mb_to_fee`（备注“用于充值商家服务费”）+ `fee_offset`（备注“商家余额充值”） | −500.00 | `mb_fee` +500.00 | 600.00 − 500.00 = **100.00** | −500.00 | +500.00 | 780.00 − 500.00 = **280.00** |
| 再提 100.01 | 拒绝 `MB_SHORT`（最多 100.00） | | | 100.00 | | | 280.00 |
| 平台转账 100.00，管理员记打款（BDO-100） | `mb_payout` | −100.00 | `mb_paid` +100.00 | 100.00 − 100.00 = **0** | 不动 | | 280.00 |
| 再打 0.01 | 拒绝 `MB_SHORT`（最多 0） | | | 0 | | | 280.00 |

- 商家余额账：`mb_balance` 0、`mb_coupon` −600.00、`mb_paid` +100.00、`mb_fee` +500.00，相加 0（W70）
- 服务费账：`fee_due` +280.00、`fee_charged` −780.00、`fee_offset` +500.00，相加 0（W63）；`fee_offset` 500.00 = `mb_fee` 500.00（W66）
- 订单上记着 `subsidy_booked` 600.00；商家账单页的月结单 1 单 600.00，没有“整张入账”的时间
- 服务费明细多一行“商家余额充值”500.00，备注“商家余额充值”；商家账单页的提现记录里是“提现充平台服务费”500.00，备注“用于充值商家服务费”
- 同一个幂等键再发一次：还是那一条提现，不多记

### B-S83 欠费停用着，余额也不自动抵；转错了撤销，两边一起回去（`TestBalanceSampleMerchantBalanceRevoke`，凭证 `mb_coupon`、`mb_to_fee`、`fee_offset`、`mb_to_fee_revoke`、`fee_offset_revoke`、`mb_payout`、`mb_payout_revoke`，规则 W63、W66、W69–W71）

平台给这个商户单独设了欠费上限 **15.00**。一张商城自取单：商品 390.00，用了平台出的 50.00 券，服务费 390.00 × 5% = **19.50**，到上限，停用；取走的同一刻 50.00 进了余额。

| 步骤 | 商家余额 | 欠服务费 | 停用 |
|---|---|---|---|
| 订单取走 | **50.00** | **19.50**（余额比欠的多，也不抵） | 停用（19.50 ≥ 15.00） |
| 这个月过完，写月结单 50.00 | 50.00（月结单不入账） | 19.50 | 还停用着 |
| 管理员转 19.50 充服务费 | 50.00 − 19.50 = **30.50** | 19.50 − 19.50 = **0** | 恢复 |
| 撤销这笔（原因“转错了商家”） | 30.50 + 19.50 = **50.00** | 0 + 19.50 = **19.50** | 又停用 |
| 再撤销一次 | 拒绝 `INVALID_STATE` | | |
| 打款 50.00（BDO-50） | 50.00 − 50.00 = **0** | 19.50 | 停用 |
| 撤销这笔（原因“流水号记错了”） | 0 + 50.00 = **50.00** | 19.50 | 停用 |
| 重新打款 50.00（BDO-5000） | 50.00 − 50.00 = **0** | 19.50 | 停用 |

- 商家余额账：`mb_balance` 0、`mb_coupon` −50.00、`mb_paid` 50.00 − 50.00 + 50.00 = **+50.00**、`mb_fee` 19.50 − 19.50 = **0**，相加 0（W70）
- 服务费账：`fee_due` +19.50、`fee_charged` −19.50、`fee_offset` 19.50 − 19.50 = **0**，相加 0（W63）
- 撤销都是加反向凭证，原来那张不动；撤销“转去充服务费”时两边在同一个事务里各记一张（W66）

### B-S84 连锁店：两家门店的订单进同一个商家余额（`TestBalanceSampleMerchantBalanceTwoStores`，凭证 `mb_coupon`、`mb_payout`，规则 W70、W71）

一个商户两家门店。总店一张商城自取单 390.00、平台券 50.00；二店一张 390.00、平台券 30.00。服务费各 390.00 × 5% = 19.50，共 **39.00**。

- 总店的单取走：`mb_coupon` 50.00，余额 **50.00**；二店的单取走：`mb_coupon` 30.00，各写各的门店，进同一个余额：50.00 + 30.00 = **80.00**；服务费还欠 **39.00**，没抵
- 这个月过完，写月结单：总店 **50.00**，二店 **30.00**，都不入账，余额还是 80.00
- 两家门店的账单页各看到自己那张月结单，读到的是同一个余额
- 平台一次打款 80.00（BDO-80）：`mb_payout`，余额 80.00 − 80.00 = **0**
- 商家余额账：`mb_balance` 0、`mb_coupon` −80.00、`mb_paid` +80.00，相加 0（W70）

### B-S85 以前完成的订单补记一次；以前整张入账的月结单不重记（`TestBalanceSampleMerchantBalanceFromBefore`，凭证 `mb_coupon`、`mb_payout`，规则 W70、W71；迁移 00401）

改成按订单入账以前（PR #682 是每月写月结单时整张入账），库里可能留着两种订单：完成了、补贴还没进余额的；所在月份的月结单已经整张入了账的。两种都只能进余额一次。

一家菲律宾的店，商城单 5%。两张商城自取单，都是商品 390.00：第一张平台券 **40.00**，是以前完成的，补贴没进余额；第二张平台券 **60.00**，是上个月的，它那张月结单 60.00 以前整张入了账。服务费各 390.00 × 5% = 19.50，共 **39.00**。

| 步骤 | 凭证 | 商家余额 |
|---|---|---|
| 第一张是以前完成的 | 没有 `mb_coupon`；逐单检查报 W70（补贴 40.00，余额里 0） | 0 |
| 后台任务跑一轮 | `mb_coupon` 40.00（键 `mb_coupon:o订单id`） | **40.00** |
| 再跑一轮 | 没有新凭证 | 40.00 |
| 第二张的月结单 60.00，以前整张入了账 | `mb_coupon` 60.00（键 `mb_coupon:月结单id`，备注“coupon statement 月份”） | 40.00 + 60.00 = **100.00** |
| 后台任务再跑 | 没有新凭证（这张单带着月结单的标记） | 100.00（不是 160.00） |
| 平台打款 100.00（BDO-100） | `mb_payout` | 100.00 − 100.00 = **0** |

- 商家余额账：`mb_balance` 0、`mb_coupon` −100.00（订单记的 40.00 + 月结单记的 60.00）、`mb_paid` +100.00，相加 0（W70）
- 服务费还欠 **39.00**，没抵
- 商家账单页上只有那张以前整张入账的月结单带着入账时间

### B-S86 订单完成以后退款：平台券不再补的部分从商家余额收回（`TestBalanceSampleMerchantBalanceRefund`，凭证 `mb_coupon`、`mb_coupon_back`、`fee_charge`、`fee_return`，规则 W70、W72、FW7；金额见 PRICING_CHECK.md 样例 BT-S1）

brian 2026-12-24 定：订单完成后又退款，平台补的钱要收回（docs/PLATFORM_FEE_DESIGN.md 第 13.8 节）。退款把订单按“去掉退掉的商品”重算，平台券还抵多少，平台就还补多少。

一家菲律宾的店，商城单 5%，没有别的活动。两张商城自取单：

- A：饭 120.00 + 面 130.00 × 2 = 380.00，平台券 **50.00**，顾客付 330.00；服务费 380.00 × 5% = 19.00
- B：茶 30.00 + 蛋糕 200.00 = 230.00，平台券 **50.00**，顾客付 180.00；服务费 230.00 × 5% = 11.50

| 步骤 | 退给顾客 | 平台券还补 | 凭证 | 商家余额 | 欠服务费 |
|---|---|---|---|---|---|
| A 取走 | | 50.00 | `mb_coupon` 50.00 | **50.00** | 19.00 |
| B 取走 | | 50.00 | `mb_coupon` 50.00 | 50.00 + 50.00 = **100.00** | 19.00 + 11.50 = **30.50** |
| A 退饭 | 剩下的 260.00 − 50.00 = 210.00，退 330.00 − 210.00 = **120.00** | 剩下的 260.00 还够抵 50.00：**50.00**，不收回 | 没有 `mb_coupon_back`、没有收回记录 | 100.00 | A 的服务费 260.00 × 5% = 13.00，退回 6.00：**24.50** |
| A 退两份面（最后的商品） | 剩下的 **210.00** 全退 | 商品退完：**0** | `mb_coupon_back` 50.00（键 `mb_coupon_back:退款id`） | 100.00 − 50.00 = **50.00** | A 的服务费 0，退回 13.00：**11.50** |
| B 先试算退蛋糕 | 建议 180.00 | 会收回 20.00 | 不落库 | 50.00 | 11.50 |
| B 退蛋糕 | 剩下茶 30.00，平台券最多抵 30.00，应付 0：退 180.00 − 0 = **180.00** | 50.00 → **30.00** | `mb_coupon_back` 20.00 | 50.00 − 20.00 = **30.00** | B 的服务费 30.00 × 5% = 1.50，退回 10.00：**1.50** |

- 商家余额账：`mb_balance` 30.00、`mb_coupon` −100.00、`mb_back` +70.00，相加 0（W70）；账本四行，记完后的余额依次 50.00、100.00、50.00、30.00
- 收回记录：A 一行 50.00 → 0，B 一行 50.00 → 30.00，都已记账；A 退饭那一笔没有行（W72）
- 两张订单自己的金额（小计、合计、平台券补贴 50.00）没有变
- 把两张单挪到上个月写月结单：**2 单、100.00**（订单完成时的数，P8），不入账，余额还是 30.00；再跑一轮后台任务，不重复收回
- 商家账单页、平台后台：余额 30.00，平台券补贴入账 100.00，退款收回 70.00
- B 剩下的茶，顾客一分没付（平台券抵完了），所以不能再记退款（`REFUND_NOT_PAID`）：这 30.00 是平台替顾客付给店里的茶钱，留在余额里

### B-S87 余额已经打款，退款收回时不够：记成负数，之后的补贴先补上（`TestBalanceSampleMerchantBalanceRefundShort`，凭证 `mb_coupon`、`mb_payout`、`mb_coupon_back`，规则 W66、W70–W72）

同一种店。三张商城自取单，商品都是 390.00，服务费各 390.00 × 5% = 19.50。

| 步骤 | 凭证 | 商家余额 | 欠服务费 |
|---|---|---|---|
| C（平台券 50.00）取走 | `mb_coupon` 50.00 | **50.00** | 19.50 |
| 平台转账 50.00，管理员记打款（BDO-50） | `mb_payout` 50.00 | 50.00 − 50.00 = **0** | 19.50 |
| C 整单退（退给顾客 340.00） | `mb_coupon_back` 50.00 | 0 − 50.00 = **−50.00** | C 的服务费退回 19.50：**0** |
| 打款 1.00；转去充服务费 1.00 | 都拒绝 `MB_SHORT` | −50.00 | 0 |
| D（平台券 30.00）取走 | `mb_coupon` 30.00 | −50.00 + 30.00 = **−20.00** | 19.50 |
| 打款 1.00 | 拒绝 `MB_SHORT` | −20.00 | 19.50 |
| E（平台券 50.00）取走 | `mb_coupon` 50.00 | −20.00 + 50.00 = **30.00** | 19.50 + 19.50 = **39.00** |
| 打款 30.01 | 拒绝 `MB_SHORT` | 30.00 | 39.00 |
| 打款 30.00（BDO-30） | `mb_payout` 30.00 | 30.00 − 30.00 = **0** | 39.00 |

- 商家余额账：`mb_balance` 0、`mb_coupon` −130.00、`mb_back` +50.00、`mb_paid` +80.00，相加 0（W70）；余额最低到 −50.00，没有低过 −`mb_back`
- 服务费账：`fee_due` +39.00、`fee_charged` −39.00，没有 `fee_offset`：余额是负数的时候也没有拿服务费去抵，服务费也没有因为余额有钱自动少（W66）
- 账本六行，记完后的余额依次 50.00、0、−50.00、−20.00、30.00、0；两笔打款记完都不小于 0（W71）

以前的订单（`TestMerchantBalanceRefundFromBefore`）：以前完成、补贴 40.00 还没进余额的订单整单退，退款时先入账再收回，余额 0（`mb_coupon` −40.00、`mb_back` +40.00），后台再跑一轮不重记；以前整张入账的月结单（60.00）后面的订单整单退，收回 60.00；这次改动以前已经整单退过、没收回的订单（补贴 20.00 还在余额里），逐单检查报 BT1，后台一轮补收回一次（键是这张订单最后一笔退款的 `mb_coupon_back:退款id`），再跑不重记；订单还没完成就有退款让补贴变少时（现在走不到：完成前按商品退款只有集运丢件，集运单不带平台券），收回记录先等着，订单入账时紧跟着记。

### B-S88 停用以前提交的小额付款，确认了也不恢复（`TestBalanceSampleFeePaySentBeforeStopped`，凭证 `fee_charge`、`fee_pay`，规则 W63、W65、W69；PRICING_CHECK.md 的 FW14；审查 d70f746 B44-12，brian 2026-12-25 定）

这个商户单独的上限 50.00，小额线照默认。商城自取单每张商品 390.00，服务费 390.00 × 5% = 19.50。

| 步骤 | 凭证 | 欠 | 停用吗 |
|---|---|---|---|
| 第一张取走 | `fee_charge` 19.50 | **19.50** | 没有（39%） |
| 店主提交 19.50（那一刻欠 19.50），平台还没看 | 不记 | 19.50 | 没有 |
| 第二张取走 | `fee_charge` 19.50 | **39.00** | 没有；78%，第一次提醒 |
| 第三张取走 | `fee_charge` 19.50 | **58.50** | 58.50 ≥ 50.00，**停用** |
| 平台确认早先那笔 19.50 | `fee_pay` 19.50 | 58.50 − 19.50 = **39.00** | **仍停用**：这笔是停用以前交的，不是照停用时欠的数付清 |
| 店主再提交 39.00，平台确认 | `fee_pay` 39.00 | 39.00 − 39.00 = **0** | **恢复** |

- 服务费账：`fee_due` 0、`fee_charged` −58.50、`fee_received` +58.50，相加 0（W63）
- 改之前：确认 19.50 ≥ 提交时欠的 19.50，当场恢复，商户还欠着上限的 78% 就能照常接单
- 停用以后才提交的付款不变：B-S78 的 24.50（提交时欠 24.50，确认前又记了 19.50）照样恢复

### B-S89 更正少收以后订单又退款，同一笔服务费只退一次（`TestBalanceSampleFeeCorrectedThenRefunded`，凭证 `fee_charge`、`fee_adjust`、`fee_return`，规则 W63、W64、W67；PRICING_CHECK.md 的 FW7、FW15、样例 FW-S16；审查 d70f746 B44-3）

商城自取单，5%。A 单是两件 195.00 的商品（390.00），B 单一件 390.00。平台答应 A 单服务费减半。

| 步骤 | 凭证 | 算式 | 记完后欠 | A 单的服务费 | B 单的服务费 |
|---|---|---|---|---|---|
| 两张单取走 | `fee_charge` × 2 | 390.00 × 5% = 19.50，两张 | **39.00** | 19.50 | 19.50 |
| 更正 A 单少收 9.75 | `fee_adjust` −9.75 | 39.00 − 9.75 | **29.25** | **9.75** | 19.50 |
| A 单退掉一件 | `fee_return` −4.87 | 剩 195.00 × 5% = 9.75；更正留下 9.75 ÷ 19.50 = 一半 → 4.875，记 4.88；退回 9.75 − 4.88 = 4.87 | **24.38** | **4.88** | 19.50 |
| A 单退掉另一件 | `fee_return` −4.88 | 剩 0 | **19.50** | **0** | 19.50 |
| B 单少记了，更正补收 5.50 | `fee_adjust` +5.50 | 19.50 + 5.50 | **25.00** | 0 | **25.00** |
| B 单整单退 | `fee_return` −25.00 | 剩 0 | **0** | 0 | **0** |

- 记的累计：39.00 − 9.75 − 4.87 − 4.88 + 5.50 − 25.00 = **0**，每一步欠的 = 记的累计 = 两张单现在的服务费相加（W63）
- 上限：A 单剩 9.75 时再少收 9.76 → `FEE_ADJUST_OVER`，最多 9.75；一开始不写订单就要少收 9.75 → `FEE_ADJUST_ORDER`；A 单退完再更正 → `FEE_ORDER_EMPTY`；号码找不到 → `FEE_ORDER_NONE`，两家门店有同样的短号 → `FEE_ORDER_MANY`（换长订单编号）
- 商家读的：明细里两条更正各带订单号；这一天 记 39.00、退回 34.75、更正 −4.25，净 0
- 修之前：更正只记在商户账上，A 单照 19.50 退：退一件退回 9.75、两件一共 19.50，加上更正的 9.75 一共减了 29.25。退完 A 单只剩欠 9.75，而 B 单的服务费是 19.50

### B-S90 同一批凭证算在店铺当地的哪一天（`TestBalanceSampleBS90_TheStoresDay`，凭证 `refund`、`fee_charge`、`fee_return`，规则 W2、W64；PRICING_CHECK.md 样例 S79；docs/PERFORMANCE_DESIGN.md P10）

不改记账，改的是余额账本、对账页余额、平台服务费按日期找凭证的查法。B-S73 的店：商城单饭 120.00 × 1、面 130.00 × 2、包装费 10.00，服务费 5%。

| 步骤 | 凭证 | 顾客的退款余额 | 服务费 |
|---|---|---|---|
| 送达：计费 380.00 + 10.00 = 390.00，390.00 × 5% = 19.50 | `fee_charge` 19.50 | | **19.50** |
| 退饭 120.00 进店铺余额：120.00 × 5% = 6.00 | `refund` 120.00、`fee_return` 6.00 | **120.00** | 19.50 − 6.00 = **13.50** |

凭证的时间不能改（哈希链写着），所以改的是店铺的时区：同一刻，基里巴斯（UTC+14）比帕果帕果（UTC−11）晚一两天的日期。三个时区各查一遍：

| 看哪一天 | 退进余额 | 记服务费 | 退服务费 | 净 | 余额账本 `refund` 行 | 服务费明细行 |
|---|---|---|---|---|---|---|
| 当地那一天 | 120.00 | 19.50 | 6.00 | **13.50** | 2 | 2 |
| 前一天、后一天 | 0 | 0 | 0 | 0 | 0 | 0 |

### B-S91 几张单一起核对，只说坏的那张（`TestBalanceSampleBS91_OrdersCheckedTogether`，凭证 `refund`、`spend`，规则 W4、W7；docs/RECOMPUTE_DESIGN.md CF7）

不改记账，改的是全账本检查怎么查订单：原来一张一张查，现在一次查一批。没有税和包装费的店，鸡 169.00、茶 69.00、水 30.00。

| 单 | 谁 | 怎么付 | 凭证 | 记完后的退款余额 |
|---|---|---|---|---|
| 甲 | X | 两份鸡 338.00 付现金，退一份 169.00 进余额 | `refund` 169.00 | X **169.00** |
| 乙 | X | 茶 + 水 69.00 + 30.00 = 99.00，全用余额 | `spend` 99.00 | X 169.00 − 99.00 = **70.00** |
| 丙 | Y | 和甲一样 | `refund` 169.00 | Y **169.00** |

三张一起查、换个顺序查、单独查，都没有问题。再直接改坏两张（改完还原）：

| 改坏什么 | 应该报 |
|---|---|
| 乙单上写的余额付款 99.00 改成 98.00 | 乙：W4 账本从余额扣了 99.00，订单说 98.00 |
| 丙的退款记录“进余额”169.00 改成 168.00 | 丙：W7 退款说进了 168.00，账本是 169.00 |

甲和乙是同一位顾客，甲仍然没有问题；三张一起查、换顺序查、单独查，报的一字不差。

### B-S92 推广金：转账充值确认了才记，确认错了撤销，申请退回、平台转回去才记（`TestBalanceSampleTgTopups`，凭证 `tg_pay`、`tg_pay_revoke`、`tg_refund`、`tg_refund_revoke`，规则 W73、W76、W78；docs/MALL_ADS_DESIGN.md 第 9 节）

一家菲律宾的店（₱），店主林老板给推广金充值。推广金五个账户里 `tg_from_mb`、`tg_spent` 这个样例一直是 0，不列。

| 步骤 | 凭证 | `tg_balance` | `tg_paid` | `tg_out` | 记完后的推广金 |
|---|---|---|---|---|---|
| 店主提交一笔转账 2,000.00（收款账户、转账时间、单号末四位 8173、截图） | 无（等平台确认） | | | | 0 |
| 平台确认 2,000.00；再确认一次 `TG_TOPUP_DECIDED` | `tg_pay` | +2,000.00 | −2,000.00 | | **2,000.00** |
| 同一张截图再提交一笔充值：`TG_PROOF_USED`；拿它去付服务费：`VALIDATION`；先拿另一张截图付服务费 50.00（只提交、不确认，服务费账不动），再拿这张来充值：`TG_PROOF_USED` | 无 | | | | 2,000.00 |
| 第二笔说是 500.00，到账 480.00：平台按 480.00 确认，不写原因 `VALIDATION`，写“到账少了 20.00 手续费”才行 | `tg_pay`（备注是那条原因） | +480.00 | −480.00 | | 2,000.00 + 480.00 = **2,480.00** |
| 业务员当面收了现金 300.00，平台自己记一笔（必写原因“业务员当面收”，记成平台来源、已确认的充值） | `tg_pay` | +300.00 | −300.00 | | 2,480.00 + 300.00 = **2,780.00** |
| 第二笔其实没到账，平台撤销：不写原因 `VALIDATION`；写“其实没到账，银行退回了” | `tg_pay_revoke`（指着第二笔的 `tg_pay`） | −480.00 | +480.00 | | 2,780.00 − 480.00 = **2,300.00** |
| 店主申请退回 2,300.01 | 无：`TG_SHORT`，最多 2,300.00 | | | | 2,300.00 |
| 店主申请退回 2,300.00；再申请 1.00：`TG_REFUND_WAITING`（一笔还等着） | 无（等平台转回去） | | | | 2,300.00 |
| 平台线下转回去，记付款日期和转账单号 BDO-7781 | `tg_refund`（备注 BDO-7781） | −2,300.00 | | +2,300.00 | 2,300.00 − 2,300.00 = **0** |
| 同一个键再按一次 | 无：回同一笔退回 | | | | 0 |
| 转账被银行退回，钱没出去：平台撤销这笔退回（原因“转账被银行退回，钱没出去”） | `tg_refund_revoke`（指着那张 `tg_refund`） | +2,300.00 | | −2,300.00 | 0 + 2,300.00 = **2,300.00** |

最后：

- 推广金：`tg_balance` 2,300.00、`tg_paid` −2,000.00 − 480.00 − 300.00 + 480.00 = **−2,300.00**、`tg_out` 2,300.00 − 2,300.00 = **0**、`tg_from_mb` 0、`tg_spent` 0，相加 2,300.00 − 2,300.00 = 0（W73）
- 账本六行，记完后的推广金依次 2,000.00、2,480.00、2,780.00、2,300.00、0、2,300.00，没有一行小于 0（W73）
- 四笔充值：第一笔、第三笔（平台记的）确认着，第二笔撤销了，`tg_paid` 2,000.00 + 300.00 = 2,300.00 = 没撤销的确认金额之和（W76）；一笔退回撤销了，`tg_out` 0（W78）
- 商家余额六个账户、服务费账的账户全程都是 0（W77：推广金不碰另外两本账）

### B-S93 管理员从商家余额转 500.00 去充推广金，转错了两边一起撤；推广金退掉了的撤不回（`TestBalanceSampleMerchantBalanceToTg`，凭证 `mb_coupon`、`mb_to_tg`、`mb_to_tg_revoke`、`tg_from_mb`、`tg_from_mb_revoke`、`tg_refund`，还有服务费的 `fee_charge`，规则 W70、W71、W73、W77）

商城自取单 3,900.00，顾客用了平台券 1,240.00，订单完成：补贴 1,240.00 进商家余额；服务费 3,900.00 × 5% = 195.00（平台出资的优惠不从计费金额里减，PRICING_CHECK.md 的 FW3）。

| 步骤 | 凭证 | 商家余额 `mb_balance` | `mb_tg` | 推广金 `tg_balance` | `tg_from_mb` | `tg_out` | 服务费欠 |
|---|---|---|---|---|---|---|---|
| 订单完成 | `mb_coupon`、`fee_charge` | **1,240.00** | 0 | 0 | 0 | 0 | 195.00 |
| 转 500.00 去充推广金，只写一条备注（哪一条都一样） | 无：`VALIDATION` | | | | | | |
| 转 500.00，两条备注“用于充值推广金”“商家余额转入” | `mb_to_tg` + `tg_from_mb`（同一个事务） | 1,240.00 − 500.00 = **740.00** | +500.00 | **500.00** | −500.00 | 0 | 195.00 |
| 同一个键再按一次 | 无：回同一笔 | 740.00 | 500.00 | 500.00 | −500.00 | 0 | 195.00 |
| 再转 740.01 | 无：`MB_SHORT`，最多 740.00 | | | | | | |
| 转错了，还没花：撤销（原因“转错了，应该转去充服务费”） | `mb_to_tg_revoke` + `tg_from_mb_revoke` | 740.00 + 500.00 = **1,240.00** | 0 | **0** | 0 | 0 | 195.00 |
| 重新转 500.00 | `mb_to_tg` + `tg_from_mb` | **740.00** | 500.00 | **500.00** | −500.00 | 0 | 195.00 |
| 店主申请退回 200.00，平台转回去（BDO-2201） | `tg_refund` | 740.00 | 500.00 | 500.00 − 200.00 = **300.00** | −500.00 | +200.00 | 195.00 |
| 再撤销这笔转入 | 无：`TG_REVOKE_SHORT`，推广金最多 300.00 < 500.00（退掉的 200.00 已经转回给商户，撤不回） | | | | | | |

最后：

- 商家余额：`mb_balance` 740.00、`mb_coupon` −1,240.00、`mb_tg` 500.00、别的 0，相加 740.00 − 1,240.00 + 500.00 = 0（W70）；账本四行，记完后的余额依次 1,240.00、740.00、1,240.00、740.00
- 推广金：`tg_balance` 300.00、`tg_from_mb` −500.00、`tg_out` 200.00，相加 300.00 − 500.00 + 200.00 = 0（W73）；账本四行，记完后的推广金依次 500.00、0、500.00、300.00
- `mb_tg` 500.00 = −`tg_from_mb` = 没撤销的那笔转入 500.00（W77）；两条提现一条撤销了、一条没撤销，各自恰好一对凭证
- 服务费账全程欠 195.00、`fee_charged` −195.00：转来转去都不碰它（W77）
- 平台后台“账单 → 商家余额”这一行“转去充推广金”500.00，推广金那页“商家余额转来”500.00、“退回”200.00、四行记录

**和方案第 15.2 节的样例差在哪**（推广金第一批）：B-S91 先被余额全量核对按批算（PR #721）用了，推广金的余额样例整体往后挪一号，方案第 15.2 节跟着改成 B-S92–B-S94。方案的 B-S92 把充值、27 次点击共 90.95、退回一次无效点击 3.68、退回剩下的 1,912.73 写在一起，但第一批还没有点击，所以这里的 B-S92 只验充值、确认、撤销和退回，点击那一段（`tg_charge`、`tg_click_back`，规则 W74、W75）第二批写成下面的 B-S95。方案的 B-S93 是“花掉 200.00 以后再撤销被拒”，第一批用“退回 200.00”代替，验的是同一件事：出去了的钱撤不回。B-S94（欠服务费停用时广告不出、不扣钱、推广金不动）在第二批，见下面。

### B-S94 欠服务费停用：广告不出、不扣钱，推广金不动，付清以后接着扣（`TestBalanceSampleTgFeeStopped`，凭证 `tg_pay`、`tg_charge`，还有服务费的 `fee_charge`、`fee_pay`，规则 W73、W74、W77；PRICING_CHECK.md 的 TG15）

六家店都能送到顾客那里，第 6 家（600 米）一家出价 3.00，后面没人，每次扣底价 **1.00**；它的服务费上限是自己的 **30.00**。

| 步骤 | 凭证 | `tg_balance` | `tg_paid` | `tg_spent` | 可用（还没记账的） | 服务费欠 |
|---|---|---|---|---|---|---|
| 平台记收款 500.00（业务员当面收） | `tg_pay` | **500.00** | −500.00 | 0 | 500.00 | 0 |
| 它的广告在第 2 位，顾客点了一次 | 无（当场从可用里减） | 500.00 | −500.00 | 0 | 500.00 − 1.00 = **499.00**（1.00） | 0 |
| 商城两张自取单各 390.00 完成：服务费 19.50 + 19.50 = 39.00 > 30.00，停用 | `fee_charge` ×2 | 500.00 | −500.00 | 0 | 499.00（1.00） | **39.00** |
| 商城里只剩五家、没有广告；停用前展示的那张卡再点一次：不扣钱（原因“关了”） | 无 | 500.00 | −500.00 | 0 | **499.00**（1.00） | 39.00 |
| 平台记收到服务费 39.00：恢复 | `fee_pay` | 500.00 | −500.00 | 0 | 499.00（1.00） | **0** |
| 广告又在第 2 位，顾客点了一次 | 无 | 500.00 | −500.00 | 0 | 499.00 − 1.00 = **498.00**（2.00） | 0 |
| 整点记账：两次点击一张 | `tg_charge`（2 次点击） | 500.00 − 2.00 = **498.00** | −500.00 | **2.00** | 498.00（0） | 0 |

- 推广金：498.00 − 500.00 + 0 + 2.00 + 0 = **0**（W73）；停用期间推广金的账户一分没动，也没拿去抵服务费
- 服务费：`fee_due` 0、`fee_charged` −39.00、`fee_received` +39.00，相加 0；两本账之间没有一张凭证同时动两边（W77）
- 推广金只有两张凭证：`tg_pay`、`tg_charge`

### B-S95 一小时 27 次点击记一张账，平台退回一次无效点击，剩下的退回（`TestBalanceSampleTgClicksBooked`，凭证 `tg_pay`、`tg_charge`、`tg_click_back`、`tg_refund`，规则 W73、W74、W75、W78；PRICING_CHECK.md 的 TG33、TG40）

出价 5.00，每日预算 300.00。一小时里 27 次收费点击：25 次 3.37、一次 3.68、一次 3.02（各是推广码里的价格）。

| 步骤 | 凭证 | `tg_balance` | `tg_paid` | `tg_spent` | `tg_out` | 可用 |
|---|---|---|---|---|---|---|
| 林老板转账 2,000.00，平台确认 | `tg_pay` | **2,000.00** | −2,000.00 | 0 | 0 | 2,000.00 |
| 27 次点击：25 × 3.37 = 84.25，84.25 + 3.68 + 3.02 = **90.95**；当天收了 90.95（27 次），≤ 300.00 | 无 | 2,000.00 | −2,000.00 | 0 | 0 | 2,000.00 − 90.95 = **1,909.05** |
| 整点记账（键 `tg_charge:商户id:PHP:那个小时`，备注“27 次点击”），27 次点击都记在它上面 | `tg_charge` | 2,000.00 − 90.95 = **1,909.05** | −2,000.00 | **90.95** | 0 | 1,909.05 |
| 那次 3.68 申诉通过，平台退回（原因“申诉通过：同一台手机连点”）；再退一次 `TG_NOT_PAID` | `tg_click_back` | 1,909.05 + 3.68 = **1,912.73** | −2,000.00 | 90.95 − 3.68 = **87.27** | 0 | 1,912.73 |
| 当天收的还是 **90.95**（27 次）：退回不还预算 | | | | | | |
| 店主申请退回 1,912.73，平台转回去（BDO-9031） | `tg_refund` | **0** | −2,000.00 | 87.27 | **1,912.73** | 0 |

- 推广金：0 − 2,000.00 + 0 + 87.27 + 1,912.73 = **0**（W73）；账本四行，记完后的推广金依次 2,000.00、1,909.05、1,912.73、0，没有一行小于 0
- `tg_spent` 87.27 = 记了账的 90.95 − 退回的 3.68（W74）；当天 90.95 = 27 次点击之和，每次的“之前已收”接得上（点击顺序 3.68、3.02、25 × 3.37），最后一次之前已收 90.95 − 3.37 = 87.58，87.58 + 3.37 = 90.95 ≤ 300.00（W75）
- 推广金四张凭证：`tg_pay`、`tg_charge`、`tg_click_back`、`tg_refund`

### B-S96 三个月的服务费月账单，过完的两个月存下来（`TestBalanceSampleBS96_FeeMonthsKept`，凭证 `fee_charge`、`fee_return`、`fee_pay`、`fee_waive`，规则 W2、W79；docs/RECOMPUTE_DESIGN.md CF9）

不改记账，改的是月账单怎么读：过完的月份存一份，只现算之后的。B-S73 的店：饭 120.00 × 1、面 130.00 × 2、包装费 10.00，一单 390.00；商城 5%，自己的网店 0.5%。

| 月 | 发生了什么 | 凭证 | 月底欠平台 |
|---|---|---|---|
| 前两个月 | 甲（商城）390.00 × 5% = 19.50；乙（网店）390.00 × 0.5% = 1.95；月底最后一微秒付 10.00 | `fee_charge` 19.50、1.95，`fee_pay` 10.00 | 19.50 + 1.95 − 10.00 = **11.45** |
| 上个月 | 1 号 0 点整退甲的饭 120.00 × 5% = 6.00；平台减免 1.50 | `fee_return` 6.00、`fee_waive` 1.50 | 11.45 − 6.00 − 1.50 = **3.95** |
| 这个月 | 丙（商城）19.50；退乙的饭：剩 270.00 × 0.5% = 1.35，退 1.95 − 1.35 = 0.60 | `fee_charge` 19.50、`fee_return` 0.60 | 3.95 + 19.50 − 0.60 = **22.85** |

- 上个月的单这个月退款，记在这个月；前两个月的账单还是“记 21.45”，不会跟着变。
- 存下来的五行：前两个月 商城 1 笔 19.50、网店 1 笔 1.95、付款 1 笔 −10.00；上个月 退回 1 笔 −6.00、减免 1 笔 −1.50。存之前和存之后，三个月的月账单一字不差。
- 月底过了 1 小时才存（和每天关账一样）：这 1 小时里只存着前两个月的三行，上个月现算，三个月的月账单还是一字不差。测试自己定这 1 小时落在哪，每月 1 号零点到一点跑也一样。
- 这个月又送达一单 19.50：这个月记 39.00、月底 42.35，过完的两个月不动。

故意改坏存的那份（改完由“按现算的重算”写回）：

| 改坏什么 | 应该 |
|---|---|
| 前两个月商城的 19.50 改成 29.50 | 验算之前页面显示 31.45（读的是存的）；验算报“存 29.50、现算 19.50”，页面当场回到 21.45；第二晚还是同一条，不重复记 |
| 减免的笔数 1 改成 5；上个月多写一行更正 0.05 | 各报一条：“× 5、× 1”，“存 0.05、现算 0.00” |

### B-S97 商家申诉、平台同意：和平台自己退回一样记一张 `tg_click_back`；驳回不动钱（`TestBalanceSampleTgAppeal`，凭证 `tg_pay`、`tg_charge`、`tg_click_back`，规则 W73、W74、W75、W78；PRICING_CHECK.md 的 TG38；docs/MALL_ADS_DESIGN.md 第 18.6 节）

B-S96 先被另一个线程用了，这里接着用 B-S97。出价 3.00，每日预算 100.00。同一天三次收费点击 2.75、2.40、1.85。

| 步骤 | 凭证 | `tg_balance` | `tg_paid` | `tg_spent` | 可用 |
|---|---|---|---|---|---|
| 平台记一笔业务员收的现金 500.00 | `tg_pay` | **500.00** | −500.00 | 0 | 500.00 |
| 三次点击 2.75 + 2.40 + 1.85 = **7.00**，整点记账 | `tg_charge` | 500.00 − 7.00 = **493.00** | −500.00 | **7.00** | 493.00 |
| 店主对 2.40 和 2.75 申诉（“同一台手机一分钟点了三次”） | 无 | 493.00 | −500.00 | 7.00 | 493.00 |
| 平台驳回 2.40 的（写原因“间隔正常、不同网络”） | 无 | 493.00 | −500.00 | 7.00 | 493.00 |
| 平台同意 2.75 的：没带幂等键 `VALIDATION`；带了键退回（键 `tg_click_back:点击id`，备注“申诉通过 / appeal let through: 同一台手机一分钟点了三次”） | `tg_click_back` | 493.00 + 2.75 = **495.75** | −500.00 | 7.00 − 2.75 = **4.25** | 495.75 |
| 同一个请求再来一次：一样的回答、没有新凭证；换一个键 `TG_DECIDED` | 无 | 495.75 | −500.00 | 4.25 | 495.75 |
| 当天收的还是 **7.00**（3 次）：退回不还预算 | | | | | |

- 推广金：495.75 − 500.00 + 4.25 = **0**（W73）；`tg_spent` 4.25 = 记了账的 7.00 − 退回的 2.75（W74）
- 推广金三张凭证：`tg_pay`、`tg_charge`、`tg_click_back`；申诉本身（`tg_appeals`）和驳回都不是凭证

### B-S98 总部品牌的点击记在两家分店，整点合成商户的一张 `tg_charge`；总部申诉同意退回一次（`TestBalanceSampleTgChain`，凭证 `tg_pay`、`tg_charge`、`tg_click_back`，规则 W73、W74、W75、W78；PRICING_CHECK.md 的 TG8、TG16；docs/MALL_ADS_DESIGN.md 第 18.7 节）

一个商户两家店 S、T，总部品牌一品湘在两家都有分店；总部开计划，出价 3.00，每日预算 100.00。同一个小时里三个不同的人：S 的卡 2.40、T 的卡 1.85、S 的卡 2.75。

| 步骤 | 凭证 | `tg_balance` | `tg_paid` | `tg_spent` | 可用 |
|---|---|---|---|---|---|
| 平台记一笔收款 300.00 | `tg_pay` | **300.00** | −300.00 | 0 | 300.00 |
| 三次点击 2.40（S）+ 1.85（T）+ 2.75（S）= **7.00**，整点记账：一张，不按门店拆 | `tg_charge` | 300.00 − 7.00 = **293.00** | −300.00 | **7.00** | 293.00 |
| 门店 T 想申诉 T 的那次：不是门店的计划，`NOT_FOUND` | 无 | 293.00 | −300.00 | 7.00 | 293.00 |
| 总部（能看总部财务的人）对 T 的 1.85 申诉，平台同意（键 `tg_click_back:点击id`） | `tg_click_back` | 293.00 + 1.85 = **294.85** | −300.00 | 7.00 − 1.85 = **5.15** | 294.85 |
| 计划当天收的还是 **7.00**（3 次）：退回不还预算 | | | | | |

- 推广金：294.85 − 300.00 + 5.15 = **0**（W73）；`tg_spent` 5.15 = 记了账的 7.00 − 退回的 1.85（W74）
- 推广金三张凭证：`tg_pay`、`tg_charge`、`tg_click_back`；S、T 两家门店的点击明细都是空的，总部的点击明细三行（S、T、S）

### B-S100 一小时里商城的点击和房屋的点击合成一张 `tg_charge`（`TestBalanceSampleTgListing`，凭证 `tg_pay`、`tg_charge`，规则 W73、W74、W75；PRICING_CHECK.md 的 TG92、TG104；docs/LISTING_ADS_DESIGN.md 第 8.1、13.2 节）

一个商户一家店，商城计划出价 5.00、房屋计划租房出价 6.00，每日预算都是 300.00。同一个小时里不同的人点了商城的卡 5 次、这家的房子 3 次。

| 步骤 | 凭证 | `tg_balance` | `tg_paid` | `tg_spent` | 可用 |
|---|---|---|---|---|---|
| 平台记一笔收款 1,000.00 | `tg_pay` | **1,000.00** | −1,000.00 | 0 | 1,000.00 |
| 商城 4.17 + 3.68 + 4.17 + 4.17 + 4.66 = **20.85**，房屋 4.77 × 3 = **14.31**，还没到整点 | 无 | 1,000.00 | −1,000.00 | 0 | 1,000.00 − 35.16 = **964.84** |
| 整点记账：**一张**，不按频道拆，20.85 + 14.31 = **35.16**，备注“8 次点击” | `tg_charge` | 1,000.00 − 35.16 = **964.84** | −1,000.00 | **35.16** | 964.84 |

- 推广金：964.84 − 1,000.00 + 35.16 = **0**（W73）
- 点击记录：商城频道的收费点击加起来 **20.85**、房屋频道 **14.31**，8 次都挂在同一张凭证上，35.16 = 凭证金额（W74）
- 两个计划当天各收 20.85、14.31，都不超过 300.00（W75）

### B-S99 个人推广金一圈：充值、推一推的点击费、申诉退回、全部退回（`TestBalanceSampleTgcBoost`，凭证 `tgc_pay`、`tgc_charge`、`tgc_click_back`、`tgc_refund`，规则 W80–W82；docs/LISTING_ADS_DESIGN.md 第 8.2 节 TG89–TG96）

菲律宾的一个人（₱）推一推自己的冰箱（每天最多 20.00、3 天、出价 0.80）。

| 步骤 | 凭证 | `tgc_balance` | `tgc_paid` | `tgc_spent` | `tgc_out` |
|---|---|---|---|---|---|
| 转账 200.00，平台确认 | `tgc_pay` | +200.00 | −200.00 | | |
| 一个小时里三次收费点击 0.62 + 0.55 + 0.80 = 1.97 | 无（等整点）；能花的 200.00 − 1.97 = **198.03** | 200.00 | −200.00 | 0 | 0 |
| 整点记账 | `tgc_charge`（备注“3 次点击”） | −1.97 → **198.03** | | +1.97 | |
| 0.80 那次本人申诉“同一个人连着点了两次”，平台同意；再申诉一次 `TG_APPEALED` | `tgc_click_back`（键 `tgc_click_back:点击id`） | +0.80 → **198.83** | | −0.80 → **1.17** | |
| 申请全部退回：198.83，转回付款的 GCash …2468；推一推停下（停在“申请退回”） | 无（等平台转回去） | 198.83 | | | |
| 平台转回去（GC-6630） | `tgc_refund` | −198.83 → **0** | | | +198.83 |

最后：`tgc_balance` 0、`tgc_paid` −200.00、`tgc_spent` 1.17、`tgc_out` 198.83，相加 0 − 200.00 + 1.17 + 198.83 = 0（W80）；三次点击都挂在那一张 `tgc_charge` 上，1.97 = 0.62 + 0.55 + 0.80，`tgc_spent` 1.17 = 记了账的 1.97 − 退回的 0.80（W81）；那天推一推记的 1.97 = 三次点击加起来，申诉退回不还当天的额度（W82，照商城 18.1 节）。

### B-S101 花掉的撤销不了：改成禁投，剩下的不动（`TestBalanceSampleTgcSpentStays`，凭证 `tgc_pay`、`tgc_charge`，规则 W80、W83；docs/LISTING_ADS_DESIGN.md 第 9.4 节）

| 步骤 | 凭证 | `tgc_balance` | `tgc_paid` | `tgc_spent` |
|---|---|---|---|---|
| 转账 500.00，平台确认 | `tgc_pay` | **500.00** | −500.00 | |
| 推一推两次收费点击 60.20 + 60.20，整点记账 | `tgc_charge` | 500.00 − 120.40 = **379.60** | | 120.40 |
| 平台发现截图是假的，撤销这笔 500.00 | 无：`TG_REVOKE_SHORT`，最多 379.60（花掉的撤不回） | 379.60 | −500.00 | 120.40 |
| 平台改成禁投这个人（原因“截图是假的，先禁投”）：推一推停下（停在“平台”），以前展示出去的广告卡点了不收钱（`off`） | 无 | **379.60** | −500.00 | 120.40 |

最后：379.60 − 500.00 + 120.40 = 0（W80）；剩下的 379.60 不动，等平台另外处理，更正只能加新凭证（第 6 节第 5 条）。

### B-S103 个人推广金：转账充值确认了才记，确认错了撤销，申请退回只回最近付款的账户（`TestBalanceSampleTgcTopups`，凭证 `tgc_pay`、`tgc_pay_revoke`、`tgc_refund`、`tgc_refund_revoke`，规则 W80、W83、W84；docs/LISTING_ADS_DESIGN.md 第 8.2 节 TG93–TG96）

菲律宾的一个人（₱）给自己的个人推广金充值。`tgc_spent` 这个样例一直是 0（推一推在第二批上②），不列。

| 步骤 | 凭证 | `tgc_balance` | `tgc_paid` | `tgc_out` | 记完后的个人推广金 |
|---|---|---|---|---|---|
| 提交一笔转账 200.00（从 GCash …2468，单号末四位 8173，截图 X） | 无（等平台确认） | | | | 0 |
| 平台确认 200.00；再确认一次 `TG_TOPUP_DECIDED` | `tgc_pay`（备注“转账到账”） | +200.00 | −200.00 | | **200.00** |
| 截图 X 再提交一笔：`TG_SHOT_USED`；把同一张图重新上传一次再提交：也是 `TG_SHOT_USED` | 无 | | | | 200.00 |
| 第二笔说是 500.00，到账 480.00：按 480.00 确认，不写原因 `VALIDATION`，写“到账少了 20.00 手续费”才行 | `tgc_pay`（备注是那条原因） | +480.00 | −480.00 | | 200.00 + 480.00 = **680.00** |
| 第二笔其实没到账：撤销不写原因 `VALIDATION`；写“其实没到账，GCash 退回了” | `tgc_pay_revoke`（指着第二笔的 `tgc_pay`） | −480.00 | +480.00 | | 680.00 − 480.00 = **200.00** |
| 第三笔 150.00，从 Maya …1357，平台确认 | `tgc_pay` | +150.00 | −150.00 | | 200.00 + 150.00 = **350.00** |
| 申请退回 350.01 | 无：`TG_SHORT`，最多 350.00 | | | | 350.00 |
| 申请全部退回：350.00，转回 …1357（最近一次确认的是第三笔）；再申请 1.00：`TG_REFUND_WAITING` | 无（等平台转回去） | | | | 350.00 |
| 平台转回去，记付款日期和转账单号 GC-5521；同一个键再按一次回同一笔 | `tgc_refund`（备注 GC-5521） | −350.00 | | +350.00 | 350.00 − 350.00 = **0** |
| 转账被退回，钱没出去：平台撤销这笔退回（原因“转账被退回，钱没出去”） | `tgc_refund_revoke`（指着那张 `tgc_refund`） | +350.00 | | −350.00 | 0 + 350.00 = **350.00** |

最后：

- 个人推广金：`tgc_balance` 350.00、`tgc_paid` −200.00 − 480.00 + 480.00 − 150.00 = **−350.00**、`tgc_out` 350.00 − 350.00 = **0**、`tgc_spent` 0，相加 350.00 − 350.00 = 0（W80）
- 账本六行，记完后的个人推广金依次 200.00、680.00、200.00、350.00、0、350.00，没有一行小于 0（W80）
- 三笔充值：第一笔、第三笔确认着，第二笔撤销了，`tgc_paid` = −(200.00 + 150.00) = −350.00（W83）；一笔退回撤销了，`tgc_out` 0
- 这个人没有别的账户，六张凭证都不属于门店和商户（W84）

### B-S102 一张截图只用一次：商家推广金和个人推广金之间也是，按图片内容比（`TestBalanceSampleTgShotOnce`，凭证 `tg_pay`、`tgc_pay`，规则 W76、W83；docs/LISTING_ADS_DESIGN.md TG94）

| 步骤 | 凭证 | 商家 `tg_balance` | 个人 `tgc_balance` |
|---|---|---|---|
| 商家用截图 X 充推广金 1,000.00，平台确认 | `tg_pay` | **1,000.00** | 0 |
| 一个人把同一张图 X 传上来充 1,000.00：`TG_SHOT_USED` | 无 | 1,000.00 | **0**（四个账户都是 0，没有凭证） |
| 这个人用截图 Y 充 300.00，平台确认 | `tgc_pay` | 1,000.00 | **300.00** |
| 商家把图 Y 传上来付服务费：`VALIDATION`；充推广金：`TG_PROOF_USED`；换一张自己的图付服务费就能提交（只提交、不确认，服务费账不动） | 无 | **1,000.00** | 300.00 |

- 商家推广金 1,000.00 − 1,000.00 = 0（W73），个人推广金 300.00 − 300.00 = 0（W80）；两本账之间没有凭证（W77、W84）

### HZ-S2 收费活动：报名约名额，到店结账用店铺余额付一部分（`TestBalanceSampleHZS2_ClassMeetup`，凭证 `refund`、`spend`，规则 W1、W4；PRICING_CHECK.md 的 HZ65、样例 HZ-S2；docs/MEETUP_DESIGN.md 第 12 节）

甜心烘焙（价内税 12%，没有包装费和服务费）的活动挂“亲子烘焙体验”一节课，名额价 **800.00**，没有活动和券。Ana 先在本店有退款余额 **300.00**（一张自取单 338.00 退了 300.00 进余额）。

| 步骤 | 凭证 | Ana 的退款余额 | `store_refund` | `store_sales` | 记完后 Ana 的余额 |
|---|---|---|---|---|---|
| 自取单退 300.00 进余额 | `refund` | +300.00 | −300.00 | | **300.00** |
| 在活动页报名：约到一个名额，服务单应付 800.00，不收钱 | 无 | | | | 300.00 |
| 当天前台签到（= 活动签到），结账：店铺余额付 300.00 | `spend` | −300.00 | | +300.00 | 300.00 − 300.00 = **0** |
| 其余 500.00 收现金，订单 800.00 = 300.00 + 500.00 付清 | 无（现金不进余额账本） | | | | **0** |

- 店铺的账：`store_refund` −300.00 + `store_sales` +300.00 = 0 = 顾客手里的余额 0 取负。
- 换一种情况：另一节课 3 个名额都约满了，Dan 在候补第一位；Bea（也有退款余额 300.00）开课前在活动页退出：订单照约课取消，没收过钱，**没有凭证**（这家店的凭证张数前后一样），Bea 的余额一直是 **300.00**；活动报名 3 → 2，Dan 自动补上、这时才建单（800.00，那一刻的价钱，不收钱），又是 3 / 3。
- 活动不加任何凭证种类，也没有金额：活动页上的“₱800”是从课程读的，页面不加减。每一步订单 `checked`，结账以后和退出以后都跑全账本检查（`walletClean`）。

### B-S104 招聘的点击：门店的和商城的合成一张 `tg_charge`，个人的记在自己那本（`TestBalanceSampleTgJobs`，凭证 `tg_pay`、`tg_charge`、`tgc_pay`、`tgc_charge`，规则 W73、W74、W80、W81、W84；docs/LISTING_ADS_DESIGN.md 第 8、20.7 节）

好味餐厅的商城计划出价 5.00、招聘计划出价 3.00；李太太推一推她的育儿阿姨（每天最多 20.00、3 天、出价 2.50）。同一个小时里：

| 步骤 | 凭证 | 好味 `tg_balance` | 好味 `tg_spent` | 李太太 `tgc_balance` | 李太太 `tgc_spent` |
|---|---|---|---|---|---|
| 平台记好味一笔收款 500.00；李太太转账 200.00 确认 | `tg_pay`、`tgc_pay` | **500.00** | 0 | **200.00** | 0 |
| 好味：商城 3.10 + 2.85 = **5.95**，招聘 2.10 × 3 = **6.30**；李太太的职位 1.00 × 2 = **2.00**，还没到整点 | 无 | 500.00 | 0 | 200.00 | 0 |
| 整点：好味**一张**，5.95 + 6.30 = **12.25**，备注“5 次点击”；李太太一张 **2.00**，备注“2 次点击” | `tg_charge`、`tgc_charge` | 500.00 − 12.25 = **487.75** | **12.25** | 200.00 − 2.00 = **198.00** | **2.00** |

- 好味的推广金：487.75 − 500.00 + 12.25 = **0**（W73）；点击记录：商城 **5.95**、招聘 **6.30**，5 次挂在同一张凭证上，12.25 = 凭证金额（W74）
- 李太太的个人推广金：198.00 − 200.00 + 2.00 = **0**（W80）；2 次挂在她那张 `tgc_charge` 上（W81）
- 好味的凭证没动李太太的账户，李太太的也没动好味的（W84）

### B-S105 个人的月账单：月初 + 这个月的每张凭证 = 月末（`TestBalanceSampleTgcBill`，凭证 `tgc_pay`、`tgc_pay_revoke`、`tgc_charge`、`tgc_click_back`、`tgc_refund`、`tgc_refund_revoke`，规则 W80–W84；docs/LISTING_ADS_DESIGN.md 第 9.2、20.9 节）

小美这个月第一次用个人推广金；月账单只读她 `tgc_balance` 上的凭证，不记账。

| 步骤 | 凭证 | `tgc_balance` | `tgc_paid` | `tgc_spent` | `tgc_out` |
|---|---|---|---|---|---|
| 转账 300.00 确认 | `tgc_pay` | **300.00** | −300.00 | 0 | 0 |
| 又一笔 150.00 确认，截图是别人的，撤销 | `tgc_pay`、`tgc_pay_revoke` | 300.00 + 150.00 − 150.00 = **300.00** | −300.00 | 0 | 0 |
| 推一推冰箱（出价 0.80）三次点击 0.62、0.55、0.80，整点一张 | `tgc_charge` | 300.00 − 1.97 = **298.03** | −300.00 | **1.97** | 0 |
| 0.55 那次平台认定不算，退回 | `tgc_click_back` | 298.03 + 0.55 = **298.58** | −300.00 | 1.97 − 0.55 = **1.42** | 0 |
| 申请退回 100.00，平台转出 | `tgc_refund` | **198.58** | −300.00 | 1.42 | **100.00** |
| 转账被退回来了，撤销 | `tgc_refund_revoke` | **298.58** | −300.00 | 1.42 | **0** |

- 这个月的月账单：月初 **0**；充值 300.00 + 150.00 = **450.00**，撤销充值 **150.00**，点击费 **1.97**，退回点击 **0.55**，退回 **100.00**，撤销退回 **100.00**；0 + 450.00 − 150.00 − 1.97 + 0.55 − 100.00 + 100.00 = **298.58** = 月末，**7** 张凭证
- 点击那一半：一天一个推一推一行，3 次点击都收费，收的 **1.97**、退回的 **0.55**、实际花的 **1.42** = 1.97 − 0.55（这次没有跨月的点击，所以和凭证的点击费 − 退回点击一样）
- 账户：298.58 − 300.00 + 1.42 + 0 = **0**（W80）
- 上个月：月初 0、月末 0、没有凭证和点击；下个月：月初 **298.58** = 现在的，没有凭证

### B-S106 记完账才写进来的点击再记一张；一家记不了不挡别家（`TestBalanceSampleTgLateClick`，凭证 `tg_pay`、`tg_charge`、`tgc_pay`、`tgc_charge`，规则 W73、W74、W75、W81；审查 R13 B50d-4）

甲、乙两家门店各充 100.00，丙是个人，充 200.00。都是同一个小时（三小时以前的那个）的点击。

| 步 | 凭证 | 键 | 推广金 |
|---|---|---|---|
| 甲点击 2.01、1.50，整点记账 3.51 | `tg_charge` | `tg_charge:甲:PHP:小时` | 100.00 − 3.51 = **96.49** |
| 甲同一小时又写进来一次 1.20，下一次记账 | `tg_charge` | 同上加 `:2` | 96.49 − 1.20 = **95.29** |
| 同一次记账里，乙的账坏了（余额被改成 0.50，它有 1.00 要记） | 没有 | | 乙不动，报错写明是乙；甲那张照记 |
| 乙的账改好，再记 | `tg_charge` | `tg_charge:乙:PHP:小时` | 100.00 − 1.00 = **99.00** |
| 丙 0.80，记账 | `tgc_charge` | `tgc_charge:丙:PHP:小时` | 200.00 − 0.80 = **199.20** |
| 丙同一小时又来一次 0.90，记账 | `tgc_charge` | 同上加 `:2` | 199.20 − 0.90 = **198.30** |

- 甲：95.29 − 100.00 + 4.71 = **0**（W73），`tg_spent` 4.71 = 2.01 + 1.50 + 1.20（W74）；丙：198.30 − 200.00 + 1.70 = **0**
- 把 `:2` 那张的键改成别的小时，W74 查得出来
- 流水里只有充值、退回、撤销的行带单号，整点扣费的没有（审查 1184f67 B50a…-9：原来 `:2` 被当成单号 2）

### B-S107 充值撤销了，等着的退回不能再转去那个账户；注销以后钱回来，平台代为申请退回（`TestBalanceSampleTgcPayerGone`，凭证 `tgc_pay`、`tgc_pay_revoke`、`tgc_refund`、`tgc_refund_revoke`，规则 W80、W83；审查 R13 B50d-3、B50d-5、B50d-6；docs/LISTING_ADS_DESIGN.md TG95）

| 步 | 凭证 | 推广金 | 已退 |
|---|---|---|---|
| 从 …2468 充 200.00（甲笔），确认 | `tgc_pay` | **200.00** | 0 |
| 从 …1357 充 300.00（乙笔），确认 | `tgc_pay` | **500.00** | 0 |
| 申请退回 150.00：转回最近一次的 …1357 | 没有 | 500.00 | 0 |
| 乙笔撤销：等着的那笔退回一起驳回，写明请重新申请 | `tgc_pay_revoke` | 500.00 − 300.00 = **200.00** | 0 |
| 重新申请退回全部：200.00，转回 …2468；平台转出 | `tgc_refund` | **0** | **200.00** |
| 注销账号；银行把那笔退回来了，撤销 | `tgc_refund_revoke` | **200.00** | **0** |
| 同一个事务里平台代为申请退回 200.00，转回 …2468；驳回被拒（`TGC_CLOSED`） | 没有 | 200.00 | 0 |
| 平台只转了 150.00（写原因） | `tgc_refund` | 200.00 − 150.00 = **50.00** | **150.00** |
| 剩下的 50.00 同一个事务里又代为申请；平台再转出 | `tgc_refund` | **0** | **200.00** |

- 0 − 200.00 + 0 + 200.00 = **0**（W80）；账本七行，记完后的推广金依次 200.00、500.00、200.00、0、200.00、50.00、0
- 直接改坏：一笔等着的退回指着已经撤销的乙笔；已注销账号的推广金和等着退回的对不上，W83 查得出来

### B-S110 注销以后再撤销一笔充值，等着的退回跟着改成剩下的（`TestBalanceSampleTgcClosedTopupRevoked`，凭证 `tgc_pay`、`tgc_pay_revoke`、`tgc_refund`、`tgc_refund_revoke`，规则 W80、W83；审查 1184f67 B50a…-2；docs/LISTING_ADS_DESIGN.md TG95）

两个人，开头一样：从 …2468 充 200.00（甲笔）、从 …1357 充 100.00（乙笔）= 300.00；全部退回、平台转出；注销账号；银行把那笔退回来了，平台代为申请 **300.00**，转回 …1357。

| 步 | 凭证 | 推广金 | 已退 | 等着的退回 |
|---|---|---|---|---|
| 第一个人：甲笔的截图是假的，撤销 | `tgc_pay_revoke` | 300 − 200 = **100.00** | 0 | 同一张申请改成 **100.00** |
| 平台转出 100.00 | `tgc_refund` | **0** | **100.00** | 没有 |
| 第二个人：平台先转 100.00（分两次转） | `tgc_refund` | 300 − 100 = **200.00** | **100.00** | **200.00** |
| 撤销甲笔 200.00 | `tgc_pay_revoke` | 200 − 200 = **0** | 100.00 | 没有剩的：那张申请作废，写明“充值撤销以后账上没有可以退的了” |

- 第一个人：0 − 100.00 + 100.00 = **0**；第二个人：0 − 100.00 + 100.00 = **0**（W80）；两边最后都 `walletClean`（W83：已注销的账号，推广金 = 等着退回的）
- 修之前第一步申请还写着 300.00、推广金 100.00：W83 一直报警，按 300.00 付回 `TG_SHORT`，又不能驳回（`TGC_CLOSED`）；余额和凭证没错

### B-S108 填错金额撤回以后同一张截图能再交；到账金额多得不对劲再确认一次（`TestBalanceSampleTgShotAgain`，凭证 `tgc_pay`、`tgc_pay_revoke`，规则 W65、W76、W83；审查 R13 B50d-2（brian 2026-12-28 定）、B50d-13）

| 步 | 结果 | 推广金 |
|---|---|---|
| 提交 2,000.00，等着时用同一张截图再交一笔 | 第二笔拒绝 `TG_SHOT_USED` | 0 |
| 撤回，改成 200.00 用同一张截图再交；再撤回，把同一张图重新上传再交 | 收下 | 0 |
| 平台确认时多打一个 0，写成 2,000.00（比提交的 200.00 多） | 不记账，先问一次 `TGC_CONFIRM_MORE`：提交的 200.00、确认后共 2,000.00 | 0 |
| 改成 200.00 确认 | `tgc_pay` | **200.00** |
| 又提交 5,000.00，实际到账 5,100.00：多于提交的，再问一次；管理员确定 | `tgc_pay` | 200.00 + 5,100.00 = **5,300.00** |
| 第一笔其实没到账，撤销；用它的截图再交 | `tgc_pay_revoke`；再交拒绝 `TG_SHOT_USED`（确认过的截图不能再用） | 5,300.00 − 200.00 = **5,100.00** |

- 商家推广金和服务费付款同样：驳回的充值，截图能再交；等着时同一张截图去付服务费被拒，撤回以后能付
- 直接把那笔撤回的充值改回等着，两边用同一张截图，W76 查得出来

### B-S109 同一笔打款记两次，先说“这个单号记过了”；钱都转走了再记别的才说不够（`TestBalanceSampleSameTransferAgain`，凭证 `mb_coupon`、`mb_payout`、`mb_payout_revoke`，规则 W71；审查 R13 B45-4、B45-7）

一张 390.00 的自取单，平台券减 50.00，完成后补贴 50.00 进商家余额。

| 步 | 凭证 | 商家余额 | 已打款 |
|---|---|---|---|
| 订单完成 | `mb_coupon` | **50.00** | 0 |
| 甲记打款 50.00，单号 BDO-X | `mb_payout` | 50.00 − 50.00 = **0** | **50.00** |
| 乙的页面还显示 50.00，也记 50.00、单号写成 bdo-x | 没有：拒绝 `MB_REF_USED`，带着那一笔的编号、日期和 50.00（原来先说“最多 0.00”，看不出是同一笔） | 0 | 50.00 |
| 再记 50.00，单号 BDO-Y | 没有：拒绝 `MB_SHORT` | 0 | 50.00 |
| 甲那笔转错了，撤销 | `mb_payout_revoke` | 0 + 50.00 = **50.00** | 50.00 − 50.00 = **0** |

- 50.00 − 50.00 + 50.00 = **50.00**；撤销那张凭证的操作人改成不是管理员，W71 查得出来，写明“原因、管理员、操作记录”三样里不全，打款那张没有问题

### ZT-S2 用储值付过一部分的桌，整桌取消（`TestBalanceSampleZTS2_CancelTablePaidFromBalance`，凭证 `stored_spend`、`stored_return`，规则 W4、W11、W57；docs/ORDER_ACTIONS_DESIGN.md 第 12 节）

不加新凭证种类。门店不设税、服务费。顾客充 1,000.00 送 200.00。

| 步骤 | 应付 | 凭证 | 本金 | 赠送 | 用余额付的 |
|---|---|---|---|---|---|
| 扫码点套餐 456.00，自己用余额付：按 1,000 : 200 拆，本金 456.00 × 1000 ÷ 1200 = 380.00，赠送 76.00 | 456.00 | `stored_spend` | 1,000.00 − 380.00 = **620.00** | 200.00 − 76.00 = **124.00** | 456.00 |
| 又点冰沙 123.00，没付 | 456.00 + 123.00 = **579.00** | — | 620.00 | 124.00 | 456.00 |
| 店员取消整桌 | **0** | `stored_return` 一张：本金 +380.00、赠送 +76.00，`store_stored_sales` +456.00 | **1,000.00** | **200.00** | **0** |
| 再点一次取消 | 0 | — | 1,000.00 | 200.00 | 0 |

### B-S111 充值送关着：不卖新的，老储值照常付、退、退储值（`TestBalanceSampleStoredOff`，凭证 `topup`、`stored_spend`、`stored_refund`、`stored_cashout`，规则 W9、W15；docs/MERCHANT_FEATURES_DESIGN.md F18、GJ6、GJ7、第 21.5 节）

不加新凭证种类。门店不设税、服务费、包装费。充值送活动同 B-S1：充 1,000.00 送 200.00，这一档送两张 50.00 券。

| 步骤 | 计算 | 本金 | 赠送 | 门店那边 |
|---|---|---|---|---|
| 顾客出示充值码，柜台还没收钱；活动进行中 | 关不掉：`FEATURE_IN_USE`，列出“充值送活动在进行”“充值在等付款” | 0 | 0 | 0 |
| 收现金确认 | `topup` | **1,000.00** | **200.00** | `store_topup` −1,000.00、`store_bonus` −200.00 |
| 暂停活动，再关 | 关掉；登录的 `kept` 有 `stored`（顾客还有储值） | 1,000.00 | 200.00 | 不变 |
| 顾客再充、柜台给人充、新建活动、重新开始老活动 | 都是 `FEATURE_OFF`，什么都不记；店铺页不卖充值 | 1,000.00 | 200.00 | 不变 |
| 两份鸡 338.00 − 券 50.00 = 288.00，全部用储值（同 B-S1） | 赠送 ⌊28800 × 20000 ÷ 120000⌋ = **48.00**，本金 **240.00** | 760.00 | 152.00 | `store_stored_sales` +288.00 |
| 取走后退一份鸡（D7a） | 288.00 − (169.00 − 50.00) = **169.00**，全是储值（SV-S3）：本金 ⌊16900 × 24000 ÷ 28800⌋ = ⌊14083.3⌋ = **140.83**，赠送 169.00 − 140.83 = **28.17** | 760.00 + 140.83 = **900.83** | 152.00 + 28.17 = **180.17** | `store_stored_sales` 288.00 − 169.00 = **119.00** |
| 门店原因退储值（同 B-S2） | 退全部本金 **900.83**，扣回 0，作废赠送 **180.17** | 0 | 0 | `store_cashout` +900.83、`store_bonus_void` +180.17 |

- 门店那边：−1,000.00 − 200.00 + 119.00 + 900.83 + 180.17 = **0**（W15）；退完以后 `kept` 里没有 `stored`，最后 `walletClean` 全过

### B-S112 退款和找零存店铺余额关着：不存新的，余额照常付、照常回余额（`TestBalanceSampleStoreCreditOff`，凭证 `refund`、`spend`，规则 W15、W16；F20、GJ7）

不加新凭证种类。B-S3 的三张单，中间把这一项关掉。

| 步骤 | 计算 | 退款余额 | `store_refund` | `store_sales` |
|---|---|---|---|---|
| A 单 338.00 付现金，退一份鸡 169.00 存进余额（还开着） | 全是现金那份 | **169.00** | −169.00 | 0 |
| 关掉（没有要先处理的） | `kept` 有 `store_credit`；付款设置的“免找零”跟着关 | 169.00 | −169.00 | 0 |
| B 单 茶 + 水 = 99.00，全部用余额 | spend 99.00 | 70.00 | −169.00 | 99.00 |
| 退 B 单的茶，选“存入余额” | `FEATURE_OFF`，不记 | 70.00 | −169.00 | 99.00 |
| 退 B 单的茶 69.00，选退钱 | 全是余额付的：现金那份 0，余额那份 69.00 回余额（老钱回原处，不是新存） | **139.00** | −169.00 | 30.00 |
| C 单 338.00 = 余额 139.00 + 现金 199.00 | spend 139.00 | **0** | −169.00 | 169.00 |

- 门店那边 −169.00 + 169.00 = 0 = 顾客手里 0 的负数（W15）；余额用完 `kept` 里没有 `store_credit`。“免找零”关着不能选存进余额（`CHANGE_OFF`）见 ZL-S7

### B-S113 次卡关着：不卖新卡，老卡照常抵、退、退卡（`TestBalanceSamplePacksOff`，凭证 `pack_buy`、`pack_use`、`pack_return`、`pack_cashout`，规则 W21–W24；F19、GJ6、GJ7）

不加新凭证种类。B-S16 的理发店和卡：“剪发 10 次” **2,500.00**，每次抵剪发的基础价 300.00（本金 250.00 + 优惠 50.00）。

| 步骤 | 计算 | 卡上本金 / 次数 | `store_pack_in` | `store_pack_sales` | `store_pack_discount` |
|---|---|---|---|---|---|
| 柜台开始卖卡，顾客还没念验证码 | 关不掉：`FEATURE_IN_USE`，“次卡在等付款” | — | 0 | 0 | 0 |
| 念对验证码，收现金 | `pack_buy` | **2,500.00 / 10** | −2,500.00 | 0 | 0 |
| 关掉 | `kept` 有 `packs`；给另一位顾客卖卡 `FEATURE_OFF` | 2,500.00 / 10 | −2,500.00 | 0 | 0 |
| 剪发指定 Ken 450.00，卡抵 300.00，现金 150.00 | `pack_use` | **2,250.00 / 9** | −2,500.00 | +300.00 | −50.00 |
| 退这次剪发（同 B-S18） | 卡回 300.00（一次），退钱 450.00 − 300.00 = **150.00** | **2,500.00 / 10** | −2,500.00 | 0 | 0 |
| 门店原因退卡 | 退剩余本金 **2,500.00**，扣回 0 | 0 | −2,500.00 | 0 | 0（`store_pack_cashout` +2,500.00） |

- 门店那边 −2,500.00 + 2,500.00 = **0**；卡退了 `kept` 里没有 `packs`，`walletClean` 全过

### B-S114 竞价推广关着：计划开不了，推广金照常退回（`TestBalanceSampleTgOff`，凭证 `tg_pay`、`tg_refund`，规则 W73、W77；F25、GJ6、GJ7）

不加新凭证种类。

| 步骤 | `tg_balance` | `tg_paid` | `tg_out` |
|---|---|---|---|
| 业务员当面收 500.00 | **500.00** | −500.00 | 0 |
| 出价 3.00 的计划在投：关不掉（`FEATURE_IN_USE`，“推广在投”）；停投以后关掉 | 500.00 | −500.00 | 0 |
| 让计划再开始投：`FEATURE_OFF`；`kept` 有 `tg` | 500.00 | −500.00 | 0 |
| 申请退回 500.00，平台转账（停投、申请退回关着也能做） | **0** | −500.00 | **500.00** |

- 0 − 500.00 + 0 + 0 + 500.00 = **0**（W73）；推广金没了 `kept` 里没有 `tg`，`walletClean` 全过

### B-S115 申请审批和奖惩：账清了才关得掉，关着什么都不记（`TestBalanceSampleRequestsOff`，凭证 `staff_advance`、`staff_fine`、`staff_receive`、`staff_expense`，规则 W15、W28–W32、W35、W44；docs/MERCHANT_FEATURES_DESIGN.md F13、GJ6、GJ7、第 21.6 节）

不加新凭证种类。店里有一条店规“收钱当面点清”；小林有一天年假批了（十天后），不算等人处理。每一步后面是这时关“申请审批和奖惩”的结果。

| 步骤 | 小林 | 阿成 | `store_staff_cash` | `store_staff_fine` | `store_staff_cost` | 关掉 |
|---|---|---|---|---|---|---|
| 小林申请借 500.00（现金还） | 0 | 0 | 0 | 0 | 0 | 拒：等人处理（这张借款单） |
| 店主批准 | 0 | 0 | 0 | 0 | 0 | 拒：待付款（这张借款单） |
| 从钱箱付 500.00（`staff_advance`） | **−500.00** | 0 | **+500.00** | 0 | 0 | 拒：往来账没清（小林） |
| 店主按店规罚阿成 100.00 现金，等他说明 | −500.00 | 0 | +500.00 | 0 | 0 | 拒：奖惩在走（FK-0001） |
| 阿成说明，店主维持（`staff_fine`） | −500.00 | **−100.00** | +500.00 | **+100.00** | 0 | 拒：往来账没清（小林、阿成） |
| 阿成交 100.00 现金（`staff_receive`） | −500.00 | **0** | **+400.00** | +100.00 | 0 | 拒：往来账没清（小林） |
| 小林报销 200.00（一张小票），等审批 | −500.00 | 0 | +400.00 | +100.00 | 0 | 拒：等人处理（这张报销单） |
| 经理批准，冲借款（`staff_expense`） | **−300.00** | 0 | +400.00 | +100.00 | **−200.00** | 拒：往来账没清（小林） |
| 小林还 300.00 现金（`staff_receive`） | **0** | 0 | **+100.00** | +100.00 | −200.00 | **关掉** |
| 关着：小林新申请借 100.00、申请撤销那天年假 | 0 | 0 | +100.00 | +100.00 | −200.00 | 都是 `FEATURE_OFF`，不记账 |

- 店里 +100.00 + 100.00 − 200.00 = **0** = −（小林 0 + 阿成 0）（W15）；现金：付出 500.00，收回 100.00 + 300.00，净付出 100.00，就是报销的 200.00 减去罚款的 100.00
- 关掉前后往来账（店主看的整张、小林自己的三条：还款、报销、借款）读出来一样；每一步 `staffChecked`，最后 `walletClean` 全过

### B-S116 总部锁定关闭“退款和找零存店铺余额”：旧余额照常付（`TestBalanceSampleHQStoreCreditOff`，凭证 `refund`、`spend`，规则 W15、W16；F20、GJ7、GJ16，docs/MERCHANT_FEATURES_DESIGN.md 第 21.7 节）

不加新凭证种类。连锁两家店，都在第一家买，B-S3 的商品：鸡 169.00（微辣不加钱）、茶 69.00、水 30.00，不收税、服务费、包装费。和 B-S112 一样，只是关它的是总部下发（锁定），店主自己打不开。

| 步骤 | 顾客余额 | `store_refund` | `store_sales` | 说明 |
|---|---|---|---|---|
| A 两只鸡 338.00 付现金，取走 | 0 | 0 | 0 | |
| 退一只鸡 169.00 进余额（开着） | **169.00** | **−169.00** | 0 | `refund`，全是现金那份 |
| 总部模板“退款和找零存店铺余额”锁定关闭，下发 | 169.00 | −169.00 | 0 | 两家店都改（没有要先处理的），不记账；店主打开回 `FEATURE_LOCKED`；`kept` 有 `store_credit` |
| B 茶 69.00 + 水 30.00 = 99.00，全用余额 | **70.00** | −169.00 | **+99.00** | `spend` 99.00 |
| B 的茶退进余额 | 70.00 | −169.00 | +99.00 | `FEATURE_OFF`，不记账 |
| C 两只鸡 338.00 = 余额 70.00 + 现金 268.00 | **0** | −169.00 | **+169.00** | `spend` 70.00；99.00 + 70.00 |

- 店里 −169.00 + 169.00 = **0** = −（顾客 0）（W15）；余额用完以后登录的 `kept` 里不再有这一项
- 每一步 `checked`，最后 `walletClean` 全过

### B-S117 平台不开放“充值送”并一起关掉：在用的跳过，旧储值照常付（`TestBalanceSamplePlatformStoredOff`，凭证 `topup`、`stored_spend`、`stored_cashout`，规则 W9、W15；F18、GJ6、GJ7、GJ18，docs/MERCHANT_FEATURES_DESIGN.md 第 21.8 节）

不加新凭证种类。B-S111 的店和数字：门店不设税、服务费、包装费，充值送活动充 1,000.00 送 200.00（这一档送两张 50.00 券），两份鸡 338.00 − 券 50.00 = 288.00。和 B-S111 一样，只是关它的是平台“不开放：已打开的店一起关掉”。

| 步骤 | 本金 | 赠送 | `store_topup` | `store_bonus` | `store_stored_sales` | `store_cashout` | `store_bonus_void` | 说明 |
|---|---|---|---|---|---|---|---|---|
| 顾客充 1,000.00 送 200.00 | **1,000.00** | **200.00** | **−1,000.00** | **−200.00** | 0 | 0 | 0 | `topup` |
| 平台：充值送不开放，一起关掉 | 1,000.00 | 200.00 | −1,000.00 | −200.00 | 0 | 0 | 0 | 这家店跳过：`in_use`，充值送活动在进行（1 个）；还开着；不记账 |
| 店主停掉活动，平台再保存一次 | 1,000.00 | 200.00 | −1,000.00 | −200.00 | 0 | 0 | 0 | 这家店关掉，记录来源“平台”、不写人名；`kept` 有 `stored`；店主打开回 `FEATURE_CLOSED`，卖新充值回 `FEATURE_OFF` |
| 两份鸡 288.00 全用储值，取走 | **760.00** | **152.00** | −1,000.00 | −200.00 | **+288.00** | 0 | 0 | `stored_spend`：赠送 ⌊28800 × 20000 ÷ 120000⌋ = **48.00**，本金 **240.00** |
| 平台重新开放充值送 | 760.00 | 152.00 | −1,000.00 | −200.00 | +288.00 | 0 | 0 | 平台关掉的，再打开（来源“平台”）；活动还是停着；不记账 |
| 门店原因退储值 | **0** | **0** | −1,000.00 | −200.00 | +288.00 | **+760.00** | **+152.00** | `stored_cashout`：退全部本金 1,000.00 − 240.00 = **760.00**，扣回 0，作废赠送 200.00 − 48.00 = **152.00** |

- 门店那边：−1,000.00 − 200.00 + 288.00 + 760.00 + 152.00 = **0**（W15）
- 每一步 `checked`，最后 `walletClean` 全过；测试结束把平台设置改回开放、删掉平台那张表的行

### B-S118 常用组合“想多做回头客”重新打开充值送：打开不记账，之后照常记（`TestBalanceSampleComboStoredOn`，凭证 `topup`、`stored_spend`、`stored_cashout`，规则 W9、W15；F18、GJ10，docs/MERCHANT_FEATURES_DESIGN.md 第 8.2、21.9 节）

不加新凭证种类。B-S111 的店：门店不设税、服务费、包装费，充值送活动里“首充 300.00 送 30.00”这一档（不送券），一只鸡 169.00。充值送先关着，店主在进阶页点“想多做回头客”的“一次打开”，充值送和组合里其他几项一起打开（这家店别的几项原来就开着）。

| 步骤 | 本金 | 赠送 | `store_topup` | `store_bonus` | `store_stored_sales` | `store_cashout` | `store_bonus_void` | 说明 |
|---|---|---|---|---|---|---|---|---|
| 活动暂停，充值送关掉 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 卖充值回 `FEATURE_OFF`；不记账 |
| 常用组合“想多做回头客”一次打开 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 充值送开着，来源“常用组合”，没有跳过的；不记账；店主再把活动开始 |
| 首充 300.00 送 30.00 | **300.00** | **30.00** | **−300.00** | **−30.00** | 0 | 0 | 0 | `topup` |
| 一只鸡 169.00 全用储值，取走 | **146.36** | **14.64** | −300.00 | −30.00 | **+169.00** | 0 | 0 | `stored_spend`：赠送 ⌊16900 × 3000 ÷ 33000⌋ = ⌊1536.36⌋ = **15.36**，本金 169.00 − 15.36 = **153.64** |
| 门店原因退储值 | **0** | **0** | −300.00 | −30.00 | +169.00 | **+146.36** | **+14.64** | `stored_cashout`：退本金 300.00 − 153.64 = **146.36**，扣回 0，作废赠送 30.00 − 15.36 = **14.64** |

- 门店那边：−300.00 − 30.00 + 169.00 + 146.36 + 14.64 = **0**（W15）
- 每一步 `checked`，最后 `walletClean` 全过

### B-S119 朋友用余额付整单，退一件、送到后再退一件（`TestBalanceSampleBS119_FriendPaysFromBalance`，凭证 `spend`、`return`、`refund`，规则 W4–W7、W57、W58、W85、W86；PRICING_CHECK.md DF-S1）

不加新凭证种类（B-S119 到 B-S125 都是）。店不设税、服务费、包装费，配送费 49.00；卤肉饭 150.00 + 牛肉面 180.00 + 珍珠奶茶 90.00 + 49.00 = **469.00**。小周下单时请朋友付，阿杰有退款余额 620.00。

| 步骤 | 阿杰 | 小周 | 说明 |
|---|---|---|---|
| 下单，等朋友付 | 620.00 | 0 | 不记凭证 |
| 阿杰付 | **151.00** | 0 | `spend` 469.00，操作人是阿杰；620.00 − 469.00 |
| 奶茶卖完 | **241.00** | 0 | `return` 90.00；订单应付 379.00 = 余额付的 379.00 |
| 送到，卤肉饭凉了退款 | **391.00** | 0 | `refund` 150.00 |

- 阿杰净付 620.00 − 391.00 = **229.00** = 180.00 + 49.00（牛肉面和配送费）；小周的账户一张凭证都没有（W86）

### B-S120 转账付的单退款退进余额，进付款的人的余额（`TestBalanceSampleBS120_TransferRefundedIntoBalance`，凭证 `refund`，规则 W5–W7、W86；PRICING_CHECK.md DF-S3）

同一张单，阿杰转账 469.00、店员已收款，送到后奶茶洒了，店员选退进余额 90.00。以前没用过余额的单退给下单的人；代付的单 `payer_customer_id` 是阿杰：阿杰 0 + 90.00 = **90.00**，小周 **0**。对账线上收款 469.00，店铺留下 379.00。

### B-S121 下单的人先用过自己的余额，朋友付整单时退回（`TestBalanceSampleBS121_OwnBalanceComesBack`，凭证 `spend`、`return`，规则 W4、W58、W85、W86；PRICING_CHECK.md DF-S4）

| 步骤 | 小周 | 阿杰 | 订单余额付的 | 还要付 | 说明 |
|---|---|---|---|---|---|
| 小周下单，用掉余额 | **0** | 500.00 | 50.00 | **419.00** | `spend` 50.00（小周），写了门口给 500.00 |
| 阿杰付整单 | **50.00** | **31.00** | **469.00** | **0** | 同一个事务：`return` 50.00（小周），`spend` 469.00（阿杰）；500.00 − 469.00 |
| 骑手送到 | 50.00 | 31.00 | 469.00 | 0 | 骑手收 0，不找零 |

- 小周在这张单上 −50.00 + 50.00 = **0**（W86）；阿杰扣的 469.00 = 申请上的 469.00（W85）

### B-S122 转账没到账，换一位用余额付（`TestBalanceSampleBS122_NotSeenThenAnotherPays`，凭证 `spend`，规则 W4、W85；PRICING_CHECK.md DF-S5）

阿杰说转了 469.00，等店员看的时候 Maria 付：`PAY_TAKEN`，500.00 不动。店员点没收到：不记凭证。Maria 付：500.00 − 469.00 = **31.00**。订单预付 0 + 余额付 469.00 = **469.00**。

### B-S123 不够、金额变了、自己付自己：什么都不记；同一下点两次只扣一次（`TestBalanceSampleBS123_RefusedTakesNothing`，凭证 `spend`，规则 W4、W85；PRICING_CHECK.md DF-S7）

| 步骤 | 结果 | 余额 |
|---|---|---|
| 阿杰 400.00 付 469.00 | `CREDIT_SHORT` | 阿杰 400.00 |
| 小周 600.00 付自己的申请 | `PAY_ASK_OWN` | 小周 600.00 |
| 奶茶退掉，应付 379.00；Maria 页面上还是 469.00 | `PAY_CHANGED` | Maria 500.00 |
| 阿杰付 379.00，同一个键点两次 | 付好一次 | 阿杰 400.00 − 379.00 = **21.00** |
| Maria 再付 | `PAY_ASK_OVER` | Maria 500.00 |

### B-S124 朋友用储值付，两位朋友同时付，店铺拒单（`TestBalanceSampleBS124_StoredValuePaysForAFriend`，凭证 `topup`、`stored_spend`、`stored_return`，规则 W10–W13、W85、W86）

阿杰、Maria 各充 500.00 送 50.00，同时点付 469.00：只有一位付成，另一位不动。付成的那位：赠送 ⌊46900 × 5000 ÷ 55000⌋ = ⌊4263.63⌋ = **42.63**，本金 469.00 − 42.63 = **426.37**。

| 步骤 | 付成的那位 本金 / 赠送 | 另一位 本金 / 赠送 |
|---|---|---|
| 充值 | 500.00 / 50.00 | 500.00 / 50.00 |
| 同时付 469.00 | **73.63** / **7.37** | 500.00 / 50.00 |
| 店铺拒单 | **500.00** / **50.00** | 500.00 / 50.00 |

- 小周从头到尾 0；每一步 `checked`，最后 `walletClean` 全过

### B-S125 自建群拼单的整单请朋友付（`TestBalanceSampleBS125_FriendPaysAGroupOrder`，凭证 `spend`、`return`，规则 W4、W85、W86；PRICING_CHECK.md DF-S8）

Ann 发起、Bob 和 Cat 加商品的一张单，150.00 + 180.00 + 90.00 + 配送费 48.00 = 468.00，Ann 请阿杰付。群友给发起人多少只是页面上写的，不进账本。

| 步骤 | 阿杰 | Ann、Bob、Cat | 说明 |
|---|---|---|---|
| 阿杰付 | 620.00 − 468.00 = **152.00** | 0 | `spend` 468.00 |
| 奶茶卖完 | 152.00 + 90.00 = **242.00** | 0 | `return` 90.00 |

## 5. 运行时的保护（不靠测试也成立的）

### 5.1 数据库拦

- 账本表、规则表、日终表、老的平台钱包表：触发器拒绝 `UPDATE/DELETE`（追加型）。
- 账户余额：只有记账触发器能改（看 `pg_trigger_depth()`，会话变量开不了门）。只看“是不是在触发器里”还不够，以后别的触发器改余额也会被放过，所以迁移 00264 再拦两道（审查 5b80f72 M1-8，`TestBalanceMovesOnlyWithItsPosting`）：改余额的同时明细编号必须正好加 1、带着哈希，否则当场拒；事务提交时再核一次（延迟约束触发器 `wallet_account_head`）：账户头上的余额、编号、哈希必须就是它最后一行明细写的，对不上整个事务回滚。
- 同一个幂等键再记一次，内容必须和已经记的那张一样，否则 `wallet_post_journal` 报错（W20，M1-9）。
- 应用角色 `waimai_app` 没有账本表的写权限，只能调 `wallet_post_journal`；冻结、备注这几列可以改。迁移用表的所有者跑（`MIGRATE_DATABASE_URL`），应用用 `waimai_app`（`DATABASE_URL`），设置见 DEPLOY.md。用错了角色，后台“余额账本”页会显示安全警告 `APP_ROLE`。
- `order_refunds` 金额列不能改；存进余额 + 撤回 恒定；不能删。谁退的、谁批的、什么时候、原因、顾客同意方式、对应的售后单也不能改；付款方式、撤回时间和撤回人只有撤回（改成现金）时跟着变（迁移 00151，2026-12-01 审查 L12，`TestReviewRefundKeepsWhoAndWhen`）。
- 记账时只有“顾客余额会变成负数”（约束 `wallet_accounts_not_negative`）才报“余额不足”`CREDIT_SHORT`；别的规则被违反是代码错误，按错误报出来，不再说成余额不够（审查 L13，`TestReviewOnlyShortIsCreditShort`）。

- **限额没设过就按币种给默认值**（审查 21f1e0c M3-12，brian 2026-12-22 定）：门店的四条线，退进余额超过多少要经理（`credit_approve_over`）、一个人一天最多退多少（`credit_daily_limit`）、顾客授权自动用余额每单最高（`auto_spend_max`）、充值超过多少要经理（`topup_approve_over`），店主没设过时库里是空的，用的时候按门店的币种算：约等于 ₱2,000.00、₱5,000.00、₱2,000.00、₱5,000.00（`balance_limits.go` 的 `aboutPesos`，按大致汇率换算、留两位有效数字，例如 ₱2,000.00 是 S$47、₫860,000、US$34、¥5,200）。原来不分币种都存 200000 / 500000，新加坡的店等于 S$2,000.00 不用验证码，越南的店等于 ₫2,000。店主设过的数（含 0）原样用，换币种也不动。顾客第一次打开授权时页面给的建议上限（₱1,000.00）、储值大额退款的线（₱5,000.00）也这样换算（`TestAboutPesos`、`TestReviewR11BalanceLimitsInTheStoresMoney`）。店主在余额页保存“每单最高”原来存不上（接口没读这个数），现在能改、能填 0 关掉，不带这个数就不动（B02+B03+B04-1，`TestStoreCreditRoutes`）。

### 5.1a 并发时的排队

- 同一个店员在同一家店退款进余额：`creditRefundLimits` 先拿“门店 + 店员”的事务锁再数今天已退多少，两笔同时提交也不会一起越过每日额度（`TestCreditDailyLimitUnderConcurrency`：额度 30.00，两张单各退 20.00 同时提交，只进一笔）。
- 退进余额又改成现金的那笔（撤回）仍算进当天的额度：数的是 `to_credit + revoked_credit`，不然“退进余额 → 改成现金 → 再退进余额”能绕过每日额度；“下单后马上退进余额”“某个店员退得特别多”两种提醒也照这样算（2026-12-01 brian 定，审查 D3；样例 B-S14）。
- 充值档位的名额：确认充值时先锁档位行，再另一条语句数已付笔数，最后一个名额不会给两个人（`TestTopupLastPlaceUnderConcurrency`：名额 1，两位顾客同时确认，只有一笔入账 500.00 + 80.00）。

### 5.2 哈希链和指纹

每行明细的哈希接成链（W18），`wallet_chain_breaks(since)` 逐行重算。全部账户 `last_hash` 再算一个**指纹**（digest），每次检查都记在 `wallet_check_runs`，后台显示。把每天的指纹抄到账本之外（例如发到告警群），以后任何人改过历史，重算出来的指纹就对不上。

### 5.3 日终关账

每家门店（和平台、每个全连锁钱包：按商户第一次设钱包时第一家门店的时区，`merchant_wallets.timezone`）每天过了当地午夜 **1 小时**（按数据库的时钟，不按应用服务器的；2026-12-01 审查 J12：凭证的时间是它的事务开始的时间，午夜前开始、午夜后才提交的事务要等它提交完再关账，关过的日子不能再写），后台任务（每小时检查时顺带 `CloseWalletDays`）调 `wallet_close_day` 写下每个账户当天的期初、收、付、期末，关过的日子不能再改。函数自己也拦顺序（迁移 00264，审查 5b80f72 M1-6）：只关已经过完的日子；关过账的账本只能关“上一个已关日子的后一天”；第一次关账只能是账本第一笔明细那天（或更早的空日子）。跳过一天、关到未来，都报错，不会留下进不了任何日结的明细。商家后台“店铺余额 → 日终试算”、平台后台“余额账本 → 日终试算”能看到。

### 5.4 自动检查和告警

订单逐张的规则（W3–W13、W22、W55–W58、FW3–FW7、W64、W70、W72）一次查 5,000 张（`internal/app/wallet_orders_check.go`，docs/RECOMPUTE_DESIGN.md CF7），每批在同一个快照里读，查的时候有人下单付款也不会误报；单张单的检查（`checked`、`make pricing-check-db`）就是一批只有一张，用的是同一份代码，两种查法不会各说各的。核对和平台月结单、服务费提醒、欠费停用在后台任务里单独一条线（`tickBooks`），查全部时不挡着别的任务。

后台任务每小时查一次新记的账（W1、W2、W15、W16、W18、W47、W49、W52 和新动过的订单；W48 跟 W15 一起），每 24 小时查一次全部（再加 W8、W14、W19、W50、W51）。平台服务费账的 W63–W67 和停用状态 W69（`checkFeeBooks`、`checkFeeLocks`）跟全账本检查一起跑。欠费停用另有自己的后台任务 `fee_watch`（每 10 分钟）：只看跟时间走的事（最早一笔拖了多少天、商户单独上限和临时放行到期），不记账；同一轮把新的停用和待确认的付款推到 `WALLET_ALERT_WEBHOOK`（每件事只说一次）。

每小时那次只看新记的明细（docs/RECOMPUTE_DESIGN.md CF10）：动过的账户，W2 从新记的第一笔之前那行的 `balance_after` 接着加，W18 看最后一行的编号，不再每次都从账户的第一笔加起、数起。新记的明细、账户余额和编号有错，一小时内照样报；**有人改了以前的旧明细，由每天那次从第一笔加的全量核对报**（`TestHourlyCheckGoesOnFromBefore`）。关账 `wallet_close_day` 也改成只找那一天的凭证（迁移 00439），写出的每一行和原来一样。

- “新记的”从**上上次**检查记下的编号算起，不是上一次：凭证的编号在写的时候就拿了，提交可能晚一点，上一次检查读最大编号时还没提交的凭证编号比它小，从上上次算起下一个小时还会再查到它（2026-12-01 审查 L10，`TestReviewWalletCheckRereadsLateJournals`）。
- 同一时间只有一个 worker 在查：先拿会话级的 advisory 锁 `wallet_check`，拿不到就这次不查，不会两个 worker 一起查、重复告警（审查 L11，`TestReviewWalletCheckOneAtATime`）。

发现问题：

- 平台后台左侧“余额账本”出红色数字，页面顶部列出每一条问题；
- 配了 `WALLET_ALERT_WEBHOOK`（企业微信、钉钉、飞书、Slack、Telegram 机器人都可以，怎么填见 [DEPLOY.md](DEPLOY.md) 第 8 节）就推送一条，6 小时内不重复推。对方回“没收下”的不算推过，下一次检查再推。

---

## 6. 改动流程（每个涉及余额的 PR 都要做）

1. **先想清楚记账**：这次的业务是哪种凭证？动哪几个账户、各记多少？钱从哪来、到哪去？第 2.3 节表里没有的，要先加凭证种类和规则表（迁移），并写进本文第 2 节。拿不准的业务规则先问 brian。
2. **只走一个入口**：只用 `postJournal` / `postNew`（数据库函数 `wallet_post_journal`），不要直接写账本表，也不要绕过规则表。
3. **幂等**：订单派生的凭证用固定的幂等键（同一件事永远同一个键）；顾客或店员按按钮触发的写操作，前端带 `Idempotency-Key`，后端用 `idemBegin`/`idemSave`。
4. **锁顺序**：先锁顾客（`lockCustomer`），再按 `store_sales → store_refund → store_stored_sales` 锁门店账户；`inTx` 遇到死锁会重试一次，但不要依赖它。
5. **写手算样例**：在 `internal/app/balance_check_test.go` 加样例（数字手算），并写进本文第 4 节：每一步每个账户该是多少，最后门店那边加起来 = 顾客那边的负数。
6. **写场景测试**：真库建单，每一步 `checked(t, "步骤", orderID)`，最后 `walletClean(t)`（全账本 W1–W20 都过）。新的检查规则要有一条“改坏数据能被抓到”的测试。
7. **改了规则**：同步更新 `wallet_check.go`、本文第 3 节、PRICING_CHECK.md 第 2.3 节的链接。
8. **跑验算**：`make balance-check` 全部通过；有真实数据时再跑 `make pricing-check-db DAYS=0`，结果 `balance books: 0 problems`。
9. **PR 描述里写“余额验算”一节**（可以和“金额验算”合在一起）：动了哪些凭证和账户、新加的样例和测试、`make balance-check` 的结果。
10. **验算发现现有的账本身不对（不是这次改动引起的）时，先停下告诉 brian**：哪个账户、哪条规则、差多少，等 brian 决定。

### 不允许

- 用浮点数算余额，或者多处各自取整再相加
- 直接 `INSERT/UPDATE/DELETE` 账本表、`wallet_accounts.balance`，或在迁移里关掉触发器改账（老账要改只能加冲回或重分类凭证，像 00085 那样）
- 让应用用数据库所有者或超级用户连接（线上）
- 为了让测试通过去改第 4 节样例的数字，或跳过、删掉验算测试和检查规则
- 关掉或忽略后台的账本告警

---

## 7. 告警了怎么办

1. 打开平台后台“余额账本”，看问题列表（每条带规则编号、账户或凭证号）。
2. 先停掉相关操作：平台后台冻结有问题的顾客账户或整家店的余额（冻结后不能再用、不能再存），必要时暂停该店的储值活动。
3. 按规则编号查：W18 先比对备份和指纹（有人改过库）；W1/W2/W15 看最近的凭证；W16/W14/W8 看对应的退款、退储值、充值单。
4. 告诉 brian，等决定。更正只能用新凭证（冲回或调整），不能改原来的明细。
5. 更正后手动跑一次全量检查（`make pricing-check-db DAYS=0`，或等下一次每日检查），确认 0 问题，后台的红色数字才会消失。
