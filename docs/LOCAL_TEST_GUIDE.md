# 在 brian 的电脑上跑测试和构建

> **状态（2026-12-29）：现行** · 和 2026-12-29 的本机改动一起上传 · 起因：几个 Claude 会话同时在 brian 的电脑（31.8 GB 内存）上直接跑测试和构建，内存占满，电脑卡死
>
> 后来改过：
> - 代码审查 R14 第 8 批（2027-01-01，#902）：`perf-pages` 能写 `PASSWORD=`，不认识的设置说出来并停下；`open-shapes` 没把清单重写出来就报错；`e2e all` 和离开 main 时比（以前只看没提交的）；`check serial` 一律给 120 分钟；正在用的打包网页不会被清掉；分组验算中途停了会写原因，不再显示上一次的失败。

**在 brian 的电脑上，测试、类型检查、构建、浏览器测试、前端开发服务器、项目里的小脚本都通过 local-runner 在 Docker 里跑，不直接运行 `npm test`、`vue-tsc`、`go test`、`npm run dev`、`node e2e/…`、`node web/scripts/…`、`docker compose up --build`。** 直接跑没有内存上限，也不排队。GitHub 的 CI 和云端会话不受这份限制。

## 1. 有哪些命令

从项目根目录运行 `python .claude-run/ask.py run '命令'`，几条可以写在一起，前一条不过就停：

| 命令 | 做什么 | 代替直接跑 | 内存（最少 / 最多） | 实测（2026-12-29） |
|---|---|---|---|---|
| `'quick=TestOrder\|TestBags'` | 名字对得上的 Go 测试，哪个包都行；`TestX/子测试` 也可以 | `go test -run …` | 3 / 6 GB | 改了 app 包以后 28 秒，2.8 GB |
| `vet` | gofmt 和 go vet，全部 Go 代码 | `go vet ./...`、`go build ./...` | 5.5 / 7 GB | 32 秒，4.5 GB |
| `'web-test=i18n\|orders'`、`web-test=all` | 这几个前端测试文件（`web/tests/名字.test.mjs`），或者全部 | `npm test`、`node --test …` | 1 / 2 GB | 全部 685 个 26 秒，0.3 GB |
| `web-types` | 前端类型检查 | `npm run build` 的前半、`npx vue-tsc` | 5.5 / 7 GB | 69 秒，4.8 GB |
| `check` | 整套余额验算，包含金额验算 | `make balance-check` | 5.5 / 9 GB | 2,493 个 221 秒，5.2 GB（分 5 组）；和别的一起跑、只分到 5 GB 时分 3 组，384 秒，4.9 GB |
| `'e2e=flow\|chat'` | 浏览器自动测试：写整个名字就只跑那一个，写一部分是名字对得上的几个 | `node e2e/名字.cjs` | 4 / 6 GB | `flow` 一个 49 秒，1.9 GB；网页代码变了要先打包，多 50 秒 |
| `e2e-all` | CI 跑的那些浏览器测试（`e2e/ci.txt`），分三组同时跑 | `make e2e` | 6 / 8 GB | 265 个 33 分钟，5.5 GB |
| `dev`、`dev-stop` | 前端开发服务器 http://localhost:5173/：改了 `web/` 里的代码，网页一两秒内跟着变；接口是本机店铺的。启动完就让出队伍，8 小时后自己停；`dev-stop` 马上停 | `npm run dev` | 2 GB | 25 秒起来，之后占 0.2 到 0.5 GB |
| `theme-lab` | 模板实验室 http://localhost:4319/，网页按现在的代码打包；改了代码再跑一次。也用 `dev-stop` 停 | `make theme-lab` | 5 GB | 22 秒起来（网页要重新打包时更久） |
| `'theme-check=gallery QUICK=1'`、`theme-check=all` | 店铺模板检查，后面可以加 `QUICK=1`、`BASE=`、`SINCE=`；报告在这次运行的文件夹里，`theme-report/report.html`（`BASE=` 写旧的那次运行的文件夹名） | `make theme-check` | 6 / 8 GB | `gallery QUICK=1` 45 秒，3.3 GB |
| `'script=i18n check'` 等 | 项目里的小脚本，见下面 | `node web/scripts/…`、`make help-check` 等 | 2 / 5 GB | 多数 10 到 30 秒，`review-…` 75 秒，0.2 GB |
| `up` | 重新构建并启动店铺，确认首页能打开 | `docker compose up --build -d` | 5 GB | 4.7 GB |

