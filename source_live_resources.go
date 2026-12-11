package main

import (
	"sort"
	"sync"
)

// Each registration has its own identity, even when a PID
// is reused by the operating system.
type sourceLiveTrackedProcess struct {
	pid int
}

// The zero value is ready to use.
// Never hold this mutex while reading process statistics
// or waiting for an FFmpeg process.
type sourceLiveProcessRegistry struct {
	mu        sync.Mutex
	processes map[int]*sourceLiveTrackedProcess
}

func (r *sourceLiveProcessRegistry) track(
	pid int,
) func() {
	if pid <= 0 {
		return func() {}
	}

	process := &sourceLiveTrackedProcess{
		pid: pid,
	}

	r.mu.Lock()

	if r.processes == nil {
		r.processes = make(
			map[int]*sourceLiveTrackedProcess,
		)
	}

	r.processes[pid] = process

	r.mu.Unlock()

	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()

		// An old cleanup must not remove a newer
		// registration using the same numeric PID.
		if r.processes[pid] == process {
			delete(r.processes, pid)
		}
	}
}

func (r *sourceLiveProcessRegistry) snapshot() []*sourceLiveTrackedProcess {
	r.mu.Lock()

	processes := make(
		[]*sourceLiveTrackedProcess,
		0,
		len(r.processes),
	)

	for _, process := range r.processes {
		processes = append(processes, process)
	}

	r.mu.Unlock()

	sort.Slice(processes, func(i, j int) bool {
		return processes[i].pid < processes[j].pid
	})

	return processes
}

func (r *sourceLiveProcessRegistry) isCurrent(
	process *sourceLiveTrackedProcess,
) bool {
	if process == nil {
		return false
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	return r.processes[process.pid] == process
}
