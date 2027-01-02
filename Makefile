.PHONY: test build web site run migrate seed e2e pricing-check pricing-check-db balance-check open-shapes review-status review-plan review-record review-prs theme-check theme-new theme-lab nginx-check help-check ci-check

# Tests need a real PostgreSQL: TEST_DATABASE_URL=postgres://.../waimai_test
test:
	go vet ./...
	go test -count=1 -p 1 ./...

# 金额验算（docs/PRICING_CHECK.md）：凡是改动商品价格、订单金额都必须跑通。
# 需要 TEST_DATABASE_URL；app 包要整包跑，最后的重放验算会检查前面所有测试建的订单。
# app 整包在慢的机器上超过 go test 默认的 10 分钟会被掐断（不是测试失败），所以给 75 分钟（2026-12-29 在 4 核机器上单独跑要 42 分钟左右，原来的 40 分钟不够了）。CI 上 app 包分三份并行跑（tools/goshard，2026-12-28 起；整包在 CI 上 -race 要 35–52 分钟），每份 40 分钟。
pricing-check:
	go test -count=1 -v -run 'TestPricingCheck|TestPriceMatchesLegacy|TestItemDiscount|TestShare|TestPlatformPrice|TestPlatformCommission|TestFreight' ./internal/pricing/
	go test -count=1 -p 1 -timeout 75m ./internal/app/
	cd web && node --test tests/dishpromo.test.mjs tests/hqprice.test.mjs tests/changesplit.test.mjs

# 余额验算（docs/BALANCE_CHECK.md）：凡是改动店铺余额、储值、平台余额、账本都必须跑通。
# 包含整套金额验算（app 包整包跑，含余额手算样例 B-S1–B-S4 和全账本检查 W1–W20），再加余额的接口测试。
balance-check: pricing-check
	go test -count=1 -p 1 -run 'TestStoreCreditRoutes|TestCustomerCenterOverHTTP|TestStaffMoney.*OverHTTP|TestDisciplineMoneyOverHTTP|TestStockPurchaseOverHTTP|TestSupplierPayOverHTTP|TestStockReceiveCheckOverHTTP|TestStockReturnAskOverHTTP|TestRiderBackOverHTTP|TestCourierOverHTTP|TestTableCreditOverHTTP|TestDeskCreditOverHTTP|TestConsentOverHTTP|TestChangeBalanceOverHTTP|TestPlatformFee.*OverHTTP|TestTg.*OverHTTP|TestEvalKeyManualOrderBalanceNeedsMoney|TestEvalOpenMoneyReports' ./internal/httpapi/

# 开放接口返回字段清单（internal/httpapi/open_shapes.txt，docs/OPEN_API_DESIGN.md 第 14.1 节“评估 96a6f25 第 3 批”）：
# 从 httpapi 整包测试里 /open/v1 的真实回答重新写一遍，写完看一眼 git diff 再提交。需要 TEST_DATABASE_URL。
# 在新库上单独跑 httpapi，有几个和开放接口无关的测试会挂（它们靠 app 包先建的数据），不影响清单；清单对不对由 CI 整轮核对。
open-shapes:
	@touch .open-shapes-before && sleep 1
	-UPDATE_OPEN_SHAPES=1 go test -count=1 -p 1 ./internal/httpapi/
	@[ internal/httpapi/open_shapes.txt -nt .open-shapes-before ]; s=$$?; rm -f .open-shapes-before; [ $$s = 0 ] || { echo "清单没有重新生成：测试没跑到最后（上面是原因）"; exit 1; }
	git diff --stat -- internal/httpapi/open_shapes.txt

# 对一个真实数据库（DATABASE_URL）做只读的逐单重放验算，默认最近 30 天，DAYS=0 为全部。
pricing-check-db:
	go run ./cmd/pricecheck -days $(or $(DAYS),30)

