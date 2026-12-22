package domain

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"zenvosoft.com/meat-processing-traceability-app/internal/platform/fault"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/store"
)

// graph holds all links in memory for one operation.
type graph struct {
	suppliers  map[int64]Supplier
	customers  map[int64]Customer
	products   map[int64]Product
	deliveries map[int64]Delivery
	animals    map[int64]Animal
	lots       map[int64]Lot
	runs       map[int64]Run
	ships      map[int64]Shipment
	byRun      map[int64][]Input // what went into a run
	byLot      map[int64][]Input // where a lot was used
	outs       map[int64][]Lot   // what came out of a run
	byShip     map[int64][]ShipLine
	changes    map[int64][]Change
	origins    map[int64]Origin
}

func (s *Service) load(tx *store.Tx) *graph {
	g := &graph{
		suppliers: index(tx, s.suppliers), customers: index(tx, s.customers), products: index(tx, s.products),
		deliveries: index(tx, s.deliveries), animals: index(tx, s.animals), lots: index(tx, s.lots),
		runs: index(tx, s.runs), ships: index(tx, s.shipments),
		byRun: map[int64][]Input{}, byLot: map[int64][]Input{}, outs: map[int64][]Lot{},
		byShip: map[int64][]ShipLine{}, changes: map[int64][]Change{}, origins: map[int64]Origin{},
	}
	for _, in := range s.inputs.List(tx, nil) {
		g.byRun[in.RunID] = append(g.byRun[in.RunID], in)
		g.byLot[in.LotID] = append(g.byLot[in.LotID], in)
	}
	for _, l := range s.lots.List(tx, func(l Lot) bool { return l.RunID != 0 && !l.Void }) {
		g.outs[l.RunID] = append(g.outs[l.RunID], l)
	}
	for _, l := range s.shipLines.List(tx, nil) {
		g.byShip[l.LotID] = append(g.byShip[l.LotID], l)
	}
	for _, c := range s.changes.List(tx, nil) {
		g.changes[c.LotID] = append(g.changes[c.LotID], c)
	}
	return g
}

// Origin is what the label says about where meat comes from.
type Origin struct {
	Species     []string
	Born        []string
	Reared      []string
	Slaughtered []string
	Cut         []string
	KilledFrom  time.Time
	KilledTo    time.Time
	UseBy       time.Time // earliest use-by date of the meat used
}

// Text is the origin in one line, without cutting plants.
func (o Origin) Text() string {
	return fmt.Sprintf("born %s, reared %s, slaughtered %s", sorted(o.Born), sorted(o.Reared), sorted(o.Slaughtered))
}

func sorted(v []string) string {
	if len(v) == 0 {
		return "not given"
	}
	return strings.Join(slices.Sorted(slices.Values(v)), ", ")
}

func (o Origin) join(x Origin) Origin {
	o.Species, o.Born, o.Reared = add(o.Species, x.Species...), add(o.Born, x.Born...), add(o.Reared, x.Reared...)
	o.Slaughtered, o.Cut = add(o.Slaughtered, x.Slaughtered...), add(o.Cut, x.Cut...)
	if o.KilledFrom.IsZero() || (!x.KilledFrom.IsZero() && x.KilledFrom.Before(o.KilledFrom)) {
		o.KilledFrom = x.KilledFrom
	}
	if x.KilledTo.After(o.KilledTo) {
		o.KilledTo = x.KilledTo
	}
	if o.UseBy.IsZero() || (!x.UseBy.IsZero() && x.UseBy.Before(o.UseBy)) {
		o.UseBy = x.UseBy
	}
	return o
}

// origin works out the origin of a lot from everything that went into it.
func (g *graph) origin(id int64) Origin {
	if o, ok := g.origins[id]; ok {
		return o
	}
	g.origins[id] = Origin{} // stops a loop, which the rules do not allow anyway
	l := g.lots[id]
	var o Origin
	if l.Kind == LotMade {
		o = g.runOrigin(l.RunID)
		if l.Species != "" {
			o.Species = []string{l.Species}
		}
	} else {
		o = Origin{Species: add(nil, l.Species), Born: l.Born, Reared: l.Reared, Slaughtered: l.Slaughtered, Cut: l.Cut, KilledFrom: l.KilledOn, KilledTo: l.KilledOn}
	}
	o.UseBy = l.UseBy
	g.origins[id] = o
	return o
}

func (g *graph) runOrigin(id int64) Origin {
	var o Origin
	for _, in := range g.byRun[id] {
		o = o.join(g.origin(in.LotID))
	}
	if r := g.runs[id]; r.Kind == RunCutting {
		o.Cut = add(o.Cut, r.CutNo)
	}
	return o
}

