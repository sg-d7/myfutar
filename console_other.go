//go:build !windows

package main

// ownConsole csak Windowson értelmezett.
func ownConsole() bool { return false }
