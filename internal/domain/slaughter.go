package domain

import (
	"fmt"
	"slices"
	"time"

	"zenvosoft.com/meat-processing-traceability-app/internal/platform/audit"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/fault"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/store"
)

// AnimalRow is an animal with its delivery and supplier.
type AnimalRow struct {
	Animal
	Delivery Delivery
	Supplier Supplier
}

// AnimalFilter narrows the list of animals.
type AnimalFilter struct {
	Q        string
	Status   string
	Species  string
	Supplier int64
	From, To time.Time // arrival
}

func (s *Service) animalRows(tx *store.Tx, keep func(Animal) bool) []AnimalRow {
	deliveries, suppliers := index(tx, s.deliveries), index(tx, s.suppliers)
	var out []AnimalRow
	for _, a := range slices.Backward(s.animals.List(tx, keep)) {
		d := deliveries[a.DeliveryID]
		out = append(out, AnimalRow{a, d, suppliers[d.SupplierID]})
	}
	return out
}

// Animals lists animals, newest first.
func (s *Service) Animals(f AnimalFilter) ([]AnimalRow, error) {
	var out []AnimalRow
	err := s.db.View(func(tx *store.Tx) error {
		for _, a := range s.animalRows(tx, func(a Animal) bool {
			return (f.Status == "" || a.Status == f.Status || (f.Status == "hold" && a.Hold != "")) && (f.Species == "" || a.Species == f.Species)
		}) {
			if (f.Supplier == 0 || a.Supplier.ID == f.Supplier) && within(a.Delivery.ArrivedAt, f.From, f.To) &&
				has(a.Tag+" "+a.CarcassNumber()+" "+a.Supplier.Label()+" "+a.Delivery.Number(), f.Q) {
				out = append(out, a)
			}
		}
		return nil
	})
	return out, err
}

// AnimalView is everything on the page of an animal.
type AnimalView struct {
	AnimalRow
	Lot       Lot
	NeedsTest bool
	Blocks    []string // what stands against the next step
	History   []audit.Entry
}

// AnimalByID returns one animal.
func (s *Service) AnimalByID(id int64) (AnimalView, error) {
	var v AnimalView
	err := s.db.View(func(tx *store.Tx) error {
		rows := s.animalRows(tx, func(a Animal) bool { return a.ID == id })
		if len(rows) == 0 {
			return store.ErrNotFound
		}
		v.AnimalRow = rows[0]
		if v.LotID != 0 {
			var err error
			if v.Lot, err = s.lots.Get(tx, v.LotID); err != nil {
				return err
			}
		}
		cfg := s.config(tx)
		v.NeedsTest = needsTest(cfg, v.Animal)
		v.Blocks = blocks(cfg, v.Animal, time.Now())
		v.History = s.audit.For(tx, "animal", id)
		return nil
	})
	return v, err
}

// needsTest applies the age limit for laboratory tests to cattle. An unknown
// birth date counts as old.
func needsTest(cfg Settings, a Animal) bool {
	if cfg.TestMonths == 0 || a.Species != "Cattle" {
		return false
	}
	at := a.KilledAt
	if at.IsZero() {
		at = time.Now()
	}
	return a.BornOn.IsZero() || a.Months(at) >= cfg.TestMonths
}

// blocks lists the reasons against slaughter or release.
func blocks(cfg Settings, a Animal, at time.Time) []string {
	var out []string
	if a.Hold != "" {
		out = append(out, "On hold: "+a.Hold+".")
	}
	switch a.Status {
	case AnimalWaiting, AnimalFit:
		if !a.WaitUntil.IsZero() && !Midnight(at).After(a.WaitUntil) {
			out = append(out, "The withdrawal period of a medicine runs until "+day(a.WaitUntil)+".")
		}
	case AnimalKilled:
		if needsTest(cfg, a) && a.Test != "negative" {
			if a.Test == "positive" {
				out = append(out, "The laboratory test is positive. The carcass must be condemned.")
			} else {
				out = append(out, fmt.Sprintf("A laboratory test is needed (from %d months of age) and has no result yet.", cfg.TestMonths))
			}
		}
	}
	return out
}

// changeAnimal runs one step on an animal and writes the audit line.
func (s *Service) changeAnimal(actor string, id int64, action string, change func(tx *store.Tx, a *Animal) (string, error)) error {
	return s.db.Update(func(tx *store.Tx) error {
		a, err := s.animals.Get(tx, id)
		if err != nil {
			return err
		}
		detail, err := change(tx, &a)
		if err != nil {
			return err
		}
		if err := s.animals.Update(tx, &a); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, action, "animal", id, detail)
	})
}

