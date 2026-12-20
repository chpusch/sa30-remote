//go:build !windows

package main

// enableVT: Terminals auf macOS und Linux verstehen Farbcodes.
func enableVT() bool { return true }
