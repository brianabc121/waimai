// fileName is a file's name as sent: 120 characters, cut between characters
// and never in the middle of one (an emoji's halves make encodeURIComponent
// throw, review 5b80f72 F09a-19).
export const fileName = (n: string) => [...n].slice(0, 120).join('')
