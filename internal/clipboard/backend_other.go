//go:build !darwin && !windows

package clipboard

type unsupportedBackend struct{}

// NewBackend returns a stub backend for unsupported operating systems.
func NewBackend() Backend {
	return unsupportedBackend{}
}

func (unsupportedBackend) Supported() bool               { return false }
func (unsupportedBackend) ChangeCount() uint64           { return 0 }
func (unsupportedBackend) Read(int64) (Item, error)      { return Item{}, ErrUnsupported }
func (unsupportedBackend) Write(Item) error              { return ErrUnsupported }
