package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// People can write questions in a spreadsheet too: contribute/polymath-questions.ods.
// Its sheet "Questions" names the category and the writer at the top. Below a
// row that begins with "Question" there is one question in each row.
const (
	sheetName = "Questions"
	maxSheet  = 32 << 20
	maxRows   = 20000
)

var sheetColumns = []string{"question", "right answer", "first wrong answer", "second wrong answer", "third wrong answer", "note"}

// packText gives any file with questions in the plain-text format.
func packText(file string, b []byte) (string, error) {
	if strings.EqualFold(filepath.Ext(file), ".ods") {
		return sheetText(b)
	}
	return string(b), nil
}

func sheetText(b []byte) (string, error) {
	rows, err := sheetRows(b)
	if err != nil {
		return "", err
	}
	var category, writer string
	var out strings.Builder
	var wrong []error
	header, n, last := false, 0, forBoth
	for i, r := range rows {
		cell := func(c int) string {
			if c < len(r) {
				return r[c]
			}
			return ""
		}
		if !header {
			switch label := strings.ToLower(cell(0)); {
			case label == "question":
				header = true
			case strings.HasPrefix(label, "category"):
				category = cell(1)
			case strings.HasPrefix(label, "your name"):
				writer = cell(1)
			}
			continue
		}
		if strings.Join(r, "") == "" {
			continue
		}
		fail := func(format string, a ...any) {
			wrong = append(wrong, fmt.Errorf("row %d: "+format, append([]any{i + 1}, a...)...))
		}
		whole := true
		for c, name := range sheetColumns {
			if cell(c) == "" {
				fail("the %s is missing", name)
				whole = false
			}
		}
		lv, ok := levels[strings.ToLower(cell(7))]
		if !ok && cell(7) != "" {
			fail("the level is %q, but it can only be hard, easy or both", cell(7))
		}
		q := question{Text: cell(0), Options: [4]string{cell(1), cell(2), cell(3), cell(4)}, Note: cell(5)}
		if whole {
			if err := q.check(); err != nil {
				fail("%v", err)
			}
		}
		if lv != last {
			for name, l := range levels {
				if l == lv {
					fmt.Fprintf(&out, "\n# level: %s\n", name)
				}
			}
			last = lv
		}
		fmt.Fprintf(&out, "\nQ: %s\nA: %s\n- %s\n- %s\n- %s\nN: %s\n", q.Text, q.Options[0], q.Options[1], q.Options[2], q.Options[3], q.Note)
		if s := cell(6); s != "" {
			fmt.Fprintf(&out, "S: %s\n", s)
		}
		n++
	}
	if category == "" {
		wrong = append(wrong, errors.New("the category at the top is missing"))
	}
	if !header {
		wrong = append(wrong, errors.New("the row with the headings is missing. Please start from the template"))
	} else if n == 0 {
		wrong = append(wrong, errors.New("there are no questions in it yet"))
	}
	if len(wrong) > 0 {
		return "", errors.Join(wrong...)
	}
	top := "# category: " + category + "\n"
	if writer != "" {
		top += "# By: " + writer + "\n"
	}
	return top + out.String(), nil
}

