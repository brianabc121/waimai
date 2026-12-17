// 员工申请和奖惩 · 效果图第 07–12 张（用 index.html 里的公用函数：side、pc、head、tabs、phone、av、K、qs……）
// 时间都在 12-08 周二；小林的往来照设计文档 16.4 节样例 YG-S1，钱箱数字和第 11 张对得上。
Object.assign(AV, { 杰: '#0369a1', 美: '#db2777', E: '#65a30d' })

// ===================== 07 往来账 + 月结单 =====================
S[7] = () => {
  const kpi = (t, v, e, cls = '', bst = '') => `<div class="kpi ${cls}"><span>${t}</span><b style="${bst}">${v}</b><em>${e}</em></div>`
  const kp = `<div class="kpis">
    ${kpi('员工欠店里', '₱2,500', '2 人：借钱没还、采购预支没交收据', 'bad')}
    ${kpi('店里欠员工', '₱580', '2 人：报销没付、奖金随工资发', 'warn')}
    ${kpi('今天钱箱（现金）', '付出 ₱2,980 · 收回 ₱850', '进对账和交班点钞（第 11 张）', '', 'font-size:19px')}
    ${kpi('等员工确认收到', '2 笔', 'Ana ₱230（14:10）· 阿成 ₱1,250（16:20）')}
  </div>`
  const z = '<span class="z">—</span>'
  const m = (v) => v == null ? z : `<span class="${v < 0 ? 'neg' : 'pos'}">${v < 0 ? '−' : '+'}₱${Math.abs(v).toLocaleString('en')}</span>`
  const row = (a, n, post, cols, tot, plan, note, cls = '', act = '') => `<tr class="${cls}"><td><div class="row">${av(a, 1)}<div><b>${n}</b><small>${post}</small></div></div></td>${cols.map(v => `<td class="n">${m(v)}</td>`).join('')}<td class="n" style="font-size:14.5px">${tot === 0 ? '<b>₱0</b>' : `<b>${m(tot)}</b>`}</td><td>${plan || z}</td><td>${note}</td><td class="n">${act}</td></tr>`
  const table = `<div class="ocard" style="padding:0;overflow:hidden;flex:1;min-width:0">
    <div class="row" style="padding:9px 12px;border-bottom:1px solid var(--o-line)"><span class="oseg"><span class="on">往来账</span><span>月结单</span></span><span class="osearch">${I.search(13)}找员工</span><span class="sp"></span><span class="pill on">不是 0 的 5 人</span><span class="pill">全部 10 人</span><span class="ob sm">${I.dl(13)}导出</span></div>
    <table class="ot q-tb"><tr><th style="padding-left:12px">员工</th><th class="n">借钱没还</th><th class="n">采购预支没结</th><th class="n">报销没付</th><th class="n">奖金没发</th><th class="n">罚款没交</th><th class="n">合计</th><th>12 月月结</th><th>进行中的单（还没记账或等确认）</th><th></th></tr>
      ${row('林', '小林', '炒锅', [-1000, null, null, null, null], -1000, '工资里扣 ₱1,000', '报销 ₱150 待批，批了自动冲借款', 'sel', '<span class="ob sm">收钱</span>')}
      ${row('成', '阿成', '炒锅', [null, -1500, null, null, null], -1500, '', 'CG-0007 等他交收据；BX-0019 ₱1,250 已付，等他确认', '', '<span class="ob sm">收钱</span>')}
      ${row('L', 'Lorna', '保洁', [null, null, 380, null, null], 380, '', 'BX-0018 清洁用品，12-07 批准', '', '<span class="ob sm pri">付款</span>')}
      ${row('A', 'Ana', '服务员', [null, null, null, 200, null], 200, '随工资发 ₱200', 'BX-0020 ₱230 已付，等她确认', '', '')}
      ${row('M', 'Mark', '骑手', [null, null, null, null, null], 0, '', '借钱 ₱2,000 等店主批；罚款 ₱300 说明期里 → <b>都还没记账</b>', '', '')}
      <tr class="sub"><td colspan="10" style="padding-left:12px">老王、阿梅、Joy、Rico、小郑 都是 ₱0</td></tr>
      <tr class="tot"><td style="padding-left:12px">合计</td><td class="n">${m(-1000)}</td><td class="n">${m(-1500)}</td><td class="n">${m(380)}</td><td class="n">${m(200)}</td><td class="n">${z}</td><td class="n">${m(-1920)}</td><td colspan="3" style="font-weight:500;font-size:12.5px">= 员工欠店里 ₱2,500 − 店里欠员工 ₱580</td></tr>
    </table>
    <div class="oinfo" style="margin:10px 12px">${I.info(14)}<span>负数 = 员工欠店里，正数 = 店里欠员工。<b>批准或生效以后才记账</b>，还在审批、罚款说明期里的单不算。账记在现有的余额账本里（员工往来账户），每小时自动检查，和顾客余额同一套保护。</span></div>
  </div>`
  const ln = (d, t, v, bal, cls = '') => `<tr class="${cls}"><td style="white-space:nowrap">${d}</td><td>${t}</td><td class="n">${m(v)}</td><td class="n"><b>${bal === 0 ? '₱0' : m(bal)}</b></td></tr>`
  const right = `<div style="display:grid;gap:12px;align-content:start;width:520px;flex:none">
    <div class="q-rp"><h4>${av('林', 1)} 小林 · 12 月往来<span class="sp"></span><span class="ob sm">打印对账单</span></h4>
      <table class="ot q-tb"><tr><th>时间</th><th>单子</th><th class="n">加减</th><th class="n">余额</th></tr>
        ${ln('12-01<small>09:50</small>', 'JK-0004 借钱 · 钱箱现金<small>小林 09:52 点了“我收到了”</small>', -2000, -2000)}
        ${ln('12-03<small>18:20</small>', 'BX-0016 报销买菜，自动冲借款', 350, -1650)}
        ${ln('12-05<small>22:40</small>', 'FK-0002 罚款 · 店规 11<small>写了说明，复核维持后生效</small>', -200, -1850)}
        ${ln('12-08<small>10:15</small>', '还钱 · 现金交回钱箱<small>含罚款 ₱200，早班老王收</small>', 850, -1000)}
        ${ln('12-31<small>计划</small>', '月结单 · 工资里扣<small>借条写着每月从工资扣 ₱1,000</small>', 1000, 0, 'q-plan')}
      </table>
      <div class="q-hint">这就是设计文档 16.4 节的样例 YG-S1：门店这边 钱箱 +1,150、费用 −350、罚款 +200、工资里结 −1,000，加起来正好是 0。</div>
    </div>
    <div class="q-rp"><h4>${I.doc(15)} 12 月月结单 <span class="omuted" style="font-weight:500">预览 · 1 月 1 日生成</span></h4>
      <table class="ot q-tb"><tr><th>员工</th><th class="n">从工资扣</th><th class="n">随工资发</th><th>参考</th><th></th></tr>
        <tr><td>小林</td><td class="n">₱1,000<small>借钱</small></td><td class="n">${z}</td><td>出勤 22 天</td><td><span class="ob sm">已结</span></td></tr>
        <tr><td>Ana</td><td class="n">${z}</td><td class="n">₱200<small>JL-0009 奖金</small></td><td>出勤 23 天</td><td><span class="ob sm">已结</span></td></tr>
        <tr><td>阿梅</td><td class="n">${z}</td><td class="n">${z}</td><td>年假 2 天（带薪）</td><td></td></tr>
        <tr><td>小郑</td><td class="n">${z}</td><td class="n">${z}</td><td>迟到 3 次 · 补卡 2 次</td><td></td></tr>
      </table>
      <div class="q-hint">系统不发工资，只列出发工资时要扣多少、发多少，和出勤、请假、加班、迟到做参考。店主线下发完，逐人点“已结”（可以改实际扣的数），往来账跟着变。可以导出 Excel、打印。</div>
    </div>
  </div>`
  const inner = `${reqHead()}${tabs('往来账')}${kp}<div style="display:flex;gap:12px;flex:1;min-height:0">${table}${right}</div>`
  return board('07 · “往来账”：谁欠店里、店里欠谁（第三批，Q13、Q14）',
    '每个员工一本往来账，只有一个数。借钱、采购预支让它变负；报销、奖金让它变正；还钱、付款把它拉回 0。报销冲借款是自动的。Mark 的借钱还没批、罚款还在说明期，所以都还没记账。右边是小林这个月的每一笔和 12 月月结单预览。',
    pc('申请审批', inner, 'width:1700px;height:990px'))
}