# 代码审查台账（docs/reviews/，docs/CODE_REVIEW_DESIGN.md）：只读 git 和 docs/reviews/，不碰数据库。
# 在最新 main 上跑；REV= 可以换成别的提交。
#   make review-status                                    还有多少没审：只审新增、全局重审各多大，按块、按 PR
#   make review-plan MODE=new|full|pick [ID=R11] [PLAN=目录] [CHUNKS=B01,F02] [PRS=483-493]
#   make review-record PLAN=目录 [DONE=all|B01,B02] [INCOMPLETE=B05] [FINISH=1]   写 docs/reviews/coverage/R11.json（三个至少带一个）
#   make review-prs [SINCE=R7]                            上次全局重审之后每个 PR 还有多少没审
REVIEW = go run ./tools/reviewscope
review-status:
	$(REVIEW) status -rev '$(or $(REV),HEAD)'

review-plan:
	$(REVIEW) plan -rev '$(or $(REV),HEAD)' -mode '$(or $(MODE),new)' -id '$(ID)' -out '$(PLAN)' -chunks '$(CHUNKS)' -prs '$(PRS)'

review-record:
	$(REVIEW) record -plan '$(PLAN)' -done '$(DONE)' -incomplete '$(INCOMPLETE)' $(if $(FINISH),-finish)

review-prs:
	$(REVIEW) prs -rev '$(or $(REV),HEAD)' -since '$(SINCE)'

# 功能助手的目录（docs/HELPER_DESIGN.md 11.3 节）：新页面、新菜单项、要找的按钮改名挪位置，同一个 PR 里改
# internal/help/catalog/*.json，make help-check 全过（ZS27）。不用数据库。目录点名的界面文案（菜单名、按钮名）由
# `cd web && node scripts/i18n.mjs help` 写进 internal/help/texts.json。小河马的提示（internal/help/tips/*.json，12.5 节）
# 也在这里查。CI 里 Go 的几条跟后端整包跑，网页的 helper*.test.mjs 在 web 那一步按名字单独跑（不进 package.json 的 test 清单，免得和别的 PR 加测试撞同一行），i18n 那条跟 npm test 跑。
help-check:
	go test -count=1 -v -run 'TestHelpCatalog|TestRoutesOfTheRouter|TestEverySideLoads|TestCheckCatches|TestFeaturePagesRead|TestOverlay' ./internal/help/
	cd web && node --test tests/helpersearch.test.mjs && node --test tests/helperidle.test.mjs && node --test tests/helperadmin.test.mjs && node --test tests/helpertaught.test.mjs && node --test tests/helpersignals.test.mjs && node --test --test-name-pattern='helper names' tests/i18n.test.mjs

# 店铺模板（docs/STORE_THEME_API.md）：新增或改模板必须 make theme-check 全过，PR 写“模板检查”一节。
#   make theme-check [THEME=gallery]          第 ①–④ 关：先看模板的文件（theme.json、配色对比度、文案、只用 SDK、金额不自己算、体积、版本号：MB1–MB7、MB11、MB12、MB14），
#                                             再构建页面、在 16 家测试店 × 手机/平板/电脑 × 每个配色上画一遍、跑质量分（MB3–MB6、MB8–MB11），
#                                             报告在 web/theme-report/report.html（要装 playwright，见 web/scripts/theme-render.mjs）
#   make theme-check THEME=gallery QUICK=1    只看文件，再在标准店和空店上用手机画一遍（不跑质量分），改着看用
#   make theme-check … BASE=<旧报告的文件夹>   截图和旧报告比，标出变了多少
#   make theme-check … SINCE=<git 版本>        改了的模板要升版本号（MB14）跟这个版本比；默认跟 origin/main 的分叉点比
#   make theme-lab                            模板实验室：测试店在浏览器里打开看（先 npm run build）
#   make theme-new KEY=gallery NAME=画廊 [NAME_EN=Gallery]   从入门模板 starter 抄一套新的
THEME_SINCE = $(or $(SINCE),$(shell git merge-base HEAD origin/main 2>/dev/null))
theme-check:
	cd web && node scripts/theme-check.mjs $(THEME) $(if $(THEME_SINCE),--since $(THEME_SINCE))
	go test -count=1 -run TestThemesMatchTheirFiles ./internal/app/
	cd web && npm run build >/dev/null && node scripts/theme-render.mjs $(THEME) $(if $(QUICK),--quick --no-lighthouse) $(if $(BASE),--base $(BASE)) $(if $(THEME_SINCE),--since $(THEME_SINCE))

