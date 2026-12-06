# 地址框认出门牌 · 设计方案 v0.3

- v0.1（2026-12-06）：方案和效果图。
- v0.2（2026-12-06）：brian 看了效果图 03 说“在地址栏中如果被识别到是门牌的话，只需要高亮出来就好，现在是直接消失了”。改成：**门牌留在地址框里原样显示，只是高亮**，不挪到门牌栏，也不要“撤销”；下单保存时才把门牌和地址分开存。下拉顶上的提示行去掉。
- v0.3（2026-12-06）：brian 说“高亮之后门牌号也需要填到对应的输入框中”，并要查含门牌的地址是整段进地址库还是去掉门牌再进。改成：**地址框里高亮 + 门牌号栏同时填好**，两边连在一起；查了现在的代码（第 7 节）：**现在是整段存进地址库的**，方案改成去掉门牌再存，后端再加一道兜底。第 10 节的问题等 brian 定，**确认前不写代码**。

brian 的要求（2026-12-06）：

> 还需要一个功能，当用户在地址输入框中输入 4001 trump tower makati / makati Trump tower 4001 这样的地址的时候。系统需要把它解析成 地址：trump tower makati 门牌：4001 这样的形式。给我看看业内专家都是怎么做到，再给我写一份方案和设计图

效果图在 `docs/address-unit-screens/`（项目文件 `address-unit-screens/` 也有一份），原型 `docs/address-unit-prototype/`（`node render.cjs` 出图）。

| 图 | 内容 |
|---|---|
| 00-now | 现在的样子（本机测试环境截图）：打了 4001，选了谷歌推荐，4001 就没了 |
| 01-rules | 哪些认成门牌、哪些不认 |
| 02-desk-typing | 代客下单打字时：4001 在地址框里高亮，门牌号栏同时填上，找地址时不带门牌 |
| 03-desk-picked | 选中以后：地址框是“4001 + 地点”，4001 高亮；门牌号栏也填好 4001 |
| 04-customer | 顾客端：搜索框里高亮，选了楼门牌号栏填好 |

## 1. 一句话

店员或顾客把门牌和楼名打在一起（`4001 trump tower makati`、`makati Trump tower 4001`），系统用**代码规则**认出门牌：**地址框里把它高亮**（字不挪、不消失），**门牌号栏同时填上 4001**。找地址的时候不带门牌去找，地址库和谷歌都更容易找到；选中地址后门牌照样留在地址框最前面。下单保存时地址去掉门牌再存，**地址库里不会有门牌**。不用大模型，不多花谷歌的钱。

## 2. 现在的问题（效果图 00）

代客下单地址框打 `4001 trump tower makati`：

1. **地址库找不到**：地址库按整句比，带着 4001 比不上。同一个店打 `trump tower makati` 能找到“trump tower”（送过 1 次），带上 4001 就一条都没有，只剩谷歌。没有匹配时“新地址”卡也可能误出现。
2. **选了谷歌推荐，4001 就没了**：选中“Trump Tower Manila”后，地址框整句换成地点名和街道（`useGoogle` 把 `f.line` 换掉），门牌栏还是空的，只剩黄字提醒“请问顾客要楼栋、楼层和房号”。店员要回头去聊天记录里找。选地址库里的一条也一样。
3. **粘贴识别**（`pasteParse.ts`）只认带标记的门牌：`Unit 1203`、`12F`、`#12-03`、`12楼1203室`，光秃秃的 `4001` 不认。

顾客端一样：地图选点页搜索框打 `4001 trump tower`，选了楼进填写页，门牌号栏是空的。

截图里的谷歌是测试替身，按真实接口的样子返回“Trump Tower Manila”。真实谷歌对开头带数字的输入会给什么，没有真实密钥实测过；不管给什么，选中后地址框都会被换掉，4001 都会丢。

## 3. 业内怎么做

**谷歌不管门牌。** Places 自动补全没有把门牌（`subpremise`）当成要处理的东西。谷歌官方的地址表单示例选完地址后，把光标移到第二行“Apartment, unit, suite, or floor #”，让用户自己补门牌。Address Validation 能提示“缺门牌”（`CONFIRM_ADD_SUBPREMISES`），但文档说这个提示**只对美国地址**，别的国家可能认不出缺门牌。所以门牌要单独一栏，不能指望谷歌。