先跑和改动有关的几个（`quick`、`web-test`、`e2e=名字`），`check` 留到合并前跑一次。

`script=` 后面可以写：

| 写法 | 做什么 | 会改的文件 |
|---|---|---|
| `i18n check`、`i18n source` | 检查翻译、列出要翻译的文案 | 不改 |
| `i18n help` | 目录点名的界面文案 | `internal/help/texts.json` |
| `i18n offers` | 优惠文案 | `internal/app/systexts/offer_texts.json`、`web/src/offerText.ts` |
| `i18n zh-Hant` | 繁体 | `web/src/locales/zh-Hant.json` |
| `currency-names` | 币种名字 | `internal/app/systexts/currency_names.json` |
| `help-check` | 功能助手的目录检查 | 不改 |
| `open-shapes` | 开放接口返回字段清单 | `internal/httpapi/open_shapes.txt` |
| `theme-new KEY=gallery NAME=画廊 NAME_EN=Gallery` | 抄一套新模板 | `web/src/themes/` 里新的文件夹 |
| `review-status`、`review-prs SINCE=R7` | 审查台账：还有多少没审 | 不改 |
| `review-plan MODE=new PLAN=r13`、`review-record PLAN=r13 DONE=all` | 发起审查、登记；`PLAN` 只写名字，放在 `.check/review/` | `docs/reviews/`（只有 `review-record`） |
| `perf-pages /s/makati owner1:/merchant/orders NET=1`、`perf-open …` | 量本机店铺的页面多快（`scripts/perf/`） | 不改 |

脚本在代码的副本上跑，跑成了才把它该改的文件写回来；跑的时候那个文件被别人改过，就不写，会提示再跑一次。没有放进来的：`android.cjs`（要安卓模拟器）、`make pricing-check-db`（要连真的数据库）、`make nginx-check`（CI 会跑）、`site/` 官网的开发服务器（`up` 会重新构建官网）。

```
python .claude-run/ask.py status          正在跑什么、谁在排队、大概还要等多久
python .claude-run/ask.py cancel 编号      取消自己提交的
```

互相没关系的用 `--together` 提交，每条自己跑自己的，内存够就一起跑：

```
python .claude-run/ask.py run --together 'quick=TestOrder' web-test=all 'e2e=flow'
```

不同会话提交的也一样：内存够就一起跑，最多 4 条，不够才排队，排队时会写明在等什么。`up` 会重新构建大家用的店铺，单独跑。排队是正常的，不要改成直接跑。实测（2026-12-29）：`quick`、`web-types`、`vet`、`web-test=all`、`e2e=flow` 五条各自的时间加起来 185 秒，一起提交 93 秒跑完。再带上 `check`，六条一起 6 分 49 秒：短的几条 25 到 81 秒就出结果，不用等 `check`；`check` 自己分到的内存少，从 221 秒变成 384 秒。Windows 空闲内存最低 5.8 GB。能同时跑几条，多半看 Docker 里还空多少（Docker 一共 15.5 GB，店铺自己的容器占 2 到 3 GB）。

每次运行的日志在 `.check/编号/` 里（结果里写着是哪个），留三天。

## 2. 内存怎么管

