package embedsvc

import (
	"testing"

	"github.com/aidanlsb/raven/internal/embedding"
	"github.com/aidanlsb/raven/internal/index"
)

func TestSortPendingByLengthTieBreak(t *testing.T) {
	t.Parallel()
	pending := []index.PendingChunk{
		{Hash: "c", Text: "bb"},
		{Hash: "a", Text: "a"},
		{Hash: "b", Text: "bb"},
		{Hash: "d", Text: "ccc"},
	}
	sortPendingByLength(pending)
	got := make([]string, len(pending))
	for i, chunk := range pending {
		got[i] = chunk.Hash
	}
	want := []string{"a", "b", "c", "d"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}

	again := []index.PendingChunk{
		{Hash: "d", Text: "ccc"},
		{Hash: "b", Text: "bb"},
		{Hash: "c", Text: "bb"},
		{Hash: "a", Text: "a"},
	}
	sortPendingByLength(again)
	for i := range pending {
		if pending[i] != again[i] {
			t.Fatalf("second sort = %#v, want %#v", again, pending)
		}
	}
}

func TestSplitBatchesAfterLengthSort(t *testing.T) {
	t.Parallel()
	pending := make([]index.PendingChunk, embedding.BatchSize+3)
	for i := range pending {
		pending[i] = index.PendingChunk{Hash: string(rune('a' + i%26)), Text: string(make([]byte, len(pending)-i))}
	}
	sortPendingByLength(pending)
	batches := splitBatches(pending)
	if len(batches) != 2 {
		t.Fatalf("batches = %d, want 2", len(batches))
	}
	if len(batches[0]) != embedding.BatchSize || len(batches[1]) != 3 {
		t.Fatalf("batch sizes = %d, %d", len(batches[0]), len(batches[1]))
	}
	prev := 0
	for _, batch := range batches {
		for _, chunk := range batch {
			if len(chunk.Text) < prev {
				t.Fatalf("length %d came after %d", len(chunk.Text), prev)
			}
			prev = len(chunk.Text)
		}
	}
}

func TestNormalizeConcurrency(t *testing.T) {
	t.Parallel()
	got, err := normalizeConcurrency(0)
	if err != nil || got != DefaultConcurrency {
		t.Fatalf("default = %d, %v", got, err)
	}
	got, err = normalizeConcurrency(1)
	if err != nil || got != 1 {
		t.Fatalf("one = %d, %v", got, err)
	}
	if _, err := normalizeConcurrency(-1); err == nil {
		t.Fatal("negative concurrency succeeded")
	}
}
