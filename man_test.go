package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// manPage reads a manual page as plain text.
func manPage(t *testing.T, file string) string {
	b, err := os.ReadFile("man/" + file)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	return strings.NewReplacer(`\-`, "-", `\(aq`, "'", `"`, "").Replace(s)
}

func TestManual(t *testing.T) {
	page := manPage(t, "polymath.6")
	options := page[strings.Index(page, "\n.SH OPTIONS"):strings.Index(page, "\n.SH KEYS")]
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	flags := regexp.MustCompile(`flag\.Bool\("([^"]+)"`).FindAllStringSubmatch(string(src), -1)
	for _, f := range flags {
		// The Mac app alone uses -app.
		if has := strings.Contains(options, ".B -"+f[1]+"\n"); has == (f[1] == "app") {
			t.Errorf("option -%s: in the manual %v", f[1], has)
		}
	}
	for _, m := range regexp.MustCompile(`(?m)^  polymath (\w+)|^  (-[\w-]+)`).FindAllStringSubmatch(usage, -1) {
		if word := m[1] + m[2]; !regexp.MustCompile(`(?m)^\.BI? ` + word + `\b`).MatchString(page) {
			t.Error("not in the manual:", word)
		}
	}
	files := map[string]bool{}
	for _, name := range []string{"main.go", "library.go", "window.go"} {
		b, _ := os.ReadFile(name)
		for _, m := range regexp.MustCompile(`(?:configDir\(\)|Dir\(memory\)), "([^"]+)"`).FindAllStringSubmatch(string(b), -1) {
			files[m[1]] = true
			if !strings.Contains(page, ".I "+m[1]) {
				t.Error("file not in the manual:", m[1])
			}
		}
	}
	if len(flags) < 4 || len(files) < 6 {
		t.Error("this test no longer finds the options and files in the code", flags, files)
	}
}

// The example in the manual has to be a file that works.
func TestManualExample(t *testing.T) {
	page := manPage(t, "polymath-questions.5")
	_, example, _ := strings.Cut(page, "\n.nf\n")
	example, _, _ = strings.Cut(example, "\n.fi\n")
	name, qs, err := parsePack(example)
	if err != nil || name != "Jazz" || len(qs) != 2 || !qs[0].in(true) || !qs[0].in(false) || !qs[1].in(false) || qs[1].in(true) {
		t.Error(name, qs, err)
	}
	if _, _, err = parsePack("# category: Jazz\n\n\n\n\n\n\n\nB: Drums\n"); err == nil || !strings.Contains(page, err.Error()) && !strings.Contains(page, strings.ReplaceAll(err.Error(), `"`, "")) {
		t.Error("the manual shows another message than", err)
	}
}
