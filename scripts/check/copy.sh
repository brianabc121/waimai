# A copy of the code to work on, with the line ends the repository has; for the scripts beside it, which read it in.
# COPY: only these folders of it (./web ./internal/help). Not in it: the pictures of docs/ (300 MB, no program reads
# them; PICTURES=1 takes them too), what is built or installed on the computer, and the keys.
mkdir -p "$OUT"; [ -f "$OUT/.gitignore" ] || echo '*' > "$OUT/.gitignore"
# several runs at once: what each says is in a folder of its own, .check/<run>, for three days. ALL is .check itself.
ALL=$OUT; LOGS=.check
if [ -n "$CLAUDE_RUN_ID" ]; then
  find "$ALL" -mindepth 1 -maxdepth 1 -type d -name '20[0-9][0-9]*-*' -mtime +2 -exec rm -rf {} + 2>/dev/null
  run=${CLAUDE_RUN_ID#claude-run*-}; OUT=$ALL/$run; LOGS=.check/$run; mkdir -p "$OUT"
fi
mkdir -p "$WORK"; find "$WORK" -mindepth 1 -maxdepth 1 -exec rm -rf {} +  # not itself: it may be a mount
# read many files at once: over the mount of a Windows folder one after another takes ten times as long, and longer still
# when several runs start together
REPO="$REPO" WORK="$WORK" COPY="$COPY" PICTURES="$PICTURES" UV_THREADPOOL_SIZE=32 node -e '
const fs = require("fs").promises, path = require("path")
const { REPO, WORK, COPY, PICTURES } = process.env, files = []
const skip = new Set([".git", ".check", ".claude-run", ".env", "web/dist", "Claude outputs", "mobile"])
const walk = async (d) => {
  await fs.mkdir(path.join(WORK, d), { recursive: true })
  await Promise.all((await fs.readdir(path.join(REPO, d), { withFileTypes: true })).map(async (e) => {
    const p = path.posix.join(d, e.name)
    if (e.name === "node_modules" || skip.has(p) || (!PICTURES && /^docs\/.*\.(png|jpe?g|webp|gif)$/i.test(p))) return
    if (e.isDirectory()) await walk(p)
    else if (e.isSymbolicLink()) await fs.symlink(await fs.readlink(path.join(REPO, p)), path.join(WORK, p))
    else if (e.isFile()) files.push(p)
  }))
}
const copy = async () => {
  for (let p; (p = files.pop());) {
    const from = path.join(REPO, p), to = path.join(WORK, p), st = await fs.stat(from)
    // text is what has no zero byte at its start, as git sees it
    if (st.size < 2e7) {
      const b = await fs.readFile(from), text = b.includes("\r\n") && !b.subarray(0, 8000).includes(0)
      await fs.writeFile(to, text ? Buffer.from(b.toString("latin1").replaceAll("\r\n", "\n"), "latin1") : b, { mode: st.mode })
    } else await fs.copyFile(from, to)
    await fs.utimes(to, st.atime, st.mtime)
  }
}
Promise.all((COPY || ".").split(" ").filter(Boolean).map((d) => walk(path.posix.normalize(d)))).then(() => Promise.all(Array.from({ length: 32 }, copy)))
  .catch((e) => { console.error("代码没拷完：" + e.message); process.exit(1) })
' || exit 1
cd "$WORK" || exit 1