# deploy/nginx.conf in the real Nginx image (needs Docker and a built web/dist)
nginx-check:
	deploy/check-nginx.sh web/dist

theme-lab:
	cd web && node scripts/theme-lab.mjs

theme-new:
	cd web && node scripts/theme-new.mjs '$(KEY)' '$(NAME)' '$(NAME_EN)'

build:
	go build -o bin/ ./cmd/...

web:
	cd web && npm ci --no-audit --no-fund && npm run build

# The company website (docs/WEBSITE_DESIGN.md): static pages in site/dist.
site:
	cd site && npm ci --no-audit --no-fund && npm run build

migrate:
	go run ./cmd/migrate

seed:
	go run ./cmd/seed

# e2e/mapzones.cjs needs the API started with GOOGLE_MAPS_API_KEY=stub (a test map without Google).
# e2e/seo.cjs needs SEO_NOINDEX=false (a local site keeps out of search engines otherwise).
# e2e/news2.cjs needs NEWS_FETCH_LOCAL=true (its RSS feed is served on this machine; never on a live site).
# e2e/geo.cjs needs GEO_TRUST_LOCAL=true (its "ChatGPT-User" reads come from this machine; never on a live site).
# e2e/open_webhooks.cjs needs WEBHOOK_LOCAL=true (its receiver is on this machine, over http; never on a live site).
# e2e/telegram.cjs needs TELEGRAM_API=http://127.0.0.1:8099 (e2e/telegram-fake.cjs plays Telegram there; never on a live site).
# The scripts run with the feature helper off, as CI does: HELPER_CUSTOMER_ON=false HELPER_MERCHANT_ON=false HELPER_WORK_ON=false HELPER_ADMIN_ON=false
# (its button would stand over their buttons); e2e/helper.cjs turns it on and back off.
# Single process for local use: API + worker + built frontend on :8080.
run: build
	STATIC_DIR=web/dist EMBED_WORKER=true OTP_DEV_ECHO=true ./bin/api

