package domain

import (
	"testing"
	"time"
)

func TestCode128Table(t *testing.T) {
	seen := map[string]bool{}
	for i, p := range code128 {
		sum, bars := 0, 0
		for k, w := range p {
			sum += int(w - '0')
			if k%2 == 0 {
				bars += int(w - '0')
			}
		}
		if want := 11; i != stop && (sum != want || bars%2 != 0) || seen[p] {
			t.Errorf("pattern %d %q is wrong", i, p)
		}
		seen[p] = true
	}
	// 10 quiet + (start + 3 + check) x 11 + stop 13 + 10 quiet
	if b, err := Code128("L-1"); err != nil || b.Width != 88 {
		t.Errorf("width %d, %v", b.Width, err)
	}
	if _, err := Code128("é"); err == nil {
		t.Error("a letter outside ASCII must be refused")
	}
}

func TestMonths(t *testing.T) {
	d := func(y, m, day int) time.Time { return time.Date(y, time.Month(m), day, 0, 0, 0, 0, time.Local) }
	for _, c := range []struct {
		born, at time.Time
		want     int64
	}{{d(2024, 1, 31), d(2026, 1, 30), 23}, {d(2024, 1, 31), d(2026, 1, 31), 24}, {d(2026, 5, 1), d(2026, 4, 1), 0}} {
		if got := (Animal{BornOn: c.born}).Months(c.at); got != c.want {
			t.Errorf("%s to %s: %d, want %d", c.born, c.at, got, c.want)
		}
	}
}

func TestTraceFollowsRunsBothWays(t *testing.T) {
	g := &graph{
		lots: map[int64]Lot{1: {Kind: LotCarcass, Born: []string{"IE"}}, 2: {Kind: LotCarcass, Born: []string{"FR"}}, 3: {Kind: LotMade, RunID: 1}, 4: {Kind: LotMade, RunID: 2}},
		runs: map[int64]Run{1: {Kind: RunCutting, CutNo: "IE 9"}, 2: {Kind: RunProcessing}},
		byRun: map[int64][]Input{
			1: {{LotID: 1}, {LotID: 2}},
			2: {{LotID: 3}},
		},
		byLot:   map[int64][]Input{1: {{RunID: 1}}, 2: {{RunID: 1}}, 3: {{RunID: 2}}},
		origins: map[int64]Origin{},
	}
	for id, l := range g.lots {
		l.ID = id
		g.lots[id] = l
	}
	g.outs = map[int64][]Lot{1: {g.lots[3]}, 2: {g.lots[4]}}
	if b := g.back(map[int64]bool{4: true}); len(b) != 4 {
		t.Errorf("back found %v", b)
	}
	if f := g.forward(map[int64]bool{1: true}); len(f) != 3 || f[2] {
		t.Errorf("forward found %v", f)
	}
	if o := g.origin(4); len(o.Born) != 2 || len(o.Cut) != 1 || o.Cut[0] != "IE 9" {
		t.Errorf("origin %+v", o)
	}
}
