//go:build !linux

package player

func newMPVTap(string) mpvTap { return nil }