// ===================== 08 奖惩：建议、列表、开警告信、打印 =====================
S[8] = () => {
  const sug = `<div class="q-sug"><span class="lb">${I.spark(14)} 建议</span>
    <span class="it">${av('郑', 1)}<b>小郑</b>本月迟到 3 次 · 店规 3：一个月 3 次 → 书面警告<span class="ob sm line">开警告信</span></span>
    <span class="it">${av('J', 1)}<b>Joy</b>11 月每日清单准时率 100%<span class="ob sm">表扬</span></span>
    <span class="it">${av('R', 1)}<b>Rico</b>11 月全勤，没迟到<span class="ob sm">奖励</span></span>
    <span class="sp"></span><span class="omuted">经理点了才开，不会自动发</span></div>`
  const it = (k, title, who, ds, rt, on) => `<div class="q-it ${on ? 'on' : ''}">${K(k)}<div class="ti"><span>${title}</span></div><div class="rt">${rt}</div><div class="ds">${who}<span>·</span>${ds}</div></div>`
  const list = `<div class="q-list" style="width:410px;flex:none"><div class="bar0"><span class="oseg"><span class="on">全部</span><span>警告信</span><span>罚款单</span><span>奖励单</span></span><span class="sp"></span><span class="ob sm pri">${I.plus(12)}新建</span></div>
    ${it('wn', '书面警告 · 店规 3 迟到', `${av('郑', 1)} 小郑 · 骑手`, '从“建议”开的 · 老王', qs('draft', '草稿'), 1)}
    ${it('fn', '罚款 ₱300 · 店规 8 公物', `${av('M', 1)} Mark · 骑手`, '12-06 保温箱摔裂 · 经理开的，复核后要你确认', qs('wait', '说明期 · 剩 5 天'))}
    ${it('rw', '奖金 ₱200 · 顾客点名表扬', `${av('A', 1)} Ana · 服务员`, '12-03、12-06 两条评价 · 你确认了', qs('ok', '已生效 · 随工资发'))}
    ${it('rw', '表扬 · 顾客评价点名', `${av('梅', 1)} 阿梅 · 饮品台`, '“珍珠奶茶好喝，小姐姐很热情”', qs('ok', '她看过了'))}
    ${it('fn', '罚款 ₱200 · 店规 11 安全', `${av('林', 1)} 小林 · 炒锅`, '12-04 打烊没关燃气阀 · 他写了说明，12-05 复核维持', qs('ok', '已生效 · 交了现金'))}
    ${it('wn', '提醒 · 店规 5 仪容', `${av('成', 1)} 阿成 · 炒锅`, '11-20 上班没戴帽子 · 6 个月有效', qs('ok', '已签收'))}
    ${it('wn', '提醒 · 店规 3 迟到', `${av('林', 1)} 小林 · 炒锅`, '2026-04-11 · 不再算进升级', qs('exp', '已过期'))}
  </div>`
  const f = (l, v) => `<div class="ofield" style="grid-template-columns:86px 1fr;padding:3px 0;align-items:start"><label style="padding-top:5px">${l}</label><div>${v}</div></div>`
  const facts = `<table class="ot q-tb" style="background:#fff;border:1px solid var(--o-line);border-radius:8px"><tr><th>日期</th><th>排班</th><th>上班打卡</th><th class="n">迟到</th></tr>
    <tr><td>12-02 周三</td><td>早班 10:00</td><td>10:12</td><td class="n neg">12 分</td></tr>
    <tr><td>12-05 周六</td><td>早班 10:00</td><td>10:25</td><td class="n neg">25 分</td></tr>
    <tr><td>12-07 周一</td><td>早班 10:00</td><td>10:18</td><td class="n neg">18 分</td></tr></table>`
  const editor = `<div class="q-det" style="flex:1;min-width:0;gap:7px">
    <div class="row"><h3>${K('wn')}警告信</h3><span class="omuted">JG-0005</span>${qs('draft', '草稿')}</div>
    ${f('员工', `<div class="row">${av('郑', 1)}<b>小郑</b><span class="ptag">骑手</span><span class="omuted">入职 2025-08-15 · 有效的警告 0 封</span></div>`)}
    ${f('级别', `<div class="q-lv3"><span>提醒<small>6 个月有效</small></span><span class="on">书面警告<small>12 个月 · 发出就生效</small></span><span>最后警告<small>12 个月 · 先给说明期</small></span></div>`)}
    ${f('依据店规', `<div class="oin" style="display:grid;gap:1px;padding:5px 9px"><b>第 3 条 · 考勤</b><span style="font-size:12.5px">迟到超过 5 分钟算迟到。一个月 3 次书面警告，5 次最后警告。</span></div><div class="q-hint" style="margin-top:3px">${I.check(11)} 小郑 12-01 读过改过的这一条（店规改了员工要点“已读”）</div>`)}
    ${f('事实', `${facts}<div class="q-hint" style="margin-top:3px">从考勤带出来，可以改、可以加照片</div>`)}
    ${f('改进要求', '<div class="ta" style="padding:5px 9px">按排班准时到店；路上有事先在工作台说一声，或者提前请假、换班。</div>')}
    ${f('有效期', '<div class="row"><span class="oin">12 个月，到 2027-12-08</span><span class="omuted">过期后留档，不再算进升级</span></div>')}
    ${f('打印语言', `<div class="row"><span class="pill on">${I.check(11)} 中文（店里）</span><span class="pill on">${I.check(11)} English（小郑选的）</span></div>`)}
    <div class="q-acts" style="margin-top:2px"><span class="ob pri">发给小郑</span><span class="ob">存草稿</span><span class="ob">${I.print(13)}打印</span></div>
    <div class="q-hint">发出后小郑在工作台签收（第 09 张）；当面给、他不肯点的，点“当面交给，员工拒签”，选一位见证人。</div>
  </div>`
  const letter = `<div class="q-letter" style="flex:none;align-self:start">
    <div class="lh"><span class="lg">马</span><div><b>马卡蒂小馆</b><small>Makati City · 菲律宾</small></div><span class="sp"></span><small style="color:#6b7280">JG-0005</small></div>
    <h2>书面警告<small>WRITTEN WARNING</small></h2>
    <div class="kv"><span>员工</span><b>小郑（骑手）</b><span>日期</span><b>2026-12-08</b><span>依据</span><b>店规第 3 条 · 考勤（迟到）</b><span>有效期</span><b>12 个月，到 2027-12-08</b></div>
    <div class="sec"><b>事实 · Facts</b><p>你按排班应 10:00 到店，12-02 10:12、12-05 10:25、12-07 10:18 才打卡，一个月迟到 3 次。<br><span style="color:#6b7280">You clocked in late 3 times this month (12, 25 and 18 minutes after your 10:00 shift).</span></p></div>
    <div class="sec"><b>改进要求 · What we expect</b><p>按排班准时到店；有事提前在工作台请假或换班。<br><span style="color:#6b7280">Arrive on time for your shifts; ask for leave or a swap in the app in advance.</span></p></div>
    <div class="sec"><b>再犯 · If it happens again</b><p>有效期内同一条店规再犯，会升为最后警告。<br><span style="color:#6b7280">Another breach of this rule within the validity period leads to a final warning.</span></p></div>
    <p style="font-size:11.5px;color:#4b5563;background:#f6f6f4;border-radius:5px;padding:5px 8px">签收只表示你收到了这封信，不表示同意，你可以写下自己的说明。<br>Signing only confirms you received this letter. It does not mean you agree.</p>
    <div class="sig"><div>开单人 Issued by<br><b>老王（经理）</b> 2026-12-08</div><div>员工签收 Received by<br><b>小郑</b> ____________</div></div>
  </div>`
  const inner = `${reqHead()}${tabs('奖惩')}${sug}<div style="display:flex;gap:12px;flex:1;min-height:0">${list}${editor}${letter}</div>`
  return board('08 · “奖惩”：系统建议、开警告信、打印（第四批，Q15–Q17）',
    '顶上一条“建议”：小郑一个月迟到 3 次，正好碰上店规第 3 条，点“开警告信”就带出员工、级别、店规和考勤记录。中间是警告信、罚款单、奖励单的列表，罚款单有说明期。右边是打印出来的 A4 信纸，店里语言和员工语言双语，签收只表示收到。',
    pc('申请审批', inner, 'width:1720px;height:930px'))
}

