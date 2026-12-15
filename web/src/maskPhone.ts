// A number shown to the head office: the last four digits only, whatever its
// length (review 5b80f72 F06-14: 7 or 8 digits were shown whole).
export function maskPhone(p: string): string {
  const d = p.replace(/\s+/g, '')
  return d.length > 4 ? `••• ${d.slice(-4)}` : '•••'
}
