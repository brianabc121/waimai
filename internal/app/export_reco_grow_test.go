package app

// What the tests of the tags growing by themselves reach inside the package
// (docs/PLAZA_RECO_DESIGN.md §25.11): beside export_test.go, whose end every
// open change adds to.

// SetRecoGrowLiveMax sets with how many tags in use none is made any more,
// and answers what puts the number back.
func SetRecoGrowLiveMax(n int) func() {
	was := recoGrowLiveMax
	recoGrowLiveMax = n
	return func() { recoGrowLiveMax = was }
}

// The numbers a look at the tags goes by.
const (
	RecoGrowMinPosts   = recoGrowMinPosts
	RecoGrowMinWriters = recoGrowMinWriters
	RecoGrowNightMax   = recoGrowNightMax
	RecoGrowLooseMin   = recoGrowLooseMin
)