// Inspect records the inspection of the living animal.
func (s *Service) Inspect(actor string, id int64, fit bool, note string) error {
	action := "found fit for slaughter"
	if !fit {
		action = "condemned before slaughter"
	}
	return s.changeAnimal(actor, id, action, func(_ *store.Tx, a *Animal) (string, error) {
		if a.Status != AnimalWaiting {
			return "", fault.Invalid("", "%s is already inspected.", a.Tag)
		}
		if !fit && note == "" {
			return "", fault.Invalid("", "Enter the reason.")
		}
		a.Status, a.Reason = AnimalFit, note
		if !fit {
			a.Status = AnimalCondemned
		}
		return note, nil
	})
}

// InspectAll passes every waiting animal of a delivery.
func (s *Service) InspectAll(actor string, delivery int64) (int, error) {
	n := 0
	err := s.db.Update(func(tx *store.Tx) error {
		if _, err := s.deliveries.Get(tx, delivery); err != nil {
			return err
		}
		for _, a := range s.animals.List(tx, func(a Animal) bool { return a.DeliveryID == delivery && a.Status == AnimalWaiting && a.Hold == "" }) {
			a.Status = AnimalFit
			if err := s.animals.Update(tx, &a); err != nil {
				return err
			}
			if err := s.audit.Add(tx, actor, "found fit for slaughter", "animal", a.ID, "with the whole delivery"); err != nil {
				return err
			}
			n++
		}
		if n == 0 {
			return fault.Invalid("", "No animal of this delivery is waiting for inspection.")
		}
		return s.audit.Add(tx, actor, "inspected", "delivery", delivery, fmt.Sprintf("%d records found fit", n))
	})
	return n, err
}

// Died records an animal that died before slaughter.
func (s *Service) Died(actor string, id int64, reason string) error {
	return s.changeAnimal(actor, id, "died", func(_ *store.Tx, a *Animal) (string, error) {
		if a.Status != AnimalWaiting && a.Status != AnimalFit {
			return "", fault.Invalid("", "%s is no longer in the lairage.", a.Tag)
		}
		a.Status, a.Reason = AnimalDead, reason
		return reason, nil
	})
}

// Kill records slaughter with the hot carcass weight. The kill number counts
// from 1 each day. The same weight sent again changes nothing.
func (s *Service) Kill(actor string, id int64, kg float64, grade, fat string) (a Animal, repeated bool, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		if a, err = s.animals.Get(tx, id); err != nil {
			return err
		}
		if a.Status == AnimalKilled && a.HotKg == kg {
			repeated = true
			return nil
		}
		cfg, now := s.config(tx), time.Now()
		switch a.Status {
		case AnimalFit:
		case AnimalWaiting:
			return fault.Invalid("", "%s was not inspected before slaughter.", a.Tag)
		default:
			return fault.Invalid("", "%s is %s.", a.Tag, a.StatusText())
		}
		if b := blocks(cfg, a, now); len(b) > 0 {
			return fault.Invalid("", "%s: %s", a.Tag, b[0])
		}
		if err := checkCarcass(cfg, a, kg, grade, fat); err != nil {
			return err
		}
		a.KillNo, a.KilledAt = 1, now.UTC()
		for _, x := range s.animals.List(tx, func(x Animal) bool { return x.KillNo > 0 && Midnight(x.KilledAt).Equal(Midnight(now)) }) {
			a.KillNo = max(a.KillNo, x.KillNo+1)
		}
		a.Status, a.HotKg, a.Grade, a.Fat = AnimalKilled, kg, grade, fat
		if err := s.animals.Update(tx, &a); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "slaughtered", "animal", id, fmt.Sprintf("%s, hot %g kg, %s %s", a.CarcassNumber(), kg, grade, fat))
	})
	return a, repeated, err
}

func checkCarcass(cfg Settings, a Animal, kg float64, grade, fat string) error {
	if a.LiveKg > 0 && kg >= a.LiveKg {
		return fault.Invalid("", "The carcass cannot weigh as much as the living animal (%g kg).", a.LiveKg)
	}
	grades, fats := cfg.GradeLists()
	if (grade != "" && !slices.Contains(grades, grade)) || (fat != "" && !slices.Contains(fats, fat)) {
		return fault.Invalid("", "Conformation %q or fat class %q is not in the settings.", grade, fat)
	}
	return nil
}