- 不够不开始：Docker 里要够这条命令用，Windows 要留 2 GB（brian 定的），正在跑的几条还可能用到的也先留出来；不够就等，没有别的在跑、等 30 分钟还不够算没跑成。
- 开跑有上限：容器用 `docker-compose.check.yml` 的 `mem_limit`（不换到硬盘上），到了上限只停这一次运行，店铺不受影响。
- Windows 空闲内存连续 15 秒低于 1 GB，停掉最后开始的那一条。
- 结果里的“内存不足”不是测试没过：看“内存最高”和“上限”，少跑几个，或者看看别的什么占着内存。

## 3. 脚本在哪

| 文件 | 作用 |
|---|---|
| `docker-compose.check.yml` | 几个服务：Go 测试 `check`（临时数据库也在这个容器里，一个上限管住整次运行）、前端检查 `web`、浏览器测试 `e2e`（浏览器、后台、数据库都在一个容器里）、小脚本 `script`、开发服务器 `dev`、模板实验室 `theme-lab`。改了它要 brian 双击 `.claude-run\setup.cmd` 重新批准 |
| `scripts/check/run.sh`、`web.sh`、`e2e.sh`、`script.sh`、`dev.sh`、`lab.sh` | 容器里跑的步骤；改这几个不用重新批准 |
| `scripts/check/copy.sh`、`mods.sh`、`pages.sh`、`db.sh` | 上面几个共用的：复制代码、前端的包、打包网页（网页代码没变就用上次的）、临时数据库 |
| `scripts/check/ids.sql` | 新数据的编号从 1001 开始（账号表除外）：有些测试写死编号 1 表示“不存在的东西”，在全新的空数据库里会正好碰上真的一行 |
| `scripts/check/Dockerfile`、`Dockerfile.web`、`Dockerfile.e2e` | 容器里的工具；改了要把 `docker-compose.check.yml` 里镜像名后面的数字加一 |
| `scripts/check/parallel.mjs` | `check` 的分组：app 包按 `weights.json` 里每个文件的秒数分成几组同时跑，每组一个自己的数据库；`zz_*_test.go` 的总核对每组最后都跑，跑完清点有没有漏掉的测试，再把各组的 `TestBooksTogetherAsAlone` 合起来核对一遍（它在单少的时候会跳过最后一问） |
| `.claude-run/` | local-runner 自己（不进 git），说明在 `.claude-run/README.md` |

**`zz_ledger_test.go` 说某一种流水没有（`no "close" rows in the ledger`）：** 它要求每组的订单里各种流水都有，而加一个测试文件就会让各组重新分。会产生少见流水的几个测试写在 `parallel.mjs` 的 `EVERY` 里，每组都跑。缺哪一种，就往 `EVERY` 里加一个会产生它的测试，不要改 `zz_ledger_test.go` 的检查。

## 4. 浏览器测试

- 和 CI 一样的后台设置、一样的演示数据，每次一个全新的数据库；本机店铺的数据一点不动。
- 一个没过，后面的照样跑完，最后列出没过的。截图在这次运行的文件夹里的 `shots/`，每个脚本说了什么在 `e2e-1.log`，后台日志在 `e2e-api-1.log`（`e2e-all` 照 `e2e/ci.txt` 分组，编号就是组号）。
- 同一组里的脚本用同一个数据库，排在后面的可能受前面没过的影响：先单独跑没过的那个。
- 平时只跑和改动有关的几个，`e2e-all` 很久，合并前需要时再跑。

## 5. 写前端测试要注意

- 比较路径先换成 `/`（`web/scripts/i18n.mjs` 的 `slashes`）：Windows 上是 `\`，对不上时会把上万条当成错。
- 不要拿几万条的数组直接 `assert.deepEqual`：不一样的时候，Node 找差别要的内存随条数的平方涨，十万条要几十 GB，`--max-old-space-size` 管不住。先比前 50 条，或者只比条数。
- 仓库在 Windows 上检出是 CRLF，按行比较的测试先去掉 `\r`。
