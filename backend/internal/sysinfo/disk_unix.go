//go:build !windows

package sysinfo

import (
	"strconv"

	"golang.org/x/sys/unix"
)

func diskOf(path string) (Disk, error) {
	var fs unix.Statfs_t
	if err := unix.Statfs(path, &fs); err != nil {
		return Disk{}, err
	}
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		return Disk{}, err
	}
	size := uint64(fs.Bsize)
	return Disk{
		Total:  uint64(fs.Blocks) * size,
		Free:   uint64(fs.Bavail) * size,
		Volume: strconv.FormatUint(uint64(st.Dev), 10),
	}, nil
}
