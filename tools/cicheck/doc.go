// Package cicheck holds the machine check of docs/CI_GUIDE.md: its tests read
// .github/workflows/ci.yml, e2e/ci.txt and tools/goshard/shard.sh and fail
// when a rule of the guide's section 3 (CI1–CI10) is broken.
//
//	make ci-check   (go test -count=1 ./tools/cicheck/)
//
// It needs no database; CI runs it in backend 2 with the other small
// packages. A new rule goes into the guide first, then here.
package cicheck
