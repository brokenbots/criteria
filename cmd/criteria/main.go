// Criteria CLI entrypoint.
package main

import (
	"fmt"
	"os"

	"github.com/brokenbots/criteria/internal/adapter/environment/sandbox"
	"github.com/brokenbots/criteria/internal/cli"
)

func main() {
	// Sandbox shim entry point: if the criteria binary is re-exec'd
	// as a pre-exec wrapper for a sandboxed adapter, apply the
	// restrictions and jump to the real adapter binary before any
	// CLI logic runs.
	if ran, err := sandbox.RunIfEnv(); ran {
		if err != nil {
			fmt.Fprintln(os.Stderr, "sandbox shim failed:", err)
			os.Exit(125)
		}
		// Should not reach here — RunIfEnv calls syscall.Exec.
		os.Exit(0)
	} else if err != nil {
		fmt.Fprintln(os.Stderr, "sandbox shim check failed:", err)
		os.Exit(125)
	}

	root := newRootCmd()
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if code := cli.OSErrorCode(err); code > 0 {
			os.Exit(code)
		}
		os.Exit(1)
	}
}
