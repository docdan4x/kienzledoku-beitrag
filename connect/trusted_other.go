//go:build !linux

package main

func trustedPaths(path string) bool { return false }
