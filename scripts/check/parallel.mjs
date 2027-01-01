// The whole money check, with the tests of internal/app in several groups at once (run.sh; docs/PRICING_CHECK.md §1).
//
// What is run is what the Makefile says (make -n), so a line added there is run here too. Only the line that runs the
// whole of internal/app is taken apart: each group has a database of its own, a copy of one already migrated, and the
// files of tests given to it, in the order Go has them. The tests of zz_*_test.go look at every order made before them,
// so every group ends with all of them: no order is left unchecked. They also want one of every kind of change to an
// order, so every group has the tests of EVERY too. At the end every test must be among the results.
import { spawn, execFileSync } from 'node:child_process'
import { availableParallelism } from 'node:os'
import fs from 'node:fs'

const what = process.argv[2], OUT = process.env.OUT || '/out', base = process.env.TEST_DATABASE_URL
const t0 = Date.now(), failed = []
// zz_ledger_test.go wants rows of every kind (placed, addon, void, refund, adjust, table, close) among the orders before
// it. Which files a group gets changes with every new file of tests, so the few tests that make the rare kinds run in
// every group, not only in the one that has their file. When it says that a kind has no rows, add a test that makes one.
const EVERY = ['TestDineCheckoutDiscount', 'TestPricingCheckChain']
const say = (s) => console.log(s)
const secs = (from) => Math.round((Date.now() - from) / 1000)
const read = (p) => fs.readFileSync(p, 'utf8')
const dbURL = (name) => { const u = new URL(base); u.pathname = '/' + name; return u.href }
const run1 = new URL(base).pathname.slice(1)
const psql = (...sql) => execFileSync('psql', ['-q', '-v', 'ON_ERROR_STOP=1', dbURL('postgres'), ...sql.flatMap((s) => ['-c', s])], { stdio: ['ignore', 'ignore', 'inherit'] })

// a command with its output in a file; says how it ended
function run(cmd, args, log, opt = {}) {
  return new Promise((done) => {
    const f = fs.openSync(log, 'w')
    const p = spawn(cmd, args, { stdio: ['ignore', f, f], cwd: opt.cwd, env: { ...process.env, ...opt.env } })
    const end = (code) => { fs.closeSync(f); done(code) }
    p.on('error', (e) => { fs.writeSync(f, String(e)); end(1) })
    p.on('close', (code) => end(code ?? 1))
  })
}
const logs = []
// The log of it all, however it ends: stopped half way, by a line of the Makefile that changed or by psql, it says why, and
// run.sh does not show what an earlier run left (review 1184f67 B33-5).
let why = ''
process.on('uncaughtException', (e) => { why = String(e?.stack || e); process.exit(1) })
process.on('exit', () => {
  const parts = logs.filter((l) => fs.existsSync(l)).map((l) => `\n===== ${l.split('/').pop()}\n${read(l)}`).join('')
  fs.writeFileSync(`${OUT}/last.log`, parts + (why && `\nnot ok 中途停了：${why}\n`))
  if (why) say(`中途停了：${why}`)
})
async function step(name, cmd, args, opt) {
  const log = `${OUT}/part-${name}.log`, from = Date.now()
  logs.push(log)
  const code = await run(cmd, args, log, opt)
  say(`${code === 0 ? 'ok  ' : 'FAIL'}  ${name}  ${secs(from)} 秒`)
  if (code !== 0) failed.push(`${name}（${log.split('/').pop()}）`)
  return code
}

const lines = execFileSync('make', ['-n', '-f', 'Makefile.check', `${what}-check`], { encoding: 'utf8' }).split('\n').filter((l) => /\S/.test(l) && !l.startsWith('make'))
const isApp = (l) => /^go test .*\.\/internal\/app\/\s*$/.test(l) && !l.includes('-run')
if (lines.filter(isApp).length !== 1) { why = `Makefile 里“整包跑 internal/app”的那一行变了，拆不了组。先用 check serial，再改 scripts/check/parallel.mjs。\n${lines.join('\n')}`; process.exit(1) }
const onDB = lines.filter((l) => l.includes('./internal/httpapi/'))
const free = lines.filter((l) => !isApp(l) && !onDB.includes(l))

