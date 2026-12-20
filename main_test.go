package main

import (
	"testing"
	"time"
)

func TestServerZone(t *testing.T) {
	old := time.Local
	defer func() { time.Local = old }()
	t.Setenv("TZ", "")
	serverZone("/usr/share/zoneinfo/Europe/Berlin")
	if _, off := time.Date(2026, 7, 1, 12, 0, 0, 0, time.Local).Zone(); off != 2*3600 {
		t.Errorf("Sommerzeit Berlin erwartet, Offset %d", off)
	}
	time.Local = old
	t.Setenv("TZ", "UTC")
	serverZone("/usr/share/zoneinfo/Europe/Berlin")
	if time.Local != old {
		t.Error("mit gesetztem TZ darf nichts geändert werden")
	}
}
