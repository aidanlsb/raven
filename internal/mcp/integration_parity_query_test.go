//go:build integration

package mcp_test

import (
	"testing"

	"github.com/aidanlsb/raven/internal/testutil"
)

func runMCPParityQueryTests(t *testing.T, binary string) {
	t.Run("query_full", func(t *testing.T) {
		vMCP := testutil.NewTestVault(t).
			WithSchema(testutil.PersonProjectSchema()).
			WithFile("projects/alpha.md", `---
type: project
status: active
---
# Alpha
`).
			WithFile("projects/beta.md", `---
type: project
status: paused
---
# Beta
`).
			Build()
		vCLI := testutil.NewTestVault(t).
			WithSchema(testutil.PersonProjectSchema()).
			WithFile("projects/alpha.md", `---
type: project
status: active
---
# Alpha
`).
			WithFile("projects/beta.md", `---
type: project
status: paused
---
# Beta
`).
			Build()
		server := newTestServer(t, vMCP.Path, binary)

		vMCP.RunCLI("reindex").MustSucceed(t)
		vCLI.RunCLI("reindex").MustSucceed(t)

		mcpResult := server.callTool("query", map[string]interface{}{
			"query_string": "type:project .status==active",
			"limit":        10,
			"offset":       0,
		})
		cliResult := vCLI.RunCLI("query", "type:project .status==active", "--limit", "10", "--offset", "0")

		assertEnvelopeParity(t, mcpResult, cliResult, []string{"query_kind", "type", "items", "total", "returned", "offset", "limit", "has_more"})
	})

	t.Run("query_membership", func(t *testing.T) {
		files := map[string]string{
			"people/ada.md":     "---\ntype: person\nname: Ada\nemail: ada@example.com\n---\n",
			"people/bob.md":     "---\ntype: person\nname: Bob\n---\n",
			"projects/alpha.md": "---\ntype: project\ntitle: Alpha\nstatus: active\nowner: people/ada\n---\n",
			"projects/beta.md":  "---\ntype: project\ntitle: Beta\nstatus: paused\nowner: people/bob\n---\nAda reviews [[people/ada]].\n",
			"projects/gamma.md": "---\ntype: project\ntitle: Gamma\nstatus: done\n---\n",
		}
		build := func() *testutil.TestVault {
			v := testutil.NewTestVault(t).WithSchema(testutil.PersonProjectSchema())
			for path, content := range files {
				v = v.WithFile(path, content)
			}
			return v.Build()
		}
		vMCP, vCLI := build(), build()
		server := newTestServer(t, vMCP.Path, binary)
		vMCP.RunCLI("reindex").MustSucceed(t)
		vCLI.RunCLI("reindex").MustSucceed(t)

		valid := `type:project oneof(.owner, type:person exists(.email))`
		mcpResult := server.callTool("query", map[string]interface{}{"query_string": valid})
		cliResult := vCLI.RunCLI("query", valid)
		cliResult.MustSucceed(t)
		cliResult.AssertResultCount(t, "items", 1)
		assertEnvelopeParity(t, mcpResult, cliResult, []string{"query_kind", "type", "items", "total", "returned"})

		invalid := `type:project oneof(.owner, type:project)`
		mcpResult = server.callTool("query", map[string]interface{}{"query_string": invalid})
		cliResult = vCLI.RunCLI("query", invalid)
		cliResult.MustFail(t, "QUERY_INVALID")
		assertEnvelopeParity(t, mcpResult, cliResult, nil)
	})

	t.Run("query_apply_object_preview", func(t *testing.T) {
		vMCP := testutil.NewTestVault(t).
			WithSchema(testutil.PersonProjectSchema()).
			WithFile("projects/alpha.md", `---
type: project
status: active
---
# Alpha
`).
			WithFile("projects/beta.md", `---
type: project
status: paused
---
# Beta
`).
			Build()
		vCLI := testutil.NewTestVault(t).
			WithSchema(testutil.PersonProjectSchema()).
			WithFile("projects/alpha.md", `---
type: project
status: active
---
# Alpha
`).
			WithFile("projects/beta.md", `---
type: project
status: paused
---
# Beta
`).
			Build()
		server := newTestServer(t, vMCP.Path, binary)

		vMCP.RunCLI("reindex").MustSucceed(t)
		vCLI.RunCLI("reindex").MustSucceed(t)

		mcpResult := server.callTool("query", map[string]interface{}{
			"query_string": "type:project .status==active",
			"apply":        []interface{}{"set status=done"},
		})
		cliResult := vCLI.RunCLI("query", "type:project .status==active", "--apply", "set status=done")

		assertEnvelopeParity(t, mcpResult, cliResult, []string{"preview", "action", "items", "skipped", "total", "fields"})
		vMCP.AssertFileContains("projects/alpha.md", "status: active")
		vMCP.AssertFileNotContains("projects/alpha.md", "status: done")
		vCLI.AssertFileContains("projects/alpha.md", "status: active")
		vCLI.AssertFileNotContains("projects/alpha.md", "status: done")
	})

	t.Run("query_apply_trait_confirm", func(t *testing.T) {
		taskFile := `---
type: page
---
# Task 1

- @priority(low) First task
- @priority(low) Second task
`
		vMCP := testutil.NewTestVault(t).
			WithSchema(testutil.PersonProjectSchema()).
			WithFile("tasks/task1.md", taskFile).
			Build()
		vCLI := testutil.NewTestVault(t).
			WithSchema(testutil.PersonProjectSchema()).
			WithFile("tasks/task1.md", taskFile).
			Build()
		server := newTestServer(t, vMCP.Path, binary)

		vMCP.RunCLI("reindex").MustSucceed(t)
		vCLI.RunCLI("reindex").MustSucceed(t)

		mcpResult := server.callTool("query", map[string]interface{}{
			"query_string": "trait:priority .value==low",
			"apply":        []interface{}{"update priority high"},
			"confirm":      true,
		})
		cliResult := vCLI.RunCLI("query", "trait:priority .value==low", "--apply", "update priority high", "--confirm")

		assertEnvelopeParity(t, mcpResult, cliResult, []string{"action", "items", "total", "modified", "skipped", "errors"})
	})

	t.Run("query_saved_list", func(t *testing.T) {
		vMCP := testutil.NewTestVault(t).WithSchema(testutil.MinimalSchema()).Build()
		vCLI := testutil.NewTestVault(t).WithSchema(testutil.MinimalSchema()).Build()
		server := newTestServer(t, vMCP.Path, binary)

		vMCP.RunCLI("query", "saved", "set", "overdue", "trait:due .value<today", "--description", "Overdue tasks").MustSucceed(t)
		vCLI.RunCLI("query", "saved", "set", "overdue", "trait:due .value<today", "--description", "Overdue tasks").MustSucceed(t)

		mcpResult := server.callTool("query_saved_list", map[string]interface{}{})
		cliResult := vCLI.RunCLI("query", "saved", "list")

		assertEnvelopeParity(t, mcpResult, cliResult, []string{"queries"})
	})

	t.Run("query_saved_get", func(t *testing.T) {
		vMCP := testutil.NewTestVault(t).WithSchema(testutil.MinimalSchema()).Build()
		vCLI := testutil.NewTestVault(t).WithSchema(testutil.MinimalSchema()).Build()
		server := newTestServer(t, vMCP.Path, binary)

		vMCP.RunCLI("query", "saved", "set", "overdue", "trait:due .value<today", "--description", "Overdue tasks").MustSucceed(t)
		vCLI.RunCLI("query", "saved", "set", "overdue", "trait:due .value<today", "--description", "Overdue tasks").MustSucceed(t)

		mcpResult := server.callTool("query_saved_get", map[string]interface{}{
			"name": "overdue",
		})
		cliResult := vCLI.RunCLI("query", "saved", "get", "overdue")

		assertEnvelopeParity(t, mcpResult, cliResult, []string{"name", "query", "args", "description"})
	})

	t.Run("query_saved_set", func(t *testing.T) {
		vMCP := testutil.NewTestVault(t).WithSchema(testutil.MinimalSchema()).Build()
		vCLI := testutil.NewTestVault(t).WithSchema(testutil.MinimalSchema()).Build()
		server := newTestServer(t, vMCP.Path, binary)

		mcpResult := server.callTool("query_saved_set", map[string]interface{}{
			"name":         "overdue",
			"query_string": "trait:due .value<today",
			"description":  "Overdue tasks",
		})
		cliResult := vCLI.RunCLI("query", "saved", "set", "overdue", "trait:due .value<today", "--description", "Overdue tasks")

		assertEnvelopeParity(t, mcpResult, cliResult, []string{"name", "query", "args", "description", "status"})
	})

	t.Run("query_saved_remove", func(t *testing.T) {
		vMCP := testutil.NewTestVault(t).WithSchema(testutil.MinimalSchema()).Build()
		vCLI := testutil.NewTestVault(t).WithSchema(testutil.MinimalSchema()).Build()
		server := newTestServer(t, vMCP.Path, binary)

		vMCP.RunCLI("query", "saved", "set", "overdue", "trait:due .value<today").MustSucceed(t)
		vCLI.RunCLI("query", "saved", "set", "overdue", "trait:due .value<today").MustSucceed(t)

		mcpResult := server.callTool("query_saved_remove", map[string]interface{}{
			"name": "overdue",
		})
		cliResult := vCLI.RunCLI("query", "saved", "remove", "overdue")

		assertEnvelopeParity(t, mcpResult, cliResult, []string{"name", "removed"})
	})
}
