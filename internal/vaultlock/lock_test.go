package vaultlock

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestAcquireVaultSerializes(t *testing.T) {
	t.Parallel()

	vaultPath := t.TempDir()
	release, err := AcquireVault(vaultPath)
	if err != nil {
		t.Fatalf("AcquireVault: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		second, err := AcquireVault(vaultPath)
		if err != nil {
			done <- err
			return
		}
		second()
		done <- nil
	}()

	select {
	case err := <-done:
		t.Fatalf("second lock completed before release: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	release()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("second AcquireVault: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("second AcquireVault did not complete after release")
	}
}

func TestBeginMutationConcurrentIncrements(t *testing.T) {
	t.Parallel()

	vaultPath := t.TempDir()
	path := filepath.Join(vaultPath, "note.md")
	if err := os.WriteFile(path, []byte("0"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	const n = 16
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			release, err := BeginMutation(vaultPath, path)
			if err != nil {
				errs <- err
				return
			}
			defer release()
			content, err := os.ReadFile(path)
			if err != nil {
				errs <- err
				return
			}
			next := string(content) + "x"
			if err := os.WriteFile(path, []byte(next), 0o644); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent mutation: %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(got) != 1+n {
		t.Fatalf("lost updates: got %q (%d bytes), want %d bytes", got, len(got), 1+n)
	}
}
