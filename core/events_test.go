package core

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEventsHandle(t *testing.T) {
	e := &upnpEvents{wake: make(chan struct{}, 1), token: "abc", sid: "uuid:1"}
	body := `<e:propertyset><e:property><LastChange>&lt;Event&gt;&lt;InstanceID val="0"&gt;&lt;TransportState val="PAUSED_PLAYBACK"/&gt;&lt;/InstanceID&gt;&lt;/Event&gt;</LastChange></e:property></e:propertyset>`
	// falsches Token und falsche SID werden abgewiesen
	for _, c := range []struct{ path, sid string }{{"/upnp/event/xyz", "uuid:1"}, {"/upnp/event/abc", "uuid:2"}} {
		r := httptest.NewRequest("NOTIFY", c.path, strings.NewReader(body))
		r.Header.Set("SID", c.sid)
		w := httptest.NewRecorder()
		e.handle(w, r)
		if w.Code != 412 || e.usable() {
			t.Fatalf("%s/%s: Code %d, usable %v", c.path, c.sid, w.Code, e.usable())
		}
	}
	r := httptest.NewRequest("NOTIFY", "/upnp/event/abc", strings.NewReader(body))
	r.Header.Set("SID", "uuid:1")
	w := httptest.NewRecorder()
	e.handle(w, r)
	if w.Code != 200 || !e.usable() || e.lastVal != "PAUSED_PLAYBACK" {
		t.Fatalf("Code %d, usable %v, lastVal %q", w.Code, e.usable(), e.lastVal)
	}
	select {
	case <-e.wake:
	default:
		t.Fatal("kein Wecken")
	}
}

func TestNoteHost(t *testing.T) {
	e := &upnpEvents{}
	r := httptest.NewRequest("GET", "http://192.168.1.20:8030/api/state", nil)
	e.noteHost(r)
	if e.lanHost != "192.168.1.20:8030" {
		t.Fatalf("lanHost %q", e.lanHost)
	}
	e.lanHost = ""
	r = httptest.NewRequest("GET", "http://sa30.example.org/api/state", nil)
	r.Header = http.Header{}
	e.noteHost(r)
	if e.lanHost != "" {
		t.Fatalf("Domain übernommen: %q", e.lanHost)
	}
}
