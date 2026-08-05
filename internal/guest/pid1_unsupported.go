//go:build !linux

package guest

func InitializePID1() error { return nil }
