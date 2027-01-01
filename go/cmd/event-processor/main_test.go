package main

import (
	"errors"
	"sync"
	"testing"
)

func TestFeatureFlagCacheConcurrent(t *testing.T) {
	oldLookup := flagLookup
	oldCache := featureFlagCache
	flagLookup = func(name string) (string, error) {
		if name == "enabled" {
			return "true", nil
		}
		return "", errors.New("missing")
	}
	featureFlagCache = make(map[string]bool)
	defer func() {
		flagLookup = oldLookup
		featureFlagCache = oldCache
	}()

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !isFeatureEnabled("enabled") {
				t.Error("expected enabled")
			}
			if isFeatureEnabled("missing") {
				t.Error("expected missing false")
			}
		}()
	}
	wg.Wait()
}
