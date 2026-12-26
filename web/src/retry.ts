// Two small helpers for requests whose answer may be late or lost
// (docs/CODE_REVIEW_FIX_PLAN.md H08, H09, M14).

export function randomKey(): string {
  return globalThis.crypto?.randomUUID ? globalThis.crypto.randomUUID() : String(Date.now()) + Math.random().toString(16).slice(2)
}

interface Keep { getItem(k: string): string | null; setItem(k: string, v: string): void; removeItem(k: string): void }

// stableKey gives one Idempotency-Key per content: pressing the button again,
// or asking again after a lost answer, sends the same key for as long as
// what is being sent stays the same, so the server finds the first try. The
// key changes when the content does, and after done(). With keep (a
// sessionStorage) it also survives a reload of the page.
export function stableKey(keep?: Keep, name = 'idem-key') {
  let print = '', key = ''
  if (keep) {
    try {
      const saved = JSON.parse(keep.getItem(name) ?? 'null') as { print: string; key: string } | null
      if (saved && typeof saved.print === 'string' && typeof saved.key === 'string') ({ print, key } = saved)
    } catch { /* an unreadable value is no key */ }
  }
  return {
    for(content: unknown): string {
      const p = JSON.stringify(content)
      if (!key || p !== print) {
        print = p; key = randomKey()
        try { keep?.setItem(name, JSON.stringify({ print, key })) } catch { /* private mode: the key lives as long as the page */ }
      }
      return key
    },
    done() {
      print = ''; key = ''
      try { keep?.removeItem(name) } catch { /* nothing kept */ }
    },
  }
}

// sameAgain is for a request whose content the page works out from what it
// shows, and what it shows moves with what the request did. When the answer
// was lost the first try may have gone through: the page read again then has
// other rows, and what it would send is another request, with another key
// (review d70f746 F14-1: the money a rider handed in was taken, and the next
// tap said nothing was). So until the server answers, the next try sends what
// was sent, word for word.
export function sameAgain<T>() {
  let lost: { body: T; key: string } | null = null
  return {
    take: (body: T) => lost ?? { body, key: randomKey() },
    // after a failure: true while the next try is the same again
    failed(e: unknown, sent: { body: T; key: string }): boolean { lost = refused(e) ? null : sent; return !!lost },
    done() { lost = null },
  }
}

// refused says the server answered the request and turned it down (a 4xx):
// nothing was recorded, so its key is spent and the next try is a new
// request. A lost answer (no status) or a 5xx may have been recorded all the
// same: the key stays, and asking again finds the first try instead of
// being taken for a new request (review 21f1e0c F14-2: a rider's hand-in
// sent again with a new key was answered "nothing held, the money was not
// taken" although the first try had taken it).
export function refused(e: unknown): boolean {
  const status = (e as { status?: unknown } | null)?.status
  // 408: something on the way gave up waiting, and the server may have gone on
  return typeof status === 'number' && status >= 400 && status < 500 && status !== 408
}

// latest tells a late answer from the current one: take a ticket before the
// request, and use the answer only when the ticket still holds.
//   const mine = turn.next(); const r = await get(...); if (!mine()) return
export function latest() {
  let seq = 0
  return { next(): () => boolean { const n = ++seq; return () => n === seq } }
}

// openTurns is latest for a page where the person opens things and the page
// also reads the open one again by itself: the person's open (or close)
// drops every answer still on its way, their own earlier ones and the
// page's; a quiet read drops only earlier quiet reads, never the person's
// open. With one latest() for both, a quiet read that started after the
// person opened something else threw that open away (review R11 F03-9).
export function openTurns() {
  let opens = 0
  const person = latest(), quiet = latest()
  return {
    open(): () => boolean { opens++; return person.next() },
    close(): void { opens++; person.next() },
    refresh(): () => boolean { const at = opens, mine = quiet.next(); return () => mine() && at === opens },
  }
}

// oneList is for a list whose every change is answered with the whole of it
// as it then is. Changes and reads go to the server one after another, in the
// order they were asked for, and an answer is kept only when no change was
// asked for since: with two on their way at once, the answer of the first,
// coming last, brought back what the second had taken out.
export function oneList() {
  let line: Promise<unknown> = Promise.resolve(), changes = 0
  function go<T>(ask: () => Promise<T>, keep: (list: T) => void): Promise<void> {
    const at = changes
    const mine = line.then(ask)
    line = mine.catch(() => { /* the one asking hears of it */ })
    return mine.then(list => { if (at === changes) keep(list) })
  }
  return {
    read: go,
    change<T>(ask: () => Promise<T>, keep: (list: T) => void): Promise<void> { changes++; return go(ask, keep) },
  }
}

// parts runs several reads on their own: one that fails does not hold back
// what the others brought. The caller shows what arrived and reports what
// did not (docs/CODE_REVIEW_FIX_PLAN.md M12).
export async function parts<T extends Record<string, () => Promise<unknown>>>(loaders: T):
  Promise<{ values: { [K in keyof T]?: Awaited<ReturnType<T[K]>> }; errors: { [K in keyof T]?: Error } }> {
  const names = Object.keys(loaders) as (keyof T)[]
  const done = await Promise.allSettled(names.map(n => loaders[n]()))
  const values: Record<string, unknown> = {}, errors: Record<string, Error> = {}
  done.forEach((r, i) => {
    const n = names[i] as string
    if (r.status === 'fulfilled') values[n] = r.value
    else errors[n] = r.reason instanceof Error ? r.reason : new Error(String(r.reason))
  })
  return { values, errors } as never
}

// screenState says what a live screen should tell its reader: 'never' when
// nothing was ever read (an empty screen is NOT "no orders"), 'stale' when
// the last good read is older than limit, 'failing' when the latest read
// failed but the data is still recent, 'ok' otherwise.
export function screenState(lastOK: number | null, failed: boolean, now: number, limit: number): 'ok' | 'failing' | 'stale' | 'never' {
  if (lastOK === null) return failed ? 'never' : 'ok' // the first read is still on its way
  if (now - lastOK > limit) return 'stale'
  return failed ? 'failing' : 'ok'
}

// signOut sends the sign-out and says whether the person is really out: yes
// when the server confirmed it, or said the session was already gone (401);
// no when the request was lost or the server failed, because then the
// session still works and the device must not pretend otherwise (M15).
export async function signOut(send: () => Promise<unknown>): Promise<boolean> {
  try { await send(); return true } catch (e) {
    return (e as { status?: number })?.status === 401
  }
}
