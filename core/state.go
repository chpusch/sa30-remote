package core

import (
	"bytes"
	"encoding/json"
	"sync"
)

// State ist der Zustand, den die Oberfläche sieht. Änderungen gehen per Server-Sent Events an alle Browser,
// dabei werden nur geänderte Werte gesendet.
type State struct {
	mu   sync.Mutex
	m    map[string]any
	subs map[chan string]struct{}
}

func newState(initial map[string]any) *State {
	if checkStateKeys {
		for k := range initial {
			mustKnowStateKey(k)
		}
	}
	return &State{m: initial, subs: map[chan string]struct{}{}}
}

func jsonEqual(a, b any) bool {
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}

// Publish übernimmt die Werte und benachrichtigt die Abonnenten über die tatsächlichen Änderungen.
func (s *State) Publish(patch map[string]any) {
	s.mu.Lock()
	changed := map[string]any{}
	for k, v := range patch {
		if checkStateKeys {
			mustKnowStateKey(k)
		}
		old, ok := s.m[k]
		if ok && jsonEqual(old, v) {
			continue
		}
		s.m[k] = v
		changed[k] = v
	}
	if len(changed) == 0 {
		s.mu.Unlock()
		return
	}
	msg, _ := json.Marshal(changed)
	for ch := range s.subs {
		select {
		case ch <- string(msg):
		default: // sehr langsamer Browser: Nachricht verwerfen statt alles aufzuhalten
		}
	}
	s.mu.Unlock()
}

func (s *State) Set(k string, v any) { s.Publish(map[string]any{k: v}) }

func (s *State) Get(k string) any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[k]
}

// Bool liefert true nur für den Wert true (wie „is True“ in Python).
func (s *State) Bool(k string) bool {
	v, _ := s.Get(k).(bool)
	return v
}

// Int liefert den Wert als Zahl und ob er gesetzt ist.
func (s *State) Int(k string) (int, bool) {
	v, ok := s.Get(k).(int)
	return v, ok
}

func (s *State) Str(k string) string {
	v, _ := s.Get(k).(string)
	return v
}

func (s *State) JSON() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, _ := json.Marshal(s.m)
	return b
}

func (s *State) JSONIndent() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	_ = enc.Encode(s.m)
	return string(bytes.TrimRight(buf.Bytes(), "\n"))
}

func (s *State) Subscribe() chan string {
	ch := make(chan string, 256)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	return ch
}

func (s *State) Unsubscribe(ch chan string) {
	s.mu.Lock()
	delete(s.subs, ch)
	s.mu.Unlock()
}

func (s *State) SubCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.subs)
}
