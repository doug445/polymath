package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// LibreOffice filled in the template for these, like a player would.
func TestSheet(t *testing.T) {
	read := func(file string) (string, error) {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return packText(file, b)
	}
	text, err := read("testdata/pack.ods")
	if err != nil {
		t.Fatal(err)
	}
	name, qs, err := parsePack(text)
	if err != nil || name != "Jazz" || len(qs) != 4 || !strings.Contains(text, "# By: Zoë Example\n") || strings.Count(text, "\nS: https://") != 4 {
		t.Fatal(err, text)
	}
	if q := qs[0]; q.Text != "Who wrote 'Goodbye Pork Pie Hat'?" || q.Options[0] != "Charles Mingus" || q.Note != "It's an elegy for Lester Young. He wore such a hat." || q.in(true) {
		t.Errorf("%+v", q)
	}
	if q := qs[1]; q.Text != "Which jazz musician was nicknamed Satchmo?" || q.in(false) {
		t.Errorf("%+v", q) // it has a comment
	}
	if q := qs[2]; q.Options[0] != "1959" || !q.in(true) || !q.in(false) {
		t.Errorf("%+v", q)
	}

	_, err = read("testdata/mistakes.ods")
	if err == nil {
		t.Fatal("accepted a sheet with mistakes")
	}
	for _, want := range []string{"category at the top is missing", "row 5: the second wrong answer is missing", `row 6: the level is "difficult"`, "row 6: a question needs four different answers", "row 7: the note is missing"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("no %q in: %v", want, err)
		}
	}
	if _, err = read("contribute/polymath-questions.ods"); err == nil || !strings.Contains(err.Error(), "no questions in it yet") || strings.Contains(err.Error(), "row") {
		t.Error("the empty template:", err)
	}
	if _, err := sheetText([]byte("PK, but not really")); err == nil {
		t.Error("accepted something else")
	}

	// In the player's folder, a sheet works like any other file.
	dir := t.TempDir()
	b, _ := os.ReadFile("testdata/pack.ods")
	bad, _ := os.ReadFile("testdata/mistakes.ods")
	if err := os.MkdirAll(filepath.Join(dir, "questions"), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "questions", "a.ods"), bad, 0o600)
	_ = os.WriteFile(filepath.Join(dir, "questions", "b.ods"), b, 0o600)
	if _, tp := open(t, dir).find("Jazz"); tp == nil || tp.count(false) != 3 || tp.count(true) != 2 {
		t.Error("the sheet is not in the game")
	}
}

func TestCheckFile(t *testing.T) {
	var out strings.Builder
	save := filepath.Join(t.TempDir(), "jazz.txt")
	if err := checkFile(&out, "testdata/pack.ods", save); err != nil || !strings.Contains(out.String(), "Jazz: 4 questions, 3 for the hard game and 2 for the easier one.") {
		t.Fatal(err, out.String())
	}
	if err := checkFile(&out, "testdata/pack.ods", save); err == nil {
		t.Error("wrote over a file")
	}
	out.Reset()
	if err := checkFile(&out, save, ""); err != nil || strings.Contains(out.String(), "- ") {
		t.Error("the saved file:", err, out.String())
	}
	if err := checkFile(&out, "testdata/mistakes.ods", ""); err == nil {
		t.Error("accepted mistakes")
	}
	out.Reset()
	if err := checkFile(&out, "questions/1-history.txt", ""); err != nil || !strings.Contains(out.String(), "Asked already, in the category History") {
		t.Error("did not notice questions that exist:", err)
	}
}

// Whoever sent in questions is thanked in the README.
func TestCredits(t *testing.T) {
	b, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, credits, ok := strings.Cut(string(b), "\n### Credits")
	credits, _, _ = strings.Cut(credits, "\n## ")
	if !ok {
		t.Fatal("no credits in the README")
	}
	files, _ := fs.Glob(builtin, "questions/*.txt")
	for _, f := range files {
		b, _ := builtin.ReadFile(f)
		for _, m := range regexp.MustCompile(`(?m)^# By: (.*\S)`).FindAllStringSubmatch(string(b), -1) {
			if !strings.Contains(credits, m[1]) {
				t.Errorf("%s is by %s, who is not in the credits", f, m[1])
			}
		}
	}
}
