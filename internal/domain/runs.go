package domain

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"zenvosoft.com/meat-processing-traceability-app/internal/platform/audit"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/fault"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/store"
)

// InputRow is meat in a run with its lot.
type InputRow struct {
	Input
	Lot LotRow
}

// RunRow is a run with its sums.
type RunRow struct {
	Run
	In  float64
	Out float64
	Use []InputRow
	Got []LotRow
}

// Total is everything that went in.
func (r RunRow) Total() float64 { return round2(r.In + r.OtherKg) }

// Yield = output / (meat + other ingredients) x 100.
func (r RunRow) Yield() float64 { return ratio(r.Out, r.Total()) * 100 }

// Missing = in - out - waste.
func (r RunRow) Missing() float64 { return round2(r.Total() - r.Out - r.WasteKg) }

// MissingPct is the missing weight as a percentage of the input.
func (r RunRow) MissingPct() float64 { return ratio(r.Missing(), r.Total()) * 100 }

// Share is the weight of an output as a percentage of the input.
func (r RunRow) Share(kg float64) float64 { return ratio(kg, r.Total()) * 100 }

func (s *Service) runRows(tx *store.Tx, g *graph, keep func(Run) bool) []RunRow {
	var out []RunRow
	for _, r := range slices.Backward(s.runs.List(tx, keep)) {
		out = append(out, g.run(r))
	}
	return out
}

// Runs lists runs, newest first.
func (s *Service) Runs(q, kind, status string, from, to time.Time) ([]RunRow, error) {
	var out []RunRow
	err := s.db.View(func(tx *store.Tx) error {
		out = s.runRows(tx, s.load(tx), func(r Run) bool {
			return (kind == "" || r.Kind == kind) && (status == "" || r.Status == status) && within(r.StartedAt, from, to) && has(r.Number()+" "+r.Room+" "+r.Note, q)
		})
		return nil
	})
	return out, err
}

// RunView is everything on the page of a run.
type RunView struct {
	RunRow
	Origin   Origin
	Animals  int64
	Offer    []LotRow // lots that can go in
	Products []Product
	Warnings []string
	History  []audit.Entry
}

// RunByID returns one run.
func (s *Service) RunByID(id int64) (RunView, error) {
	var v RunView
	err := s.db.View(func(tx *store.Tx) error {
		r, err := s.runs.Get(tx, id)
		if err != nil {
			return err
		}
		g := s.load(tx)
		v.RunRow = g.run(r)
		v.Origin = g.runOrigin(id)
		start := map[int64]bool{}
		for _, u := range v.Use {
			start[u.LotID] = true
		}
		for _, a := range g.animalsOf(g.back(start)) {
			v.Animals += a.Heads
		}
		for _, l := range v.Got {
			if !v.Origin.UseBy.IsZero() && l.UseBy.After(v.Origin.UseBy) {
				v.Warnings = append(v.Warnings, fmt.Sprintf("Lot %s may be used until %s, but meat in this run only until %s.", l.Number, day(l.UseBy), day(v.Origin.UseBy)))
			}
		}
		if len(v.Origin.Born) > 1 || len(v.Origin.Slaughtered) > 1 {
			v.Warnings = append(v.Warnings, "This run mixes origins. The labels name all of them.")
		}
		for _, u := range v.Use {
			if u.Lot.Hold != "" {
				v.Warnings = append(v.Warnings, fmt.Sprintf("Lot %s in this run is on hold: %s.", u.Lot.Number, u.Lot.Hold))
			}
		}
		if r.Status == RunOpen {
			v.Offer = s.lotRows(tx, g, func(l Lot) bool {
				return l.Stock > 0 && l.Hold == "" && !l.Expired(time.Now()) && l.RunID != id && (r.Kind == RunCutting || l.Kind != LotCarcass)
			})
			slices.Reverse(v.Offer) // oldest first
			for _, p := range s.products.List(tx, func(p Product) bool { return p.Active }) {
				if r.Kind == RunProcessing || p.Species == "" || len(v.Origin.Species) == 0 || slices.Contains(v.Origin.Species, p.Species) {
					v.Products = append(v.Products, p)
				}
			}
		}
		v.History = s.audit.For(tx, "run", id)
		return nil
	})
	return v, err
}

