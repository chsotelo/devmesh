package recall

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func counter(n *atomic.Int32, gate chan struct{}) Fetch {
	return func(context.Context) (any, error) {
		if gate != nil {
			<-gate
		}
		return int(n.Add(1)), nil
	}
}

func TestFirstQuestionWaitsOnlyWhenAsked(t *testing.T) {
	c := New()
	var n atomic.Int32
	gate := make(chan struct{})
	a := c.Get(context.Background(), "k", time.Minute, false, counter(&n, gate))
	if a.Known || !a.Refreshing {
		t.Fatalf("without wait: %+v", a)
	}
	close(gate)
	a = c.Get(context.Background(), "k", time.Minute, true, counter(&n, nil))
	if !a.Known || a.Value != 1 || a.Refreshing {
		t.Fatalf("with wait: %+v", a)
	}
}

func TestOldAnswerIsShownWhileAskedAgain(t *testing.T) {
	c := New()
	now := time.Unix(1000, 0)
	c.now = func() time.Time { return now }
	var n atomic.Int32
	c.Get(context.Background(), "k", time.Second, true, counter(&n, nil))

	now = now.Add(time.Minute)
	gate := make(chan struct{})
	a := c.Get(context.Background(), "k", time.Second, true, counter(&n, gate))
	if a.Value != 1 || !a.Refreshing {
		t.Fatalf("stale read: %+v", a)
	}
	close(gate)
	c.Wait()
	a = c.Get(context.Background(), "k", time.Hour, true, counter(&n, nil))
	if a.Value != 2 || a.Refreshing {
		t.Fatalf("after refresh: %+v", a)
	}
}

func TestOneQuestionAtATime(t *testing.T) {
	c := New()
	var n atomic.Int32
	gate := make(chan struct{})
	for i := 0; i < 5; i++ {
		c.Get(context.Background(), "k", time.Minute, false, counter(&n, gate))
	}
	close(gate)
	c.Wait()
	if n.Load() != 1 {
		t.Fatalf("asked %d times", n.Load())
	}
}

func TestForgetAndSet(t *testing.T) {
	c := New()
	var n atomic.Int32
	c.Get(context.Background(), "doors", time.Hour, true, counter(&n, nil))
	c.Get(context.Background(), "ports:a", time.Hour, true, counter(&n, nil))
	c.Forget("ports:")
	if a := c.Get(context.Background(), "doors", time.Hour, true, counter(&n, nil)); a.Refreshing {
		t.Fatal("doors was not forgotten")
	}
	a := c.Get(context.Background(), "ports:a", time.Hour, true, counter(&n, nil))
	if !a.Refreshing || a.Value != 2 {
		t.Fatalf("forgotten answer: %+v", a)
	}
	c.Wait()
	c.Set("ports:a", 99)
	if a := c.Get(context.Background(), "ports:a", time.Hour, true, counter(&n, nil)); a.Value != 99 || a.Refreshing {
		t.Fatalf("after Set: %+v", a)
	}
}

func TestFailureKeepsTheLastAnswer(t *testing.T) {
	c := New()
	var n atomic.Int32
	c.Get(context.Background(), "k", time.Hour, true, counter(&n, nil))
	c.Forget("k")
	boom := errors.New("boom")
	c.Get(context.Background(), "k", time.Hour, true, func(context.Context) (any, error) { return nil, boom })
	c.Wait()
	a := c.Get(context.Background(), "k", time.Hour, true, counter(&n, nil))
	if a.Value != 1 || !errors.Is(a.Err, boom) {
		t.Fatalf("after failure: %+v", a)
	}
}

func TestWaitGivesUpWithTheRequest(t *testing.T) {
	c := New()
	gate := make(chan struct{})
	defer close(gate)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	var n atomic.Int32
	if a := c.Get(ctx, "k", time.Hour, true, counter(&n, gate)); a.Known {
		t.Fatalf("answer out of nowhere: %+v", a)
	}
}