// the limit of this container, with its database in it, and never more than is free
const freeGB = Number(/MemAvailable:\s+(\d+)/.exec(read('/proc/meminfo'))[1]) / 1048576
const limit = (() => { try { return Number(read('/sys/fs/cgroup/memory.max')) / 1073741824 } catch { return 0 } })()
const memGB = Math.min(freeGB, limit || freeGB)
// 200 connections in run.sh, some 25 a group; a group and its database take some 1.1 GB at the end,
// and building the tests of httpapi beside them 1.6 (2026-12-29: 4 groups were too many for 5 GB)
const groups = Number(process.env.GROUPS_N) || Math.max(1, Math.min(6, Math.floor(availableParallelism() / 2), Math.floor((memGB - 1.6) / 1.1)))
say(`${availableParallelism()} 个线程，能用的内存 ${memGB.toFixed(1)} GB：app 包分 ${groups} 组同时跑`)

const others = []
const bin = '/tmp/app.test', cwd = 'internal/app'
const finish = async () => {
  await Promise.all(others)
  if (failed.length) { say(`\n没过的：\n  ${failed.join('\n  ')}`); process.exit(1) }
  process.exit(0)
}
// alone: it takes the most memory of all, some 4 GB when nothing is in the cache
if (await step('build', 'go', ['test', '-c', '-o', bin, './internal/app/'])) await finish()
others.push(...free.map((l, i) => step(`other-${i + 1}`, 'sh', ['-c', l])), step('vet', 'go', ['vet', './internal/app/', './internal/httpapi/']))
const tpl = `${run1}_tpl`
psql(`CREATE DATABASE ${tpl}`)
if (await step('migrate', bin, ['-test.run', '^$'], { cwd, env: { TEST_DATABASE_URL: dbURL(tpl) } })) await finish()

execFileSync('psql', ['-q', '-v', 'ON_ERROR_STOP=1', dbURL(tpl), '-f', 'scripts/check/ids.sql'], { stdio: 'inherit' })

