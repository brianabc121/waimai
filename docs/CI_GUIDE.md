# CI 规范：怎么加测试、怎么加任务

> **状态（2026-12-28）：现行**（brian 2026-12-28：“给我写一个 CI 创建标准，以后新的 CI 都需要按照这个标准去创建”）· 随 PR #832（CI 拆成多个并行任务）一起写 · 机器检查在 `tools/cicheck`（`make ci-check`，CI 的 backend 2 每次都跑）· 全部文档见[总目录](README.md)。
>
> 后来改过：（还没有）

**改 `.github/workflows/`、`e2e/ci.txt`、`e2e/ci-*.sh`、`tools/goshard/`、`tools/cicheck/`，或者加了要在 CI 里跑的新测试，都按这份做；PR 描述写“CI 改动”一节（模板里有）。第 3 节的规矩由 `make ci-check` 检查，不过就不能合并。**

## 1. 现在的 CI 长什么样

一次 CI（`.github/workflows/ci.yml`，PR、main 推送、每天两次定时）同时起 12 个任务，互相不等：

| 检查名 | 做什么 | 用时（2026-12-28 PR #832 第一次完整跑，没排队） |
|---|---|---|
| `backend 1` | gofmt、go vet；app 包测试第 1 份；地址整套测试（不带 -race） | 14 分钟（app 那份 8 分钟） |
| `backend 2` | app 包测试第 2 份；除 app、httpapi 外的所有 Go 包（含 `tools/cicheck`） | 18 分钟（app 那份 9 分钟，其余包 4 分钟） |
| `backend 3` | app 包测试第 3 份；httpapi | 23 分钟（app 那份 12 分钟，httpapi 5 分钟） |
| `web` | 前端测试、类型检查和构建、nginx 配置 | 约 4 分钟 |
| `security` | govulncheck、gosec、gitleaks、npm audit | 约 6 分钟 |
| `site` | 官网构建和检查 | 不到 1 分钟 |
| `e2e 1`–`e2e 6` | `e2e/ci.txt` 的六组浏览器脚本，每组自己的新库、演示数据和服务器 | 1–5 组 18–19 分钟，第 6 组 14 分钟 |

- 那一次整次 CI 24 分钟（拆之前 12-26 中位 64 分钟，其中排队 19）。后端三份不匀，之后按每个测试的秒数把 `GOSHARD_SHARES` 从 `1,1,1` 调成 `1064,728,680`，调完的那一轮（PR #832 第二轮）三份 24 / 16 / 19 分钟：第 1 份碰上慢机器，同一批测试比第一轮慢 1.44 倍，按同一台机器折算三份各约 17–19 分钟。每个任务准备（取代码、装 Go、apt、编译测试）约 3–5 分钟。**机器快慢能差 1.4 倍以上，比份额不匀影响大：只看一轮别调份额，要看几轮里同一批测试的秒数。**
- **后端怎么分**：`tools/goshard/shard.sh K`。app 包测试按文件名顺序切成三段（按测试个数，份额在 ci.yml 的 `GOSHARD_SHARES`），每段在自己的新库上 `-race` 跑；`zz_*_test.go`（每张订单、整本账的检查）每段最后都跑。日志只留失败测试的输出，任务摘要列每个包用时和最慢的 20 个测试，artifact `go-test-times-K` 存每个测试的秒数；每两分钟写一行跑完几个、现在停在哪个测试，卡住时看得出是哪个（R13 第 10 批）。
- **只改文档的 PR**（只动 `docs/` 和 `.md`）：每个跑代码的任务第一步 `bash e2e/ci-changed.sh`，后面的步骤都 `if: env.CODE == 'true'`，跳过算通过。这份 `docs/CI_GUIDE.md` 例外：`tools/cicheck` 要读它，只改它的 PR 也照跑（R13 第 10 批）。
- **并发**：同一个 PR 新推送取消旧的；main 一次只跑一轮（排着的被更新的取代）；定时运行各跑各的。
- **没有必过检查**：仓库没设分支保护的必过检查，合并看全部检查是否通过。改了检查名要在 PR 里写出来。

## 2. 先记住的限制

