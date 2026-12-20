package main

import (
	"strings"
	"testing"
)

func TestQRSize(t *testing.T) {
	for _, c := range []struct {
		text string
		size int
	}{{"http://10.0.0.5:1", 21}, {"http://192.168.178.123:8030", 25}, {strings.Repeat("z", 134), 41}, {strings.Repeat("z", 135), 0}} {
		if m := qrEncode(c.text); len(m) != c.size {
			t.Errorf("%d Zeichen: Größe %d, erwartet %d", len(c.text), len(m), c.size)
		}
	}
}