**开源地址解析库靠模型给每个词打标签。**

- libpostal：用 OpenStreetMap 等数据训练。标签里楼名是 `house`，街道门牌号码是 `house_number`，单元是 `unit`，楼层是 `level`。训练数据里的单元、楼层是程序加上去的。
  - 好处是覆盖多国写法。
  - 坏处是模型数据约 2GB，要单独起一个服务。
  - 写法不常见就认错：有人报过 `L10`（10 楼）被认成路名。
  - 楼名前面光秃秃的数字很容易被当成街道门牌号码，这正是我们要分开的情况。
- usaddress（美国）：用条件随机场。`Suite 100` 拆成 `OccupancyType` + `OccupancyIdentifier`。认错了要自己补训练样本。

**地址校验公司（Smarty、Loqate）有单独的“二级地址”字段。** Smarty 的 `secondary` 字段填 `Apt 52` 或 `52`。整句输入时，像二级地址的部分会被处理，也可能因此比不上地址。这类服务按次收费，主要覆盖美国和欧洲。

**外卖平台把门牌单独问。**

- Grab 选好位置后，单独问楼层和单元号。很多顾客把门牌写在给骑手的备注里：84% 的单带备注，Grab 用 AI 从备注里提炼楼名、地标、单元号，在骑手快到时显示。
- 新加坡有顾客投诉 App 没记上门牌，骑手把餐放在了信箱上。
- Baymard 的测试发现，地址“第二行”让人犹豫、填错。

**菲律宾的写法**（银行挂牌房产的地址）：

- 例子：`Unit 823, 8/F, Avida Towers San Lorenzo, Tower 1, Chino Roces Ave…`。
- 房号常带楼层：2901 在 29 楼，3802 在 38 楼。
- 也有 `10Q`、`L-1` 这种写法。
- 楼名里常带 `Tower 1`、`Tower B`。

**结论**：业内通行的是“地址只用来找地点，门牌单独一栏”，门牌靠规则或模型从用户打的字里认出来。我们按 brian 的要求，屏幕上只高亮、不挪字，保存时再分开存。我们主要是菲律宾和华人的几种写法，用代码规则就够。再加一步核对：选中地点后，看这个数字在不在地点的街道地址里。这样比上一个 2GB 的模型更准、更省，出了错也看得懂为什么。

## 4. 认成什么样（效果图 01）

屏幕上地址框里还是原样，门牌那段高亮，门牌号栏同时填好；“存的地址”“存的门牌”两栏是下单保存时分开存的样子，地址库存的就是“存的地址”。

| 打的字 | 存的地址 | 存的门牌 | 为什么 |
|---|---|---|---|
| `4001 trump tower makati` | trump tower makati | 4001 | 最前面的数字，后面跟的不是街道 |
| `makati Trump tower 4001` | makati Trump tower | 4001 | 楼名后面 3 位以上的数字 |
| `trump tower 4001 makati` | trump tower makati | 4001 | 同上，在中间也认 |
| `4001A Trump Tower`、`40-01 Trump Tower` | Trump Tower | 4001A、40-01 | 数字带一个字母或一个横杠也算 |
| `#4001 trump tower` | trump tower | #4001 | `#` 加数字 |
| `Unit 4001 Trump Tower` | Trump Tower | Unit 4001 | 带 Unit、Rm、Room、Apt、Suite、Flat（粘贴现在就认） |
| `40F trump tower`、`40/F` | trump tower | 40F | 楼层（粘贴现在就认） |
| `川普大厦 40楼4001室` | 川普大厦 | 40楼4001室 | 中文楼、室、栋、单元（粘贴现在就认） |
| `Avida Tower 2 2905` | Avida Tower 2 | 2905 | “Tower 2”是楼名，后面的 2905 才是门牌 |

**这些不认，不高亮，留在地址里：**

