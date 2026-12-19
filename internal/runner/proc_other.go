//go:build !unix

package runner

import "os/exec"

// isolateProcessGroup is a no-op where process groups are unavailable; the
// default cancellation kills the direct child and WaitDelay bounds the rest.
func isolateProcessGroup(*exec.Cmd) {}
