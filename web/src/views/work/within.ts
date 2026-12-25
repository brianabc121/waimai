// within waits for something at most ms: true when it was done by then.
// What it waits for goes on by itself; its failure is not thrown.
export function within(ms: number, what: Promise<unknown>): Promise<boolean> {
  return new Promise(done => {
    const timer = setTimeout(() => done(false), ms)
    what.then(() => true, () => true).then(ok => { clearTimeout(timer); done(ok) })
  })
}