| 打的字 | 为什么 |
|---|---|
| `Avida Tower 2`、`Tower B`、`Phase 3` | Tower、Towers、Bldg、Building、Phase、Wing 后面 1–2 位数字或一个字母，是楼名的一部分 |
| `6750 Ayala Ave`、`#12 Jupiter St`、`88 Kalayaan Avenue` | 数字后面是街道词（St、Street、Ave、Avenue、Road、Rd、Blvd、Drive、Dr、Lane、Ln、Highway、Hwy、Ext、Extension，中文 路、街、道、巷、弄、号）：是街道门牌号码，谷歌要靠它找 |
| `Salcedo Village Makati 1227` | 城市、区名后面的 4 位数是邮编（菲律宾邮编 4 位） |
| `Brgy 123`、`Purok 4`、`Zone 5`、`Sitio 2`、`Blk 5 Lot 12`、`Km 21` | 村、区、地块、里程的编号 |
| `4001` | 只有数字，没有地址 |
| `0917 555 0123` | 电话号码（粘贴时先认出电话，不会当门牌） |

规则（写成一个函数，第 9 节）：

1. 先认带标记的门牌，就是 `pasteParse.ts` 现有的 Unit、Rm、`12F`、`#12-03`、楼、室、栋、单元。
2. 再认光秃秃的数字：2–5 位，可以带一个字母（`4001A`），或者一个横杠连数字、字母（`40-01`、`L-1`），前面可以带 `#`。
   - **在最前面**：后面一个词是街道词就不认，是街道门牌号码；否则认。
   - **在中间或最后**：前面一个词是楼名词（Tower、Residences、Condo、Condominium、Building、Bldg、Place、Plaza、Suites、Center、Centre、Mall、Hotel、Court、Heights、Manor、Mansion、Gardens、Square、Park、City）时，数字至少 3 位才认，1–2 位是楼名的一部分。前面是街道词、村区地块词，或者是 4 位数跟在城市、区名后面，都不认。前面是别的词，至少 3 位才认。
3. 一句里只认一处，认最前面那处。拿不准的宁可不认。
4. **选中地点时再核对**：如果选中的地址库条目或谷歌地点的街道地址里本来就有这个数字（比如 `6750 Ayala Avenue`），说明它是街道门牌号码，不再另加到最前面，也不高亮。

## 5. 代客下单（效果图 02、03）

**打字时**（效果图 02）：

- 地址框里的字不动，认出来的门牌那段**马上高亮**（金色底）。
- **门牌号栏同时填上 4001**，旁边绿色小字“已识别”（粘贴识别现在用的同一个标签）。
- 找地址库和谷歌时，用去掉门牌的字（`trump tower makati`）去找，地址库能比上，“新地址”卡不会因为门牌误出现。在地图上找时，地图搜索框带的也是去掉门牌的字。
- 下拉和现在一样，不加提示行。

**高亮和门牌号栏连在一起**：

- 地址框里的门牌改了（4001 改成 4002），门牌号栏跟着改；地址框里删掉了，门牌号栏里自动填的也去掉。
- 门牌号栏原来就有店员自己填的别的字（比如 `40F`）：加在后面，变成 `40F 4001`。门牌号栏里已经有 4001 就不重复加。
- 认错了（不是门牌）：**点一下高亮的字就取消**，门牌号栏里自动填的那段也一起去掉。店员在门牌号栏里把 4001 删了，地址框里也不再高亮。
- 店员在门牌号栏里自己改过的字，地址框再怎么改都不会被覆盖。

**选中以后**（效果图 03）：选中下拉里的一条（这个号码用过的、地址库、本店送过的、谷歌）、在地图上点“就是这里”或粘贴，地址框换成地点名和街道时，**门牌放在最前面**：`4001 Trump Tower Manila, Century City, Kalayaan Ave, Makati`，4001 还是高亮，门牌号栏还是 4001。

- “这是一处有名字的地点，请问顾客要楼栋、楼层和房号”的黄字提醒：认出门牌就不显示。
- 选“这个号码用过的”地址，地址里自带门牌（比如上次存的 1203），这次打的是 4001：门牌号栏用这次打的 4001（顾客这次说的）。

**下单保存时**：

- 地址存去掉高亮那段的字（`Trump Tower Manila, Century City, Kalayaan Ave, Makati`），门牌存门牌号栏里的字（`4001`）。
- 订单、会员地址、地址库都是这样分开存，地址库只记地点（第 7 节）。
- 骑手、小票、订单详情照现在一样，地址和门牌分两行显示。
- 下次再用这个会员地址，地址框是地点，门牌号栏是 4001（和现在一样）。

## 6. 顾客端（效果图 04）