# Run back to back, the tests sign in faster than the API allows from one
# address; e2e/patient-login.cjs makes every browser retry a refused login.
E2E_NODE = node -r ./e2e/patient-login.cjs
e2e:
	$(E2E_NODE) e2e/flow.cjs
	$(E2E_NODE) e2e/delivery_fail.cjs
	$(E2E_NODE) e2e/rider_swap.cjs
	$(E2E_NODE) e2e/lostorder.cjs
	$(E2E_NODE) e2e/dinein.cjs
	$(E2E_NODE) e2e/dineextras.cjs
	$(E2E_NODE) e2e/dinenotes.cjs
	$(E2E_NODE) e2e/notememory_staff.cjs
	$(E2E_NODE) e2e/notememory_customer.cjs
	$(E2E_NODE) e2e/optiontemplates.cjs
	$(E2E_NODE) e2e/optiontemplates2.cjs
	$(E2E_NODE) e2e/templates.cjs
	$(E2E_NODE) e2e/admin.cjs
	$(E2E_NODE) e2e/dinedesk.cjs
	$(E2E_NODE) e2e/void.cjs
	$(E2E_NODE) e2e/overpaid.cjs
	$(E2E_NODE) e2e/courier_over.cjs
	$(E2E_NODE) e2e/storecredit.cjs
	$(E2E_NODE) e2e/stored.cjs
	$(E2E_NODE) e2e/pospages.cjs
	$(E2E_NODE) e2e/storage.cjs
	$(E2E_NODE) e2e/gifts.cjs
	$(E2E_NODE) e2e/itempromos.cjs
	$(E2E_NODE) e2e/workshifts.cjs
	$(E2E_NODE) e2e/menupage.cjs
	$(E2E_NODE) e2e/imageimport.cjs
	$(E2E_NODE) e2e/aiusage.cjs
	$(E2E_NODE) e2e/airelays.cjs
	$(E2E_NODE) e2e/mapzones.cjs
	$(E2E_NODE) e2e/mapgoogle.cjs
	$(E2E_NODE) e2e/staff.cjs
	$(E2E_NODE) e2e/entry.cjs
	$(E2E_NODE) e2e/approve.cjs
	$(E2E_NODE) e2e/duty.cjs
	$(E2E_NODE) e2e/attendance.cjs
	$(E2E_NODE) e2e/kitchenreport.cjs
	$(E2E_NODE) e2e/progress.cjs
	$(E2E_NODE) e2e/checkout.cjs
	$(E2E_NODE) e2e/riderreport.cjs
	$(E2E_NODE) e2e/staffexport.cjs
	$(E2E_NODE) e2e/settings.cjs
	$(E2E_NODE) e2e/responsive.cjs
	$(E2E_NODE) e2e/storefront.cjs
	$(E2E_NODE) e2e/manualorder.cjs
	$(E2E_NODE) e2e/multibrand_desk.cjs
	$(E2E_NODE) e2e/addon.cjs
	$(E2E_NODE) e2e/members.cjs
	$(E2E_NODE) e2e/addressbook.cjs
	$(E2E_NODE) e2e/placename.cjs
	$(E2E_NODE) e2e/manualaddress.cjs
	$(E2E_NODE) e2e/orderpicture.cjs
	$(E2E_NODE) e2e/deliverystats.cjs
	$(E2E_NODE) e2e/menuimport.cjs
	$(E2E_NODE) e2e/coupons.cjs
	$(E2E_NODE) e2e/coupon_batches.cjs
	$(E2E_NODE) e2e/bills.cjs
	$(E2E_NODE) e2e/tg.cjs
	$(E2E_NODE) e2e/addressform.cjs
	$(E2E_NODE) e2e/account.cjs
	$(E2E_NODE) e2e/chat.cjs
	$(E2E_NODE) e2e/support.cjs
	$(E2E_NODE) e2e/stickers.cjs
	$(E2E_NODE) e2e/me.cjs
	$(E2E_NODE) e2e/signup.cjs
	$(E2E_NODE) e2e/posts.cjs
	$(E2E_NODE) e2e/training.cjs
	$(E2E_NODE) e2e/jobs.cjs
	$(E2E_NODE) e2e/plaza.cjs
	$(E2E_NODE) e2e/plazapc.cjs
	$(E2E_NODE) e2e/market.cjs
	$(E2E_NODE) e2e/seo.cjs
	$(E2E_NODE) e2e/news.cjs
	$(E2E_NODE) e2e/news2.cjs
	$(E2E_NODE) e2e/news3.cjs
	$(E2E_NODE) e2e/orders.cjs
	$(E2E_NODE) e2e/review-remove.cjs
	$(E2E_NODE) e2e/media.cjs
	$(E2E_NODE) e2e/mall.cjs
	$(E2E_NODE) e2e/dishpage.cjs
	$(E2E_NODE) e2e/currency.cjs
	$(E2E_NODE) e2e/i18n.cjs
	$(E2E_NODE) e2e/menutranslate.cjs
	$(E2E_NODE) e2e/langsmore.cjs
	$(E2E_NODE) e2e/i18nadmin.cjs
	$(E2E_NODE) e2e/zawgyi.cjs
	$(E2E_NODE) e2e/longtext.cjs
	$(E2E_NODE) e2e/helper.cjs

# CI 规范（docs/CI_GUIDE.md 第 3 节 CI1–CI10）：改 .github/workflows/、e2e/ci.txt、tools/goshard 后跑；不要数据库，几秒。
ci-check:
	go test -count=1 ./tools/cicheck/
