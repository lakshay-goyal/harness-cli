package deploy_test

import (
	"errors"
	"time"
)

// Test helpers copied from the monitor package tests, because a test can only use helpers of its own package.

// updateTestRandomBytes are the three random bytes of the spec example id (0a1b2c).
var updateTestRandomBytes = []byte{0x0a, 0x1b, 0x2c}

// updateRepeatingRandomSource returns 0a 1b 2c forever, so every update in one test gets the same id.
type updateRepeatingRandomSource struct {
	position int
}

func (source *updateRepeatingRandomSource) Read(buffer []byte) (int, error) {
	for index := range buffer {
		buffer[index] = updateTestRandomBytes[source.position%len(updateTestRandomBytes)]
		source.position++
	}
	return len(buffer), nil
}

// updateEmptyRandomSource has no bytes at all (finder E16).
type updateEmptyRandomSource struct{}

func (updateEmptyRandomSource) Read(buffer []byte) (int, error) {
	return 0, errors.New("update fake: the random source is empty")
}

// updateSteppingClock answers a later time on every call, so a test can tell one clock read from two.
type updateSteppingClock struct {
	next time.Time
	step time.Duration
}

// Now returns the next time and moves on by one step.
func (clock *updateSteppingClock) Now() time.Time {
	current := clock.next
	clock.next = clock.next.Add(clock.step)
	return current
}
