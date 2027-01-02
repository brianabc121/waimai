# 联系人、群聊列表和陌生消息 · 设计方案

> **状态（2027-01-03）：已落实，两批都在 PR #929** · brian 2027-01-02 23:42 选“自己加，不用对方同意”，其余按推荐 · 全部文档见[总目录](README.md)。第 2 节写的是改之前的样子；做出来和正文不一样的地方见第 12 节。

起因：brian 2027-01-02 说“给我为所有用户新增联系人列表的功能。同时还要区分陌生消息的功能。先给我调研下业内专家的做法，再给我写一份设计方案和效果图”，接着又说“还有群组列表的功能”。

我的理解：“所有用户”是**所有登录的顾客端用户**，手机和电脑都有。商家后台、骑手和员工不在这一版里（原因见第 8 节）。

效果图在 [mockups/contacts-screens/](mockups/contacts-screens/)，是照现在页面的颜色和尺寸画的，不是真页面的截图；里面的人名和群名都是编的。

## 1. 一句话方案

消息页顶上放三个标签：**聊天、联系人、群聊**。不认识的人发来的私聊不进“聊天”，先收在**“陌生消息”**里，看清是谁再决定聊不聊。

## 2. 现在是什么样

| 要的功能 | 现在 |
|---|---|
| 联系人列表 | 没有。最接近的是广场里的“关注列表”，那里没有“私聊”按钮，消息页也没有入口通过去 |
| 群组列表 | 没有单独一页。消息页的“群”筛选能看到群，但按最后一条消息排；归档的群要去“已归档”里找；看不出哪个群是我管的 |
| 区分陌生消息 | 没有。群友第一次发来的私聊，和熟人、店铺、骑手的消息排在一起，一样推送、一样算红色数字 |

现在能私聊的只有两种人：同一个群的群友、互相关注的人。对方回复之前最多发 3 条。所以现在的“陌生消息”实际就是**不熟的群友**发来的，尤其是几百人的店铺粉丝群。

## 3. 业内怎么做

| 谁 | 做法 | 我们怎么用 |
|---|---|---|
| **LINE**（官方帮助，2026-10 更新） | 日本、台湾、泰国的“聊天”页最上面新加了“好友”标签；聊天还能分成好友、群组、官方账号几个文件夹 | 联系人放在消息页顶上，不另开底部导航 |
| **LINE 陌生消息**（官方帮助） | 不是好友的人发来的消息和群邀请，进“消息请求”；能加好友、拉黑、删除；有请求时才出现这一栏 | 一样：有才出现 |
| **微信**（2019 年的第三方教程） | 通讯录里的“群聊”只有自己点过“保存到通讯录”的群；没保存又从聊天列表删掉的群，没人说话就很难找到 | **不学这一点**：还在里面的群全部列出来，不用先保存 |
| **WhatsApp**（官方博客，2024） | 聊天列表有“群组”筛选；联系人可以只存在 WhatsApp 里，不写进手机通讯录 | 加联系人是自己一个人的事，不用对方同意；不读手机通讯录 |
| **WhatsApp**（TechCrunch，2025-10） | 测试给“对方没回复的消息”设每月上限 | 我们已经有：对方回复前最多 3 条 |
| **Instagram**（Engadget，2023-08） | 不认识的人在对方接受之前只能发 1 条，而且只能是文字，防骚扰图片 | 接受之前只能发文字 |
| **TikTok**（TechCrunch，2023-01） | 没关注的人发来的进“消息请求”，能接受、删除、举报；谁能私信我可以选 | “谁能主动私聊我”改成三选一 |
| **Discord**（官方帮助） | 接受之前图片不显示，链接是点不开的文字 | 链接点不开 |
| **Viber**（官方帮助） | 接受之前，对方看不到你在不在线、读没读 | 一样 |
| **Telegram**（Droid Life，2025-03） | 陌生人第一次发来时，显示共同的群、哪个月注册、最近有没有改名换头像 | 显示共同的群、注册月份、公开动态数 |
| **KakaoTalk**（韩国时报，2025-10） | 把好友列表改成像 Instagram 的动态流，用户强烈反对，约一周后宣布恢复成列表 | **联系人页只放人**，不放动态和广告 |
| **Facebook**（Quartz，2016-04） | 陌生消息藏得太深，记者自己就漏看了 7 条正经消息 | 放在消息页最上面一行，写出是谁 |
| **CDT 研究**（32 个 14 到 21 岁的年轻人，记了三周日记） | 建议：给陌生人加一点阻力；在当下提醒风险；删除、拉黑、举报要随手能用 | 第 6 节 |

