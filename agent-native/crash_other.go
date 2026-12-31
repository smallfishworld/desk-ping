//go:build !windows

package main

import "log"

func logPanic(where string, recovered any) {
	log.Printf("panic in %s: %v", where, recovered)
}

func recoverAndLog(where string) {
	if r := recover(); r != nil {
		logPanic(where, r)
	}
}
