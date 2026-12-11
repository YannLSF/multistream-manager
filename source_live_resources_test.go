package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestSourceLiveResourcesRegistry(t *testing.T) {
	var registry sourceLiveProcessRegistry

	if len(registry.snapshot()) != 0 {
		t.Fatal("registry must initially be empty")
	}

	releaseA := registry.track(1234)
	releaseB := registry.track(5678)

	processes := registry.snapshot()

	if len(processes) != 2 {
		t.Fatal("expected two processes")
	}

	if processes[0].pid != 1234 ||
		processes[1].pid != 5678 {
		t.Fatal("unexpected registered PIDs")
	}

	releaseA()
	releaseA()

	if len(registry.snapshot()) != 1 {
		t.Fatal("cleanup is not idempotent")
	}

	releaseB()

	if len(registry.snapshot()) != 0 {
		t.Fatal("registry leaked a process")
	}
}

func TestSourceLiveResourcesPIDReuse(t *testing.T) {
	var registry sourceLiveProcessRegistry

	releaseOld := registry.track(1234)

	old := registry.snapshot()[0]

	releaseNew := registry.track(1234)

	current := registry.snapshot()[0]

	if old == current {
		t.Fatal("process registration identity reused")
	}

	releaseOld()

	if registry.isCurrent(old) {
		t.Fatal("old registration still current")
	}

	if !registry.isCurrent(current) {
		t.Fatal("old cleanup removed new registration")
	}

	releaseNew()

	if len(registry.snapshot()) != 0 {
		t.Fatal("new registration not released")
	}
}

func TestSourceLiveResourcesConcurrentRegistry(t *testing.T) {
	var registry sourceLiveProcessRegistry
	var wg sync.WaitGroup

	for i := 0; i < 64; i++ {
		wg.Add(1)

		go func(pid int) {
			defer wg.Done()

			for j := 0; j < 20; j++ {
				release := registry.track(pid)

				for _, process := range registry.snapshot() {
					_ = registry.isCurrent(process)
				}

				release()
			}
		}(1000 + i)
	}

	wg.Wait()

	if len(registry.snapshot()) != 0 {
		t.Fatal("concurrent registry leaked processes")
	}
}

func TestSourceLiveResourcesAggregation(t *testing.T) {
	app := testLiveApp()
	app.clockTicks = 100

	managerPID := os.Getpid()
	firstPID := managerPID + 100000
	secondPID := managerPID + 100001

	releaseFirst := app.sourceLiveProcesses.track(firstPID)
	defer releaseFirst()

	releaseSecond := app.sourceLiveProcesses.track(secondPID)
	defer releaseSecond()

	ticks := map[int]uint64{
		managerPID: 100,
		firstPID:   200,
		secondPID:  300,
	}

	ram := map[int]uint64{
		managerPID: 100 * 1024,
		firstPID:   200 * 1024,
		secondPID:  300 * 1024,
	}

	read := func(pid int) (uint64, uint64, error) {
		value, ok := ticks[pid]

		if !ok {
			return 0, 0, fmt.Errorf("unknown PID")
		}

		return value, ram[pid], nil
	}

	now := time.Now()

	app.sampleResourcesWith(now, read)

	res := app.resources

	if res.SourceLiveReaders != 2 ||
		res.SourceLiveSampled != 2 ||
		res.SourceLiveMaxReaders != 4 ||
		!res.MetricsAvailable {
		t.Fatal("incorrect reader statistics", res)
	}

	if res.SourceLive.RSSBytes != 500*1024 {
		t.Fatal("incorrect cumulative live RAM")
	}

	if res.Total.RSSBytes != 600*1024 {
		t.Fatal("live RAM missing from total")
	}

	if res.Total.CPUPercent != 0 {
		t.Fatal("first sample must not invent CPU usage")
	}

	ticks[managerPID] += 50
	ticks[firstPID] += 100
	ticks[secondPID] += 50

	app.sampleResourcesWith(
		now.Add(2*time.Second),
		read,
	)

	res = app.resources

	if res.Manager.CPUPercent != 25 {
		t.Fatal("incorrect Manager CPU")
	}

	if res.SourceLive.CPUPercent != 75 {
		t.Fatal("incorrect Source Live CPU")
	}

	if res.Total.CPUPercent != 100 {
		t.Fatal("Source Live CPU missing from total")
	}

	releaseFirst()

	app.sampleResourcesWith(
		now.Add(4*time.Second),
		read,
	)

	res = app.resources

	if res.SourceLiveReaders != 1 ||
		res.SourceLiveSampled != 1 ||
		res.SourceLive.RSSBytes != 300*1024 {
		t.Fatal("stopped reader remains accounted for")
	}

	if _, ok := app.resourcePrev[firstPID]; ok {
		t.Fatal("obsolete CPU sample retained")
	}

	releaseSecond()

	app.sampleResourcesWith(
		now.Add(6*time.Second),
		read,
	)

	res = app.resources

	if res.SourceLiveReaders != 0 ||
		res.SourceLiveSampled != 0 ||
		res.SourceLive.CPUPercent != 0 ||
		res.SourceLive.RSSBytes != 0 {
		t.Fatal("resources not cleared after last reader")
	}
}