查不到抖音、小红书的官方说明，只有第三方网站说抖音对陌生人约 3 条，所以没有拿来当依据。

## 4. 联系人（效果图 01、03、06）

| 编号 | 规则 |
|---|---|
| LX1 | **谁是联系人**：①和我互相关注的人，自动出现；②我自己点“加到联系人”的人 |
| LX2 | **加联系人不用对方同意，也不通知对方**，别人看不到我的联系人。不是“加好友”：一个人加就行 |
| LX3 | **加不等于能发**：能不能私聊照旧看同一个群、互相关注，或者对方回复过。不能私聊的，气泡是灰的，写明原因（被对方拉黑时只写“现在不能私聊”） |
| LX4 | **在哪加**：群里点头像出来的资料卡、私聊页、接受陌生消息以后 |
| LX5 | **备注名**：最多 20 个字，只有自己看得到；联系人、私聊、消息列表、推送里显示备注，群里仍显示对方昵称 |
| LX6 | **排序**：最上面一行是最近聊过的人（最多 5 个），下面按备注或昵称的首字母，中文按拼音。能搜备注和昵称 |
| LX7 | 点气泡直接进私聊；点这个人看资料卡。电脑上资料卡在右边 |
| LX8 | **移出联系人**：不通知对方，聊天记录还在，不取消关注。互相关注的人移出以后不会自己跑回来 |
| LX9 | 拉黑就从我的联系人里去掉。对方那边如果手动加过我，我还在 TA 的列表里，只是不能私聊，TA 看不出是被拉黑 |
| LX10 | 最多 2000 人。对方注销了就从列表里消失 |

## 5. 群聊列表（效果图 01、04）

| 编号 | 规则 |
|---|---|
| LX11 | **还在里面的群全部列出来**，包括归档的、免打扰的、很久没人说话的 |
| LX12 | 分三段：我管理的（群主、管理员）、我加入的、店铺粉丝群。顶上能只看群聊、粉丝群或活动群，能搜群名 |
| LX13 | 每行：头像、群名、我的身份、人数、最近哪天有消息、没看的条数；我管的群有人申请进群时写“2 人申请” |
| LX14 | 点一下进群。右上角“+”照旧建新群 |
| LX15 | 已经退出或解散的群不列。还是**谁也不能把别人拉进群**（[USER_GROUP_DESIGN.md](USER_GROUP_DESIGN.md) 定的，不变） |

“聊天”里的“群”筛选保留：那里看谁刚说了话，这里找某一个群。

## 6. 陌生消息（效果图 02、05、07）

**什么算陌生消息**：别人主动发来的私聊，而且对方不是我的联系人、我没回过、也没点过接受。三条都满足才算。

