package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"
)

// mainStart is when the program's packages were initialized, for
// platforms that don't say when the process started.
var mainStart = time.Now()

// launch is the first photo's way to the screen, step by step, in
// milliseconds from the process's start; each step's first time counts.
var launch struct {
	steps []string
	at    map[string]int64
}

// mark notes that the first run of step happened now.
func mark(step string) {
	if launch.at == nil {
		launch.at = map[string]int64{}
	}
	if _, ok := launch.at[step]; ok {
		return
	}
	launch.at[step] = time.Since(processStart()).Milliseconds()
	launch.steps = append(launch.steps, step)
}

func writeLaunchPerfEvent(event string, ms int64, milestones map[string]int64) {
	out := os.Getenv("PICA_PERF_LAUNCH_OUT")
	if out == "" {
		return
	}
	f, err := os.OpenFile(out, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	rec := struct {
		Event      string           `json:"event"`
		Ms         int64            `json:"ms"`
		Milestones map[string]int64 `json:"milestones,omitempty"`
	}{
		Event:      event,
		Ms:         ms,
		Milestones: milestones,
	}
	if b, err := json.Marshal(rec); err == nil {
		_, _ = f.Write(append(b, '\n'))
	}
}

// logFirstPhoto writes, once per run, how long the first photo took to
// show from the process's start, and when each step on its way happened.
// On macOS it reaches the unified log under the app's bundle ID:
//
//	/usr/bin/log show --last 5m --predicate 'subsystem == "com.flintwright.pica"'
func (v *viewer) logFirstPhoto() {
	if v.firstLogged {
		return
	}
	v.firstLogged = true
	shown := time.Since(processStart()).Milliseconds()
	var steps []string
	milestones := make(map[string]int64, len(launch.steps))
	for _, s := range launch.steps {
		steps = append(steps, fmt.Sprintf("%s %d", s, launch.at[s]))
		milestones[s] = launch.at[s]
	}
	log.Printf("first photo shown %d ms after the process started (%s)", shown, strings.Join(steps, ", "))
	writeLaunchPerfEvent("first_photo", shown, milestones)
	if os.Getenv("PICA_PERF_QUIT_AFTER") == "photo" {
		v.cx.Quit()
	}
}

// logFirstRaw writes, once per run when PICA_PERF_LAUNCH_OUT is set, how long
// the first developed RAW frame took from process start.
func (v *viewer) logFirstRaw() {
	if v.firstRawLogged {
		return
	}
	v.firstRawLogged = true
	if os.Getenv("PICA_PERF_LAUNCH_OUT") == "" && os.Getenv("PICA_PERF_QUIT_AFTER") == "" {
		return
	}
	ms := time.Since(processStart()).Milliseconds()
	writeLaunchPerfEvent("first_raw", ms, nil)
	if os.Getenv("PICA_PERF_QUIT_AFTER") == "raw" {
		// Wait briefly for any async master persistence before exiting when warming.
		if os.Getenv("PICA_PERF_QUIT_DELAY_MS") != "" {
			v.cx.AfterFunc(300*time.Millisecond, v.cx.Quit)
		} else {
			v.cx.Quit()
		}
	}
}
