//go:build !linux

package cataloghistory

func metadataBarrier(root string, dirs ...string) (*metadataFlush, error) { return nil, nil }
