// Where a rider's kept door photos are in the phone's storage (laterPhoto.ts):
// "work-photo:12:345" is account 12's photo of delivery 345. They were kept
// by the delivery alone ("work-photo:345"), whoever was signed in (review
// 21f1e0c F03-3). No imports: session.ts reads these at a sign-out without
// loading the workbench.
export const PHOTO_PREFIX = 'work-photo:'

export const photoKey = (user: number, task: number) => `${PHOTO_PREFIX}${user}:${task}`

// photoTasks are the deliveries whose photo this account kept, among the
// storage's keys.
export function photoTasks(keys: string[], user: number): number[] {
  if (!(user > 0)) return []
  const mine = `${PHOTO_PREFIX}${user}:`
  return keys.filter(k => k.startsWith(mine)).map(k => Number(k.slice(mine.length))).filter(n => Number.isInteger(n) && n > 0)
}

// photoKeysToDrop are the keys that go when this account signs out: its own
// photos (sent first when there is signal), and those kept before photos
// had an owner, which are nobody's to send. Another account's stay for that
// rider's next sign-in.
export function photoKeysToDrop(keys: string[], user: number): string[] {
  const mine = `${PHOTO_PREFIX}${user}:`
  return keys.filter(k => k.startsWith(PHOTO_PREFIX) && ((user > 0 && k.startsWith(mine)) || !k.slice(PHOTO_PREFIX.length).includes(':')))
}