1. **账号同时最多 20 个任务**（GitHub 免费档，Pro 40、Team 60）。一次 CI 12 个任务，两个 PR 同时跑就要排队。**多一个任务 = 每次 CI 多约 4 分钟准备时间（取代码、装 Go/Node、apt、建库）+ 多一个排队的位子。**
2. **一次 CI 最多 14 个任务**（`tools/cicheck` 按 matrix 展开后数）。超过要先问 brian（可能要升级账号）。
3. **单个任务目标 25 分钟以内**，超过就拆（第 5 节）；`timeout-minutes` 最多 60。
4. 长时间运行放 CI 跑，不在本机整轮跑（brian 2026-11-29）。

## 3. 写 ci.yml 的规矩（`make ci-check` 检查）

| 编号 | 规矩 | 为什么 |
|---|---|---|
| CI1 | 每个任务写 `timeout-minutes`，不超过 60 | 卡住的任务别占着 20 个位子之一几个小时 |
| CI2 | 不加只为了等别人、汇总、判断的任务；任务之间不写 `needs:` | 每个 `needs:` 后面的任务要再排一次队（2026-12-26 一次 CI 要排三次队） |
| CI3 | 用 matrix 的任务写 `fail-fast: false`，名字带编号（`backend ${{ matrix.shard }}`） | 一组挂了别停掉别的组；日志里一眼看出是哪组 |
| CI4 | 跑 Go 测试或 e2e 的任务（有 `services:` 数据库的），checkout 写 `fetch-depth: 2`，第一步 `bash e2e/ci-changed.sh`，后面每一步 `if:` 带 `env.CODE == 'true'`（失败时上传日志的步骤可以只写 `failure()` / `always()`） | 只改文档的 PR 不白跑 |
| CI5 | matrix 任务上传的 artifact 名字带 `matrix` 的值（只有一组会产出、`if:` 用 `hashFiles(…)` 判断的可以不带，例如 `theme-report`），都写 `retention-days` | 同名会互相冲突；不写默认留 90 天 |
| CI6 | 装的工具写死版本：`go install …@v1.2.3`、`npm install …@1.2.3`，不写 `@latest` | 别人发新版不该让我们的 CI 突然变红 |
| CI7 | 顶上的 `concurrency` 不改：PR 取消旧的、main 进 `ci-main` 一次一轮、定时各自跑 | 12-25 main 同时跑好几轮占了 31% 的机器时间 |
| CI8 | `e2e/ci.txt` 的组数和 `e2e-group` 的 matrix 一致；`tools/goshard/shard.sh` 的份数和 `backend` 的 matrix 一致 | 少一组就有脚本或测试悄悄不跑 |
| CI9 | 一次 CI 展开后的任务数不超过 14 | 第 2 节 |
| CI10 | 装系统包用 `bash e2e/ci-apt.sh 包名`，不直接 `apt-get` | 镜像慢的时候会卡几十分钟（2026-12-22 卡过 58 分钟） |

`make ci-check` 不需要数据库，几秒跑完；`tools/cicheck` 的测试就是这些规矩，改规矩先改这份文档再改测试。

## 4. 加测试：先放进现有的任务

**新测试一律放进现有任务，不新开任务、不在 ci.yml 加步骤**，除了下面写明的情况。

### 4.1 Go 测试
- 写在对应的包里，CI 自动跑（`go test ./...` 的包都在 backend 1–3 里）。新包会进 backend 2。
- **app 包的测试会被切到三份之一，在新库上跑，同一份里前面的文件也可能不在了**：不能靠别的文件留下的数据。要国家、广场城市、表情包、模板版本、余额检查记录这类东西，测试自己造（`internal/httpapi/http_test.go` 的 `fixture.plazaCity` 是例子）。httpapi 也一样，能在空库上单独跑。
- 要“查这一轮所有测试建的订单 / 账”的检查，写进 `internal/app/zz_*_test.go`：每一份最后都跑，查这一份建的。这类检查里的“至少有几种”断言要在一份里也成立。
- 建账号的新测试包，`TestMain` 里设 `app.PasswordCost = bcrypt.MinCost`（-race 下 bcrypt 慢 12 倍）。
- 跟钟点有关的不用“now + 几小时”当“今天稍后”（用 `laterToday`、`inDaytime`）；要不重的值用 `uniq`。
- `-race` 不能关。整套很慢、`-race` 下要好几分钟的测试（像地址整套 36400 条）：测试里 `if raceOn { t.Skip(...) }`，名字加进 backend 1 “Address rules, whole test sets”那一步的 `-run` 里，不另开任务。
- 有一个 app 包测试比别的慢很多（任务摘要里最慢的那几个，超过 60 秒），先看能不能变快，再考虑份额。

