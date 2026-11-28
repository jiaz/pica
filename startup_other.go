//go:build !darwin

package main

import "time"

// processStart returns when the program's packages were initialized.
func processStart() time.Time { return mainStart }
