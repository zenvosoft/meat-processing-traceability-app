package domain

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"zenvosoft.com/meat-processing-traceability-app/internal/platform/audit"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/fault"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/store"
)

// LotRow is a lot with its names and its origin.
type LotRow struct {
	Lot
	Product  Product
	Supplier Supplier
	Tag      string // ear tag or group mark of a carcass
	Origin   Origin
	Warn     bool // the use-by date is near or over
}

// Name describes the content of the lot.
func (l LotRow) Name() string {
	if l.Kind == LotCarcass {
		return l.Species + " carcass"
	}
	return l.Product.Name
}

func (s *Service) lotRows(tx *store.Tx, g *graph, keep func(Lot) bool) []LotRow {
	limit := s.config(tx).WarnDays
	var out []LotRow
	for _, l := range slices.Backward(s.lots.List(tx, keep)) {
		r := g.row(l)
		r.Warn = l.Stock > 0 && !l.UseBy.IsZero() && l.DaysLeft() <= limit
		out = append(out, r)
	}
	return out
}

// LotFilter narrows the list of lots.
type LotFilter struct {
	Q       string
	State   string // stock (default), hold, due, all
	Kind    string
	Product int64
}

// Lots lists lots, newest first.
func (s *Service) Lots(f LotFilter) ([]LotRow, error) {
	var out []LotRow
	err := s.db.View(func(tx *store.Tx) error {
		for _, l := range s.lotRows(tx, s.load(tx), func(l Lot) bool {
			return !l.Void && (f.Kind == "" || l.Kind == f.Kind) && (f.Product == 0 || l.ProductID == f.Product) && (l.Stock > 0 || f.State == "all" || (f.State == "hold" && l.Hold != ""))
		}) {
			if (f.State != "hold" || l.Hold != "") && (f.State != "due" || l.Warn) &&
				has(strings.Join([]string{l.Number, l.TheirLot, l.Tag, l.Name(), l.Place, l.Supplier.Code}, " "), f.Q) {
				out = append(out, l)
			}
		}
		return nil
	})
	return out, err
}

// LotUse is meat of a lot that went somewhere.
type LotUse struct {
	Input Input
	Run   Run
}

// LotSale is meat of a lot in a shipment.
type LotSale struct {
	ShipLine
	Lot      LotRow
	Shipment Shipment
	Customer Customer
}

// LotView is everything on the page of a lot.
type LotView struct {
	LotRow
	Run     Run // where it was made
	Made    []LotRow
	Uses    []LotUse
	Sales   []LotSale
	Changes []Change
	History []audit.Entry
	Code    Barcode
}

// Used, Sold and Changed are sums for the balance of the lot.
func (v LotView) Used() float64 {
	t := 0.0
	for _, u := range v.Uses {
		t += u.Input.Kg
	}
	return round2(t)
}

// Sold is what was loaded for customers.
func (v LotView) Sold() float64 {
	t := 0.0
	for _, x := range v.Sales {
		t += x.Kg
	}
	return round2(t)
}

// Changed is what was destroyed or corrected, below zero for a loss.
func (v LotView) Changed() float64 {
	t := 0.0
	for _, c := range v.Changes {
		t += c.Kg
	}
	return round2(t)
}

// LotByID returns one lot.
func (s *Service) LotByID(id int64) (LotView, error) {
	var v LotView
	err := s.db.View(func(tx *store.Tx) error {
		g := s.load(tx)
		rows := s.lotRows(tx, g, func(l Lot) bool { return l.ID == id })
		if len(rows) == 0 {
			return store.ErrNotFound
		}
		v.LotRow = rows[0]
		v.Run = g.runs[v.RunID]
		for _, in := range g.byRun[v.RunID] {
			v.Made = append(v.Made, g.row(g.lots[in.LotID]))
		}
		for _, in := range g.byLot[id] {
			v.Uses = append(v.Uses, LotUse{in, g.runs[in.RunID]})
		}
		v.Sales = g.sales(id)
		v.Changes = g.changes[id]
		v.History = s.audit.For(tx, "lot", id)
		v.Code, _ = Code128(v.Number)
		return nil
	})
	return v, err
}

// LotIDByNumber finds a lot by its number.
func (s *Service) LotIDByNumber(number string) (int64, error) {
	var id int64
	err := s.db.View(func(tx *store.Tx) error {
		l, ok := s.lots.First(tx, func(l Lot) bool { return l.Number == code(number) && !l.Void })
		if !ok {
			return store.ErrNotFound
		}
		id = l.ID
		return nil
	})
	return id, err
}