// ===================== 09 工作台：签收警告信、罚款写说明、收到奖励 =====================
S[9] = () => {
  const ln = (a, b) => `<div class="q-ph-ln"><span>${a}</span><b>${b}</b></div>`
  const p1 = phone(`${sb('wht', '18:02')}${rtop('警告信 JG-0005', qs('wait', '待签收'))}
    <div class="wpb" style="gap:9px">
      <div class="q-blk" style="border-color:#f3b4a9;box-shadow:inset 3px 0 #c0392b">
        <div class="row">${K('wn')}<div><b style="font-size:16.5px">书面警告</b><div style="font-size:12px;color:#78716c">老王 · 12-08 17:50 发给你</div></div></div>
        <div>${ln('依据', '店规第 3 条 · 迟到')}${ln('有效期', '到 2027-12-08')}</div>
      </div>
      <div class="q-blk"><h5>事实</h5><div class="q-pp"><p>你按排班应 10:00 到店：</p><p>12-02 周三 10:12（迟到 12 分）<br>12-05 周六 10:25（迟到 25 分）<br>12-07 周一 10:18（迟到 18 分）</p></div>
        <h5>改进要求</h5><div class="q-pp"><p>按排班准时到店；路上有事先在工作台说一声，或者提前请假、换班。</p></div></div>
      <div class="q-okc" style="background:#eef4fb;border-color:#cfe0f3;color:#24507a">${I.info(13)} 签收只表示你收到了，不表示同意</div>
      <div class="q-fl"><label>我的说明（选填，店主和经理都看得到）</label><div class="q-in" style="min-height:64px;align-items:flex-start;font-size:13.5px">12-05 摩托车爆胎，在路上修了 20 分钟。以后会早点出门。</div></div>
    </div>
    <div class="rfoot"><span class="wbtn">${I.print(14)}</span><span class="wbtn pri" style="flex:4">${I.check(15)} 我已收到（签收）</span></div>`)

  const p2 = phone(`${sb('wht', '18:10')}${rtop('罚款单 FK-0003', qs('wait', '说明期'))}
    <div class="wpb" style="gap:9px">
      <div class="q-blk"><div class="row">${K('fn')}<div><div style="font-size:12px;color:#78716c">罚款（还没生效）</div><div class="q-amt" style="font-size:26px">₱300</div></div><span class="sp"></span><div style="text-align:right;font-size:12px;color:#78716c">老王 12-08 开<br>复核后店主确认</div></div>
        <div>${ln('依据', '店规第 8 条 · 公物')}${ln('钱怎么交', '月结单里从工资扣')}</div>
        <div class="q-pp" style="font-size:12.5px">12-06 20:40 送单时保温箱从车上掉下摔裂，新的 ₱600，按一半算。</div>
        <div class="q-rcs">${pho('📦', 'g4')}${pho('📦', 'g1')}</div></div>
      <div class="banner soon">${I.clock(14)} 还有 5 天可以写说明（到 12-13 18:00）</div>
      <div class="q-law"><b>菲律宾 · 当地规定</b>劳动法第 113 条：除法律允许的项目外不能从工资里扣钱。弄坏、弄丢东西要赔的，要先让员工说明、按实际损失，每周扣的不超过当周工资的 20%。</div>
      <div class="q-fl"><label>我的说明 <span style="font-weight:500;color:#78716c">· 写了以后经理会复核</span></label><div class="q-in" style="min-height:56px;align-items:flex-start;font-size:13px;display:block">The strap broke while I was riding. I can pay ₱150.<div style="font-size:11.5px;color:#78716c;margin-top:3px">${I.globe(11)} 店里看到会自动有“翻译”</div></div></div>
    </div>
    <div class="rfoot"><span class="wbtn">我接受</span><span class="wbtn pri" style="flex:2">提交说明</span></div>`)

  const p3 = phone(`${sb('wht', '18:20')}${rtop('奖励单 JL-0009', qs('ok', '已生效'))}
    <div class="wpb" style="gap:9px">
      <div class="q-hero"><div style="font-size:30px">🏅</div><b style="font-size:15px">谢谢你，Ana！</b><div class="big">₱200</div><div style="font-size:13px">顾客点名表扬 2 次 · 随 12 月工资发</div></div>
      <div class="q-quote"><small>★★★★★ 12-03 · 堂食顾客</small>Ana 很贴心，主动帮我们拿了儿童椅。</div>
      <div class="q-quote"><small>★★★★★ 12-06 · 外卖顾客</small>Thank you Ana for the quick service!</div>
      <div class="q-blk" style="gap:4px">${ln('开单', '老王 · 店主 12-07 确认')}${ln('怎么发', '12 月月结单，随工资发')}
        <div class="swr" style="padding-top:6px;border-top:1px solid #f3f2f0">${sw(1)}<span><b>上光荣榜</b><br><span style="color:#78716c">同事在“我的”里能看到这条表扬，不显示金额</span></span></div></div>
      <div class="q-blk" style="gap:6px"><h5>🏆 12 月光荣榜</h5>
        <div class="row" style="font-size:13px">${av('A', 1)}<b>Ana</b><span style="color:#78716c">顾客点名表扬 2 次</span></div>
        <div class="row" style="font-size:13px">${av('梅', 1)}<b>阿梅</b><span style="color:#78716c">顾客评价点名</span></div></div>
    </div>
    <div class="rfoot"><span class="wbtn pri">知道了</span></div>`)
  return board('09 · 员工收到警告信、罚款单、奖励单（第四批）',
    '左：小郑签收警告信，页面写明“签收只表示收到，不表示同意”，可以写自己的说明。中：Mark 的罚款还在说明期，没生效；按店铺国家固定显示当地规定。右：Ana 的奖金和顾客评价原话，自己选要不要上光荣榜（默认关，只显示表扬不显示金额）。',
    col(p1, '<b>签收警告信</b>：写说明、签收；不肯点的由经理记“拒签”+ 见证人') + col(p2, '<b>罚款写说明</b>：说明期里不生效；写了说明经理复核') + col(p3, '<b>奖励单</b>：奖金随工资发；光荣榜自己选'))
}

