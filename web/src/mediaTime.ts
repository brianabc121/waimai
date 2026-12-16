// knownSecs: how long a video is, as the browser tells it; a length it cannot
// tell (Infinity for some streams, NaN) is 0, unknown, and the server decides
// (review 5b80f72 F11a-10).
export const knownSecs = (d: number) => (Number.isFinite(d) && d > 0 ? d : 0)