// StartRun opens a run.
func (s *Service) StartRun(actor string, in Run) (int64, error) {
	err := s.db.Update(func(tx *store.Tx) error {
		in.Status, in.StartedAt, in.CutNo = RunOpen, time.Now().UTC(), s.config(tx).CutNo
		return save(s, tx, s.runs, &in, actor, "run", in.KindText()+", "+in.Room)
	})
	return in.ID, err
}

// changeRun changes an open run and writes the audit line.
func (s *Service) changeRun(actor string, id int64, action string, change func(tx *store.Tx, r *Run, g *graph) (string, error)) error {
	return s.db.Update(func(tx *store.Tx) error {
		r, err := s.runs.Get(tx, id)
		if err != nil {
			return err
		}
		if r.Status != RunOpen {
			return fault.Invalid("", "%s is %s.", r.Number(), r.Status)
		}
		detail, err := change(tx, &r, s.load(tx))
		if err != nil {
			return err
		}
		if err := s.runs.Update(tx, &r); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, action, "run", id, detail)
	})
}

// AddInput takes meat of a lot into a run.
func (s *Service) AddInput(actor string, id, lotID int64, part string, kg float64) error {
	return s.changeRun(actor, id, "meat taken in", func(tx *store.Tx, r *Run, g *graph) (string, error) {
		l, err := s.take(tx, lotID, kg, time.Now())
		if err != nil {
			return "", err
		}
		if l.RunID == id {
			return "", fault.Invalid("", "Lot %s comes out of this run.", l.Number)
		}
		if r.Kind == RunProcessing && l.Kind == LotCarcass {
			return "", fault.Invalid("", "A carcass must be cut first.")
		}
		if r.Kind == RunCutting {
			if err := checkCutting(s.config(tx), g, id, l); err != nil {
				return "", err
			}
		}
		// A loop would break the trace: the lot must not contain meat of this run.
		if above := g.back(map[int64]bool{lotID: true}); slices.ContainsFunc(g.outs[id], func(o Lot) bool { return above[o.ID] }) {
			return "", fault.Invalid("", "Lot %s already contains meat of this run.", l.Number)
		}
		if old, ok := s.inputs.First(tx, func(x Input) bool { return x.RunID == id && x.LotID == lotID && x.Part == part }); ok {
			old.Kg = round2(old.Kg + kg)
			err = s.inputs.Update(tx, &old)
		} else {
			err = s.inputs.Insert(tx, &Input{RunID: id, LotID: lotID, Part: part, Kg: kg})
		}
		return strings.TrimSpace(fmt.Sprintf("%g kg of %s %s", kg, l.Number, part)), err
	})
}

// checkCutting keeps a cutting run to one species and, when the settings ask
// for it, to one origin and a number of carcasses.
func checkCutting(cfg Settings, g *graph, run int64, l Lot) error {
	now := g.runOrigin(run)
	if len(g.byRun[run]) == 0 {
		return nil
	}
	next := g.origin(l.ID)
	if l.Species != "" && len(now.Species) > 0 && !slices.Contains(now.Species, l.Species) {
		return fault.Invalid("", "This run cuts %s. Start another run for %s.", strings.Join(now.Species, ", "), l.Species)
	}
	if cfg.OneOrigin && now.Text() != next.Text() {
		return fault.Invalid("", "The origin differs. This run: %s. Lot %s: %s. Start another run.", now.Text(), l.Number, next.Text())
	}
	if cfg.MaxCarcasses > 0 && l.Kind == LotCarcass {
		seen := map[int64]bool{l.ID: true}
		for _, in := range g.byRun[run] {
			if g.lots[in.LotID].Kind == LotCarcass {
				seen[in.LotID] = true
			}
		}
		if int64(len(seen)) > cfg.MaxCarcasses {
			return fault.Invalid("", "A run may take at most %d carcasses.", cfg.MaxCarcasses)
		}
	}
	return nil
}