// sheetRows reads the cells of the sheet "Questions" in an OpenDocument file.
func sheetRows(b []byte) ([][]string, error) {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, errors.New("this is not an OpenDocument spreadsheet (.ods)")
	}
	f, err := z.Open("content.xml")
	if err != nil {
		return nil, errors.New("this is not an OpenDocument spreadsheet (.ods)")
	}
	defer f.Close()
	d := xml.NewDecoder(io.LimitReader(f, maxSheet))
	var rows [][]string
	var row []string
	var text strings.Builder
	in, para, skip := false, 0, 0
	repeatRow, repeatCell := 1, 1
	attr := func(e xml.StartElement, name string) string {
		for _, a := range e.Attr {
			if a.Name.Local == name {
				return a.Value
			}
		}
		return ""
	}
	count := func(e xml.StartElement, name string) int {
		n, err := strconv.Atoi(attr(e, name))
		if err != nil || n < 1 {
			return 1
		}
		return n
	}
	for {
		t, err := d.Token()
		if err == io.EOF {
			return nil, fmt.Errorf("it has no sheet called %q. Please start from the template", sheetName)
		} else if err != nil {
			return nil, fmt.Errorf("the spreadsheet is damaged: %w", err)
		}
		switch e := t.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "table":
				in = attr(e, "name") == sheetName
			case "table-row":
				row, repeatRow = nil, count(e, "number-rows-repeated")
			case "table-cell", "covered-table-cell":
				text.Reset()
				repeatCell = count(e, "number-columns-repeated")
			case "annotation": // a comment on a cell
				skip++
			case "p":
				para++
				text.WriteByte(' ')
			case "s", "tab", "line-break":
				text.WriteByte(' ')
			}
		case xml.CharData:
			if in && para > 0 && skip == 0 {
				text.Write(e)
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "table":
				if in {
					return rows, nil
				}
			case "annotation":
				skip--
			case "p":
				para--
			case "table-cell", "covered-table-cell":
				s := straight.Replace(strings.Join(strings.Fields(text.String()), " "))
				for range min(repeatCell, 8-len(row)) { // the rest of the row is not ours
					row = append(row, s)
				}
			case "table-row":
				if !in {
					break
				}
				if strings.Join(row, "") == "" { // often a million empty ones at the end
					repeatRow = min(repeatRow, maxRows-len(rows))
				}
				if len(rows)+repeatRow > maxRows {
					return nil, fmt.Errorf("it has more than %d rows", maxRows)
				}
				for range repeatRow {
					rows = append(rows, row)
				}
			}
		}
	}
}

// Spreadsheets turn quotes into curly ones, and the other questions have none.
var straight = strings.NewReplacer("‘", "'", "’", "'", "“", `"`, "”", `"`)

// checkFile is for people who write questions, and for whoever publishes them.
// It says what is wrong with a file and can save it in the plain-text format.
func checkFile(w io.Writer, file, save string) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	text, err := packText(file, b)
	if err != nil {
		return fmt.Errorf("please correct this in %s:\n%w", filepath.Base(file), err)
	}
	name, qs, err := parsePack(text)
	if err != nil {
		return fmt.Errorf("please correct this in %s:\n%w", filepath.Base(file), err)
	}
	if len(qs) == 0 {
		return fmt.Errorf("there are no questions in %s yet", filepath.Base(file))
	}
	lib, err := openLibrary("", "")
	if err != nil {
		return err
	}
	have := map[string]string{}
	for _, t := range lib.topics {
		for _, q := range t.Qs {
			have[q.key()] = "the category " + t.Name + " that comes with Polymath"
		}
	}
	pack := topic{Name: name, Qs: qs}
	fmt.Fprintf(w, "%s: %d questions, %d for the hard game and %d for the easier one.\n", name, len(qs), pack.count(false), pack.count(true))
	longest, sources := 0, strings.Count(text, "\nS: ")
	for _, q := range qs {
		if where := have[q.key()]; where != "" {
			fmt.Fprintf(w, "- Asked already, in %s: %s\n", where, q.Text)
		}
		have[q.key()] = "this file"
		o := q.Options
		if len(o[0]) > max(len(o[1]), len(o[2]), len(o[3])) {
			longest++
		}
	}
	if len(qs) < minQuestions {
		fmt.Fprintf(w, "- A category needs at least %d questions.\n", minQuestions)
	}
	if sources < len(qs) {
		fmt.Fprintf(w, "- %d have no source. You can play without, but not publish them.\n", len(qs)-sources)
	}
	if len(qs) >= 10 && longest*2 > len(qs) {
		fmt.Fprintf(w, "- The right answer is the longest one in %d of them, which gives it away.\n", longest)
	}
	if save != "" {
		f, err := os.OpenFile(save, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) // never over another file
		if err != nil {
			return err
		}
		_, err = f.WriteString(text)
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
		fmt.Fprintln(w, "Saved as", save)
	}
	fmt.Fprintln(w, "The file can be read, and the game can use it.")
	return nil
}
