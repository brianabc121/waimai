// fileName is a file's name as sent: 120 characters, cut between characters
// and never in the middle of one (an emoji's halves make encodeURIComponent
// throw, review 5b80f72 F09a-19). A name cut keeps its ending (".pdf"): the
// file is kept and handed back under this name, and without the ending the
// phone does not know what opens it (review 21f1e0c F12-18).
const MAX = 120
export function fileName(n: string): string {
  const cs = [...n]
  if (cs.length <= MAX) return n
  // the ending: a dot and up to ten letters or digits, not the whole name
  const ext = /^.+(\.[A-Za-z0-9]{1,10})$/s.exec(n)?.[1] ?? ''
  return cs.slice(0, MAX - ext.length).join('') + ext
}
