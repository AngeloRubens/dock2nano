//go:build !windows

package cmd

import "syscall"

// openNonblock makes the open of a pipe return at once.
const openNonblock = syscall.O_NONBLOCK
