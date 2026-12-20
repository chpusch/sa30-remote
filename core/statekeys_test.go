package core

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// In allen Tests des Kerns muss jeder gesetzte Zustandsschlüssel in statekeys.txt stehen.
func TestMain(m *testing.M) {
	checkStateKeys = true
	os.Exit(m.Run())
}

func TestStateKeysFile(t *testing.T) {
	if len(stateKeys) < 40 {
		t.Fatalf("nur %d Schlüssel gelesen", len(stateKeys))
	}
	// jeder Schlüssel, den der Kern im Quelltext setzt (Publish/Set mit festem Namen), steht in der Liste
	src := map[string]bool{}
	files, _ := filepath.Glob("*.go")
	reSet := regexp.MustCompile(`state\.Set\("([a-z_0-9]+)"`)
	rePub := regexp.MustCompile(`(?:Publish|\bp)\(map\[string\]any\{(.*)\}\)`)
	reKey := regexp.MustCompile(`(?:^|, |\{)"([a-z_0-9]+)":`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(b), "\n") {
			for _, m := range reSet.FindAllStringSubmatch(line, -1) {
				src[m[1]] = true
			}
			if m := rePub.FindStringSubmatch(line); m != nil {
				// verschachtelte Objekte ({"name": …} eines Senders) nicht mitzählen
				top := regexp.MustCompile(`\{[^{}]*\}`).ReplaceAllString(m[1], "")
				for _, k := range reKey.FindAllStringSubmatch(top, -1) {
					src[k[1]] = true
				}
			}
		}
		for k := range src {
			mustKnowStateKey(k)
		}
	}
	if len(src) < 20 {
		t.Fatalf("Quelltextsuche fand nur %d Schlüssel, Muster prüfen", len(src))
	}
	for _, k := range powerDependent {
		mustKnowStateKey(k)
	}
	for k, where := range stateKeys {
		if where != "alle" && where != "web" {
			t.Errorf("%s: Oberflächen %q, erlaubt: alle, web", k, where)
		}
	}
}
