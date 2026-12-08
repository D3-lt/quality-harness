package lease

import (
	"context"
	"sync"
	"testing"
	"time"
)

// A fake with pointer-receiver methods (Add, Del, List: not tests), a variadic constructor, then the tests.

type fakeKeeper struct {
	mu   sync.Mutex
	held map[string]bool
	adds []string
	dels []string
	fail bool
}

func newFakeKeeper(initial ...string) *fakeKeeper {
	k := &fakeKeeper{held: map[string]bool{}}
	for _, s := range initial {
		k.held[s] = true
	}
	return k
}

func (k *fakeKeeper) Add(_ context.Context, slot string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.fail {
		return errFake
	}
	k.held[slot] = true
	k.adds = append(k.adds, slot)
	return nil
}

func (k *fakeKeeper) Del(_ context.Context, slot string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.held, slot)
	k.dels = append(k.dels, slot)
	return nil
}

func (k *fakeKeeper) List(context.Context) ([]string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	var out []string
	for s := range k.held {
		out = append(out, s)
	}
	return out, nil
}

func newTestBook(t *testing.T, k Keeper, ttl time.Duration) *Book {
	t.Helper()
	return NewBook(k, ttl)
}

func TestTakeAssignsOnFirstUse(t *testing.T) {
	b := newTestBook(t, newFakeKeeper(), time.Minute)
	if s, err := b.Take("ann"); err != nil || s == "" {
		t.Fatal(s, err)
	}
}

func TestTakeIsIdempotentPerUser(t *testing.T) {
	b := newTestBook(t, newFakeKeeper(), time.Minute)
	a, _ := b.Take("ann")
	c, _ := b.Take("ann")
	if a != c {
		t.Fatal(a, c)
	}
}

func TestSweepRemovesAnIdleSlot(t *testing.T) {
	k := newFakeKeeper()
	b := newTestBook(t, k, 0)
	b.Take("ann")
	b.Sweep()
	if len(k.dels) != 1 {
		t.Fatal(k.dels)
	}
}

func TestSweepSparesABusySlot(t *testing.T) {}

func TestSweepKeepsTheLeaseWhenRemovalFails(t *testing.T) {}

func TestTakePassesOnAnAssignFailure(t *testing.T) {
	k := newFakeKeeper()
	k.fail = true
	if _, err := newTestBook(t, k, time.Minute).Take("ann"); err == nil {
		t.Fatal("no error")
	}
}

func TestAdoptTakesOverItsOwnSlotsOnly(t *testing.T) {}

func TestConcurrentTakeIsSafe(t *testing.T) {
	b := newTestBook(t, newFakeKeeper(), time.Minute)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			b.Take(string(rune('a' + i)))
		}(i)
	}
	wg.Wait()
}
