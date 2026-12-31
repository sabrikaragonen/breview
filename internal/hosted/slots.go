// Package hosted holds the resource limits of a hosted breview server: how many
// reviews are computed at once and how big the disk cache may grow.
package hosted

import (
	"context"
	"net/http"
	"sync"

	"github.com/sabrikaragonen/breview/internal/github"
)

// queuePerSlot bounds how many computations of one user may wait per slot.
const queuePerSlot = 4

// Slots bounds concurrent review computations, globally and per user.
type Slots struct {
	global  chan struct{}
	perUser int

	mu    sync.Mutex
	users map[string]*userSlots
}

type userSlots struct {
	run  chan struct{}
	refs int // running and waiting
}

// NewSlots allows global computations at once, perUser of them per user.
func NewSlots(global, perUser int) *Slots {
	return &Slots{global: make(chan struct{}, max(global, 1)), perUser: max(perUser, 1), users: map[string]*userSlots{}}
}

// Acquire waits for a slot for owner (a token hash). wait, when not nil, is
// called once if it has to wait. The returned function frees the slot.
func (s *Slots) Acquire(ctx context.Context, owner string, wait func()) (func(), error) {
	s.mu.Lock()
	u := s.users[owner]
	if u == nil {
		u = &userSlots{run: make(chan struct{}, s.perUser)}
		s.users[owner] = u
	}
	if u.refs >= s.perUser*(1+queuePerSlot) {
		s.mu.Unlock()
		return nil, &github.StatusError{Code: http.StatusTooManyRequests, Msg: "too many reviews of yours are already being computed; try again shortly"}
	}
	u.refs++
	s.mu.Unlock()
	drop := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if u.refs--; u.refs == 0 {
			delete(s.users, owner)
		}
	}
	told := false
	take := func(ch chan struct{}) error {
		select {
		case ch <- struct{}{}:
			return nil
		default:
		}
		if wait != nil && !told {
			told = true
			wait()
		}
		select {
		case ch <- struct{}{}:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	// The user's own slot first, so that one user cannot queue on the global ones.
	if err := take(u.run); err != nil {
		drop()
		return nil, err
	}
	if err := take(s.global); err != nil {
		<-u.run
		drop()
		return nil, err
	}
	return func() {
		<-s.global
		<-u.run
		drop()
	}, nil
}
