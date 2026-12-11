package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	quranskill "github.com/MuslimSalat/muslimsalat-alexa/quran"
)

// The committed skill packages match this generator, every intent has a handler in its skill, and every slot
// value id is one the skill understands.
func TestModels(t *testing.T) {
	root := filepath.Join("..", "..")
	for _, sk := range []struct {
		dir   string
		build func(bool) model
	}{{"salat", salatModel}, {"quran", quranModel}} {
		src := ""
		files, _ := filepath.Glob(filepath.Join(root, sk.dir, "*.go"))
		for _, f := range files {
			if !strings.HasSuffix(f, "_test.go") {
				b, _ := os.ReadFile(f)
				src += string(b)
			}
		}
		for _, loc := range allLocales {
			path := filepath.Join(root, sk.dir, "skill-package", "interactionModels", "custom", loc+".json")
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%s: %v (run go run ./tools/models)", path, err)
			}
			var onDisk model
			if err := json.Unmarshal(b, &onDisk); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			want := sk.build(strings.HasPrefix(loc, "ar"))
			if !reflect.DeepEqual(roundTrip(t, want), onDisk) {
				t.Errorf("%s is out of date: run go run ./tools/models", path)
			}
			lm := onDisk.InteractionModel.LanguageModel
			if len(strings.Fields(lm.InvocationName)) < 2 {
				t.Errorf("%s: invocation name %q must be two words or more", path, lm.InvocationName)
			}
			for _, in := range lm.Intents {
				if in.Name == "AMAZON.FallbackIntent" {
					continue
				}
				if !strings.Contains(src, strconv.Quote(in.Name)) {
					t.Errorf("%s: %s has no handler in %s", path, in.Name, sk.dir)
				}
				for _, sl := range in.Slots {
					used := false
					for _, s := range in.Samples {
						used = used || strings.Contains(s, "{"+sl.Name+"}")
					}
					if !used {
						t.Errorf("%s: %s: slot %s is in no sample", path, in.Name, sl.Name)
					}
				}
				for _, s := range in.Samples {
					if strings.ContainsAny(s, ".,?!") {
						t.Errorf("%s: sample %q has punctuation", in.Name, s)
					}
				}
			}
		}
	}
	for _, s := range quranskill.Surahs {
		if len(s.SpokenEN) == 0 || len(s.SpokenAR) == 0 {
			t.Errorf("surah %d has no spoken names", s.Number)
		}
	}
	for _, p := range quranskill.Passages {
		if su, ok := quranskill.SurahByNumber(p.Surah); !ok || p.Ayah > su.Ayahs {
			t.Errorf("passage %s is not a verse", p.ID)
		}
	}
}

func roundTrip(t *testing.T, m model) model {
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var out model
	_ = json.Unmarshal(b, &out)
	return out
}
