// The size box of a home's form (views/homes/HomeEdit.vue): typed in the
// unit of the country the home is in, kept in square metres. Picking a place
// in a country of the other unit writes what the box says in that unit
// (review 1184f67 F26a-2: 50 m² went out as 50 ft², 4.6 m²). Nothing is
// imported here, so that the tests run it as it is.

export const SQFT = 10.7639

export function sizeBox() {
  // what the box said when it was last written, in square metres, and in
  // which unit it was written
  let sqm = 0, was = '', feet = false
  const metres = (v: string | number, ft: boolean) => ft ? Math.round(Number(v) / SQFT * 10) / 10 : Number(v)
  return {
    // a size read: what to write in the box
    read(m: number): string {
      sqm = m; feet = false
      return was = m ? String(m) : ''
    },
    // the country's unit is known, or changed: what the box is to say now
    unit(v: string | number, ft: boolean): string | number {
      if (ft === feet) return v
      // typed since: what it says is in the unit the box had
      if (String(v) !== was) sqm = metres(v, feet)
      feet = ft
      if (!(sqm > 0)) return v
      return was = String(ft ? Math.round(sqm * SQFT) : sqm)
    },
    // one read and not typed again goes back as it was
    out: (v: string | number): number => sqm && String(v) === was ? sqm : metres(v, feet),
  }
}
