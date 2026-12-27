//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

type fsUsageInfo struct {
	TotalKB uint64
	UsedKB  uint64
	AvailKB uint64
}

// fsUsageKB returns total/used/available space on the filesystem holding path.
func fsUsageKB(path string) (fsUsageInfo, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return fsUsageInfo{}, err
	}
	bsize := uint64(st.Bsize)
	if bsize == 0 {
		bsize = 4096
	}
	total := uint64(st.Blocks) * bsize / 1024
	avail := uint64(st.Bavail) * bsize / 1024
	used := total - avail
	return fsUsageInfo{TotalKB: total, UsedKB: used, AvailKB: avail}, nil
}

// findProcess scans /proc for the first process whose argv matches.
func findProcess(match func(argv []string) bool) (pid int, rssKB uint64, ok bool) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0, 0, false
	}
	for _, e := range entries {
		p, err := strconv.Atoi(e.Name())
		if err != nil || p <= 0 {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil || len(raw) == 0 {
			continue
		}
		argv := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
		if !match(argv) {
			continue
		}
		return p, readProcRSS(p), true
	}
	return 0, 0, false
}

func readProcRSS(pid int) uint64 {
	raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "status"))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			f := strings.Fields(line)
			if len(f) >= 2 {
				v, _ := strconv.ParseUint(f[1], 10, 64)
				return v
			}
		}
	}
	return 0
}
