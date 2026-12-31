// The files of a part of a page (src/lazyPart.ts) are brought into the
// browser's cache before the part is opened. Chrome before version 159, for
// one, keeps a script that failed to come down as failed for as long as the
// page is open: import() of it again asks nobody and fails at once, so on a
// bad connection a dialog said 正在重试 and never came. And Vite takes a
// stylesheet that failed as there the next time: the dialog came without its
// looks. A download by fetch() can be tried again, and import() then finds
// the files in the cache.
//
// What the built import() of a file calls is Vite's __vitePreload, with the
// files it needs. While lazyPart.ts asks for a part it first hands them to
// that one (window.__bringPart); every other import() is as Vite has it.
const HELPER = '\0vite/preload-helper.js', OWN = 'export const __vitePreload = '

export function partFiles() {
  return {
    name: 'part-files',
    apply: 'build',
    transform(code, id) {
      if (id !== HELPER) return
      if (!code.includes(OWN) || !code.includes('const assetsURL = ')) this.error(`${HELPER} of this version of Vite is another: see scripts/parts.mjs`)
      return {
        code: code.replace(OWN, 'const ofVite = ') + `
export const __vitePreload = (load, deps, from) => {
  const bring = window.__bringPart
  if (!bring) return ofVite(load, deps, from)
  // a part that needs no other file has no list: its own name is in load
  const own = /import\\(["'\`]\\.\\/([\\w.-]+\\.js)["'\`]\\)/.exec(String(load))
  const files = (deps || []).map(d => assetsURL(d, from))
  if (own) files.push(assetsURL('assets/' + own[1], from))
  return bring(files).then(() => ofVite(load, deps, from))
}`,
        map: null,
      }
    },
  }
}
