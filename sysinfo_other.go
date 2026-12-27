//go:build !linux

package main

import "errors"

type fsUsageInfo struct {
	TotalKB uint64
	UsedKB  uint64
	AvailKB uint64
}

func fsUsageKB(path string) (fsUsageInfo, error) {
	return fsUsageInfo{}, errors.New("fs usage not supported on this OS")
}

func findProcess(match func(argv []string) bool) (pid int, rssKB uint64, ok bool) {
	return 0, 0, false
}
