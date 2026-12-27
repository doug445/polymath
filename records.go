package main

import (
	"encoding/json"
	"maps"
	"os"
	"strings"
)

// record is one player's history over all games played at this host.
type record struct {
	Wins   int              `json:"wins"`
	Losses int              `json:"losses"`
	Ties   int              `json:"ties"`
	Best   int              `json:"best"`
	Cats   map[string]tally `json:"cats"` // by category name
}

// copy gives a client's message its own map, since it is encoded later and
// outside the game's lock.
func (r record) copy() record {
	r.Cats = maps.Clone(r.Cats)
	return r
}

// records are kept by name, ignoring case, on the host's computer.
type records struct {
	path   string // "" keeps them in RAM only
	byName map[string]*record
}

func loadRecords(path string) *records {
	r := &records{path: path}
	if !loadJSON(path, &r.byName) || r.byName == nil {
		r.byName = map[string]*record{}
	}
	return r
}

// loadJSON fills v from a file. It sets a damaged file aside, so that it is not
// overwritten, and then v may be half filled.
func loadJSON(path string, v any) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	if json.Unmarshal(b, v) != nil {
		_ = os.Rename(path, path+".damaged")
		return false
	}
	return true
}

// saveJSON replaces a file in one step. No path means RAM only.
func saveJSON(path string, v any) error {
	if path == "" {
		return nil
	}
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (r *records) of(name string) *record {
	k := strings.ToLower(name)
	if r.byName[k] == nil {
		r.byName[k] = &record{}
	}
	if r.byName[k].Cats == nil {
		r.byName[k].Cats = map[string]tally{}
	}
	return r.byName[k]
}

func (r *records) save() error { return saveJSON(r.path, r.byName) }
