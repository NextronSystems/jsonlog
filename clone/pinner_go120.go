//go:build !go1.21

package clone

// pinner does nothing: runtime.Pinner only exists as of Go 1.21,
// and the garbage collector of older Go versions does not move heap objects.
type pinner struct{}

func (*pinner) Pin(any) {}

func (*pinner) Unpin() {}
