// What the shared files load later, told to them by the entry (main.ts). The
// shared files are built into one, assets/core.js, which must not name any
// other built file: it would change, for everyone, each time that one does
// (scripts/core.mjs; the build stops when a file in it has an import() of its
// own). So such a file asks here, and main.ts, which changes with every
// update anyway, knows where things are.
export const lazy = {} as {
  /** the Zawgyi detector, about 90 KB (zawgyi.ts); asked again after it failed (bring.ts) */
  myanmar: () => Promise<unknown>
  /** what a rider's phone still keeps, before signing out (session.ts) */
  leave: () => Promise<typeof import('./views/work/leave')>
}
