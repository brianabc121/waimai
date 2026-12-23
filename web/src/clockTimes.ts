// readTimes reads a checklist's clock times ("10:00, 14:00, 18:00"): the
// times read, as HH:MM, and the pieces that are not a time, which are shown
// and stop the saving instead of being dropped (review 5b80f72 F09b-8).
export function readTimes(text: string): { times: string[]; bad: string[] } {
  const times: string[] = [], bad: string[] = []
  // full-width digits, colons and commas of a Chinese keyboard read as the
  // plain ones ("１０：００，14：00", review 21f1e0c F12-11)
  for (const s of text.normalize('NFKC').split(/[,，、\s]+/).map(x => x.trim()).filter(Boolean)) {
    const m = /^(\d{1,2}):(\d{2})$/.exec(s)
    if (m && Number(m[1]) < 24 && Number(m[2]) < 60) times.push(s.padStart(5, '0'))
    else bad.push(s)
  }
  return { times, bad }
}