const names = execFileSync(bin, ['-test.list', '.'], { cwd, encoding: 'utf8', env: { ...process.env, TEST_DATABASE_URL: '' }, maxBuffer: 1e8 }).split('\n').filter((l) => /^(Test|Example|Fuzz)\w*$/.test(l))
const fileOf = {}
for (const f of fs.readdirSync(cwd).filter((f) => f.endsWith('_test.go')))
  for (const m of read(`${cwd}/${f}`).matchAll(/^func ((?:Test|Example|Fuzz)\w*)\(/gm)) fileOf[m[1]] = f
const last = names.filter((n) => fileOf[n]?.startsWith('zz_'))
const gone = EVERY.filter((n) => !names.includes(n) || last.includes(n))
if (gone.length) { failed.push(`每组都要跑的测试没有了：${gone.join('、')}，改 scripts/check/parallel.mjs 的 EVERY`); await finish() }
const times = (n) => (last.includes(n) || EVERY.includes(n) ? groups : 1)
const files = {}
for (const n of names) if (!last.includes(n)) (files[fileOf[n] || '?'] ??= []).push(n)
// seconds a file takes, as measured once (.check/weights.json), kept in the repository so that the groups stay the same
let weights = {}
try { weights = JSON.parse(read('scripts/check/weights.json')) } catch { /* by number of tests */ }
const weight = (f) => weights[f] ?? files[f].length * 0.3
// the tests of httpapi read what this file leaves: the row of a check of the whole ledger (wallet_check_runs)
const before = 'worker_test.go'
if (onDB.length && !files[before]) { failed.push(`没有 ${before} 了：httpapi 的余额测试要接在跑过全账本检查的那组后面，改 scripts/check/parallel.mjs`); await finish() }
const group = Array.from({ length: groups }, () => ({ w: 0, files: [], names: [] }))
for (const f of Object.keys(files).sort((a, b) => weight(b) - weight(a) || (a < b ? -1 : 1))) {
  const g = group.reduce((a, b) => (b.w < a.w ? b : a))
  g.w += weight(f) + (f === before ? 20 : 0); g.files.push(f); g.names.push(...files[f])
}

const seen = {}, took = {}, broken = new Set()
async function tests(name, own, db, count = true) {
  const list = count ? [...new Set([...own, ...EVERY, ...last])] : own
  psql(`CREATE DATABASE ${db} TEMPLATE ${tpl} STRATEGY FILE_COPY`)
  const log = `${OUT}/part-${name}.log`, from = Date.now()
  logs.push(log)
  const code = await run(bin, ['-test.v', '-test.count=1', '-test.timeout=120m', '-test.run', `^(${list.join('|')})$`], log, { cwd, env: { TEST_DATABASE_URL: dbURL(db) } })
  const n = { PASS: 0, FAIL: 0, SKIP: 0 }, bad = []
  for (const m of read(log).matchAll(/^--- (PASS|FAIL|SKIP): (\w+) \(([\d.]+)s\)/gm)) {
    n[m[1]]++
    if (m[1] === 'FAIL') bad.push(m[2])
    if (!count) continue
    seen[m[2]] = (seen[m[2]] || 0) + 1
    if (own.includes(m[2])) took[fileOf[m[2]]] = (took[fileOf[m[2]]] || 0) + Number(m[3])
  }
  say(`${code === 0 ? 'ok  ' : 'FAIL'}  ${name}  ${secs(from)} 秒  过 ${n.PASS}，没过 ${n.FAIL}，跳过 ${n.SKIP}`)
  if (count) {
    for (const b of bad) { broken.add(b); failed.push(`${name}: ${b}`) }
    if (code !== 0 && !bad.length) failed.push(`${name} 中途断了（part-${name}.log）`)
  }
  return bad
}
await Promise.all(group.map(async (g, i) => {
  await tests(`app-${i + 1}`, g.names, `${run1}_${i + 1}`)
  if (g.files.includes(before)) for (const [k, l] of onDB.entries()) await step(`httpapi-${k + 1}`, 'sh', ['-c', l], { env: { TEST_DATABASE_URL: dbURL(`${run1}_${i + 1}`) } })
}))
fs.writeFileSync(`${OUT}/weights.json`, JSON.stringify(Object.fromEntries(Object.entries(took).map(([f, s]) => [f, Math.round(s * 10) / 10]).sort()), null, 1) + '\n')

const missing = names.filter((n) => (seen[n] || 0) !== times(n))
if (missing.length) failed.push(`有 ${missing.length} 个测试没有跑到：${missing.slice(0, 20).join('、')}`)
else say(`清点：${names.length} 个测试都跑到了，其中 ${last.length} 个总核对和 ${EVERY.length} 个凑齐流水种类的每组各跑一遍`)
// TestBooksTogetherAsAlone skips its last question, whether something broken showed every rule, over fewer than 500
// orders, and a group has fewer. The rules that the groups saw are put together here and asked the same.
const src = 'wallet_orders_check_test.go'
const wanted = /range \[\]string\{([^}]*)\} \{\s*if rules\[r\] == 0 \{\s*t\.Errorf\("nothing broken shows rule/.exec(read(`${cwd}/${src}`))?.[1].match(/\w+/g)
if (!wanted) failed.push(`${src} 里“每条规则都要露面”的那张表找不到了，改 scripts/check/parallel.mjs`)
else {
  const shown = new Set(group.flatMap((_, i) => [...read(`${OUT}/part-app-${i + 1}.log`).matchAll(/with a problem: map\[([^\]]*)\]/g)].flatMap((m) => m[1].split(' ').map((x) => x.split(':')[0]))))
  const not = wanted.filter((r) => !shown.has(r))
  if (not.length) failed.push(`TestBooksTogetherAsAlone：各组合起来，弄坏的单里没有露面的规则：${not.join('、')}`)
  else say(`TestBooksTogetherAsAlone 在每组都因为单少跳过最后一问，合起来核对：${wanted.length} 条规则都露面了`)
}
// only to tell where to look: a test that passes here still counts as not passed
const again = [...broken].filter((n) => !last.includes(n))
if (again.length && again.length <= 30) {
  const still = await tests('again', again, `${run1}_again`, false)
  const alone = again.filter((n) => !still.includes(n))
  if (alone.length) say(`单独重跑能过的（可能是同时跑太挤，或者靠别的测试先建的数据）：${alone.join('、')}`)
}
say(`一共 ${secs(t0)} 秒`)
await finish()