func (g *graph) row(l Lot) LotRow {
	return LotRow{Lot: l, Product: g.products[l.ProductID], Supplier: g.suppliers[l.SupplierID], Tag: g.animals[l.AnimalID].Tag, Origin: g.origin(l.ID)}
}

func (g *graph) run(r Run) RunRow {
	x := RunRow{Run: r}
	for _, in := range g.byRun[r.ID] {
		x.In += in.Kg
		x.Use = append(x.Use, InputRow{in, g.row(g.lots[in.LotID])})
	}
	for _, l := range g.outs[r.ID] {
		x.Out += l.Kg
		x.Got = append(x.Got, g.row(l))
	}
	x.In, x.Out = round2(x.In), round2(x.Out)
	return x
}

func (g *graph) sales(lot int64) []LotSale {
	var out []LotSale
	for _, l := range g.byShip[lot] {
		x := g.ships[l.ShipmentID]
		out = append(out, LotSale{l, g.row(g.lots[lot]), x, g.customers[x.CustomerID]})
	}
	return out
}

// back returns the lots and everything they were made of.
func (g *graph) back(start map[int64]bool) map[int64]bool {
	return walk(start, func(id int64) []int64 {
		var next []int64
		for _, in := range g.byRun[g.lots[id].RunID] {
			next = append(next, in.LotID)
		}
		return next
	})
}

// forward returns the lots and everything that was made of them.
func (g *graph) forward(start map[int64]bool) map[int64]bool {
	return walk(start, func(id int64) []int64 {
		var next []int64
		for _, in := range g.byLot[id] {
			for _, l := range g.outs[in.RunID] {
				next = append(next, l.ID)
			}
		}
		return next
	})
}

func walk(start map[int64]bool, next func(int64) []int64) map[int64]bool {
	seen, queue := map[int64]bool{}, []int64{}
	for id := range start {
		seen[id] = true
		queue = append(queue, id)
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, n := range next(id) {
			if !seen[n] {
				seen[n] = true
				queue = append(queue, n)
			}
		}
	}
	return seen
}