// ReceiveLot books meat bought from another plant, with the origin printed on
// its label.
func (s *Service) ReceiveLot(actor string, in Lot, born, reared, slaughtered, cut string) (int64, error) {
	in.TheirLot = code(in.TheirLot)
	in.Born, in.Reared, in.Slaughtered, in.Cut = list(born), list(reared), list(slaughtered), list(cut)
	err := s.db.Update(func(tx *store.Tx) error {
		sup, err := s.suppliers.Get(tx, in.SupplierID)
		if err != nil {
			return err
		}
		p, err := s.products.Get(tx, in.ProductID)
		if err != nil {
			return err
		}
		if sup.Kind != "plant" {
			return fault.Invalid("supplier_id", "%s is not a meat plant. Book its animals as a delivery.", sup.Label())
		}
		if !sup.Approved(time.Now()) {
			return fault.Invalid("supplier_id", "%s is not approved (approved until %s).", sup.Label(), day(sup.ApprovedUntil))
		}
		if !p.Active {
			return fault.Invalid("product_id", "%s is not in use.", p.Label())
		}
		if in.KilledOn.After(Today()) {
			return fault.Invalid("killed_on", "The slaughter date is in the future.")
		}
		if in.Expired(time.Now()) {
			return fault.Invalid("use_by", "The use-by date is over.")
		}
		if _, dup := s.lots.First(tx, func(l Lot) bool {
			return l.TheirLot == in.TheirLot && l.SupplierID == in.SupplierID && l.ProductID == in.ProductID && !l.Void
		}); dup {
			return fault.Invalid("their_lot", "This lot of the supplier is already booked.")
		}
		in.Kind, in.Species, in.Stock, in.MadeOn = LotReceived, p.Species, in.Kg, Today()
		if err := s.insertLot(tx, &in, "B"); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "received", "lot", in.ID, fmt.Sprintf("%g kg %s from %s, their lot %s", in.Kg, p.Label(), sup.Label(), in.TheirLot))
	})
	return in.ID, err
}

// insertLot stores a lot and gives it a number from the day and its ID.
func (s *Service) insertLot(tx *store.Tx, l *Lot, prefix string) error {
	if err := s.lots.Insert(tx, l); err != nil {
		return err
	}
	l.Number = fmt.Sprintf("%s%s-%04d", prefix, time.Now().Format("060102"), l.ID)
	return s.lots.Update(tx, l)
}

// changeLot changes one lot and writes the audit line.
func (s *Service) changeLot(actor string, id int64, action string, change func(tx *store.Tx, l *Lot) (string, error)) error {
	return s.db.Update(func(tx *store.Tx) error {
		l, err := s.lots.Get(tx, id)
		if err != nil {
			return err
		}
		if l.Void {
			return fault.Invalid("", "Lot %s was cancelled.", l.Number)
		}
		detail, err := change(tx, &l)
		if err != nil {
			return err
		}
		if err := s.lots.Update(tx, &l); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, action, "lot", id, detail)
	})
}

// HoldLot stops (reason given) or frees a lot.
func (s *Service) HoldLot(actor string, id int64, stop bool, reason string) error {
	action := "hold lifted"
	if stop {
		action = "put on hold"
	}
	return s.changeLot(actor, id, action, func(_ *store.Tx, l *Lot) (string, error) {
		if stop == (l.Hold != "") {
			return "", fault.Invalid("", "The hold is already set or lifted.")
		}
		l.Hold = ""
		if stop {
			l.Hold = reason
		}
		return reason, nil
	})
}

// CountLot sets the stock to what was found.
func (s *Service) CountLot(actor string, id int64, kg float64, place, reason string) error {
	return s.changeLot(actor, id, "counted", func(tx *store.Tx, l *Lot) (string, error) {
		diff := round2(kg - l.Stock)
		if kg > l.Kg {
			return "", fault.Invalid("", "The lot had only %g kg at the start.", l.Kg)
		}
		if diff != 0 {
			if err := s.changes.Insert(tx, &Change{LotID: id, Kg: diff, Reason: reason, By: actor}); err != nil {
				return "", err
			}
		}
		was := l.Stock
		l.Stock = round2(kg)
		if place != "" {
			l.Place = place
		}
		return fmt.Sprintf("%g kg, was %g kg, %s: %s", l.Stock, was, l.Place, reason), nil
	})
}

// DestroyLot takes meat out for destruction. Meat on hold may be destroyed.
func (s *Service) DestroyLot(actor string, id int64, kg float64, reason string) error {
	return s.changeLot(actor, id, "destroyed", func(tx *store.Tx, l *Lot) (string, error) {
		if kg > l.Stock {
			return "", fault.Invalid("", "Only %g kg are in stock.", l.Stock)
		}
		l.Stock = round2(l.Stock - kg)
		return fmt.Sprintf("%g kg: %s", kg, reason), s.changes.Insert(tx, &Change{LotID: id, Disposal: true, Kg: -kg, Reason: reason, By: actor})
	})
}

// take moves meat out of the stock of a lot that is free to use on a day.
func (s *Service) take(tx *store.Tx, id int64, kg float64, on time.Time) (Lot, error) {
	l, err := s.lots.Get(tx, id)
	if err != nil {
		return l, err
	}
	switch {
	case l.Void:
		return l, fault.Invalid("", "Lot %s was cancelled.", l.Number)
	case l.Hold != "":
		return l, fault.Invalid("", "Lot %s is on hold: %s.", l.Number, l.Hold)
	case l.Expired(on):
		return l, fault.Invalid("", "The use-by date of lot %s is %s.", l.Number, day(l.UseBy))
	case kg <= 0 || kg > l.Stock:
		return l, fault.Invalid("", "Lot %s has %g kg in stock.", l.Number, l.Stock)
	}
	l.Stock = round2(l.Stock - kg)
	return l, s.lots.Update(tx, &l)
}

func (s *Service) giveBack(tx *store.Tx, id int64, kg float64) error {
	l, err := s.lots.Get(tx, id)
	if err != nil {
		return err
	}
	l.Stock = round2(l.Stock + kg)
	return s.lots.Update(tx, &l)
}