// RemoveInput puts meat back that was entered by mistake.
func (s *Service) RemoveInput(actor string, id, line int64) error {
	return s.changeRun(actor, id, "meat put back", func(tx *store.Tx, r *Run, g *graph) (string, error) {
		in, err := s.inputs.Get(tx, line)
		if err != nil || in.RunID != id {
			return "", store.ErrNotFound
		}
		if x := g.run(*r); x.Out > round2(x.Total()-in.Kg) {
			return "", fault.Invalid("", "%g kg already came out of this run. Cancel those lots first.", x.Out)
		}
		if err := s.giveBack(tx, in.LotID, in.Kg); err != nil {
			return "", err
		}
		return fmt.Sprintf("%g kg of %s", in.Kg, g.lots[in.LotID].Number), s.inputs.Delete(tx, line)
	})
}

// SetOther records salt, spices, water and casings of a processing run.
func (s *Service) SetOther(actor string, id int64, kg float64, what string) error {
	return s.changeRun(actor, id, "other ingredients", func(_ *store.Tx, r *Run, g *graph) (string, error) {
		if r.Kind != RunProcessing {
			return "", fault.Invalid("", "Only a processing run has other ingredients.")
		}
		if kg > 0 && what == "" {
			return "", fault.Invalid("", "Name the ingredients with their lot numbers.")
		}
		if x := g.run(*r); x.Out > round2(x.In+kg) {
			return "", fault.Invalid("", "%g kg already came out of this run.", x.Out)
		}
		r.OtherKg, r.Other = round2(kg), what
		return fmt.Sprintf("%g kg: %s", kg, what), nil
	})
}

// AddOutput packs a product in a run and makes it a new lot. A reference that
// is already known returns the first lot and changes nothing.
func (s *Service) AddOutput(actor string, id int64, in Lot) (out Lot, repeated bool, err error) {
	if in.Ref != "" {
		err = s.db.View(func(tx *store.Tx) error {
			out, repeated = s.lots.First(tx, func(l Lot) bool { return l.Ref == in.Ref })
			return nil
		})
		if err != nil || repeated {
			return out, repeated, err
		}
	}
	err = s.changeRun(actor, id, "packed", func(tx *store.Tx, r *Run, g *graph) (string, error) {
		if in.Ref != "" && s.lots.Count(tx, func(l Lot) bool { return l.Ref == in.Ref }) > 0 {
			return "", fault.Invalid("", "Reference %s is being booked already. Send it again.", in.Ref)
		}
		p, err := s.products.Get(tx, in.ProductID)
		if err != nil {
			return "", err
		}
		x, from := g.run(*r), g.runOrigin(id)
		if !p.Active {
			return "", fault.Invalid("", "%s is not in use.", p.Label())
		}
		if x.In == 0 {
			return "", fault.Invalid("", "Take meat into the run first.")
		}
		if r.Kind == RunCutting && p.Species != "" && !slices.Contains(from.Species, p.Species) {
			return "", fault.Invalid("", "%s is not made of %s.", p.Label(), strings.Join(from.Species, ", "))
		}
		if left := round2(x.Total() - x.Out); in.Kg > left {
			return "", fault.Invalid("", "Only %g kg of the input are left.", left)
		}
		if age := days(from.KilledFrom, time.Now()); p.MaxAge > 0 && age > p.MaxAge {
			return "", fault.Invalid("", "%s must be made within %d days after slaughter. The oldest meat in this run was slaughtered %d days ago.", p.Label(), p.MaxAge, age)
		}
		in.Kind, in.RunID, in.Stock, in.MadeOn = LotMade, id, in.Kg, Today()
		if in.Species = p.Species; in.Species == "" && len(from.Species) == 1 {
			in.Species = from.Species[0]
		}
		if in.UseBy.IsZero() && p.ShelfDays > 0 {
			in.UseBy = Today().AddDate(0, 0, int(p.ShelfDays))
		}
		if in.Expired(time.Now()) {
			return "", fault.Invalid("", "The use-by date is over.")
		}
		if err := s.insertLot(tx, &in, "L"); err != nil {
			return "", err
		}
		out = in
		detail := fmt.Sprintf("%s, %g kg %s, use by %s", in.Number, in.Kg, p.Label(), day(in.UseBy))
		if err := s.audit.Add(tx, actor, "created", "lot", in.ID, detail+", "+r.Number()); err != nil {
			return "", err
		}
		return detail, nil
	})
	return out, false, err
}