// ===================== 10 设置 =====================
S[10] = () => {
  const rail = `<div class="q-rail" style="width:168px;flex:none"><div class="t">设置</div>
    <div class="c on">申请种类和审批</div><div class="c">假期</div><div class="c">提前和不准请假的日子</div><div class="c">店规<span class="n">12 条</span></div><div class="c">罚款和奖励</div><div class="c">收据分类</div><div class="c">编号和打印</div>
    <div class="t">几家店</div><div style="font-size:12px;color:var(--o-muted);padding:4px 8px;line-height:1.5">假期额度和店规整个商户共用；申请和往来账按门店（Q19）</div></div>`
  const kinds = [['lv', '请假', 1, '经理或店主'], ['pu', '补卡 · 换班 · 加班', 1, '经理或店主'], ['mn', '借钱', 1, '<b>只有店主</b> · 每人最多欠 <span class="oin" style="display:inline-flex;min-height:22px;padding:0 6px">不限</span>'], ['ex', '报销', 1, '经理或店主；超过 <span class="oin" style="display:inline-flex;min-height:22px;padding:0 6px">₱1,000</span> 店主再批'], ['cg', '采购', 1, '同上；实际超预算 <span class="oin" style="display:inline-flex;min-height:22px;padding:0 6px">10%</span> 再批'], ['rs', '离职', 1, '<b>只有店主</b>'], ['other', '其他', 0, '经理或店主']]
  const c1 = `<div class="q-card"><h4>${I.doc(16)} 申请种类和谁来批</h4>
    <table class="ot q-tb"><tr><th>种类</th><th>开</th><th>谁来批（任一人批了就算）</th></tr>
      ${kinds.map(([k, n, on, w]) => `<tr><td><div class="row">${K(k, 1)}${n}</div></td><td>${sw(on)}</td><td>${w}</td></tr>`).join('')}</table>
    <div class="q-hint">经理自己的申请只有店主批。谁有“付款”权限在“员工 → 角色权限”里设（店主默认有，经理默认没有）。</div></div>`
  const lv = [['年假（服务奖励假 SIL）', '是', '5 天', '满 12 个月', '不要'], ['病假', '否', '不限', '马上', '超过 1 天要传'], ['事假', '否', '不限', '马上', '不要'], ['调休', '是', '来自加班', '—', '不要'], ['产假', '按法律', '105 天', '—', '要'], ['陪产假', '按法律', '7 天', '—', '要']]
  const c2 = `<div class="q-card"><h4>${I.cal(15)} 假期 <span class="omuted" style="font-weight:500">菲律宾默认，可以改</span><span class="sp"></span><span class="ob sm">${I.plus(12)}加一种</span></h4>
    <table class="ot q-tb"><tr><th>假期</th><th>带薪</th><th>每年</th><th>有资格</th><th>证明</th></tr>${lv.map(r => `<tr>${r.map(c => `<td>${c}</td>`).join('')}</tr>`).join('')}</table>
    <div class="row" style="font-size:13px;flex-wrap:wrap">发放 <span class="oin">每年 1 月 1 日 ${I.chev}</span> 没用完结转 <span class="oin">0 天</span> · 额度不够 <span class="oin">能交，标红 ${I.chev}</span></div>
    <div class="row" style="font-size:13px;flex-wrap:wrap">至少提前 <span class="oin">3 天</span>（病假不限）· 不准请假的日子 <span class="q-daychips"><span>12-24</span><span>12-25</span><span>12-31</span><span>01-01</span><span style="color:var(--o-muted)">+ 加</span></span></div>
    <div class="q-hint">不满足的照样能提交，单子上标出来给批的人看（Q7）。默认值照菲律宾劳动法第 95 条（服务奖励假）、RA 11210（产假）、RA 8187（陪产假）填。</div></div>`
  const rule = (n, cat, t, s) => `<div class="q-rule"><span class="no">${n}</span><b>${cat} · ${t}</b><small>建议：${s}</small></div>`
  const c3 = `<div class="q-card"><h4>${I.lock(15)} 店规 <span class="omuted" style="font-weight:500">12 条 · 12-01 改了第 3 条 · 9/10 人已读</span><span class="sp"></span><span class="ob sm">从模板复制（餐饮）</span><span class="ob sm">${I.plus(12)}加一条</span></h4>
    ${rule(1, '考勤', '排了班不能来，要提前在工作台请假或换班', '没请假不来 → 书面警告')}
    ${rule(3, '考勤', '迟到超过 5 分钟算迟到', '一个月 3 次 → 书面警告；5 次 → 最后警告')}
    ${rule(5, '仪容', '上班戴帽子、穿围裙，不戴戒指手链', '提醒')}
    ${rule(8, '公物', '个人原因弄坏、弄丢店里的东西，按实际损失赔', '罚款单（金额按损失）')}
    ${rule(11, '安全', '打烊前检查燃气阀、电源、门窗', '罚款 ₱200 + 书面警告')}
    <div class="q-hint">员工在工作台“我的 → 店规”随时能看；改了要点“已读”（Mark 还没读第 3 条）。</div></div>`
  const c4 = `<div class="q-card"><h4>💸 罚款和奖励</h4>
    <div class="swr">${sw(1)}<span><b>罚款可以带金额</b> <span class="omuted">平台按国家开关，菲律宾：允许</span></span></div>
    <div class="row" style="font-size:13px">说明期 <span class="oin">5 天</span><span class="omuted">菲律宾默认 5 天，其他国家 3 天；说明期里罚款不生效</span></div>
    <div class="row" style="font-size:13px">钱怎么交（默认） <span class="oseg"><span class="on">交现金到钱箱</span><span>月结单从工资扣</span><span>只记录</span></span><span class="omuted">开单时可以改</span></div>
    <div class="row" style="font-size:13px">${I.lock(13)} 经理开的罚款和奖金要店主确认 <span class="omuted">（固定）</span></div>
    <div class="q-law"><b>开单页和员工页固定显示 · 菲律宾</b>劳动法第 113 条：除法律允许的项目外不能从工资里扣钱，罚款一般不能直接扣工资。弄坏、弄丢东西要赔的，要先让员工说明、按实际损失，每周扣的不超过当周工资的 20%。系统只做记录，请按当地规定处理。</div>
    <div class="row" style="font-size:13px;flex-wrap:wrap">建议奖励：${cbx(1)} 顾客点名表扬 ${cbx(1)} 清单准时率 100% ${cbx(1)} 全勤</div>
    <div class="swr">${sw(0)}<span><b>光荣榜</b> <span class="omuted">员工自己同意才上，不显示金额</span></span></div></div>`
  const inner = `${reqHead()}${tabs('设置')}<div style="display:flex;gap:12px;flex:1;min-height:0">${rail}<div class="q-set" style="grid-template-rows:auto auto">${c1}${c2}${c3}${c4}</div></div>`
  return board('10 · “设置”：种类和审批、假期、店规、罚款（Q2、Q3、Q6、Q7、Q16）',
    '一页看全。九种申请可以停用；借钱、离职只有店主批，报销和采购超过金额线店主再批。假期按店铺国家给默认值（这里是菲律宾）。店规一条一个编号，写“建议怎么处理”，奖惩页的建议就从这里来。罚款的说明期和当地规定提示也在这里。',
    pc('申请审批', inner, 'width:1700px;height:940px'))
}

