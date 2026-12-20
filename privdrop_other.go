//go:build !linux

package main

// dropPrivileges ist nur im Linux-Container nötig.
func dropPrivileges(string) {}
