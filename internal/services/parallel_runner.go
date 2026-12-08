package services

import (
	"context"
	"errors"
	"sync"
)

// ErrNilTask is put in a task's slot when the task itself is nil (a programming error; exit 1).
var ErrNilTask = errors.New("parallel runner: task is nil")

// smallestWorkerLimit is used when the caller asks for fewer than one worker,
// so RunBounded can never wait forever for a free slot.
const smallestWorkerLimit = 1

// RunBounded runs every task with at most workerLimit running at once and returns errors[i] for tasks[i].
//
// Every task's error is kept: one failing task does not stop the others. When ctx is
// cancelled, tasks that have not started yet are skipped and their slot holds ctx.Err();
// tasks that already started receive the cancelled ctx. RunBounded returns only after every
// started task has returned. It never logs; the calling service does.
func RunBounded(ctx context.Context, tasks []func(context.Context) error, workerLimit int) []error {
	taskErrors := make([]error, len(tasks))
	// Each value in freeSlots is one running task; a full channel means "wait for a task to finish".
	freeSlots := make(chan struct{}, limitAtLeastOne(workerLimit))
	var waitGroup sync.WaitGroup

	for taskIndex, task := range tasks {
		// 1. Wait until fewer than workerLimit tasks are running.
		freeSlots <- struct{}{}

		// 2. Do not start the task when the run was cancelled meanwhile.
		if err := ctx.Err(); err != nil {
			<-freeSlots
			taskErrors[taskIndex] = err
			continue
		}

		// 3. Start the task; it frees its slot when it returns.
		waitGroup.Add(1)
		go runTaskInSlot(ctx, task, taskIndex, taskErrors, freeSlots, &waitGroup)
	}

	// 4. Wait for every started task before handing back the results.
	waitGroup.Wait()
	return taskErrors
}

// runTaskInSlot runs one task on its own goroutine, writes its result into its own slot
// (no other goroutine writes there) and then frees the slot.
func runTaskInSlot(ctx context.Context, task func(context.Context) error, taskIndex int, taskErrors []error, freeSlots chan struct{}, waitGroup *sync.WaitGroup) {
	defer waitGroup.Done()
	defer releaseSlot(freeSlots)

	taskErrors[taskIndex] = runOneTask(ctx, task)
}

// runOneTask runs the task, or returns ErrNilTask when there is no task to run.
func runOneTask(ctx context.Context, task func(context.Context) error) error {
	if task == nil {
		return ErrNilTask
	}
	return task(ctx)
}

// releaseSlot frees one slot so the next task may start.
func releaseSlot(freeSlots chan struct{}) {
	<-freeSlots
}

// limitAtLeastOne turns a limit below 1 into 1.
func limitAtLeastOne(workerLimit int) int {
	if workerLimit < smallestWorkerLimit {
		return smallestWorkerLimit
	}
	return workerLimit
}
