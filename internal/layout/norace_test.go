//go:build !race

package layout

// raceDetector says whether the tests run with -race, which makes the layout tests about 20 times slower.
const raceDetector = false
