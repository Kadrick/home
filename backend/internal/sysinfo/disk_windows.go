package sysinfo

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func diskOf(path string) (Disk, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return Disk{}, err
	}
	var free, total, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree); err != nil {
		return Disk{}, err
	}
	return Disk{Total: total, Free: free, Volume: strings.ToUpper(filepath.VolumeName(path))}, nil
}
