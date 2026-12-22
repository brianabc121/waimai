// closeNotes puts away the push notifications of a conversation that was
// read on another device or page (docs/READ_RECEIPT_DESIGN.md §9, §12.5),
// by the tag each push carries (internal/app/chat_alerts.go). Only while one
// of our pages is open: a web page cannot do it in the background.
export function closeNotes(tag: string) {
  if (!tag || !('serviceWorker' in navigator)) return
  navigator.serviceWorker.getRegistration().then(r => r?.getNotifications({ tag })).then(ns => ns?.forEach(n => n.close())).catch(() => null)
}

// readHint is "read" of this side's own, heard on the page's event stream:
// { r: read up to, s: true, g: the notifications' tag }.
export interface ReadHint { u?: string; p?: string; r?: number; s?: boolean; g?: string }
