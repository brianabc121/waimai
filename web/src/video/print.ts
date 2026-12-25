// The same file is told again by its size and its two ends. In the worker,
// and on the page where the browser cannot start one (an iPhone before iOS
// 16.4): without it no video was taken at all (review d70f746 F22-9).
export async function printOf(f: Blob): Promise<string> {
  const end = 256 << 10
  const bytes = await new Blob([String(f.size), f.slice(0, end), f.slice(Math.max(0, f.size - end))]).arrayBuffer()
  return [...new Uint8Array(await crypto.subtle.digest('SHA-256', bytes))].slice(0, 16).map(b => b.toString(16).padStart(2, '0')).join('')
}