### 4.2 e2e 脚本
- 加进 `e2e/ci.txt` **用时最少的那一组**（看最近一次 CI 各组任务摘要的合计秒数），放在它用到的数据的脚本后面；每个脚本必须能在新的演示数据上单独跑。
- 要对象存储（MinIO、`E2E_S3_ENDPOINT`）的放第 1 或第 2 组。
- 不在 ci.yml 加步骤，不新开组；一组超过 25 分钟按第 5 节拆。

### 4.3 前端、官网测试
- 前端测试进 `web` 的 `npm test`；功能助手的测试按名字 `node --test tests/helper*.test.mjs` 跑（已有的那一步）。官网进 `site` 的 `npm run build` 检查。

## 5. 一个任务太长了：怎么拆

先按第 2 节算账：拆一刀多一个任务（每次 CI 多约 4 分钟机器时间、多一个排队位子），换来这个任务的时间减半。

- **e2e 一组超过 25 分钟**：从中间按用时对半切成两组，不挪脚本、不改顺序；ci.yml 的 matrix 加一个数，ci.txt 头上写清楚旧组号变成了哪两组。
- **后端三份不匀或一份超过 25 分钟**：先调 `GOSHARD_SHARES`。下载三份的 artifact `go-test-times-K`，合成一个文件（`zz_` 的测试每份都有，留一份），用 `goshard run -parts 3 -part 1 -times 合成的文件 -shares 各份想要的 app 秒数 -every 'zz_*_test.go' -list internal/app` 看三份各多少个测试，把这三个数（减去每份都跑的 zz 测试个数）写进 `GOSHARD_SHARES`；各份想要的秒数 = 平均任务用时 − 这份的其余时间（准备、其余包、httpapi）。还不够再把份数从 3 加到 4：ci.yml 的 matrix、`tools/goshard/shard.sh` 的份数和每份的角色一起改。
- **只为几个检查新开一个任务**只在三种情况：要不同的系统或运行环境、要不同的触发时机、要跑超过 3 分钟且和现有任务都不相干。新任务也要守第 3 节。
- 拆完的 PR 里写：拆之前和之后每个任务的用时、一次 CI 的任务数（第 2 节）。

## 6. 量 CI 用时的办法

- 每个 e2e 组、每份后端的任务摘要（Actions 页面点进任务往下拉）有每个脚本 / 每个包的秒数和最慢的测试。
- 排队时间 = 任务的 `started_at − created_at`：`gh api repos/brianabc121/waimai/actions/runs/<id>/jobs`。
- 一段时间里同时在跑几个任务、每天用了多少机器时间，按 runs 和 jobs 的开始结束时间扫一遍（量法见 2026-12-26 那次调查的记录）。

## 7. PR 里写什么

改了 CI（第一段列的文件）的 PR，描述里写“CI 改动”一节：

- 改了什么、为什么；检查名有没有变。
- 一次 CI 的任务数（展开后）和改前改后每个任务的用时（第一次跑完补上）。
- `make ci-check` 的结果。

## 8. 来历

- 2026-12-11（PR #360、#362、#363、#364）：bcrypt 在测试里改轻、e2e 分三组、定时跑、文档 PR 跳过，一次 CI 从 72 分钟降到 17 分钟。
- 2026-12-26：一次 CI 又要一个多小时：账号 20 个任务排满，app 包涨到 32 分钟，main 每次合并都完整跑。
- 2026-12-28（PR #832）：后端拆三份、e2e 拆六组、去掉两个排队的小任务、main 一次一轮；同一天写了这份规范和 `tools/cicheck`。
