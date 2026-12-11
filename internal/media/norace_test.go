//go:build !race

package media

// raceDetector: this test binary runs with the race detector, which makes drawing the animations take minutes.
const raceDetector = false
