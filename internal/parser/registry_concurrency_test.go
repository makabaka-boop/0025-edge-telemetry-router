package parser_test

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"edgetelemetry/internal/model"
	"edgetelemetry/internal/parser"
)

type uniqueParser struct {
	deviceType string
}

func (p uniqueParser) Type() string        { return p.deviceType }
func (p uniqueParser) DisplayName() string { return p.deviceType }
func (p uniqueParser) Firmware() string    { return "test" }
func (p uniqueParser) Parse(model.IngestFrame) (*model.ParsedFrame, error) {
	return nil, nil
}

func TestRegistryConcurrentInstancesRemainIsolated(t *testing.T) {
	const (
		instanceCount = 256
		rounds        = 512
	)

	registries := make([]*parser.Registry, instanceCount)
	types := make([]string, instanceCount)

	var created sync.WaitGroup
	created.Add(instanceCount)
	start := make(chan struct{})

	var workers sync.WaitGroup
	workers.Add(instanceCount)

	var registerCalls int64
	var enumerationCalls int64
	var isolationViolations int64

	for i := 0; i < instanceCount; i++ {
		i := i
		go func() {
			defer workers.Done()

			registry := parser.NewRegistry()
			deviceType := fmt.Sprintf("concurrent_test_type_%03d", i)
			registries[i] = registry
			types[i] = deviceType

			if got := registry.Types(); len(got) != 0 {
				atomic.AddInt64(&isolationViolations, 1)
			}

			created.Done()
			<-start

			candidate := uniqueParser{deviceType: deviceType}
			for round := 0; round < rounds; round++ {
				registry.Register(candidate)
				atomic.AddInt64(&registerCalls, 1)

				available := registry.Types()
				atomic.AddInt64(&enumerationCalls, 1)
				if len(available) != 1 || available[0] != deviceType {
					atomic.AddInt64(&isolationViolations, 1)
				}
			}
		}()
	}

	created.Wait()
	close(start)
	workers.Wait()

	wantCalls := int64(instanceCount * rounds)
	if got := atomic.LoadInt64(&registerCalls); got != wantCalls {
		t.Fatalf("Register call count = %d, want %d", got, wantCalls)
	}
	if got := atomic.LoadInt64(&enumerationCalls); got != wantCalls {
		t.Fatalf("Types call count = %d, want %d", got, wantCalls)
	}
	if got := atomic.LoadInt64(&isolationViolations); got != 0 {
		t.Fatalf("observed %d cross-instance type enumerations", got)
	}

	for i, registry := range registries {
		ownType := types[i]
		registered, ok := registry.Get(ownType)
		if !ok {
			t.Fatalf("registry %d does not contain its parser %q", i, ownType)
		}
		if got := registered.Type(); got != ownType {
			t.Fatalf("registry %d parser type = %q, want %q", i, got, ownType)
		}

		peerType := types[(i+1)%instanceCount]
		if _, ok := registry.Get(peerType); ok {
			t.Fatalf("registry %d unexpectedly contains peer parser %q", i, peerType)
		}

		available := registry.Types()
		if len(available) != 1 || available[0] != ownType {
			t.Fatalf("registry %d types = %v, want only %q", i, available, ownType)
		}
	}
}