| 编号 | 规则 |
|---|---|
| LX16 | 收成消息页最上面一行“陌生消息”，写出名字和几个人。没有就不出现 |
| LX17 | **不算进红色数字，不逐条推送**；每天最多推一次“有 2 个人想和你聊”，能关 |
| LX18 | 点开先看对方：共同的群、注册月份、公开动态、是不是新账号（沿用现有定义：注册 7 天内且没下过单） |
| LX19 | **接受之前**：对方看不到我读没读、在不在线；对方只能发文字，图片、视频要等接受以后（现在图片直接显示、视频先模糊，这一条会改掉）；链接点不开；固定一行防骗提示 |
| LX20 | **接受**：会话回到“聊天”，以后照常提醒。不会自动加成联系人，顶上问一句要不要加 |
| LX21 | **不理会**：从列表里去掉，不通知对方，TA 再发也不提醒。以后想聊，点 TA 的头像“发消息”就行 |
| LX22 | **拉黑、举报**：用现在的名单和处理流程。平台照旧只看得到被举报的那几条 |
| LX23 | 30 天没处理的自动按“不理会”算 |
| LX24 | 加成联系人，或变成互相关注，会话自动回到“聊天” |
| LX25 | **这些不算陌生消息**，位置不变：店铺、骑手、平台客服、群消息、闲置、房屋、招聘、黄页咨询、平台运营号。这些都是有事才找来的，放进去会误事 |

**隐私设置**：“允许群友和互相关注的人私聊我”从开关改成“谁能主动私聊我”：

1. 群友和联系人（原来开着的都是这一项）
2. 只有联系人
3. 谁都不行（原来关着的都是这一项）

**上线那天的老会话**：我回过的、我先发的、对方是联系人的，都留在“聊天”；只有对方发过、我从没回过的，移到“陌生消息”。

## 7. 入口放哪（效果图 08）

| | 做法 | 好处 | 代价 |
|---|---|---|---|
| **A 顶上三个标签（推荐）** | 聊天、联系人、群聊并排 | 各点一下就到，三个字都看得见 | 标题“消息”两个字让位给标签 |
| B 右上角一个图标 | 点进“通讯录”，群聊是里面的一行 | 消息页几乎不变，和微信像 | 图标没有字，不容易发现；看群要点两次 |

顾客从**店铺自己的网址**进来时，消息页照旧只显示和这家店有关的，不出现联系人和群聊标签。

## 8. 这一版不做

| 不做 | 原因 |
|---|---|
| 好友申请、要对方同意 | 多一道来回，还会多出一种骚扰（反复申请）。互相关注已经是双方都同意 |
| 读手机通讯录、“你可能认识的人” | [FOLLOW_DESIGN.md](FOLLOW_DESIGN.md) 已经定了不做 |
| 让不同群、没互相关注的人也能发私聊 | 私信是骚扰和诈骗的主要渠道（广场 Q9）。先看“陌生消息”挡不挡得住再说 |
| 联系人旁边显示在线 | 容易变成被盯着看；私聊里照旧有 |
| 联系人分组、标签 | 人多了再说 |
| 商家、骑手、员工的联系人 | 商家找顾客有“会员”和“客户消息”；骑手只能在订单期间联系顾客；员工之间现在没有聊天，要做得单独出方案 |

## 9. 技术方案（给开发看的；实际做法见第 12 节）

