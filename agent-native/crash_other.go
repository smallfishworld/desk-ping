//go:build !windows

package main

import "log"

func writeCrashLog(where string, recovered any, _ []byte) {
	log.Printf("error in %s: %v", where, recovered)
}

func logPanic(where string, recovered any) {
	writeCrashLog(where, recovered, nil)
}

func recoverAndLog(where string) {
	if r := recover(); r != nil {
		logPanic(where, r)
	}
}
