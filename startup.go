package main

import (
	"fmt"
	"log"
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
	for _, s := range launch.steps {
		steps = append(steps, fmt.Sprintf("%s %d", s, launch.at[s]))
	}
	log.Printf("first photo shown %d ms after the process started (%s)", shown, strings.Join(steps, ", "))
}
