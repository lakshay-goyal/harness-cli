package sidecar

import (
	"context"
	"errors"
	"sync"

	"harness_cli/internal/apperrors/sharederrors"
)

// callAnswer is what a waiting call receives: the sidecar's response, or the error that ended the call.
type callAnswer struct {
	response wireMessage
	err      error
}

// pendingCall is one request that waits for its response.
type pendingCall struct {
	method        string
	answerChannel chan callAnswer // buffered with room for one answer, so the sender never blocks
}

// clientFailure says why the client can no longer make calls.
type clientFailure struct {
	// err is the error every call gets (crashed, protocol violation), when the Start context did not end.
	err error
	// startContextError is the Start context's error when that context ending stopped the sidecar.
	startContextError error
}

// errorForCall returns the error a call to method gets once the client has failed.
func (failure clientFailure) errorForCall(method string) error {
	if failure.startContextError != nil {
		return errorForDoneContext(method, failure.startContextError)
	}
	return failure.err
}

// errorForDoneContext turns a context error into the typed error of a call: a passed deadline is
// ErrSidecarCallTimedOut, anything else is ErrSidecarCallCancelled (spec R11).
func errorForDoneContext(method string, contextError error) error {
	if errors.Is(contextError, context.DeadlineExceeded) {
		return sharederrors.NewErrSidecarCallTimedOut(method, contextError)
	}
	return sharederrors.NewErrSidecarCallCancelled(method, contextError)
}

// pendingCalls hands out request ids and keeps the calls that wait for a response.
// One mutex guards everything in it (ADR 0005).
type pendingCalls struct {
	mutex    sync.Mutex
	language string
	lastID   int64
	waiting  map[int64]pendingCall
	closing  bool           // Close has started: new calls get ErrSidecarClosed
	failure  *clientFailure // nil while the sidecar is healthy
}

// newPendingCalls creates an empty table. The first id handed out is 1.
func newPendingCalls(language string) *pendingCalls {
	return &pendingCalls{language: language, waiting: map[int64]pendingCall{}}
}

// add gives a new call its id and its answer channel. It fails when the client is closing or broken.
func (calls *pendingCalls) add(method string) (int64, chan callAnswer, error) {
	calls.mutex.Lock()
	defer calls.mutex.Unlock()

	if calls.failure != nil { // checked first: a crash stays the reason after Close
		return 0, nil, calls.failure.errorForCall(method)
	}
	if calls.closing {
		return 0, nil, sharederrors.NewErrSidecarClosed(calls.language)
	}
	id, answerChannel := calls.register(method)
	return id, answerChannel, nil
}

// addShutdown gives Close's sidecar.shutdown request an id, even though the client is closing.
// Nobody waits for its answer; registering it only keeps the answer from being logged as unknown.
func (calls *pendingCalls) addShutdown() int64 {
	calls.mutex.Lock()
	defer calls.mutex.Unlock()

	id, _ := calls.register(shutdownMethod)
	return id
}

// register stores a new pending call. The caller holds the mutex.
func (calls *pendingCalls) register(method string) (int64, chan callAnswer) {
	calls.lastID++
	answerChannel := make(chan callAnswer, 1)
	calls.waiting[calls.lastID] = pendingCall{method: method, answerChannel: answerChannel}
	return calls.lastID, answerChannel
}

// remove forgets a call that stopped waiting. A response that arrives for it later is dropped.
func (calls *pendingCalls) remove(id int64) {
	calls.mutex.Lock()
	defer calls.mutex.Unlock()

	delete(calls.waiting, id)
}

// deliver hands a response to the call with this id. It reports false when no call waits for the id.
func (calls *pendingCalls) deliver(id int64, response wireMessage) bool {
	calls.mutex.Lock()
	defer calls.mutex.Unlock()

	call, found := calls.waiting[id]
	if !found {
		return false
	}
	delete(calls.waiting, id)
	call.answerChannel <- callAnswer{response: response}
	return true
}

// failAll ends every waiting call and every later call with the failure. The first failure wins. A process that ends
// because of Close is no failure: Close already ended every waiting call, and later calls get ErrSidecarClosed.
func (calls *pendingCalls) failAll(failure clientFailure) {
	calls.mutex.Lock()
	defer calls.mutex.Unlock()

	if calls.failure == nil && calls.closing {
		return
	}
	if calls.failure == nil {
		calls.failure = &failure
	}
	for id, call := range calls.waiting {
		call.answerChannel <- callAnswer{err: calls.failure.errorForCall(call.method)}
		delete(calls.waiting, id)
	}
}

// hasFailed reports whether the sidecar is gone or broken, so that every later call fails.
func (calls *pendingCalls) hasFailed() bool {
	calls.mutex.Lock()
	defer calls.mutex.Unlock()

	return calls.failure != nil
}

// beginClosing marks the client as closing and ends every waiting call with ErrSidecarClosed.
// It reports true when Close had already started, so the second Close does nothing.
func (calls *pendingCalls) beginClosing() bool {
	calls.mutex.Lock()
	defer calls.mutex.Unlock()

	if calls.closing {
		return true
	}
	calls.closing = true
	for id, call := range calls.waiting {
		call.answerChannel <- callAnswer{err: sharederrors.NewErrSidecarClosed(calls.language)}
		delete(calls.waiting, id)
	}
	return false
}
