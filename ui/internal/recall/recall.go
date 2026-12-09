// Package recall remembers the last answer to every question the panel asks devmesh, so a page
// is drawn from what is already known instead of waiting for a command. An answer that is old
// is still shown, and asked again in the background; only a question never asked before waits.
package recall

import (
	"context"
	"strings"
	"sync"
	"time"
)

const (
	askTimeout = 60 * time.Second
	workers    = 4
)

// Fetch asks the question.
type Fetch func(ctx context.Context) (any, error)

// Answer is what is known about one question right now.
type Answer struct {
	Value      any
	Err        error // the last time it was asked, it failed
	Known      bool  // it has been asked at least once
	Refreshing bool  // it is being asked again: what is here may be about to change
}

type entry struct {
	value   any
	err     error
	at      time.Time
	known   bool
	stale   bool
	loading chan struct{} // closed when the question in flight is answered
}

// Cache is safe for concurrent use.
type Cache struct {
	now func() time.Time
	sem chan struct{}

	mu      sync.Mutex
	entries map[string]*entry
	wg      sync.WaitGroup
}

// New returns an empty cache.
func New() *Cache {
	return &Cache{now: time.Now, sem: make(chan struct{}, workers), entries: map[string]*entry{}}
}

// Wait blocks until everything asked in the background has been answered (tests).
func (c *Cache) Wait() { c.wg.Wait() }

// Get returns what is known about key and asks again when that is older than ttl. With wait, a
// question that was never answered is waited for (until ctx ends); otherwise Known is false.
func (c *Cache) Get(ctx context.Context, key string, ttl time.Duration, wait bool, fetch Fetch) Answer {
	c.mu.Lock()
	e := c.entries[key]
	if e == nil {
		e = &entry{}
		c.entries[key] = e
	}
	if e.loading == nil && (!e.known || e.stale || c.now().Sub(e.at) > ttl) {
		c.ask(key, e, fetch)
	}
	loading := e.loading
	if e.known || !wait || loading == nil {
		a := Answer{Value: e.value, Err: e.err, Known: e.known, Refreshing: loading != nil}
		c.mu.Unlock()
		return a
	}
	c.mu.Unlock()

	select {
	case <-loading:
	case <-ctx.Done():
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return Answer{Value: e.value, Err: e.err, Known: e.known, Refreshing: e.loading != nil}
}

// ask starts the question in the background. The caller holds the lock.
func (c *Cache) ask(key string, e *entry, fetch Fetch) {
	done := make(chan struct{})
	e.loading = done
	e.stale = false
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.sem <- struct{}{}
		ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
		value, err := fetch(ctx)
		cancel()
		<-c.sem

		c.mu.Lock()
		// An answer set while this one was on its way (Set) is newer than what was asked.
		if e.loading == done {
			e.loading = nil
			e.err = err
			e.at = c.now()
			if err == nil || !e.known {
				e.value = value
			}
			e.known = true
		}
		c.mu.Unlock()
		close(done)
	}()
}

// Set stores an answer the caller already knows (an action just produced it).
func (c *Cache) Set(key string, value any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entries[key]
	if e == nil {
		e = &entry{}
		c.entries[key] = e
	}
	e.value, e.err, e.known, e.stale, e.at, e.loading = value, nil, true, false, c.now(), nil
}

// Forget marks every answer whose key starts with prefix as old: it is still shown, and asked
// again the next time someone looks.
func (c *Cache) Forget(prefix string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, e := range c.entries {
		if strings.HasPrefix(key, prefix) {
			e.stale = true
		}
	}
}