func (g *graph) animalsOf(lots map[int64]bool) []Animal {
	var out []Animal
	for id := range lots {
		if a, ok := g.animals[g.lots[id].AnimalID]; ok {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b Animal) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// TraceSource is something that matched the search.
type TraceSource struct {
	Kind string
	Text string
	Link string
}

// SupplierShare is a supplier behind the traced meat.
type SupplierShare struct {
	Supplier Supplier
	Animals  int64
	Received float64 // kg of meat bought
}

// CustomerShare is a customer that received traced meat.
type CustomerShare struct {
	Customer  Customer
	Kg        float64
	Returned  float64
	Shipments int
	First     time.Time
	Last      time.Time
}

// Left is what the customer still has or has sold on.
func (c CustomerShare) Left() float64 { return round2(c.Kg - c.Returned) }

// Trace is the answer to a search in both directions.
type Trace struct {
	Query     string
	Sources   []TraceSource
	Start     []LotRow    // the lots the search began with
	Animals   []AnimalRow // behind the start lots, or found directly
	Suppliers []SupplierShare
	Before    []LotRow // lots that went into the start lots
	After     []LotRow // the start lots and everything made of them
	Sales     []LotSale
	Customers []CustomerShare
	InStock   float64
	Held      float64
	Loading   float64 // on a truck that has not left
	Shipped   float64
	Waiting   int // animals before their release
}

// Found reports whether anything matched.
func (t Trace) Found() bool { return len(t.Sources) > 0 }

// Heads counts the animals.
func (t Trace) Heads() int64 {
	n := int64(0)
	for _, a := range t.Animals {
		n += a.Heads
	}
	return n
}

// find looks for a lot, an ear tag, a supplier, a delivery, a run or a shipment.
func (g *graph) find(q string) (src []TraceSource, lots, animals map[int64]bool) {
	lots, animals = map[int64]bool{}, map[int64]bool{}
	q = code(q)
	if q == "" {
		return nil, lots, animals
	}
	for _, l := range byID(g.lots) {
		if !l.Void && (l.Number == q || l.TheirLot == q) {
			src = append(src, TraceSource{"Lot", l.Number + " " + g.row(l).Name(), fmt.Sprintf("/lots/%d", l.ID)})
			lots[l.ID] = true
		}
	}
	for _, r := range byID(g.runs) {
		if r.Number() == q {
			src = append(src, TraceSource{"Run", r.Number() + " " + r.KindText(), fmt.Sprintf("/runs/%d", r.ID)})
			for _, l := range g.outs[r.ID] {
				lots[l.ID] = true
			}
		}
	}
	for _, x := range byID(g.ships) {
		if x.Number() == q {
			src = append(src, TraceSource{"Shipment", x.Number() + " to " + g.customers[x.CustomerID].Name, fmt.Sprintf("/shipments/%d", x.ID)})
			for lot, lines := range g.byShip {
				if slices.ContainsFunc(lines, func(l ShipLine) bool { return l.ShipmentID == x.ID }) {
					lots[lot] = true
				}
			}
		}
	}
	loads := map[int64]bool{}
	for _, p := range byID(g.suppliers) {
		if p.Code == q || p.Holding == q {
			src = append(src, TraceSource{"Supplier", p.Label(), fmt.Sprintf("/suppliers/%d", p.ID)})
			for _, d := range g.deliveries {
				loads[d.ID] = loads[d.ID] || d.SupplierID == p.ID
			}
			for _, l := range g.lots {
				if l.SupplierID == p.ID {
					lots[l.ID] = true
				}
			}
		}
	}
	for _, d := range byID(g.deliveries) {
		if d.Number() == q || d.Document == q {
			src = append(src, TraceSource{"Delivery", d.Number() + " from " + g.suppliers[d.SupplierID].Name, fmt.Sprintf("/deliveries/%d", d.ID)})
			loads[d.ID] = true
		}
	}
	for _, a := range byID(g.animals) {
		if a.Tag == q {
			src = append(src, TraceSource{"Animal", a.Tag + " " + a.Species, fmt.Sprintf("/animals/%d", a.ID)})
		}
		if a.Tag == q || loads[a.DeliveryID] {
			animals[a.ID] = true
			if a.LotID != 0 {
				lots[a.LotID] = true
			}
		}
	}
	return src, lots, animals
}

// byID lists the records of an index in the order they were made.
func byID[T any, P store.Row[T]](m map[int64]T) []T {
	ids := make([]int64, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := make([]T, 0, len(m))
	for _, id := range ids {
		out = append(out, m[id])
	}
	return out
}

func (g *graph) rows(ids map[int64]bool) []LotRow {
	var out []LotRow
	for _, l := range byID(g.lots) {
		if ids[l.ID] {
			out = append(out, g.row(l))
		}
	}
	return out
}

func (g *graph) trace(q string) Trace {
	src, lots, direct := g.find(q)
	t := Trace{Query: q, Sources: src, Start: g.rows(lots)}
	if len(src) == 0 {
		return t
	}
	before, after := g.back(lots), g.forward(lots)
	t.After = g.rows(after)
	for _, l := range g.rows(before) {
		if !lots[l.ID] {
			t.Before = append(t.Before, l)
		}
	}
	for _, a := range g.animalsOf(before) {
		direct[a.ID] = true
	}
	shares := map[int64]*SupplierShare{}
	share := func(id int64) *SupplierShare {
		if shares[id] == nil {
			shares[id] = &SupplierShare{Supplier: g.suppliers[id]}
		}
		return shares[id]
	}
	for _, a := range byID(g.animals) {
		if !direct[a.ID] {
			continue
		}
		d := g.deliveries[a.DeliveryID]
		t.Animals = append(t.Animals, AnimalRow{a, d, g.suppliers[d.SupplierID]})
		share(d.SupplierID).Animals += a.Heads
		if a.Status == AnimalWaiting || a.Status == AnimalFit || a.Status == AnimalKilled {
			t.Waiting++
		}
	}
	for id := range before {
		if l := g.lots[id]; l.SupplierID != 0 {
			x := share(l.SupplierID)
			x.Received = round2(x.Received + l.Kg)
		}
	}
	for _, id := range slices.Sorted(keys(shares)) {
		t.Suppliers = append(t.Suppliers, *shares[id])
	}
	customers, trips := map[int64]*CustomerShare{}, map[int64]bool{}
	for _, l := range t.After {
		t.InStock = round2(t.InStock + l.Stock)
		if l.Hold != "" {
			t.Held = round2(t.Held + l.Stock)
		}
		for _, x := range g.sales(l.ID) {
			t.Sales = append(t.Sales, x)
			if x.Shipment.Status != ShipDispatched {
				t.Loading = round2(t.Loading + x.Kg)
				continue
			}
			t.Shipped = round2(t.Shipped + x.Kg)
			c := customers[x.Customer.ID]
			if c == nil {
				c = &CustomerShare{Customer: x.Customer, First: x.Shipment.DispatchedAt}
				customers[x.Customer.ID] = c
			}
			c.Kg, c.Returned = round2(c.Kg+x.Kg), round2(c.Returned+x.Returned)
			if !trips[x.Shipment.ID] {
				trips[x.Shipment.ID] = true
				c.Shipments++
			}
			if x.Shipment.DispatchedAt.Before(c.First) {
				c.First = x.Shipment.DispatchedAt
			}
			if x.Shipment.DispatchedAt.After(c.Last) {
				c.Last = x.Shipment.DispatchedAt
			}
		}
	}
	for _, id := range slices.Sorted(keys(customers)) {
		t.Customers = append(t.Customers, *customers[id])
	}
	return t
}

func keys[V any](m map[int64]V) func(func(int64) bool) {
	return func(yield func(int64) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// TraceCode searches a code and follows it to animals, suppliers and customers.
func (s *Service) TraceCode(q string) (Trace, error) {
	var t Trace
	err := s.db.View(func(tx *store.Tx) error { t = s.load(tx).trace(q); return nil })
	return t, err
}

// HoldTrace stops everything that the search found: lots in stock or on a
// truck that has not left, and animals before their release.
func (s *Service) HoldTrace(actor, q, reason string) (lots, animals int, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		t := s.load(tx).trace(q)
		waiting := map[int64]bool{}
		for _, x := range t.Sales {
			waiting[x.LotID] = waiting[x.LotID] || x.Shipment.Status == ShipLoading
		}
		for _, r := range t.After {
			if l := r.Lot; l.Hold == "" && (l.Stock > 0 || waiting[l.ID]) {
				l.Hold = reason
				if err := s.lots.Update(tx, &l); err != nil {
					return err
				}
				if err := s.audit.Add(tx, actor, "put on hold", "lot", l.ID, reason+", trace of "+q); err != nil {
					return err
				}
				lots++
			}
		}
		for _, r := range t.Animals {
			if a := r.Animal; a.Hold == "" && (a.Status == AnimalWaiting || a.Status == AnimalFit || a.Status == AnimalKilled) {
				a.Hold = reason
				if err := s.animals.Update(tx, &a); err != nil {
					return err
				}
				if err := s.audit.Add(tx, actor, "put on hold", "animal", a.ID, reason+", trace of "+q); err != nil {
					return err
				}
				animals++
			}
		}
		if lots+animals == 0 {
			return fault.Invalid("", "Nothing is left here that can be put on hold.")
		}
		return nil
	})
	return lots, animals, err
}

// Exercises lists trace exercises, newest first.
func (s *Service) Exercises() ([]Exercise, error) {
	var out []Exercise
	err := s.db.View(func(tx *store.Tx) error {
		out = s.exercises.List(tx, nil)
		slices.Reverse(out)
		return nil
	})
	return out, err
}

// ExerciseByID returns one exercise.
func (s *Service) ExerciseByID(id int64) (Exercise, error) { return get(s, s.exercises, id) }

// StartExercise starts the clock for a code.
func (s *Service) StartExercise(actor, q, reason string) (int64, error) {
	e := Exercise{Code: code(q), Reason: reason, By: actor, StartedAt: time.Now().UTC()}
	err := s.db.Update(func(tx *store.Tx) error {
		t := s.load(tx).trace(q)
		if !t.Found() {
			return fault.Invalid("code", "Nothing in the records has the code %s.", e.Code)
		}
		if len(t.Start) == 0 {
			return fault.Invalid("code", "%s has no released carcass and no lot yet. There is no weight to balance.", e.Code)
		}
		e.Target = s.config(tx).TraceMinutes
		return save(s, tx, s.exercises, &e, actor, "exercise", e.Code+": "+reason)
	})
	return e.ID, err
}

// StopExercise stops the clock and balances the start lots:
//
//	accounted % = (used in runs + shipped + destroyed or corrected + counted in the store) / made x 100
func (s *Service) StopExercise(actor string, id int64, found float64, note string) error {
	return s.db.Update(func(tx *store.Tx) error {
		e, err := s.exercises.Get(tx, id)
		if err != nil {
			return err
		}
		if !e.Open() {
			return fault.Invalid("", "%s is already finished.", e.Number())
		}
		g := s.load(tx)
		t := g.trace(e.Code)
		for _, l := range t.Start {
			e.Made += l.Kg
			e.Book += l.Stock
			for _, in := range g.byLot[l.ID] {
				e.Used += in.Kg
			}
			for _, x := range g.byShip[l.ID] {
				e.Shipped += x.Kg
			}
			for _, c := range g.changes[l.ID] {
				e.Changed -= c.Kg
			}
		}
		e.Made, e.Book, e.Used, e.Shipped, e.Changed = round2(e.Made), round2(e.Book), round2(e.Used), round2(e.Shipped), round2(e.Changed)
		e.Found, e.Note, e.StoppedAt = found, note, time.Now().UTC()
		e.Lots, e.Animals, e.Customers = len(t.After), int(t.Heads()), len(t.Customers)
		if found != e.Book && note == "" {
			return fault.Invalid("", "The records say %g kg, you counted %g kg. Explain the difference in the note.", e.Book, found)
		}
		if err := s.exercises.Update(tx, &e); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "finished", "exercise", id, fmt.Sprintf("%.1f %% accounted for in %d minutes", e.Accounted(), int(e.Took().Minutes())))
	})
}
