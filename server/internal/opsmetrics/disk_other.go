//go:build !linux

package opsmetrics

func diskUsage() *int64 { return nil }
