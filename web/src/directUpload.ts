// Uploading a picture straight to the object store
// (docs/OBJECT_STORAGE_DESIGN.md §9): ask the server for a ticket, PUT the
// file to the ticket's address, tell the server it is there. The server
// answers "proxy" when files do not go to an object store, and the file is
// sent to the server as before. So is a file the store could not be reached
// with: some networks cannot reach the store's domain, and nobody should be
// left unable to upload because of it.
import { ApiError, post, upload } from './api'

interface Ticket { mode: 'direct' | 'proxy'; token?: string; url?: string; headers?: Record<string, string> }

const wait = (ms: number) => new Promise(done => setTimeout(done, ms))

// The server may not have the file's arrival yet, or the answer may be lost
// on the way: saying it again is safe and answers the same.
async function complete(base: string, token: string): Promise<string> {
  for (let i = 0; ; i++) {
    try {
      return (await post<{ url: string }>(`${base}/uploads/${token}/complete`)).url
    } catch (e) {
      const again = e instanceof ApiError && (e.code === 'NETWORK' || e.code === 'UPLOAD_MISSING' || e.status >= 500)
      if (!again || i >= 3) throw e
      await wait(600 * (i + 1))
    }
  }
}

// base is the API prefix of the branch, /merchant/branches/7 or /admin/branches/7.
// Answers the address to save on the product or the store.
export async function uploadImage(base: string, file: Blob): Promise<string> {
  let ticket: Ticket = { mode: 'proxy' }
  try {
    ticket = await post<Ticket>(`${base}/uploads`, { kind: 'image', mime: file.type, size: file.size })
  } catch (e) {
    // a server from before this existed, or a hiccup: the old way still works
    if (!(e instanceof ApiError) || (e.code !== 'NETWORK' && e.status !== 404 && e.status < 500)) throw e
  }
  if (ticket.mode === 'direct' && ticket.url && ticket.token) {
    let sent = false
    try {
      const res = await fetch(ticket.url, { method: 'PUT', headers: ticket.headers ?? {}, body: file })
      sent = res.ok
    } catch { /* the store's domain cannot be reached from here */ }
    if (sent) {
      try {
        return await complete(base, ticket.token)
      } catch (e) {
        // refused for what it is: sending it again another way would not help
        if (e instanceof ApiError && e.code === 'UPLOAD_REJECTED') throw e
      }
    }
  }
  return (await upload<{ url: string }>(`${base}/images`, file)).url
}

// Where the ticket for a file is asked, told from where the file is going.
export function ticketPath(target: string): string {
  const branch = target.match(/^\/merchant\/branches\/\d+/)
  if (branch) return branch[0] + '/uploads'
  // the news desk's pictures: a news editor may not ask the platform's own
  if (target.startsWith('/admin/news/')) return '/admin/news/uploads'
  return '/' + target.split('/')[1] + '/uploads' // /customer, /rider, /admin
}

// sendFile sends any other file (a photo, a picture of a post, a
// promotional video): straight to the object store when the server gives a
// ticket, and then the ticket's token to target instead of the file; through
// the server, as before, when it does not, or when the store cannot be
// reached from here. Answers what target answers.
// headers go with the request to target (what must not be in its address).
export async function sendFile<T = any>(target: string, kind: string, file: Blob, headers: Record<string, string> = {}): Promise<T> {
  let ticket: Ticket = { mode: 'proxy' }
  try {
    ticket = await post<Ticket>(ticketPath(target), { kind, mime: file.type, size: file.size })
  } catch { /* no ticket: the server says what is wrong with the file when it gets it */ }
  if (ticket.mode === 'direct' && ticket.url && ticket.token) {
    let sent = false
    try {
      sent = (await fetch(ticket.url, { method: 'PUT', headers: ticket.headers ?? {}, body: file })).ok
    } catch { /* the store's domain cannot be reached from here */ }
    const to = target + (target.includes('?') ? '&' : '?') + 'upload=' + ticket.token
    for (let i = 0; sent; i++) {
      try {
        return await post<T>(to, undefined, headers)
      } catch (e) {
        if (!(e instanceof ApiError)) throw e
        const again = e.code === 'NETWORK' || e.code === 'UPLOAD_MISSING' || e.status >= 500
        if (again && i < 3) { await wait(600 * (i + 1)); continue }
        // lost on the way or expired: the old way still works. Anything else
        // is about the file or about who sends it, and stands.
        if (again || e.code === 'UPLOAD_EXPIRED' || e.code === 'NOT_FOUND') break
        throw e
      }
    }
  }
  return upload<T>(target, file, headers)
}