// ===================== 11 和其他页面的联动 =====================
S[11] = () => {
  const L = (a, b, cls = '') => `<div class="q-ln ${cls}"><span>${a}</span><b>${b}</b></div>`
  const recon = `<div class="q-mini"><h4>${I.doc(15)} 财务 → 对账 · 钱箱（今天到 16:30）<span class="sp"></span><span class="tagw">第三批</span></h4>
    ${L('现金收款', '₱9,050')}${L('骑手交回现金', '+₱1,200')}${L('现金退款', '−₱120')}
    ${L('付给员工（钱箱现金）<small style="display:block;font-weight:500;color:#6b5a4e;font-size:11.5px">CG-0007 阿成采购预支 1,500 · BX-0020 Ana 230 · BX-0019 阿成 1,250</small>', '−₱2,980', 'new')}
    ${L('员工交回（钱箱现金）<small style="display:block;font-weight:500;color:#6b5a4e;font-size:11.5px">小林还钱 850（含罚款 200）</small>', '+₱850', 'new')}
    ${L('付给供应商（钱箱现金）', '₱0', 'new')}
    ${L('钱箱应有', '₱8,000', 'tot')}
    <div class="q-hint">9,050 + 1,200 − 120 − 2,980 + 850 = 8,000。其他项（储值、小费……）今天是 0，图里省略。转账和店主自己付不进钱箱，在对账页另一块“员工往来”里列。</div></div>`
  const count = `<div class="q-mini"><h4>${I.clock(15)} 交班点钞 · 早班 10:00–16:00<span class="sp"></span><span class="tagw">第三批</span></h4>
    ${L('现金收款', '₱8,120')}${L('骑手交回现金', '+₱1,200')}${L('现金退款', '−₱120')}
    ${L('付给员工<small style="display:block;font-weight:500;color:#6b5a4e;font-size:11.5px">11:30 阿成 1,500 · 14:10 Ana 230</small>', '−₱1,730', 'new')}
    ${L('员工交回<small style="display:block;font-weight:500;color:#6b5a4e;font-size:11.5px">10:15 小林 850</small>', '+₱850', 'new')}
    ${L('应有', '₱8,320', 'tot')}${L('实点（老王）', '₱8,320 · 差 0 ✓')}
    <div class="q-hint">按付钱那一刻算班：阿成报销 ₱1,250 是 16:20 付的，算晚班，不算进早班。</div></div>`
  const att = `<div class="q-mini"><h4>${I.check(15)} 员工 → 考勤（有了排班以后）<span class="sp"></span><span class="tagw">第二批</span></h4>
    <table class="ot q-tb"><tr><th>日期</th><th>员工</th><th>排班</th><th>打卡</th><th>标记</th></tr>
      <tr><td>12-07 周一</td><td>小郑</td><td>早班 10:00–16:00</td><td>10:18 – 没打</td><td><span class="otag bad">迟到 18 分</span> <span class="otag warn">补卡待批</span></td></tr>
      <tr><td>12-07 周一</td><td>Rico</td><td>晚班 16:00–22:00</td><td>16:03 – 22:05</td><td><span class="otag ok">正常</span> <span class="omuted">宽限 5 分</span></td></tr>
      <tr><td>12-07 周一</td><td>老王</td><td>全天 10:00–22:00</td><td>09:52 – 21:20</td><td><span class="otag warn">早退 40 分</span></td></tr>
      <tr><td>12-12 周六</td><td>阿梅</td><td>晚班 16:00–22:00</td><td>—</td><td><span class="otag off">请假 · 年假</span> <span class="omuted">不算缺勤</span></td></tr>
      <tr><td>12-12 周六</td><td>Joy</td><td>晚班（顶阿梅）</td><td>—</td><td><span class="omuted">还没到</span></td></tr></table>
    <div class="q-hint">只标出来给店主看，<b>不扣钱</b>。一个月迟到 3 次会在“奖惩”里建议开警告信（第 08 张）。工作汇总多“请假天数（带薪 / 不带薪）”。第一批还没有排班时，考勤只显示请假。</div></div>`
  const y = (h) => 26 + (h - 10) * 34
  const bk = (lane, a, b, t, mv) => `<div class="bk2 ${mv ? 'mv' : ''}" style="top:${y(a)}px;height:${(b - a) * 34 - 2}px">${t}</div>`
  const cal = `<div class="q-mini"><h4>${I.cal(15)} 服务店 · 预约日历（发廊 · 12-10 周四）<span class="sp"></span><span class="tagw">第一批</span></h4>
    <div class="q-cal" style="height:300px">
      <div class="tc">${[10, 12, 14, 16].map(h => `<span style="top:${y(h)}px">${h}:00</span>`).join('')}</div>
      <div class="ln"><div class="hd2">${av('杰', 1)}阿杰</div>${bk(0, 10.5, 11.5, '<b>10:30 剪发 · 王先生</b>')}${bk(0, 13, 14, '<b>13:00 洗吹 · Kim</b>')}</div>
      <div class="ln"><div class="hd2">${av('美', 1)}小美</div>${bk(1, 11, 12, '<b>11:00 剪发 · 何小姐</b>')}<div class="lvz" style="top:${y(13)}px;height:${5 * 34}px">请假 · 事假（下午）</div>${bk(1, 14, 15, '<b>14:00 剪发 · 陈小姐</b>→ 换给 Leo（他空着）', 1)}${bk(1, 16, 17.5, '<b>16:00 烫发 · 林太太</b>→ 换给阿杰', 1)}</div>
      <div class="ln"><div class="hd2">${av('E', 1)}Leo</div>${bk(2, 10, 11, '<b>10:00 剪发 · 张先生</b>')}${bk(2, 12, 13, '<b>12:00 染发 · Joy</b>')}${bk(2, 16.5, 17.5, '<b>16:30 剪发 · 赵先生</b>')}</div>
    </div>
    <div class="q-hint">服务店本来就有服务人员排班。批小美下午的假时，审批页列出这 2 单：换给有空的人，或通知顾客改时间；批了以后她下午不能再被约。</div></div>`
  const strip = `<div class="q-strip">
    <div><b>✅ 每日清单</b><p>“每人一份”的事项不发给请假的人；“大家一份”的照常，由在班的人做。</p></div>
    <div><b>📊 班次报表</b><p>付给员工、员工交回按付钱那一刻归班，和现金退款一样。</p></div>
    <div><b>🗂 员工档案</b><p>员工页点开一个人：入职日期、假期额度、申请、奖惩、往来余额，一页看全。</p></div>
    <div><b>🔒 不碰订单金额</b><p>都不改计价引擎；动钱的只有往来账和钱箱，第三、四批按两本验算文档验算。</p></div></div>`
  return `<div class="board"><h2>11 · 和其他页面的联动</h2><p class="lead">请假批了，考勤、排班、服务预约、每日清单跟着改；从钱箱付给员工、员工交回的现金，进对账和交班点钞，点钞才对得上。下面的数字和第 07 张、设计文档 16.4 节样例一致。</p>
    <div style="display:grid;justify-items:center;gap:14px;padding-top:12px"><div style="display:grid;grid-template-columns:1fr 1fr;gap:14px;width:1560px">${recon}${count}${att}${cal}</div>${strip}</div></div>`
}

