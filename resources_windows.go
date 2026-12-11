package main

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// GetProcessTimes reports durations in 100 ns units.
const defaultClockTicks = 10000000

var resourcePSAPI = windows.NewLazySystemDLL("psapi.dll")

var resourceGetProcessMemoryInfo = resourcePSAPI.NewProc("GetProcessMemoryInfo")

// Matches the Windows PROCESS_MEMORY_COUNTERS structure.
// SIZE_T fields use uintptr to preserve the native layout
// on both 32-bit and 64-bit systems.
type windowsProcessMemoryCounters struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

func detectClockTicks() float64 {
	return defaultClockTicks
}

// FILETIME durations must not be interpreted as dates.
func resourceFiletimeTicks(value windows.Filetime) uint64 {
	return uint64(value.HighDateTime)<<32 |
		uint64(value.LowDateTime)
}

func readProcCounters(pid int) (uint64, uint64, error) {
	if pid <= 0 || uint64(pid) > uint64(^uint32(0)) {
		return 0, 0, fmt.Errorf("invalid process PID")
	}

	handle, err := windows.OpenProcess(
		windows.PROCESS_QUERY_LIMITED_INFORMATION,
		false,
		uint32(pid),
	)

	if err != nil {
		return 0, 0, fmt.Errorf("open process: %w", err)
	}

	defer windows.CloseHandle(handle)

	var creation windows.Filetime
	var exit windows.Filetime
	var kernel windows.Filetime
	var user windows.Filetime

	if err := windows.GetProcessTimes(
		handle,
		&creation,
		&exit,
		&kernel,
		&user,
	); err != nil {
		return 0, 0, fmt.Errorf("read process times: %w", err)
	}

	var memory windowsProcessMemoryCounters

	memory.CB = uint32(unsafe.Sizeof(memory))

	if err := resourceGetProcessMemoryInfo.Find(); err != nil {
		return 0, 0, fmt.Errorf(
			"resolve process memory API: %w",
			err,
		)
	}

	ok, _, callErr := resourceGetProcessMemoryInfo.Call(
		uintptr(handle),
		uintptr(unsafe.Pointer(&memory)),
		uintptr(memory.CB),
	)

	if ok == 0 {
		return 0, 0, fmt.Errorf(
			"read process memory: %v",
			callErr,
		)
	}

	ticks := resourceFiletimeTicks(kernel) +
		resourceFiletimeTicks(user)

	return ticks, uint64(memory.WorkingSetSize), nil
}
