package main

import (
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"
)

func TestResourceNativeCounters(t *testing.T) {
	if runtime.GOOS != "linux" &&
		runtime.GOOS != "windows" {
		t.Skip("native counters unavailable on this OS")
	}

	pid := os.Getpid()

	ticksA, ramA, err := readProcCounters(pid)

	if err != nil {
		t.Fatal(err)
	}

	if ramA == 0 {
		t.Fatal("current process has no measured resident memory")
	}

	ticksB, ramB, err := readProcCounters(pid)

	if err != nil {
		t.Fatal(err)
	}

	if ticksB < ticksA {
		t.Fatal("CPU counters decreased")
	}

	if ramB == 0 {
		t.Fatal("second RAM sample unavailable")
	}

	if detectClockTicks() <= 0 {
		t.Fatal("invalid clock tick frequency")
	}

	if runtime.GOOS == "windows" &&
		detectClockTicks() != 10000000 {
		t.Fatal("incorrect Windows clock tick frequency")
	}
}

func TestResourceNativeInvalidPID(t *testing.T) {
	if _, _, err := readProcCounters(-1); err == nil {
		t.Fatal("invalid PID unexpectedly accepted")
	}
}

func TestResourceNativeManagerSample(t *testing.T) {
	if runtime.GOOS != "linux" &&
		runtime.GOOS != "windows" {
		t.Skip("native counters unavailable on this OS")
	}

	app := testLiveApp()

	app.clockTicks = detectClockTicks()
	app.sampleResources()

	res := app.resources

	if !res.MetricsAvailable ||
		!res.MetricsComplete {
		t.Fatal("native Manager measurements unavailable", res)
	}

	if res.Manager.RSSBytes == 0 {
		t.Fatal("native Manager RAM unavailable")
	}

	if res.Total.RSSBytes != res.Manager.RSSBytes {
		t.Fatal("unexpected RAM accounting")
	}

	if res.SourceLiveReaders != 0 ||
		res.SourceLiveSampled != 0 {
		t.Fatal("unexpected live readers")
	}
}

func TestSourceLiveResourcesMetricsCompleteness(t *testing.T) {
	app := testLiveApp()

	managerPID := os.Getpid()
	readerPID := managerPID + 100000

	release := app.sourceLiveProcesses.track(readerPID)
	defer release()

	now := time.Now()

	complete := func(pid int) (uint64, uint64, error) {
		return 100, 2048, nil
	}

	partial := func(pid int) (uint64, uint64, error) {
		if pid == managerPID {
			return 100, 2048, nil
		}

		return 0, 0, fmt.Errorf("reader unavailable")
	}

	unavailable := func(pid int) (uint64, uint64, error) {
		return 0, 0, fmt.Errorf("counter unavailable")
	}

	app.sampleResourcesWith(now, complete)

	if !app.resources.MetricsAvailable ||
		!app.resources.MetricsComplete {
		t.Fatal("complete sample not reported")
	}

	app.sampleResourcesWith(
		now.Add(time.Second),
		partial,
	)

	if !app.resources.MetricsAvailable ||
		app.resources.MetricsComplete {
		t.Fatal("partial sample not reported")
	}

	if app.resources.SourceLiveReaders != 1 ||
		app.resources.SourceLiveSampled != 0 {
		t.Fatal("incorrect partial reader accounting")
	}

	app.sampleResourcesWith(
		now.Add(2*time.Second),
		unavailable,
	)

	if app.resources.MetricsAvailable ||
		app.resources.MetricsComplete {
		t.Fatal("unavailable sample reported available")
	}

	release()

	app.sampleResourcesWith(
		now.Add(3*time.Second),
		complete,
	)

	if !app.resources.MetricsComplete ||
		app.resources.SourceLiveReaders != 0 {
		t.Fatal("complete idle sample not restored")
	}
}
