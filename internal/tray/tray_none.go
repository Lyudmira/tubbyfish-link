//go:build darwin && !cgo

package tray

func Run(c Controller) error { return ErrUnavailable }
