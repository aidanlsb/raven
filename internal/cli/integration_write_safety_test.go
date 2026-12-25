//go:build integration

package cli_test

import (
	"encoding/json"
	"os/exec"
	"strings"
	"sync"
	"testing"

	"github.com/aidanlsb/raven/internal/contenthash"
	"github.com/aidanlsb/raven/internal/testutil"
)

func TestIntegration_ReadJSONIncludesContentHash(t *testing.T) {
	t.Parallel()
	content := "---\ntype: person\nname: Bob\n---\n# Bob\n"
	v := testutil.NewTestVault(t).
		WithSchema(testutil.PersonProjectSchema()).
		WithFile("people/bob.md", content).
		Build()
	v.RunCLI("reindex").MustSucceed(t)

	result := v.RunCLI("read", "people/bob", "--raw")
	result.MustSucceed(t)
	got := result.DataString("content_hash")
	want := contenthash.Sum([]byte(content))
	if got != want {
		t.Fatalf("content_hash = %q, want %q", got, want)
	}
}

func TestIntegration_IfMatchSetAndConflict(t *testing.T) {
	t.Parallel()
	v := testutil.NewTestVault(t).
		WithSchema(testutil.PersonProjectSchema()).
		Build()
	created := v.RunCLI("new", "person", "Freya")
	created.MustSucceed(t)
	id := created.DataString("id")

	read := v.RunCLI("read", id, "--raw")
	read.MustSucceed(t)
	hash := read.DataString("content_hash")
	if hash == "" {
		t.Fatal("missing content_hash")
	}

	matched := v.RunCLI("set", id, "email=freya@example.com", "--if-match", hash)
	matched.MustSucceed(t)

	stale := v.RunCLI("set", id, "email=other@example.com", "--if-match", hash)
	stale.MustFail(t, "CONFLICT")
	if stale.Error == nil || stale.Error.Details["current_hash"] == nil {
		t.Fatalf("CONFLICT details missing current_hash: %#v", stale.Error)
	}
	current := v.ReadFile("people/freya.md")
	if !strings.Contains(current, "freya@example.com") {
		t.Fatalf("conflicted set mutated file: %q", current)
	}
	if strings.Contains(current, "other@example.com") {
		t.Fatalf("stale hash wrote new email: %q", current)
	}

	editRead := v.RunCLI("read", id, "--raw")
	editRead.MustSucceed(t)
	editHash := editRead.DataString("content_hash")
	v.RunCLI("edit", id, "Freya", "Freya Updated", "--if-match", editHash).MustSucceed(t)
	v.RunCLI("edit", id, "Freya Updated", "Nope", "--if-match", editHash).MustFail(t, "CONFLICT")
}

func TestIntegration_ConcurrentAddsDoNotLoseLines(t *testing.T) {
	t.Parallel()
	v := testutil.NewTestVault(t).
		WithSchema(testutil.MinimalSchema()).
		WithFile("notes/log.md", "---\ntype: page\n---\n# Log\n").
		Build()
	v.RunCLI("reindex").MustSucceed(t)

	binary := testutil.BuildCLI(t)
	const n = 8
	var wg sync.WaitGroup
	errs := make(chan string, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cmd := exec.Command(binary, "--vault-path", v.Path, "--json", "add", "--to", "notes/log.md", "line-"+strings.Repeat("x", i+1))
			out, err := cmd.CombinedOutput()
			if err != nil {
				errs <- string(out)
				return
			}
			var resp struct {
				OK bool `json:"ok"`
			}
			if jsonErr := json.Unmarshal(out, &resp); jsonErr != nil || !resp.OK {
				errs <- string(out)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Fatalf("concurrent add failed: %s", msg)
	}

	got := v.ReadFile("notes/log.md")
	for i := 0; i < n; i++ {
		want := "line-" + strings.Repeat("x", i+1)
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
}

func TestIntegration_AtomicWriteLeavesCompleteFile(t *testing.T) {
	t.Parallel()
	v := testutil.NewTestVault(t).
		WithSchema(testutil.PersonProjectSchema()).
		Build()
	created := v.RunCLI("new", "person", "Sif")
	created.MustSucceed(t)
	id := created.DataString("id")

	binary := testutil.BuildCLI(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 20; i++ {
			cmd := exec.Command(binary, "--vault-path", v.Path, "--json", "set", id, "email=sif@example.com")
			_ = cmd.Run()
		}
	}()

	for i := 0; i < 40; i++ {
		content := v.ReadFile("people/sif.md")
		if !strings.HasPrefix(content, "---\n") || !strings.Contains(content, "type: person") {
			t.Fatalf("reader saw incomplete file: %q", content)
		}
	}
	<-done
}