func TestSourceLiveResourcesReusedPIDCPU(t *testing.T) {
	app := testLiveApp()
	app.clockTicks = 100

	pid := os.Getpid() + 100000

	releaseOld := app.sourceLiveProcesses.track(pid)

	var ticks uint64 = 100

	read := func(p int) (uint64, uint64, error) {
		return ticks, 1024, nil
	}

	now := time.Now()

	app.sampleResourcesWith(now, read)

	releaseOld()

	releaseNew := app.sourceLiveProcesses.track(pid)
	defer releaseNew()

	ticks = 1000

	app.sampleResourcesWith(
		now.Add(time.Second),
		read,
	)

	if app.resources.SourceLive.CPUPercent != 0 {
		t.Fatal("CPU delta crossed process registrations")
	}
}

func TestSourceLiveResourcesUnavailableCounters(t *testing.T) {
	app := testLiveApp()

	release := app.sourceLiveProcesses.track(
		os.Getpid() + 100000,
	)
	defer release()

	app.sampleResourcesWith(
		time.Now(),
		func(pid int) (uint64, uint64, error) {
			return 0, 0, fmt.Errorf("counters unavailable")
		},
	)

	res := app.resources

	if res.MetricsAvailable {
		t.Fatal("unavailable counters reported available")
	}

	if res.SourceLiveReaders != 1 {
		t.Fatal("reader count must not depend on counters")
	}

	if res.SourceLiveSampled != 0 {
		t.Fatal("unavailable reader marked as sampled")
	}
}

func TestSourceLiveResourcesPartialSample(t *testing.T) {
	app := testLiveApp()

	managerPID := os.Getpid()
	readerPID := managerPID + 100000

	release := app.sourceLiveProcesses.track(readerPID)
	defer release()

	app.sampleResourcesWith(
		time.Now(),
		func(pid int) (uint64, uint64, error) {
			if pid == managerPID {
				return 100, 1024, nil
			}

			return 0, 0, fmt.Errorf("process unavailable")
		},
	)

	if !app.resources.MetricsAvailable {
		t.Fatal("Manager counters should be available")
	}

	if app.resources.SourceLiveReaders != 1 ||
		app.resources.SourceLiveSampled != 0 {
		t.Fatal("incomplete sample not reported")
	}
}

func TestSourceLiveResourcesJSON(t *testing.T) {
	data, err := json.Marshal(ResourceSummary{
		SourceLive: ProcessResources{
			CPUPercent: 1.5,
			RSSBytes:   2048,
		},
		SourceLiveReaders:    2,
		SourceLiveMaxReaders: 4,
		SourceLiveSampled:    2,
		MetricsAvailable:     true,
	})

	if err != nil {
		t.Fatal(err)
	}

	var object map[string]any

	if err := json.Unmarshal(data, &object); err != nil {
		t.Fatal(err)
	}

	for _, key := range []string{
		"manager",
		"forwards",
		"previews",
		"source_live",
		"source_live_readers",
		"source_live_max_readers",
		"source_live_sampled",
		"metrics_available",
		"total",
	} {
		if _, ok := object[key]; !ok {
			t.Fatal("missing JSON field", key)
		}
	}

	if object["source_live_readers"] != float64(2) ||
		object["source_live_max_readers"] != float64(4) ||
		object["metrics_available"] != true {
		t.Fatal("incorrect JSON resource values")
	}
}

func TestSourceLiveResourcesProcessLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix process fixture")
	}

	app := testLiveApp()

	fake := filepath.Join(
		t.TempDir(),
		"fake-ffmpeg",
	)

	script := "#!/bin/sh\n" +
		"printf 'FLV\\001\\005\\000\\000\\000\\011\\000\\000\\000\\000'\n" +
		"exec sleep 60\n"

	if err := os.WriteFile(
		fake,
		[]byte(script),
		0700,
	); err != nil {
		t.Fatal(err)
	}

	app.settings.FFmpegBin = fake

	streams := newSourceLiveServer(
		app,
		context.Background(),
	)

	server := httptest.NewServer(
		http.HandlerFunc(streams.serveHTTP),
	)

	defer server.Close()
	defer streams.close()

	client := &http.Client{
		Timeout: 10 * time.Second,
	}

	resp, err := client.Get(
		server.URL + testLiveQuery,
	)

	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatal("stream startup failed", resp.StatusCode)
	}

	header := make([]byte, 13)

	if _, err := io.ReadFull(resp.Body, header); err != nil {
		t.Fatal(err)
	}

	processes := app.sourceLiveProcesses.snapshot()

	if len(processes) != 1 || processes[0].pid <= 0 {
		t.Fatal("running process not registered")
	}

	resp.Body.Close()

	deadline := time.Now().Add(5 * time.Second)

	for {
		if len(app.sourceLiveProcesses.snapshot()) == 0 {
			break
		}

		if time.Now().After(deadline) {
			t.Fatal("process registration not released")
		}

		time.Sleep(25 * time.Millisecond)
	}
}
