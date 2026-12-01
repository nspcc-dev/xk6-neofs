package datagen

import (
	"sync"
	"testing"

	"github.com/grafana/sobek"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.k6.io/k6/js/modulestest"
)

func TestGenerator(t *testing.T) {
	vu := &modulestest.VU{
		RuntimeField: sobek.New(),
	}

	t.Run("fails on negative size", func(t *testing.T) {
		require.Panics(t, func() {
			_ = NewGenerator(vu, -1)
		})
	})

	t.Run("creates slice of zero size", func(t *testing.T) {
		size := 0
		g := NewGenerator(vu, size)
		slice := g.nextSlice()
		require.Len(t, slice, size)
		require.Nil(t, g.buf)

		resp := g.GenPayload(true)
		require.Empty(t, resp.Payload.Bytes())
		require.Equal(t, "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", resp.Hash)
	})

	t.Run("creates slice of specified size", func(t *testing.T) {
		size := 10
		g := NewGenerator(vu, size)
		slice := g.nextSlice()
		require.Len(t, slice, size)
	})

	t.Run("creates a different slice on each call", func(t *testing.T) {
		g := NewGenerator(vu, 1000)
		slice1 := g.nextSlice()
		slice2 := g.nextSlice()
		// Each slice should be unique (assuming that 1000 random bytes will never coincide
		// to be identical)
		assert.NotEqual(t, slice1, slice2)
	})

	t.Run("keeps generating slices after consuming entire tail", func(t *testing.T) {
		g := NewGenerator(vu, 1000)
		initialSlice := g.nextSlice()
		for range TailSize {
			g.nextSlice()
		}
		// After we looped around our tail and returned to the beginning we should have a
		// unique slice - not the same as in the beginning
		sliceAfterTail := g.nextSlice()
		assert.NotEqual(t, initialSlice, sliceAfterTail)
	})

	t.Run("separate generators produce distinct initial slices", func(t *testing.T) {
		const count = 64
		start := make(chan struct{})
		slices := make([][]byte, count)

		var wg sync.WaitGroup
		for i := range count {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				g := NewGenerator(nil, 32)
				<-start
				slices[idx] = g.nextSlice()
			}(i)
		}
		close(start)
		wg.Wait()

		seen := make(map[string]struct{}, count)
		for _, s := range slices {
			require.Len(t, s, 32)
			key := string(s)
			require.NotContains(t, seen, key)
			seen[key] = struct{}{}
		}
	})
}
