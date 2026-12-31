//go:build !windows

package main

import "log"

func recoverAndLog(where string) {
	if r := recover(); r != nil {
		log.Printf("panic in %s: %v", where, r)
	}
}
