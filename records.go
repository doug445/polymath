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
	r := &records{path: path, byName: map[string]*record{}}
	if b, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(b, &r.byName) != nil || r.byName == nil {
			// Set a damaged file aside rather than overwrite it.
			_ = os.Rename(path, path+".damaged")
			r.byName = map[string]*record{}
		}
	}
	return r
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

func (r *records) save() error {
	if r.path == "" {
		return nil
	}
	b, err := json.MarshalIndent(r.byName, "", " ")
	if err != nil {
		return err
	}
	tmp := r.path + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, r.path)
}