// ===================== 12 整体流程和分批 =====================
S[12] = () => {
  const n = (t, s, c = '') => `<span class="n ${c}">${t}<small>${s}</small></span>`
  const ar = '<span class="ar">→</span>'
  const r1 = `<div class="q-flowrow"><h3>${K('lv', 1)} 员工找店里批的事（请假、补卡、换班、加班、借钱、报销、采购、离职、其他）</h3>
    <div class="q-chain">${n('员工提交', '工作台“我的 → 新申请”，或经理在后台替他记')}${ar}${n('经理或店主批', '借钱、离职只有店主；超 ₱1,000 店主再批', 'r')}${ar}${n('批准后自动连带', '请假：排班、考勤、清单、服务预约')}${ar}${n('付款', '钱箱现金 / 转账 / 店主自己付')}${ar}${n('员工点“我收到了”', '3 天没点提醒他，7 天标黄')}${ar}${n('完成', '留档，可以打印', 'g')}</div>
    <div class="q-chain"><span class="omuted" style="margin-right:10px;font-size:13px">另外几条路：</span>${n('驳回', '写原因', 'b')}<span class="ar">·</span>${n('退回补充', '员工改了再交')}<span class="ar">·</span>${n('撤回', '还没批时员工自己撤')}<span class="ar">·</span>${n('撤销', '批了以后取消，连带的改回去；动过钱的加一笔冲回')}</div></div>`
  const r2 = `<div class="q-flowrow"><h3>${K('wn', 1)} 店里发给员工的单（警告信、罚款单、奖励单）</h3>
    <div class="q-chain">${n('开单', '依据哪条店规、事实（考勤自动带出）、照片')}${ar}${n('说明期', '罚款和最后警告：3 天（菲律宾 5 天）', 'r')}${ar}${n('复核', '维持 / 减轻 / 撤销，写一句理由')}${ar}${n('店主确认', '经理开的罚款和奖金')}${ar}${n('生效', '罚款、奖金进往来账', 'g')}${ar}${n('员工签收', '只表示收到；拒签记见证人')}${ar}${n('过期', '提醒 6 个月、书面 12 个月')}</div>
    <div class="q-hint" style="font-size:12.5px">提醒、书面警告、表扬发出就生效，不走说明期和复核。顶上“建议”（迟到 3 次、顾客点名表扬、全勤）只提示，经理点了才开。</div></div>`
  const r3 = `<div class="q-flowrow"><h3>${I.cal(17)} 请假批了以后，连带改哪些地方</h3>
    <div class="q-hub"><div class="c"><b>请假 QJ-0031 批准</b><small>一处批，连带的地方自动改；撤销会改回去。假期额度是天数，不是钱。</small></div>
      <div class="g">
        <div><b>📅 排班 <span class="ptag">第二批</span></b><p>那几天盖“请假”；撞了的班三选一：空出来让同岗位认领 / 指定谁顶 / 以后再排</p></div>
        <div><b>🕘 考勤</b><p>那几天显示请假，不算缺勤；工作汇总多“请假天数”</p></div>
        <div><b>✅ 每日清单</b><p>“每人一份”的不发给他，“大家一份”的照常</p></div>
        <div><b>✂️ 服务预约</b><p>那段时间不能再约；已经约了的单列出来，换人或通知顾客改时间</p></div>
      </div></div></div>`
  const r4 = `<div class="q-flowrow"><h3>💵 钱怎么走（第三、四批）</h3>
    <div class="q-money">
      <div class="bx"><b>单子</b><p>借钱、报销、采购、罚款、奖金</p><p style="color:#6b5a4e">批准或生效以后才记账；审批中、说明期里的不记</p></div><div class="ar">→</div>
      <div class="bx q-lg"><b>员工往来账（余额账本）</b><p>每人每店一个数：负数员工欠店里，正数店里欠员工；报销自动冲借款</p><p style="color:#24507a">新账户和凭证，哈希链、每小时检查、日终关账都是现成的</p></div><div class="ar">→</div>
      <div class="bx q-dw"><b>钱箱（新表记每一笔进出）</b><p>钱箱现金付出、收回进对账和交班点钞，按付钱那一刻归班</p><p style="color:#8a5a00">转账、店主自己付不进钱箱，另列</p></div><div class="ar">→</div>
      <div class="bx"><b>月结单</b><p>每月 1 日生成：从工资扣多少、随工资发多少</p><p style="color:#6b5a4e">系统不发工资；店主线下发完点“已结”</p></div>
    </div></div>`
  const b = (t, s, ok, ck) => `<div class="b"><h6>${t}</h6><p>${s}</p><span class="ck ${ok ? 'no' : 'yes'}">${ck}</span></div>`
  const r5 = `<div class="q-batches">
    ${b('① 申请中心和请假', '申请框架（种类、审批、撤回撤销、评论、推送、编号）、请假和假期额度、补卡、其他；连考勤、服务预约、每日清单；后台“申请审批”、工作台“我的”申请块', 1, '不动钱')}
    ${b('② 排班', '所有店都能用的排班表（服务人员排班并进来）、请假盖上、撞班三选一、空班认领、换班、加班调休、迟到早退缺勤', 1, '不动钱')}
    ${b('③ 借钱、报销、采购', '收据和重复提醒、部分批准、冲借款、三种采购买法、付款收钱、确认收到、往来账、月结单、离职结清；对账和交班点钞', 0, '余额验算 + 金额验算')}
    ${b('④ 奖惩', '店规（模板、已读）、警告信（三级、签收拒签、打印双语）、罚款单（说明期、复核、当地规定）、奖励单、员工档案', 0, '余额验算（罚款、奖金）')}
  </div>`
  return `<div class="board"><h2>12 · 整体怎么串起来、分几批做</h2><p class="lead">两种单子两条路：员工找店里批的，和店里发给员工的。请假连排班和考勤；钱走员工往来账和钱箱。确认后分四批，一批一个 PR；第三、四批动钱，必须按 BALANCE_CHECK 和 PRICING_CHECK 验算。</p>
    <div style="display:grid;justify-items:center;gap:14px;padding-top:12px">${r1}${r2}${r3}${r4}${r5}</div></div>`
}
