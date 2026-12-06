//go:build !linux

package main

func storageAvailable(string) bool {
	return true
}
