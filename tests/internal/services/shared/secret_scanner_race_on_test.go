//go:build race

package shared_test

// secretScannerTimeLimitFactor stretches the large-text time limit when the race detector
// is on, because it slows this test about 30 times (0.7 s becomes about 20 s alone).
const secretScannerTimeLimitFactor = 6
