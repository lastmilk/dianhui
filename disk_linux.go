package main

import "syscall"

func storageAvailable(path string) bool {
	var stats syscall.Statfs_t
	if syscall.Statfs(path, &stats) != nil || stats.Blocks == 0 {
		return false
	}
	return float64(stats.Bavail)/float64(stats.Blocks) > 0.20
}
