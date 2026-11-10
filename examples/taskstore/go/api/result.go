// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package api

import "fmt"

// Result is what the server answers with — the `Result` sum in cases/taskstore.serify.
//
// The arms are named for the outcome rather than the operation, because several
// operations share one: create, read and update all answer Found.
type Result interface{ isResult() }

type (
	Accepted struct{} // arity 0 — a delete that worked, nothing to send back
	Found    Task     // arity N — the task as it now stands
	Listing  TaskPage // arity N — a page of tasks plus the total
	Failed   APIError // arity N — the request did not work
)

func (Accepted) isResult() {}
func (Found) isResult()    {}
func (Listing) isResult()  {}
func (Failed) isResult()   {}

// Tag ordinals for Result, in the declaration order of `Result` in cases/taskstore.serify.
const (
	resultAccepted uint8 = iota
	resultFound
	resultListing
	resultFailed
)

func appendResult(buf []byte, r Result) ([]byte, error) {
	switch v := r.(type) {
	case Accepted:
		return append(buf, resultAccepted), nil
	case Found:
		return appendTask(append(buf, resultFound), Task(v))
	case Listing:
		return appendPage(append(buf, resultListing), TaskPage(v))
	case Failed:
		return appendAPIError(append(buf, resultFailed), APIError(v))
	default:
		return nil, fmt.Errorf("taskstore: unhandled result %T", r)
	}
}

func readResult(b []byte) (Result, []byte, error) {
	tag, b, err := readU8(b)
	if err != nil {
		return nil, b, err
	}
	switch tag {
	case resultAccepted:
		return Accepted{}, b, nil
	case resultFound:
		t, b, err := readTask(b)
		return Found(t), b, err
	case resultListing:
		p, b, err := readPage(b)
		return Listing(p), b, err
	case resultFailed:
		e, b, err := readAPIError(b)
		return Failed(e), b, err
	default:
		return nil, b, fmt.Errorf("taskstore: unknown result tag %d", tag)
	}
}
