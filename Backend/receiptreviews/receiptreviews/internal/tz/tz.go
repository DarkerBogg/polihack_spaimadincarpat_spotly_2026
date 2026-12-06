// Package tz loads IANA time zones with a process-wide cache.
//
// main imports time/tzdata, which embeds the zone database in the binary, so
// zones resolve identically on Linux, macOS and Windows (Windows has no
// system zoneinfo that Go can read).
package tz

import (
	"sync"
	"time"
)

var cache sync.Map // zone name -> *time.Location

// Load returns the named zone, falling back to UTC for unknown names (a bad
// value in the database must never break a request).
func Load(name string) *time.Location {
	if v, ok := cache.Load(name); ok {
		return v.(*time.Location)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		loc = time.UTC
	}
	cache.Store(name, loc)
	return loc
}
