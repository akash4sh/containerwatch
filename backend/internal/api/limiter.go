package api

import (
	"net"
	"sync"
	"time"
)

// The global window bounds the number of peer keys and the semaphore bounds
// concurrent Argon2 allocations. Only the direct connection peer is trusted.
type loginLimiter struct {
	mu     sync.Mutex
	end    time.Time
	total  int
	peers  map[string]int
	active chan struct{}
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{active: make(chan struct{}, 2)}
}

func (l *loginLimiter) allow(address string, now time.Time) bool {
	peer, _, err := net.SplitHostPort(address)
	if err != nil {
		peer = "unknown"
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if !now.Before(l.end) {
		l.end = now.Add(time.Minute)
		l.total = 0
		l.peers = make(map[string]int)
	}
	if l.total >= 120 || l.peers[peer] >= 10 {
		return false
	}
	l.total++
	l.peers[peer]++
	return true
}

func (l *loginLimiter) tryPasswordCheck() bool {
	select {
	case l.active <- struct{}{}:
		return true
	default:
		return false
	}
}

func (l *loginLimiter) finishPasswordCheck() { <-l.active }
