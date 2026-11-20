// Package faultpoint lets tests crash the program at a chosen spot, to check
// that the database survives a crash there.
//
// The code calls Hit("some-name") at interesting moments, for example right
// after writing to the log. Normally that does nothing. If the program was
// started with TRAFIK_CRASH_AT=some-name, it stops dead at that Hit, as if
// someone pulled the plug.
package faultpoint

import "os"

// Set once when the program starts and never changed after, so it's safe to
// read from any goroutine without a lock.
var (
	enabled bool
	target  string
)

func init() {
	target = os.Getenv("TRAFIK_CRASH_AT")
	enabled = target != ""
}

// Hit crashes the program if name is the point chosen with TRAFIK_CRASH_AT.
// It exits with code 137, the code a killed process gets. os.Exit skips all
// deferred functions and doesn't close or flush anything, which is what a
// real crash looks like.
func Hit(name string) {
	if !enabled {
		return
	}
	if name == target {
		os.Exit(137)
	}
}
