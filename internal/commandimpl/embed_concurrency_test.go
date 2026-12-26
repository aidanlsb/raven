package commandimpl

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/commandexec"
	"github.com/aidanlsb/raven/internal/embedding"
	"github.com/aidanlsb/raven/internal/testutil"
)

func newManyChunkVault(t *testing.T, n int) (*testutil.TestVault, *testutil.FakeEmbedder) {
	t.Helper()
	embedder := testutil.NewFakeEmbedder(t)
	builder := testutil.NewTestVault(t).
		WithSchema(testutil.MinimalSchema()).
		WithRavenYAML(embedder.VaultConfig())
	for i := 0; i < n; i++ {
		body := strings.Repeat("n", i+1) + fmt.Sprintf(" note-%02d", i)
		builder = builder.WithFile(fmt.Sprintf("notes/n%02d.md", i), body+"\n")
	}
	return builder.Build(), embedder
}

func TestEmbedSortsPendingTextByLength(t *testing.T) {
	t.Parallel()
	v, embedder := newManyChunkVault(t, embedding.BatchSize+8)
	runReindex(t, v, nil)
	runEmbed(t, v, map[string]any{"concurrency": 1})

	batches := embedder.TakeBatches()
	if len(batches) < 2 {
		t.Fatalf("got %d batches, want length-sorted work split across batches", len(batches))
	}
	prev := 0
	seen := 0
	for _, batch := range batches {
		if len(batch) == 0 || len(batch) > embedding.BatchSize {
			t.Fatalf("batch size %d", len(batch))
		}
		for _, text := range batch {
			if len(text) < prev {
				t.Fatalf("text length %d came after %d", len(text), prev)
			}
			prev = len(text)
			seen++
		}
	}
	if seen < embedding.BatchSize+8 {
		t.Fatalf("embedded %d texts, want at least %d", seen, embedding.BatchSize+8)
	}
}

func TestEmbedConcurrencyOverlapsRequests(t *testing.T) {
	t.Parallel()
	v, embedder := newManyChunkVault(t, embedding.BatchSize*2+4)
	runReindex(t, v, nil)
	embedder.SetDelay(40 * time.Millisecond)

	var mu sync.Mutex
	var progress []int
	result := HandleEmbed(context.Background(), commandexec.Request{
		VaultPath: v.Path,
		Args:      map[string]any{"concurrency": 2},
		Progress: func(done, total int) {
			mu.Lock()
			progress = append(progress, done)
			mu.Unlock()
			if done > total {
				t.Errorf("progress %d/%d", done, total)
			}
		},
	})
	if !result.OK {
		t.Fatalf("embed failed: %#v", result.Error)
	}
	if embedder.MaxConcurrent() < 2 {
		t.Fatalf("max concurrent requests = %d, want at least 2", embedder.MaxConcurrent())
	}
	if got := embeddingCounts(t, result); !strings.HasPrefix(got, "cached=0 embedded=") || !strings.HasSuffix(got, " missing=0") {
		t.Fatalf("counts = %s", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(progress) == 0 {
		t.Fatal("no progress reports")
	}
	prev := 0
	for _, done := range progress {
		if done < prev {
			t.Fatalf("progress went backwards: %v", progress)
		}
		prev = done
	}
}

func TestEmbedConcurrencyOneStaysSerial(t *testing.T) {
	t.Parallel()
	v, embedder := newManyChunkVault(t, embedding.BatchSize*2+4)
	runReindex(t, v, nil)
	embedder.SetDelay(20 * time.Millisecond)
	runEmbed(t, v, map[string]any{"concurrency": 1})
	if embedder.MaxConcurrent() != 1 {
		t.Fatalf("max concurrent requests = %d, want 1", embedder.MaxConcurrent())
	}
}

func TestEmbedCancelsInFlightOnProviderFailure(t *testing.T) {
	t.Parallel()
	v, embedder := newManyChunkVault(t, embedding.BatchSize*2+4)
	runReindex(t, v, nil)
	embedder.SetDelay(80 * time.Millisecond)
	embedder.FailAfter(2)

	result := runEmbed(t, v, map[string]any{"concurrency": 2})
	if warningCodes(result) != "EMBEDDINGS_UNAVAILABLE" {
		t.Fatalf("warnings = %q, want EMBEDDINGS_UNAVAILABLE", warningCodes(result))
	}
	if embedder.Cancelled() == 0 {
		t.Fatal("provider failure did not cancel in-flight embedding requests")
	}
}

func TestEmbedConcurrentRejectedInputFallback(t *testing.T) {
	t.Parallel()
	v, embedder := newManyChunkVault(t, embedding.BatchSize+8)
	runReindex(t, v, nil)
	embedder.RejectText("note-03")

	result := runEmbed(t, v, map[string]any{"concurrency": 2})
	if warningCodes(result) != "EMBEDDINGS_INCOMPLETE" {
		t.Fatalf("warnings = %q, want EMBEDDINGS_INCOMPLETE", warningCodes(result))
	}
	counts, _ := result.Data.(map[string]interface{})
	if counts["missing"] != 1 {
		t.Fatalf("counts = %s, want one rejected text", embeddingCounts(t, result))
	}
}

func TestEmbedConcurrencyFlagValidation(t *testing.T) {
	t.Parallel()
	v, _ := newSemanticVault(t)
	runReindex(t, v, nil)

	for _, value := range []any{0, -1, 0.0} {
		result := HandleEmbed(context.Background(), commandexec.Request{
			VaultPath: v.Path,
			Args:      map[string]any{"concurrency": value},
		})
		if result.OK || result.Error == nil || result.Error.Code != codes.ErrInvalidInput {
			t.Fatalf("concurrency %v error = %#v, want INVALID_INPUT", value, result.Error)
		}
	}

	if got := embeddingCounts(t, runEmbed(t, v, map[string]any{"concurrency": 1})); got != "cached=0 embedded=5 missing=0" {
		t.Fatalf("concurrency 1: %s", got)
	}
}

func TestEmbedRestartsOnModelChangeBeforeConcurrentBatches(t *testing.T) {
	t.Parallel()
	v, embedder := newManyChunkVault(t, embedding.BatchSize+8)
	runReindex(t, v, nil)
	runEmbed(t, v, map[string]any{"concurrency": 2})
	embedder.TakeTexts()

	embedder.SetModel("fake-2")
	for i := 0; i < embedding.BatchSize+2; i++ {
		v.WriteFile(fmt.Sprintf("notes/new%02d.md", i), fmt.Sprintf("fresh note %d\n", i))
	}
	runReindex(t, v, nil)

	result := runEmbed(t, v, map[string]any{"concurrency": 2})
	if !result.OK {
		t.Fatalf("embed after model change failed: %#v", result.Error)
	}
	counts, _ := result.Data.(map[string]interface{})
	if counts["missing"] != 0 || counts["model"] != "fake-2" {
		t.Fatalf("after model change: %#v", result.Data)
	}
}