- 地图选点页（`PlacePicker.vue`）搜索框打 `4001 trump tower`：4001 在搜索框里高亮，用 `trump tower` 去搜。
- 选了楼进填写页（`AddressForm.vue`）：门牌号栏已经填好 4001，旁边是现有的绿色“已识别”。门牌号栏已经有字时不动。
- 填写页的“粘贴识别”也认光秃秃的门牌（同一套规则）。

## 7. 存进地址库的是什么

**现在的代码（2026-12-06 查过，main b1ab7f51）：含门牌的地址是整段存进地址库的。**

- 代客下单：下单时 `PlaceStaffOrder` 调 `rememberAddress(m.AddressLine, …)`（`internal/app/members.go`），把地址框里的字原样交给地址库，只要有图钉就入库。地址库的 `remember()` 注释写着“只记地点，不记门牌”，但它不会自己去掉地址里的门牌，只是不读门牌栏。
- 用测试库实际跑了一次（临时测试，跑完删了）：
  - 地址框 `4001 Trump Tower Makati`、门牌栏空，在地图上定位后下单：地址库多了一条 **`4001 Trump Tower Makati`**，订单地址也是这一整段，门牌是空的。
  - 地址框 `Avida Tower`、门牌栏 `2905`：地址库是 `Avida Tower`，门牌只在订单里。
- 选了谷歌推荐时，现在 4001 会被整句换掉（第 2 节），所以不会进地址库；选的地点地址库里已经有（同一个谷歌地点 ID），也只是加一次使用次数。**问题出在店员打了门牌、没选推荐，直接在地图上定位或粘贴定位就下单**，这时地址库会多出一条带门牌的“新地点”。
- 顾客自己下的单：地址库用订单的地址（地点名 + 街道），门牌在单独的门牌号栏，不会进地址库；只有顾客把门牌打进地址那一栏才会带进去。

**改成：去掉门牌再存。** 不加表，不加列：

1. 前端：下单时地址发去掉高亮那段的字，门牌发门牌号栏的字（第 5 节）。
2. 后端兜底（`remember()`，代客下单和顾客单都走这里）：存进地址库前，如果地址最前面或最后面那个词和这单的门牌一样（比如地址 `4001 Trump Tower`、门牌 `4001`），去掉再存。这样店员在地址框和门牌栏各打了一次 4001、或者以后别的入口传来的地址，也不会把门牌带进地址库。只比和门牌完全一样的那个词，不猜，不会误删街道门牌号码。
3. 订单和会员地址也存分开后的地址和门牌，骑手看到的地址和门牌分两行。

这样 `4001 trump tower` 和 `trump tower` 以后就是同一条，地址库更干净；送餐统计、热力图按地址比，也不会再被门牌拆散。项目还没上线，现在地址库里已有的带门牌的条目不处理。

## 8. 不变的

- 门牌栏还是选填。
- 地址框下的一行字、新地址卡、下拉排序都不变（docs/MANUAL_ADDRESS_DESIGN.md v0.5）。
- **不涉及金额和余额**。配送费只看图钉。

## 9. 技术方案（给开发看）

- 新文件 `web/src/unitSplit.ts`，纯函数：`splitUnit(text, { places?: string[], skip?: string[] })` 返回 `{ address, unit, from, to } | null`。`places` 是门店所在城市、区的名字，用来认邮编；`skip` 是店员点掉的门牌。`pasteParse.ts` 里的门牌正则挪进来，两处共用一份。
- 单元测试 `tests/unitsplit.test.mjs`：第 4 节两张表的每一行都进测试，另外加中文、大小写、多余空格、全角数字。
- 高亮：`<textarea>` 本身不能给一段字上色，用业内常见的“背景镜像”做法：textarea 背景透明，后面垫一个字体、内边距、换行完全一样的 div，div 里同样的字只有门牌那段带底色，滚动跟着 textarea 同步。光标、输入法、复制粘贴都还是原生 textarea，不用 contenteditable。做成小组件 `UnitMark.vue`，代客下单地址框和顾客端搜索框共用。点高亮的字：组件在点击位置算出落在门牌那段，就把它加进 `skip`。
- `ManualOrderView.vue`：
  - 认出门牌时同步门牌号栏：记下自动填的是哪一段（`unitAuto`），地址框改了只改这一段；店员动过门牌号栏的别的字不碰；门牌号栏里这段被删了就把它加进 `skip`。
  - 地址库（`ownAddresses`）、谷歌（`suggestPlaces`）、地图（`PlaceDesk` 的 `query`）用去掉门牌的字去找。
  - `useHint`、`useGoogle`、`picked`、`addrPaste`：换地址框的字时，如果原来认出了门牌、而且选中的街道地址里没有这个数字，就把门牌加在最前面。`useHint` 这时门牌号栏用这次打的，不用存的。
  - 黄字“请问顾客要楼栋、楼层和房号”：认出门牌时不显示。
  - 下单时 `address_line` 发去掉门牌的字，`unit` 发门牌号栏的字。
