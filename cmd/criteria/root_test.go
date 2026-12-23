// CLI root wiring tests: pin the registered subcommand surface.
package main

import (
	"strings"
	"testing"
)

// TestRunAliasNotRegistered pins the removal of the deprecated
// `criteria run` alias (removed in favor of `criteria apply --server`).
// It also requires the live `apply` command so a broken root wiring
// cannot pass by registering nothing at all.
func TestRunAliasNotRegistered(t *testing.T) {
	root := newRootCmd()
	haveApply := false
	for _, c := range root.Commands() {
		if c.Name() == "run" {
			t.Fatalf("`criteria run` is registered; it was removed — do not re-add the alias without a deprecation cycle")
		}
		if c.Name() == "apply" {
			haveApply = true
		}
	}
	if !haveApply {
		t.Fatal("root command does not register `apply`; root wiring is broken")
	}
}

// TestRunAliasIsUnknownCommand verifies that invoking the removed alias
// fails at the parser level (unknown command) instead of running anything.
func TestRunAliasIsUnknownCommand(t *testing.T) {
	root := newRootCmd()
	var out strings.Builder
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"run", "--workflow", "workflow.hcl", "--server", "http://localhost:8080"})
	if err := root.Execute(); err == nil {
		t.Fatal("criteria run executed; want an unknown-command error after removal")
	} else if !strings.Contains(err.Error(), "unknown command") {
		t.Fatalf("want unknown-command error, got: %v", err)
	}
	if strings.Contains(out.String(), "deprecated") {
		t.Fatalf("removed alias wrote unexpected output: %q", out.String())
	}
}