// VoidOutput cancels a lot that was packed by mistake and never touched.
func (s *Service) VoidOutput(actor string, id, lotID int64) error {
	return s.changeRun(actor, id, "lot cancelled", func(tx *store.Tx, _ *Run, g *graph) (string, error) {
		l, err := s.lots.Get(tx, lotID)
		if err != nil || l.RunID != id {
			return "", store.ErrNotFound
		}
		if l.Void || l.Stock != l.Kg || len(g.byLot[lotID]) > 0 || len(g.byShip[lotID]) > 0 || len(g.changes[lotID]) > 0 {
			return "", fault.Invalid("", "Lot %s was already used, shipped, counted or cancelled.", l.Number)
		}
		was := l.Kg
		l.Void, l.Kg, l.Stock, l.Packs = true, 0, 0, 0
		if err := s.lots.Update(tx, &l); err != nil {
			return "", err
		}
		detail := fmt.Sprintf("%s, %g kg", l.Number, was)
		return detail, s.audit.Add(tx, actor, "cancelled", "lot", lotID, detail)
	})
}

// CloseRun ends a run. More missing weight than the tolerance needs a remark.
func (s *Service) CloseRun(actor string, id int64, waste float64, doc, remark string) error {
	return s.changeRun(actor, id, "closed", func(tx *store.Tx, r *Run, g *graph) (string, error) {
		r.WasteKg, r.WasteDoc, r.Remark = round2(waste), doc, remark
		x := g.run(*r)
		if x.In == 0 || x.Out == 0 {
			return "", fault.Invalid("", "A run needs meat in and at least one lot out. Cancel it if nothing was done.")
		}
		if x.Missing() < 0 {
			return "", fault.Invalid("", "Output and waste are %g kg more than the input. Check the weights.", -x.Missing())
		}
		if waste > 0 && doc == "" {
			return "", fault.Invalid("", "Enter the collection document or container of the waste.")
		}
		if limit := s.config(tx).Tolerance; math.Round(x.MissingPct()*100)/100 > limit && remark == "" {
			return "", fault.Invalid("", "%g kg (%.1f %%) are missing. Above %g %% explain it in the remark.", x.Missing(), x.MissingPct(), limit)
		}
		r.Status, r.ClosedAt = RunClosed, time.Now().UTC()
		return strings.TrimSuffix(fmt.Sprintf("in %g kg, out %g kg, waste %g kg, missing %g kg, %s", x.Total(), x.Out, waste, x.Missing(), remark), ", "), nil
	})
}

// ReopenRun opens a closed run again.
func (s *Service) ReopenRun(actor string, id int64, reason string) error {
	return s.db.Update(func(tx *store.Tx) error {
		r, err := s.runs.Get(tx, id)
		if err != nil {
			return err
		}
		if r.Status != RunClosed {
			return fault.Invalid("", "Only a closed run can be opened again.")
		}
		r.Status, r.ClosedAt = RunOpen, time.Time{}
		if err := s.runs.Update(tx, &r); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "opened again", "run", id, reason)
	})
}

// CancelRun gives all meat back. It is refused when lots were packed.
func (s *Service) CancelRun(actor string, id int64, reason string) error {
	return s.changeRun(actor, id, "cancelled", func(tx *store.Tx, r *Run, g *graph) (string, error) {
		if g.run(*r).Out > 0 {
			return "", fault.Invalid("", "Lots came out of this run. Cancel them first.")
		}
		for _, in := range g.byRun[id] {
			if err := s.giveBack(tx, in.LotID, in.Kg); err != nil {
				return "", err
			}
			if err := s.inputs.Delete(tx, in.ID); err != nil {
				return "", err
			}
		}
		r.Status, r.Remark, r.OtherKg = RunCancelled, reason, 0
		return reason, nil
	})
}
