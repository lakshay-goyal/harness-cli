// fake_clock.ts gives every test the same "now", like FixedClock in internal/testutil/testutil.go.

// fixedTimeText is the instant every test uses: the same as testutil.FixedTime in Go.
export const fixedTimeText = "2026-11-28T09:00:00.000Z";

// fixedClock returns a clock function that always returns fixedTimeText.
export function fixedClock(): () => Date {
  return function readFixedTime(): Date {
    return new Date(fixedTimeText);
  };
}
