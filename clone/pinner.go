//go:build go1.21

package clone

import "runtime"

// pinner keeps the memory it pins from being moved by the garbage collector.
type pinner = runtime.Pinner