- **表**：`customer_contacts(owner_id, person_id, state, remark, created_at)`，`state` 是 `added` 或 `hidden`（互相关注但被我移出的）。互相关注不存进来，读 `customer_follows` 现算，取消关注就自动消失。
- **会话**：`deal_threads` 加 `other_accepted_at`、`other_ignored_at`。开会话的人是 customer 一侧，所以只有 other 一侧需要记。
- **判断只写一处**：`dm.go` 里一个 SQL 片段算“对我是不是陌生会话”，收件箱列表 `MyDMs`、红色数字 `inboxCountSQL`、推送 `runMemberAlert` 都用它。列表和数字有 `inboxSame` 测试对着，要一起改。
- **只能发文字**由服务器拦（图片走 `SendDMPhoto`，视频、卡片也要拦），不只在页面上藏按钮。已读回执和在线状态也在服务器这边不给。
- **隐私设置**：`community_profiles.dm_ok`（是 / 否）换成三档，迁移时照第 6 节对应。
- **接口**：`GET /customer/contacts`、`PUT` 和 `DELETE /customer/contacts/:handle`、`GET /customer/strangers`、`POST /customer/dms/:id/accept`、`/ignore`。群聊列表用现有的 `GET /customer/groups`，加上我的身份、是不是活动群，现在最多回 100 个，要能翻页。接口里照旧不出现顾客编号和手机号。
- **页面**：`InboxView.vue` 顶部改成标签，联系人、群聊、陌生消息各一个新文件；资料卡 `PersonCard.vue` 加“加到联系人”“备注名”“共同的群”；`MemberChatPage.vue` 加接受栏；`MePrivacy.vue` 改三选一。拼音首字母用浏览器自带的中文排序，不加新的库。电脑宽度用 [PAGE_WIDTH.md](PAGE_WIDTH.md) 的。
- **要一起改的**：11 种语言的文字、功能助手目录 `internal/help/catalog/customer.json`、[USER_GROUP_DESIGN.md](USER_GROUP_DESIGN.md) 第 21 节（群友私聊）、[CHAT_VIDEO_DESIGN.md](CHAT_VIDEO_DESIGN.md) 第 25 节（视频先模糊）和 [IM_UX_DESIGN.md](IM_UX_DESIGN.md) 的说明。
- **和别的方案碰同一处**：“聊天与 Telegram 互通”也要改收件箱，两个都获批的话要排先后，不同时改。
- **测试**：联系人的加、移出、拉黑、注销；陌生消息的进、出、数字、推送、只能发文字；老会话迁移；浏览器测试手机、1707、2560 三种宽度。
- **不涉及**商品价格、订单金额和余额。

## 10. 分两批做

1. **联系人和群聊列表**：三个标签、资料卡、备注名。
2. **陌生消息**：单独一行、接受或不理会、隐私三选一、每天一次的提醒。

两批都先在本机做，做完更新本地店铺给 brian 看。

## 11. brian 定了的（2027-01-02 23:42）

| # | 问题 | 定的 | 没选的 |
|---|---|---|---|
| 1 | 加联系人要不要对方同意 | **不用**，自己加就行 | 要对方同意，像微信好友 |
| 2 | 谁能发来陌生消息 | **照旧只有群友**（和互相关注的人一样，照旧能私聊） | 广场上任何人都能先发 1 条文字 |
| 3 | 入口 | **A 顶上三个标签** | B 右上角图标 |
| 4 | 接受之前能发几条 | **照旧 3 条，改成只能文字** | 只能 1 条 |

## 12. 做出来的样子（2027-01-03）

**表**（迁移 `00591_contacts.sql`）

- `customer_contacts`：`owner_id`、`person_id`、`state`（`added` 自己加的，`hidden` 互相关注但移出了，空的只写了备注）、`remark`。主键是自己的编号，不是两个人，以后要放“不是我们顾客的人”（Telegram 来的）时 `person_id` 可以留空。
- `deal_threads` 加 `other_accepted_at`、`other_ignored_at`；以前对方回过的老会话当作已接受。
- `community_profiles` 的 `dm_ok` 换成 `dm_who`（`mates`、`contacts`、`none`），加 `strangers_tell`、`strangers_told_at`。

**后台**

- `internal/app/contacts.go`：谁是联系人（`contactSQL`，一处写，别处都用它）、加、移出、备注、群聊列表。`internal/app/strangers.go`：陌生会话的判断（`dmWaiting`、`dmStranger`，收件箱、红色数字、推送都用它）、接受、不理会、全部不理会、30 天清理和每天最多一次的提醒（夜里不发；后台任务 `stranger_sweep`，每 10 分钟看一次）。
- 接口：`GET /customer/contacts`、`PUT`/`DELETE /customer/contacts/:handle`、`GET /customer/group-list`、`GET /customer/strangers`、`POST /customer/strangers/ignore-all`、`POST /customer/dms/:id/accept`、`/ignore`。`GET /customer/inbox` 多一项 `strangers`（几个人、几个没看、两个名字）。
- 新错误码：`DM_TEXT_ONLY`（接受前发图片、视频）、`CONTACTS_FULL`（2000 位）、`NOT_CONTACT`（给不是联系人的人写备注）。