- `PlacePicker.vue`：搜索框用 `UnitMark`，搜索用去掉门牌的字，`Picked` 加 `unit`；`AddressForm.vue` 收到 `unit` 且门牌号栏空时填上，标“已识别”。
- 后端只改一处：`address_book.go` 的 `remember()` 存进地址库前去掉和门牌一样的首尾词（第 7 节第 2 条），新函数 `dropUnit(line, unit)`。Go 测试 `TestBookDropsUnit`：地址 `4001 Trump Tower` + 门牌 `4001` 进地址库是 `Trump Tower`；`6750 Ayala Ave` + 门牌 `12F` 原样；代客单和顾客单各一次。
- 新文案约 2 条（高亮的鼠标提示“门牌，点一下取消”，前缀 `mad.`、`adp.`），12 种语言补齐。
- 浏览器测试：
  - `e2e/manualaddress.cjs` 加一步：打 `4001 trump tower makati`，4001 高亮、门牌号栏是 4001，地址库找到，选中后地址框以 4001 开头、仍高亮，下单后订单的门牌是 4001、地址和地址库都不带 4001；再试点掉高亮，门牌号栏跟着清掉。
  - `e2e/addresspick.cjs` 加一步：搜 `4001 trump tower`，到填写页门牌号是 4001。
- 一个 PR，CI 过了合并。

## 10. 要你定的问题

每个问题第一个是我推荐的。v0.2、v0.3 按 brian 说的改了 Q1，Q11 跟着定了。

| # | 问题 | 推荐 | 其他选择 |
|---|---|---|---|
| Q1 | 认出门牌后屏幕上怎么显示 | **地址框里高亮，门牌号栏同时填好（brian 定）** | — |
| Q2 | 用在哪 | **代客下单地址框 + 粘贴识别 + 顾客端地图搜索** | 只做代客下单 |
| Q3 | 门牌号栏原来有店员填的别的字（比如 40F） | **加在后面（40F 4001），已经有 4001 就不重复** | 不动门牌号栏，只高亮 |
| Q4 | 选“这个号码用过的”地址，存的门牌和这次打的不一样 | **用这次打的** | 用存的 |
| Q5 | 数字后面是街道（6750 Ayala Ave） | **不认，是街道门牌号码** | 也认 |
| Q6 | 楼名后面的数字 | **1–2 位不认（Tower 2 是楼名），3 位以上才认** | 都认 |
| Q7 | Blk 5 Lot 12 这种地块编号 | **留在地址里，不高亮** | 认成门牌 |
| Q8 | 认错了怎么办 | **点一下高亮的字取消，门牌号栏里的一起去掉** | 不能取消，店员自己改字 |
| Q9 | 怎么认 | **代码规则 + 选中地点时核对** | 接 libpostal（要多起一个约 2GB 的服务）或大模型（每次打字都要调，慢且花钱） |
| Q10 | 选中谷歌地点后门牌放哪 | **放地址框最前面，骑手一眼看到** | 放回原来打的位置（前面或后面） |
| Q11 | 顾客端选了楼以后 | **门牌号栏填好 4001（和代客下单一样）** | — |
| Q12 | 地址库去掉门牌 | **前端分开存 + 后端兜底去掉和门牌一样的首尾词** | 只靠前端 |

## 11. 第一版不做

- 楼层单独一栏：门牌栏一格写 `40F 4001` 就够，骑手看得懂。
- 用大模型解析乱写的地址：规则不认的，不高亮，店员照常手动填门牌。
- 谷歌地址校验（Address Validation）：缺门牌的提示只对美国地址有用。
- 后台批量把老地址里的门牌拆出来：项目还没上线，不需要。

