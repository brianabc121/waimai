//go:build race

package addrtext

// raceOn: the tests run under -race, where the address rules' whole test
// sets take minutes; ci.yml runs them once more without it.
const raceOn = true