**页面**

- `views/im/InboxView.vue` 顶上三个标签，地址是 `/messages`、`/messages?tab=contacts`、`/messages?tab=groups`、`/messages?view=strangers`；电脑上右边开着会话时，左边换标签不关右边。`ContactList.vue`、`GroupList.vue`、`StrangerList.vue` 点到才下载，样式共用 `people.css`；文字在 `src/people.ts`（`ct.*`），拼音分组在 `src/im/letters.ts`。
- 资料卡 `PersonCard.vue` 改成和效果图 06 一样：备注名、共同的群、主页各一行，“关注、加到联系人、私聊”一排。电脑上联系人的资料卡是 `/messages/contacts/<主页号>`（`ContactPage.vue`），在列表右边。私聊页点头像也出这张卡。
- `MemberChatPage.vue`：陌生人的资料在上面（电脑 1280 以上在右边），下面“拉黑、不理会、接受，开始聊”。

**和正文不一样的、写代码时定的**

| 地方 | 做法 | 为什么 |
|---|---|---|
| LX19 “链接点不开” | 没有另外改 | 私聊里的链接本来就是纯文字，点不开 |
| 群聊列表的接口 | 新的 `GET /customer/group-list`，一次全给 | `GET /customer/groups` 是给收件箱的，最多 100 个，没有身份 |
| “不理会”之后自己去找 TA | 从 TA 的资料卡点“私聊”，会话就回到“聊天” | 是自己又想聊了 |
| “只有联系人”时 | 关着的是“新开始的”；已经聊起来的照常 | 和原来关掉开关时一样 |
| 店铺自己的网址里 | 没有三个标签，也没有“陌生消息” | 那里只有和这家店有关的会话 |

**测试**：`internal/app/contacts_test.go`（联系人、群聊列表、陌生消息的进出、数字、提醒、30 天）、`internal/httpapi/contacts_test.go`、`web/tests/letters.test.mjs`（字母分组）、`e2e/contacts.cjs`（CI 第 2 组，手机、1707、2560）；`e2e/member-chat.cjs`、`e2e/deal-video.cjs` 跟着新规则改了。

## 13. 资料出处（2027-01-02 查）

- LINE：聊天页的“好友”标签 https://help.line.me/line/?contentId=200001630 ；消息请求 https://help.line.me/line/smartphone?contentId=200002115 ；聊天文件夹 https://help.line.me/line/?contentId=20023873
- 微信群“保存到通讯录”（网易号教程，2019-12）：https://www.163.com/dy/article/EVBFVRNH05313EVD.html
- WhatsApp：筛选 https://blog.whatsapp.com/find-messages-faster-with-chat-filters ；联系人 https://blog.whatsapp.com/making-it-easier-to-add-and-manage-contacts ；限制没回复的消息 https://techcrunch.com/2025/10/17/whatsapp-will-curb-the-number-of-messages-people-and-businesses-can-send-without-a-response
- Instagram：https://www.engadget.com/instagram-fights-dm-spam-with-limits-on-text-and-photos-165013992.html
- TikTok：https://techcrunch.com/2023/01/26/tiktok-expands-dm-settings-let-users-choose-who-can-message-them/
- Discord：https://support.discord.com/hc/articles/7924992471191
- Viber：https://help.viber.com/hc/hu/articles/8962997886749-Message-requests-inbox
- Telegram：https://www.droid-life.com/2025/03/10/telegram-gets-chromecast-support-better-ways-to-verify-users/
- KakaoTalk：https://www.koreatimes.co.kr/amp/business/tech-science/20251001/kakaotalk-blunder-what-went-wrong-with-koreas-largest-messaging-app
- Facebook：https://qz.com/657324/you-might-be-missing-important-messages-on-facebook-if-you-havent-checked-a-hidden-second-inbox
- CDT 研究：https://cdt.org/insights/more-tools-more-control-lessons-from-young-users-on-handling-unwanted-messages-online/