// Regrade corrects weight and classification before the release.
func (s *Service) Regrade(actor string, id int64, kg float64, grade, fat, reason string) error {
	return s.changeAnimal(actor, id, "weight or class corrected", func(tx *store.Tx, a *Animal) (string, error) {
		if a.Status != AnimalKilled {
			return "", fault.Invalid("", "Only a carcass that is not released can be corrected.")
		}
		if err := checkCarcass(s.config(tx), *a, kg, grade, fat); err != nil {
			return "", err
		}
		was := fmt.Sprintf("%g kg %s %s", a.HotKg, a.Grade, a.Fat)
		a.HotKg, a.Grade, a.Fat = kg, grade, fat
		return fmt.Sprintf("%g kg %s %s, was %s: %s", kg, grade, fat, was, reason), nil
	})
}

// RecordTest stores a laboratory result.
func (s *Service) RecordTest(actor string, id int64, result, ref string) error {
	return s.changeAnimal(actor, id, "laboratory test", func(_ *store.Tx, a *Animal) (string, error) {
		if a.Status != AnimalKilled {
			return "", fault.Invalid("", "A result is recorded between slaughter and release.")
		}
		a.Test, a.TestRef = result, ref
		return result + ", " + ref, nil
	})
}

// Release turns an inspected carcass into a lot that can be cut or sold.
func (s *Service) Release(actor string, id int64, cold, temp, trim float64, place string) error {
	return s.changeAnimal(actor, id, "released", func(tx *store.Tx, a *Animal) (string, error) {
		if a.Status != AnimalKilled {
			return "", fault.Invalid("", "%s is %s.", a.Tag, a.StatusText())
		}
		cfg := s.config(tx)
		if b := blocks(cfg, *a, time.Now()); len(b) > 0 {
			return "", fault.Invalid("", "%s", b[0])
		}
		if temp > cfg.MaxTemp {
			return "", fault.Invalid("", "The core is %g °C. It must be at most %g °C.", temp, cfg.MaxTemp)
		}
		if cold > a.HotKg-trim {
			return "", fault.Invalid("", "At most %g kg can be left: %g kg hot weight less %g kg cut off.", round2(a.HotKg-trim), a.HotKg, trim)
		}
		a.Status, a.ColdKg, a.Temp, a.TrimKg, a.ReleasedAt = AnimalReleased, cold, temp, trim, time.Now().UTC()
		l := Lot{
			Number: a.CarcassNumber(), Kind: LotCarcass, AnimalID: id, Species: a.Species, Kg: cold, Stock: cold, Packs: a.Heads,
			MadeOn: Midnight(a.KilledAt), KilledOn: Midnight(a.KilledAt), Place: place,
			Born: list(a.BornIn), Reared: list(a.RearedIn), Slaughtered: add(nil, cfg.SlaughterNo),
		}
		if err := s.lots.Insert(tx, &l); err != nil {
			return "", err
		}
		a.LotID = l.ID
		detail := fmt.Sprintf("%s, cold %g kg, %g °C, %g kg cut off by the inspection", l.Number, cold, temp, trim)
		return detail, s.audit.Add(tx, actor, "created", "lot", l.ID, detail)
	})
}

// Condemn takes a whole carcass out after slaughter.
func (s *Service) Condemn(actor string, id int64, reason string) error {
	return s.changeAnimal(actor, id, "condemned", func(_ *store.Tx, a *Animal) (string, error) {
		if a.Status != AnimalKilled {
			return "", fault.Invalid("", "Only a carcass that is not released can be condemned. Destroy released meat from the page of the lot.")
		}
		a.Status, a.Reason = AnimalCondemned, reason
		return reason, nil
	})
}

// HoldAnimal stops (reason given) or frees an animal before its release.
func (s *Service) HoldAnimal(actor string, id int64, stop bool, reason string) error {
	action := "hold lifted"
	if stop {
		action = "put on hold"
	}
	return s.changeAnimal(actor, id, action, func(_ *store.Tx, a *Animal) (string, error) {
		if a.Status == AnimalReleased || a.Status == AnimalCondemned || a.Status == AnimalDead {
			return "", fault.Invalid("", "%s is %s. A hold is not possible here.", a.Tag, a.StatusText())
		}
		if stop == (a.Hold != "") {
			return "", fault.Invalid("", "The hold is already set or lifted.")
		}
		a.Hold = ""
		if stop {
			a.Hold = reason
		}
		return reason, nil
	})
}
