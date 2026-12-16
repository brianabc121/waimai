// What an answer's status means for something waiting to be sent or read
// again (review 5b80f72 F09a-7, F09b-14).

// refusedStatus: the server said no to this one request (a 4xx about the
// request itself): what waited is dropped. Signed out (401), too slow (408)
// and too many at once (429) are not about it: it waits and goes again.
export const refusedStatus = (status: number) => status >= 400 && status < 500 && status !== 401 && status !== 408 && status !== 429

// tryAgainStatus: no answer at all (0), too slow, too many at once, or the
// server's own trouble (5xx): read again next time.
export const tryAgainStatus = (status: number) => status === 0 || status === 408 || status === 429 || status >= 500

// goneStatus: the server says what was asked for is not there (404, or a
// code that ends in NOT_FOUND / UNKNOWN). Anything else, a dropped line
// included, is trouble reading it: the page offers to try again rather than
// saying it does not exist (review 5b80f72 F11a-23).
export const goneStatus = (status: number, code = '') => status === 404 || /(_NOT_FOUND|_UNKNOWN)$/.test(code) || code === 'NOT_FOUND'
