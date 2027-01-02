# 给 AI 编码助手（Claude、codex 等）的仓库规则

用户用中文交流；文档、提交说明、PR 描述用中文写。

## 铁规则：金额改动必须验算

**凡是新增或改动涉及商品价格、订单金额的功能（菜价、规格、加料、活动、券、结账打折/抹零/改实收、服务费、包装费、配送费、税、加单、退菜、退款、对账、账单、金额流水、币种），都必须按 [docs/PRICING_CHECK.md](docs/PRICING_CHECK.md) 验算，验算全部通过才能合并。这是项目负责人 brian 定的规则，不能出错，没有例外。**

具体要做（详见 PRICING_CHECK.md 第 5 节）：

1. 所有算钱的地方只走 `internal/app/money.go` 的 `loadMoney → choosePromo → priceMoney → saveMoney` 和 `internal/pricing.Price`，不要另写一份金额计算；改单只读订单自己的快照。
2. 在 `internal/pricing/check_test.go` 的 `TestPricingCheckSamples` 加手算样例（数字手算，不许照着程序输出抄），并写进 PRICING_CHECK.md 第 4 节。
3. 在 `internal/app` 写真库场景测试，每一步调用 `checked(t, "步骤", orderID)`；对照第 3 节的场景清单补齐。
4. 引擎加新阶段或新规则时，同步更新 `pricing.Check` 和 PRICING_CHECK.md 第 2 节；改了后端算法，同步 `web/src/dishPromo.ts` 和它的测试。
5. 跑 `make pricing-check`（需要 `TEST_DATABASE_URL`）全部通过，PR 描述里写“金额验算”一节和运行结果。
6. 验算发现**现有**算法有错时，先停下告诉 brian（哪张单、哪条规则、差多少），等他决定；不要改断言或样例数字去凑结果，不要跳过或删掉验算测试。

## 铁规则：余额改动必须重新验算

**凡是新增或改动涉及余额的功能（店铺退款余额、储值“充值送”、平台余额和奖励金、余额账本、对账和账单里的余额部分），都必须按 [docs/BALANCE_CHECK.md](docs/BALANCE_CHECK.md) 重新验算，验算全部通过才能合并。这也是 brian 定的规则，没有例外。**

具体要做（详见 BALANCE_CHECK.md 第 6 节）：

1. 先写清楚记账：哪种凭证、动哪几个账户、各记多少，写进 BALANCE_CHECK.md 第 2 节；新凭证种类要加进规则表 `wallet_journal_rules`。
2. 只用 `postJournal` / `postNew`（数据库函数 `wallet_post_journal`）记账，不直接写账本表；订单派生的凭证用固定幂等键，按钮触发的写操作前端带 `Idempotency-Key`。
3. 在 `internal/app/balance_check_test.go` 加手算样例（数字手算，不许照着程序输出抄），写进 BALANCE_CHECK.md 第 4 节；场景测试每一步 `checked`，最后 `walletClean`。
4. 跑 `make balance-check`（包含 `make pricing-check`）全部通过，PR 描述里写“余额验算”一节和运行结果。
5. 验算或线上告警发现**现有**的账不对时，先停下告诉 brian（哪个账户、哪条规则、差多少），等他决定；不要改断言或样例数字，不要跳过或删掉检查，更正只能加新凭证。

## 其他

- 后端 Go（`internal/`、`cmd/`），前端 Vue 3（`web/`），数据库 PostgreSQL，迁移在 `internal/db/migrations/`。
- 测试需要真库：`TEST_DATABASE_URL=postgres://.../waimai_test`，`go test -count=1 -p 1 ./...`；CI 见 `.github/workflows/ci.yml`。提交前 `gofmt -l .` 为空、`go vet ./...` 通过。
- **在 brian 的电脑上（项目里有 `.claude-run` 文件夹）跑测试、类型检查、构建、浏览器测试、前端开发服务器和项目里的脚本，都走 local-runner：`python .claude-run/ask.py run '命令'`，不直接运行 `npm test`、`vue-tsc`、`go test`、`npm run dev`、`node e2e/…`、`make …`、`docker compose up --build`。** 直接跑没有内存上限，几个会话一起跑卡死过电脑。有哪些命令、各要多少内存见 [docs/LOCAL_TEST_GUIDE.md](docs/LOCAL_TEST_GUIDE.md)。
- 设计文档都在 `docs/`，总目录是 [docs/README.md](docs/README.md)（按功能分组，写了每份落实到哪、后来改了什么）。改功能前先在总目录找到对应方案，读它顶部的“状态”格再读正文。
- **顾客端页面在电脑上的宽度只有一份标准（brian 2027-01-02 定），写在 [docs/PAGE_WIDTH.md](docs/PAGE_WIDTH.md)**：改顾客端页面的样式、加新页面前先读；宽度只用 `web/src/pageWidth.css` 的变量和现成的框架，不写死数字；改完跑 `web-test=pagewidth` 和 `e2e=pagewidth`。
- 文档要跟着代码走：新方案在总目录加一行；方案落实、推翻旧决定、整份被取代时，同一个 PR 里更新总目录那一行和旧文档顶部的状态格（规矩见总目录文末“维护规矩”）。
- 代码审查按审查台账 [docs/reviews/](docs/reviews/README.md) 做（方案 [docs/CODE_REVIEW_DESIGN.md](docs/CODE_REVIEW_DESIGN.md)）：发起前 `make review-status` 看还有多少没审、让 brian 选只审新增还是全局重审；审完 `make review-record` 登记覆盖清单、写一页总结；以前定过的事查 [docs/reviews/KNOWN.md](docs/reviews/KNOWN.md)，不再问一遍。
- CI（`.github/workflows/`、`e2e/ci.txt`、`e2e/ci-*.sh`、`tools/goshard/`）：**新加或改 CI 任务、加要在 CI 里跑的测试，都照 [docs/CI_GUIDE.md](docs/CI_GUIDE.md) 做（brian 2026-12-28 定）**：新测试放进现有任务，不新开任务、不加 `needs:`；app 包测试会被分到三份之一在新库上跑，不能靠别的文件留下的数据；新 e2e 脚本加进 ci.txt 用时最少的组；一次 CI 最多 14 个任务。改了 CI 的 PR `make ci-check` 全过，PR 写“CI 改动”一节。
- 功能助手的目录（`internal/help/catalog/*.json`，方案 [docs/HELPER_DESIGN.md](docs/HELPER_DESIGN.md) 第 11 节）：**新页面、新菜单项、新的要找的按钮，按钮改名、挪位置，同一个 PR 里改目录，`make help-check` 全过**（ZS27）；开店引导的提示（`web/src/guide.ts`、`og.`、`gt.` 文案）也一样跟着改。页面上要亮的地方写 `data-help="…"`。
- 店铺模板（`web/src/themes/`，方案 [docs/STORE_THEME_DESIGN.md](docs/STORE_THEME_DESIGN.md)）：模板只用 SDK `@hm/theme`，照 [docs/STORE_THEME_API.md](docs/STORE_THEME_API.md) 写，新模板从 `make theme-new` 开始。**新增或改模板（含 SDK 和配色方案）必须 `make theme-check` 全过，PR 写“模板检查”一节贴结果。** 平台自带的模板同时登记 `internal/app/store_themes.go` 的 `Themes` 和 `web/src/themes/registry.ts`。
