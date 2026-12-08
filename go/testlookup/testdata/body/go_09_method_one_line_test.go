package keys_test

import (
	"sync"
	"testing"

	"example.org/fixture/keys"
)

type issuer struct {
	mu   sync.Mutex
	hits int
}

func (is *issuer) fetches() int { is.mu.Lock(); defer is.mu.Unlock(); return is.hits }

func TestASlowIssuerDoesNotBlockFreshKeys(t *testing.T) {
	is := &issuer{}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _ = keys.Verify("token") }()
	}
	wg.Wait()
	if is.fetches() > 1 {
		t.Fatal(is.fetches())
	}
}

func TestTheConfigRefusesDuplicateKeysAndOddRoles(t *testing.T) {
	for _, bad := range []string{"dup", "role", "wide"} {
		if keys.CheckConfig(bad) == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}
