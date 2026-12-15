package backend

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"testing"
	"time"
)

// legacyFeeHistoryFetch is the v1.1.0 fetch loop shape (unbuffered chanErr,
// return on first error), kept only to show the leak this test guards against.
func legacyFeeHistoryFetch(n int64, fetch func(int32) error) error {
	for start := int64(0); start < n; start += 4 {
		wg := sync.WaitGroup{}
		wgDone := make(chan bool)
		chanErr := make(chan error)
		for i := start; i < start+4 && i < n; i++ {
			wg.Add(1)
			go func(index int32) {
				defer wg.Done()
				if err := fetch(index); err != nil {
					chanErr <- err
				}
			}(int32(i))
		}
		go func() { wg.Wait(); close(wgDone) }()
		select {
		case <-wgDone:
		case err := <-chanErr:
			return err
		}
	}
	return nil
}

func settledGoroutines() int {
	for i := 0; i < 20; i++ {
		runtime.GC()
		time.Sleep(10 * time.Millisecond)
	}
	return runtime.NumGoroutine()
}

var errPruned = errors.New("pruned")

func TestQOMFeeHistoryNoGoroutineLeak(t *testing.T) {
	const calls = 200
	fail := func(int32) error { return errPruned }

	before := settledGoroutines()
	for i := 0; i < calls; i++ {
		_ = legacyFeeHistoryFetch(4, fail)
	}
	legacyLeak := settledGoroutines() - before
	t.Logf("legacy loop: %d calls leaked %d goroutines", calls, legacyLeak)
	if legacyLeak < 3*calls {
		t.Fatalf("expected the legacy shape to leak about 4 per call, got %d", legacyLeak)
	}

	before = settledGoroutines()
	for i := 0; i < calls; i++ {
		if err := runFeeHistoryFetchers(context.Background(), 4, fail); !errors.Is(err, errPruned) {
			t.Fatalf("want errPruned, got %v", err)
		}
		// partial failure and a panicking fetcher
		_ = runFeeHistoryFetchers(context.Background(), 9, func(i int32) error {
			if i%2 == 0 {
				return errPruned
			}
			return nil
		})
		if err := runFeeHistoryFetchers(context.Background(), 3, func(int32) error { panic("boom") }); err == nil {
			t.Fatal("panic not returned as error")
		}
	}
	if d := settledGoroutines() - before; d > 5 {
		t.Fatalf("fixed loop leaked %d goroutines over %d calls", d, calls)
	}

	// success path still runs every index exactly once
	var mu sync.Mutex
	seen := map[int32]int{}
	if err := runFeeHistoryFetchers(context.Background(), 10, func(i int32) error {
		mu.Lock()
		seen[i]++
		mu.Unlock()
		return nil
	}); err != nil || len(seen) != 10 {
		t.Fatalf("success path: err=%v seen=%v", err, seen)
	}
	// nil-result path keeps the old null-result behaviour marker
	if err := runFeeHistoryFetchers(context.Background(), 2, func(int32) error { return feeHistoryErr(nil) }); !errors.Is(err, errFeeHistoryNilResult) {
		t.Fatalf("nil result marker lost: %v", err)
	}
}

func TestQOMFeeHistoryCtxCancel(t *testing.T) {
	before := settledGoroutines()
	release := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := runFeeHistoryFetchers(ctx, 4, func(int32) error { <-release; return errPruned })
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 2*time.Second {
		t.Fatalf("ctx cancel not honoured: %v after %v", err, time.Since(start))
	}
	close(release) // stuck fetchers finish; their buffered sends never block
	if d := settledGoroutines() - before; d > 2 {
		t.Fatalf("%d goroutines left after cancel", d)
	}
}
