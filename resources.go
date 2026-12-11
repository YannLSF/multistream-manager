package main

import (
	"os"
	"time"
)

type ProcessResources struct {
	PID        int     `json:"pid,omitempty"`
	CPUPercent float64 `json:"cpu_percent"`
	RSSBytes   uint64  `json:"rss_bytes"`
}

type ResourceSummary struct {
	MetricsComplete      bool             `json:"metrics_complete"`
	SourceLive           ProcessResources `json:"source_live"`
	SourceLiveReaders    int              `json:"source_live_readers"`
	SourceLiveMaxReaders int              `json:"source_live_max_readers"`
	SourceLiveSampled    int              `json:"source_live_sampled"`
	MetricsAvailable     bool             `json:"metrics_available"`
	Manager              ProcessResources `json:"manager"`
	Forwards             ProcessResources `json:"forwards"`
	Previews             ProcessResources `json:"previews"`
	Total                ProcessResources `json:"total"`
	UpdatedAt            time.Time        `json:"updated_at,omitempty"`
}

type procCPUSample struct {
	LiveProcess *sourceLiveTrackedProcess
	Ticks       uint64
	At          time.Time
}

func addResources(dst *ProcessResources, src ProcessResources) {
	dst.CPUPercent += src.CPUPercent
	dst.RSSBytes += src.RSSBytes
}

func (a *App) sampleResources() {
	a.sampleResourcesWith(
		time.Now(),
		readProcCounters,
	)
}

func (a *App) sampleResourcesWith(
	now time.Time,
	readCounters func(int) (uint64, uint64, error),
) {
	a.mu.Lock()
	forwardPIDs := make(map[string]int, len(a.processes))
	for id, ps := range a.processes {
		if ps != nil && ps.cmd != nil && ps.cmd.Process != nil {
			forwardPIDs[id] = ps.cmd.Process.Pid
		}
	}
	previewPIDs := make(map[string]int, len(a.previews))
	for id, ps := range a.previews {
		if ps != nil && ps.cmd != nil && ps.cmd.Process != nil {
			previewPIDs[id] = ps.cmd.Process.Pid
		}
	}
	prev := a.resourcePrev
	if prev == nil {
		prev = make(map[int]procCPUSample)
	}
	clockTicks := a.clockTicks
	if clockTicks <= 0 {
		clockTicks = defaultClockTicks
	}
	a.mu.Unlock()

	liveProcesses := a.sourceLiveProcesses.snapshot()

	current := make(map[int]procCPUSample)

	sampleOne := func(
		pid int,
		liveProcess *sourceLiveTrackedProcess,
	) ProcessResources {
		ticks, rss, err := readCounters(pid)
		if err != nil {
			return ProcessResources{PID: pid}
		}
		res := ProcessResources{PID: pid, RSSBytes: rss}
		current[pid] = procCPUSample{
			Ticks:       ticks,
			At:          now,
			LiveProcess: liveProcess,
		}
		if p, ok := prev[pid]; ok &&
			p.LiveProcess == liveProcess &&
			ticks >= p.Ticks {
			elapsed := now.Sub(p.At).Seconds()
			if elapsed > 0 {
				res.CPUPercent = (float64(ticks-p.Ticks) / clockTicks) / elapsed * 100
				if res.CPUPercent < 0 {
					res.CPUPercent = 0
				}
			}
		}
		return res
	}

	manager := sampleOne(os.Getpid(), nil)
	_, metricsAvailable := current[os.Getpid()]
	byDest := make(map[string]ProcessResources, len(forwardPIDs))
	forwards := ProcessResources{}
	for id, pid := range forwardPIDs {
		res := sampleOne(pid, nil)
		byDest[id] = res
		addResources(&forwards, res)
	}
	byPreview := make(map[string]ProcessResources, len(previewPIDs))
	previews := ProcessResources{}
	for id, pid := range previewPIDs {
		res := sampleOne(pid, nil)
		byPreview[id] = res
		addResources(&previews, res)
	}
	sourceLive := ProcessResources{}
	sourceLiveSampled := 0

	for _, process := range liveProcesses {
		res := sampleOne(process.pid, process)

		if !a.sourceLiveProcesses.isCurrent(process) {
			delete(current, process.pid)
			continue
		}

		if _, ok := current[process.pid]; ok {
			sourceLiveSampled++
		}

		addResources(&sourceLive, res)
	}

	total := ProcessResources{}
	addResources(&total, manager)
	addResources(&total, forwards)
	addResources(&total, previews)
	addResources(&total, sourceLive)

	expectedSamples := 1 +
		len(forwardPIDs) +
		len(previewPIDs) +
		len(liveProcesses)

	metricsComplete := metricsAvailable &&
		len(current) == expectedSamples

	a.mu.Lock()
	a.resourcePrev = current
	a.resourceByDest = byDest
	a.resourceByPreview = byPreview
	a.resources = ResourceSummary{
		Manager:              manager,
		Forwards:             forwards,
		Previews:             previews,
		SourceLive:           sourceLive,
		SourceLiveReaders:    len(liveProcesses),
		SourceLiveMaxReaders: sourceLiveMaxReaders,
		SourceLiveSampled:    sourceLiveSampled,
		MetricsAvailable:     metricsAvailable,
		MetricsComplete:      metricsComplete,
		Total:                total,
		UpdatedAt:            now,
	}
	a.mu.Unlock()
}
