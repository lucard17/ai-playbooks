package main

import (
	"sync"
	"time"
)

// pressLogMax is how many press records the plugin keeps as handled (D76).
const pressLogMax = 4096

// pressLog is the press records the plugin has handled or answered already (a card's list is read again at each press). A record is
// claimed when its action starts and released when the action did not succeed, so a failed write leaves the press readable on the
// next event. It is bounded: when full, the records older than a card lives go first (they cannot be read again), then the oldest.
type pressLog struct {
	mu sync.Mutex
	at map[string]time.Time
}

// claim says whether the record is claimed now (true) or was claimed before (false).
func (l *pressLog) claim(record string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.at == nil {
		l.at = map[string]time.Time{}
	}
	if _, seen := l.at[record]; seen {
		return false
	}
	if len(l.at) >= pressLogMax {
		l.trim(now)
	}
	l.at[record] = now
	return true
}

// release forgets a claim: the action of the press was not done.
func (l *pressLog) release(record string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.at, record)
}

func (l *pressLog) size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.at)
}

// trim makes room for one record; the caller holds the lock.
func (l *pressLog) trim(now time.Time) {
	for k, t := range l.at {
		if now.Sub(t) > maxCardTTL*time.Second {
			delete(l.at, k)
		}
	}
	for len(l.at) >= pressLogMax {
		oldest, first := "", true
		var at time.Time
		for k, t := range l.at {
			if first || t.Before(at) {
				oldest, at, first = k, t, false
			}
		}
		delete(l.at, oldest)
	}
}
