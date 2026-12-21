package opsmetrics

import "syscall"

func diskUsage() *int64 {
	var stats syscall.Statfs_t
	if syscall.Statfs("/", &stats) != nil || stats.Blocks == 0 || stats.Bavail > stats.Blocks {
		return nil
	}
	return new(int64((stats.Blocks - stats.Bavail) * 1000 / stats.Blocks))
}