## 12. 参考

- 谷歌地址表单示例（选完地址把光标移到门牌那一行）：https://developers.google.com/maps/documentation/javascript/examples/places-autocomplete-addressform
- 谷歌 Address Validation 的缺门牌提示，只对美国地址：https://developers.google.com/maps/documentation/address-validation/add-subpremises-address-example
- libpostal（标签 house / house_number / unit / level）：https://github.com/openvenues/libpostal ；`L10` 认错的 issue：https://github.com/openvenues/libpostal/issues/615
- usaddress（条件随机场，OccupancyType / OccupancyIdentifier）：https://github.com/datamade/usaddress
- Smarty US Street API（`secondary` 字段）：https://smarty.com/docs/apis/us-street-api/reference
- Grab 用 AI 从顾客备注里提炼楼名、单元号：https://www.grab.com/inside-grab/stories/ai-consumer-notes-food-delivery-instructions/
- 新加坡 Grab 门牌没记上，餐放在信箱上：https://mustsharenews.com/grab-delivery-mailbox/
- Baymard：地址第二行的可用性问题：https://baymard.com/research-articles/address-line-2
- 菲律宾房产地址写法（银行挂牌房产列表）：https://www.bpi.com.ph/group/buenamano/condos-for-sale/ncr 、https://www.psbank.com.ph/media/9757/properties-for-sale-list_052926.pdf
- 现有设计：[MANUAL_ADDRESS_DESIGN.md](MANUAL_ADDRESS_DESIGN.md)（代客下单地址）、[ADDRESS_PICK_DESIGN.md](ADDRESS_PICK_DESIGN.md)（顾客端选点、粘贴识别）、[ADDRESS_PLACE_DESIGN.md](ADDRESS_PLACE_DESIGN.md)（地点名）、[ADDRESS_BOOK_DESIGN.md](ADDRESS_BOOK_DESIGN.md)（地址库）

## 13. 实现记录（2026-12-06）

brian 2026-12-06 回“给我按照这个方案 全面落实代码”：Q1–Q12 全按推荐，一个 PR。

- 规则：`web/src/unitSplit.ts`（`splitUnit`、`inStreet`、`unitMarks`），`pasteParse.ts` 的带标记门牌正则挪进来共用，粘贴识别在地址那一行里也认光秃秃的门牌。单元测试 `web/tests/unitsplit.test.mjs`，粘贴的加在 `pastetext.test.mjs`。
- 高亮：`web/src/views/UnitMark.vue`，盖在输入框上的一层，只有门牌那段有底色，点它就取消。代客下单地址框、顾客端地图搜索框共用。
- 代客下单（`ManualOrderView.vue`）：`uspan` 认门牌，`lineFree` 是去掉门牌的地址（找地址库、谷歌、地图，左边汇总、复制订单文字、下单都用它），门牌号栏跟着同步、旁边“已识别”；选中地点 `withUnit` 把门牌放最前面。
- 顾客端：`PlacePicker.vue` 搜索时去掉门牌、选中地点记下门牌，`Picked.unit` 带给 `AddressForm.vue`，门牌号栏空才填，标“已识别”。
- 后端：`address_book.go` 的 `dropUnit` 在 `remember()` 里先去掉和门牌一样的首尾词（代客单和顾客单都走这里）。Go 测试 `TestDropUnit`、`TestBookDropsUnit`。
- 浏览器测试：`e2e/manualaddress.cjs` 第 9 步、`e2e/addresspick.cjs` 搜索那一步。

实现时我定的（brian 没单独说过）：

- 点高亮取消、或者在门牌号栏里把自动填的删掉，这一单就不再认这个号（换会员或刷新页面才重新认）。
- 认邮编改得更细：4 位数跟在城市名后面（`Makati 1227`），或者逗号后打头、后面跟城市名（`…, 1210 Metro Manila`，谷歌地址常这样写）才算邮编；`trump tower 4001 makati` 里楼名后面的 4001 照样认成门牌。
- `7-11`、`711`（7-Eleven 便利店，常用来约地方）不认成门牌。
- 后端兜底去掉门牌时，开头的号至少 2 位数、结尾的至少 3 位数才去掉，`Avida Tower 2` 加门牌 `2` 不会被改。
