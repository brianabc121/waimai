## 改了什么

## 金额验算

<!-- 涉及商品价格、订单金额的改动必须填（docs/PRICING_CHECK.md 第 5 节）；不涉及写“不涉及”。 -->
- [ ] 不涉及金额
- [ ] 涉及金额：落在 PRICING_CHECK.md 第 3 节第 __ 格；新增手算样例 __；场景测试每步 `checked`；`make pricing-check` 结果：

## 余额验算

<!-- 涉及店铺余额、储值、平台余额、余额账本的改动必须填（docs/BALANCE_CHECK.md 第 6 节）；不涉及写“不涉及”。 -->
- [ ] 不涉及余额
- [ ] 涉及余额：动了哪些凭证和账户 __；新增手算样例 __；场景测试每步 `checked` 且 `walletClean`；`make balance-check` 结果：

## 模板检查

<!-- 改了 web/src/themes/（模板、SDK、配色方案）必须填（docs/STORE_THEME_API.md 第 9 节）；没改写“不涉及”。 -->
- [ ] 不涉及店铺模板
- [ ] 涉及店铺模板：`make theme-check` 结果：

## CI 改动

<!-- 改了 .github/workflows/、e2e/ci.txt、e2e/ci-*.sh、tools/goshard/ 必须填（docs/CI_GUIDE.md 第 7 节）；没改写“不涉及”。 -->
- [ ] 不涉及 CI
- [ ] 涉及 CI：改了什么、检查名变没变 __；一次 CI 的任务数 __；改前改后每个任务的用时 __；`make ci-check` 结果：

## 测试
