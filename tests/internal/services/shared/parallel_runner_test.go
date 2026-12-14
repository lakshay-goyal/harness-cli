package shared_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	shared "harness_cli/internal/services/shared"
)

// runningCounter records how many tasks run at the same time and the highest number seen.
// The mutex is test-only: the tasks under test run on several goroutines.
type runningCounter struct {
	mutex        sync.Mutex
	runningNow   int
	peakRunning  int
	finishedTask int
}

func (counter *runningCounter) start() {
	counter.mutex.Lock()
	defer counter.mutex.Unlock()

	counter.runningNow++
	if counter.runningNow > counter.peakRunning {
		counter.peakRunning = counter.runningNow
	}
}

func (counter *runningCounter) finish() {
	counter.mutex.Lock()
	defer counter.mutex.Unlock()

	counter.runningNow--
	counter.finishedTask++
}

// startBarrierTimeout is how long a task waits for the others to start. A runner that
// never fans out lets it run out, so the lower-bound check fails instead of hanging.
const startBarrierTimeout = 2 * time.Second

func (counter *runningCounter) readPeakRunning() int {
	counter.mutex.Lock()
	defer counter.mutex.Unlock()

	return counter.peakRunning
}

// waitUntilPeakReaches is the start barrier: it waits until at least targetRunning tasks
// have run at the same time, or until startBarrierTimeout passes.
func (counter *runningCounter) waitUntilPeakReaches(targetRunning int) {
	deadline := time.Now().Add(startBarrierTimeout)
	for time.Now().Before(deadline) {
		if counter.readPeakRunning() >= targetRunning {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

// newCountingTask builds a task that is counted while it waits at the start barrier and
// then sleeps for a short time.
func newCountingTask(counter *runningCounter, barrierTarget int, sleepTime time.Duration) func(context.Context) error {
	return func(ctx context.Context) error {
		counter.start()
		defer counter.finish()
		counter.waitUntilPeakReaches(barrierTarget)
		time.Sleep(sleepTime)
		return nil
	}
}

// T16 (R09, E13): tasks that finish out of order still put their error in their own slot.
func TestRunBoundedReturnsEachTasksErrorInItsSlot(t *testing.T) {
	sleepTimes := []time.Duration{30 * time.Millisecond, 5 * time.Millisecond, 15 * time.Millisecond, 0}
	taskErrors := []error{errors.New("task 0"), nil, errors.New("task 2"), errors.New("task 3")}
	tasks := []func(context.Context) error{}
	for taskIndex := range sleepTimes {
		sleepTime := sleepTimes[taskIndex]
		taskError := taskErrors[taskIndex]
		tasks = append(tasks, func(ctx context.Context) error {
			time.Sleep(sleepTime)
			return taskError
		})
	}

	results := shared.RunBounded(context.Background(), tasks, 4)

	if len(results) != len(tasks) {
		t.Fatalf("expected %d results, got %d", len(tasks), len(results))
	}
	for taskIndex := range tasks {
		if !errors.Is(results[taskIndex], taskErrors[taskIndex]) {
			t.Errorf("slot %d: expected %v, got %v", taskIndex, taskErrors[taskIndex], results[taskIndex])
		}
	}
}

// T17 (R09, R10, E12): never more than max(1, limit) tasks run at once, and every task runs.
// expectedMinRunning (review F04) also proves the tasks really fan out: a runner that ran
// them one by one would never reach it.
func TestRunBoundedNeverRunsMoreThanTheLimit(t *testing.T) {
	const taskCount = 3
	testCases := []struct {
		name               string
		workerLimit        int
		expectedMaxRunning int
		expectedMinRunning int
	}{
		{name: "negative limit becomes 1", workerLimit: -1, expectedMaxRunning: 1, expectedMinRunning: 1},
		{name: "zero limit becomes 1", workerLimit: 0, expectedMaxRunning: 1, expectedMinRunning: 1},
		{name: "limit 1", workerLimit: 1, expectedMaxRunning: 1, expectedMinRunning: 1},
		{name: "limit 2", workerLimit: 2, expectedMaxRunning: 2, expectedMinRunning: 2},
		{name: "limit above the task count", workerLimit: 10, expectedMaxRunning: taskCount, expectedMinRunning: 2},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			counter := &runningCounter{}
			tasks := []func(context.Context) error{}
			for taskIndex := 0; taskIndex < taskCount; taskIndex++ {
				tasks = append(tasks, newCountingTask(counter, testCase.expectedMinRunning, 20*time.Millisecond))
			}

			results := shared.RunBounded(context.Background(), tasks, testCase.workerLimit)

			if len(results) != taskCount {
				t.Fatalf("expected %d results, got %d", taskCount, len(results))
			}
			for taskIndex, result := range results {
				if result != nil {
					t.Errorf("slot %d: expected nil, got %v", taskIndex, result)
				}
			}
			if counter.finishedTask != taskCount {
				t.Errorf("expected %d tasks to run, got %d", taskCount, counter.finishedTask)
			}
			if counter.peakRunning > testCase.expectedMaxRunning {
				t.Errorf("expected at most %d running at once, saw %d", testCase.expectedMaxRunning, counter.peakRunning)
			}
			if counter.peakRunning < testCase.expectedMinRunning {
				t.Errorf("expected at least %d running at once, saw %d", testCase.expectedMinRunning, counter.peakRunning)
			}
		})
	}
}

// T18 (R09, E11): no tasks gives an empty slice that is not nil.
func TestRunBoundedWithNoTasksReturnsAnEmptySlice(t *testing.T) {
	results := shared.RunBounded(context.Background(), []func(context.Context) error{}, 3)

	if results == nil || len(results) != 0 {
		t.Errorf("expected an empty non-nil slice, got %#v", results)
	}
}

// T19 (R10, E16): a nil task gets ErrNilTask in its slot and the other tasks still run.
func TestRunBoundedPutsErrNilTaskInTheSlotOfANilTask(t *testing.T) {
	ranTasks := make([]bool, 3)
	tasks := []func(context.Context) error{
		func(ctx context.Context) error { ranTasks[0] = true; return nil },
		nil,
		func(ctx context.Context) error { ranTasks[2] = true; return nil },
	}

	results := shared.RunBounded(context.Background(), tasks, 2)

	if !errors.Is(results[1], shared.ErrNilTask) {
		t.Errorf("expected ErrNilTask in slot 1, got %v", results[1])
	}
	if results[0] != nil || results[2] != nil {
		t.Errorf("expected nil in slots 0 and 2, got %v and %v", results[0], results[2])
	}
	if !ranTasks[0] || !ranTasks[2] {
		t.Errorf("expected the good tasks to run, got %v", ranTasks)
	}
}

// T20 (R11, E14): a context cancelled before the call starts no task; every slot holds context.Canceled.
func TestRunBoundedWithACancelledContextStartsNoTask(t *testing.T) {
	cancelledContext, cancel := context.WithCancel(context.Background())
	cancel()
	ranTasks := make([]bool, 3)
	tasks := []func(context.Context) error{
		func(ctx context.Context) error { ranTasks[0] = true; return nil },
		func(ctx context.Context) error { ranTasks[1] = true; return nil },
		func(ctx context.Context) error { ranTasks[2] = true; return nil },
	}

	results := shared.RunBounded(cancelledContext, tasks, 2)

	for taskIndex := range tasks {
		if ranTasks[taskIndex] {
			t.Errorf("task %d ran, but the context was already cancelled", taskIndex)
		}
		if !errors.Is(results[taskIndex], context.Canceled) {
			t.Errorf("slot %d: expected context.Canceled, got %v", taskIndex, results[taskIndex])
		}
	}
}

// T46 (R11, edge case E30): a deadline that has already passed works like a cancel: slots hold DeadlineExceeded.
func TestRunBoundedWithAnExpiredDeadlineStartsNoTask(t *testing.T) {
	expiredContext, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	ranTasks := make([]bool, 2)
	tasks := []func(context.Context) error{
		func(ctx context.Context) error { ranTasks[0] = true; return nil },
		func(ctx context.Context) error { ranTasks[1] = true; return nil },
	}

	results := shared.RunBounded(expiredContext, tasks, 1)

	for taskIndex := range tasks {
		if ranTasks[taskIndex] {
			t.Errorf("task %d ran, but the deadline had passed", taskIndex)
		}
		if !errors.Is(results[taskIndex], context.DeadlineExceeded) {
			t.Errorf("slot %d: expected context.DeadlineExceeded, got %v", taskIndex, results[taskIndex])
		}
	}
}

// T21 (R11, E15): when task 0 cancels the context, its own error is kept and tasks 1 and 2 never start.
func TestRunBoundedCancelledMidwaySkipsTasksNotYetStarted(t *testing.T) {
	runContext, cancel := context.WithCancel(context.Background())
	defer cancel()
	firstTaskError := errors.New("task 0 stopped the run")
	var contextErrorSeenByFirstTask error
	ranTasks := make([]bool, 3)
	tasks := []func(context.Context) error{
		func(ctx context.Context) error {
			ranTasks[0] = true
			cancel()
			contextErrorSeenByFirstTask = ctx.Err()
			return firstTaskError
		},
		func(ctx context.Context) error { ranTasks[1] = true; return nil },
		func(ctx context.Context) error { ranTasks[2] = true; return nil },
	}

	results := shared.RunBounded(runContext, tasks, 1)

	if !errors.Is(results[0], firstTaskError) {
		t.Errorf("slot 0: expected the task's own error, got %v", results[0])
	}
	if !errors.Is(contextErrorSeenByFirstTask, context.Canceled) {
		t.Errorf("expected task 0 to receive the cancelled context, got ctx.Err() = %v", contextErrorSeenByFirstTask)
	}
	for taskIndex := 1; taskIndex < len(tasks); taskIndex++ {
		if ranTasks[taskIndex] {
			t.Errorf("task %d ran after the context was cancelled", taskIndex)
		}
		if !errors.Is(results[taskIndex], context.Canceled) {
			t.Errorf("slot %d: expected context.Canceled, got %v", taskIndex, results[taskIndex])
		}
	}
}
