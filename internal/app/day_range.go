package app

// The money pages (bills, reconciliation, the ledgers) are of the store's own
// days: a time belongs to the day it was by the store's clock. That day has to
// be worked out for every row, so an index on the time is of no use to it, and
// every opening of a page went over everything the store ever took
// (docs/PERFORMANCE_DESIGN.md P10). onDays asks for the rows around the days
// first, which an index finds, and then says exactly as before which of them
// are of the days: the answer is the same to the last one, whatever the time
// zone and whether its clocks changed that night.

// onDays: the time col was on one of the days from..to by the clock of tz.
// All four are SQL.
func onDays(col, tz, from, to string) string {
	return `(` + nearDays(col, from, to) + `
		AND ` + byClock(col, tz, from, to) + `)`
}

// byClock is the answer onDays gives, with no index of use to it.
func byClock(col, tz, from, to string) string {
	return `(` + col + ` AT TIME ZONE ` + tz + `)::date BETWEEN ` + from + `::date AND ` + to + `::date`
}

// nearDays holds for every time onDays holds for in any time zone, and for
// those of a day or so around them. It is not an answer by itself.
func nearDays(col, from, to string) string {
	return col + ` >= ((` + from + `::date - 1)::timestamp AT TIME ZONE 'UTC') AND ` +
		col + ` < ((` + to + `::date + 2)::timestamp AT TIME ZONE 'UTC')`
}
