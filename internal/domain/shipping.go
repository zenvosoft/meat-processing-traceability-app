package domain

import (
	"fmt"
	"slices"
	"time"

	"zenvosoft.com/meat-processing-traceability-app/internal/platform/audit"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/fault"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/store"
)

// ShipLineRow is a line with its lot.
type ShipLineRow struct {
	ShipLine
	Lot LotRow
}

// ShipmentRow is a shipment with its lines.
type ShipmentRow struct {
	Shipment
	Customer Customer
	Lines    []ShipLineRow
}

// Kg is the loaded weight.
func (r ShipmentRow) Kg() float64 {
	t := 0.0
	for _, l := range r.Lines {
		t += l.Kg
	}
	return round2(t)
}

// Packs counts the packages.
func (r ShipmentRow) Packs() int64 {
	n := int64(0)
	for _, l := range r.Lines {
		n += l.Packs
	}
	return n
}

func (s *Service) shipmentRows(tx *store.Tx, keep func(Shipment) bool) []ShipmentRow {
	g := s.load(tx)
	lines := map[int64][]ShipLineRow{}
	for _, l := range s.shipLines.List(tx, nil) {
		lines[l.ShipmentID] = append(lines[l.ShipmentID], ShipLineRow{l, g.row(g.lots[l.LotID])})
	}
	var out []ShipmentRow
	for _, x := range slices.Backward(s.shipments.List(tx, keep)) {
		out = append(out, ShipmentRow{x, g.customers[x.CustomerID], lines[x.ID]})
	}
	return out
}

// Shipments lists shipments, newest first.
func (s *Service) Shipments(q, status string, from, to time.Time) ([]ShipmentRow, error) {
	var out []ShipmentRow
	err := s.db.View(func(tx *store.Tx) error {
		for _, r := range s.shipmentRows(tx, func(x Shipment) bool { return (status == "" || x.Status == status) && within(x.Date, from, to) }) {
			if has(r.Number()+" "+r.Ref+" "+r.Vehicle+" "+r.Customer.Label(), q) {
				out = append(out, r)
			}
		}
		return nil
	})
	return out, err
}

// ShipmentView is everything on the page of a shipment.
type ShipmentView struct {
	ShipmentRow
	Offer   []LotRow
	MaxTemp float64
	History []audit.Entry
}

// ShipmentByID returns one shipment.
func (s *Service) ShipmentByID(id int64) (ShipmentView, error) {
	var v ShipmentView
	err := s.db.View(func(tx *store.Tx) error {
		rows := s.shipmentRows(tx, func(x Shipment) bool { return x.ID == id })
		if len(rows) == 0 {
			return store.ErrNotFound
		}
		v.ShipmentRow, v.MaxTemp = rows[0], s.config(tx).MaxTemp
		if v.Status == ShipLoading {
			v.Offer = s.lotRows(tx, s.load(tx), func(l Lot) bool { return l.Stock > 0 && l.Hold == "" && !l.Expired(v.Date) })
			slices.Reverse(v.Offer)
		}
		v.History = s.audit.For(tx, "shipment", id)
		return nil
	})
	return v, err
}

// StartShipment opens a shipment for loading.
func (s *Service) StartShipment(actor string, in Shipment) (int64, error) {
	err := s.db.Update(func(tx *store.Tx) error {
		c, err := s.customers.Get(tx, in.CustomerID)
		if err != nil {
			return err
		}
		if !c.Active {
			return fault.Invalid("customer_id", "%s is not in use.", c.Label())
		}
		if in.Date.Before(Today()) {
			return fault.Invalid("date", "The day is over.")
		}
		in.Status = ShipLoading
		return save(s, tx, s.shipments, &in, actor, "shipment", fmt.Sprintf("for %s on %s, order %q", c.Label(), day(in.Date), in.Ref))
	})
	return in.ID, err
}

func (s *Service) changeShipment(actor string, id int64, status, action string, change func(tx *store.Tx, x *Shipment) (string, error)) error {
	return s.db.Update(func(tx *store.Tx) error {
		x, err := s.shipments.Get(tx, id)
		if err != nil {
			return err
		}
		if x.Status != status {
			return fault.Invalid("", "%s is %s.", x.Number(), x.Status)
		}
		detail, err := change(tx, &x)
		if err != nil {
			return err
		}
		if err := s.shipments.Update(tx, &x); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, action, "shipment", id, detail)
	})
}

// Load puts meat of a lot on a shipment.
func (s *Service) Load(actor string, id, lotID int64, kg float64, packs int64) error {
	return s.changeShipment(actor, id, ShipLoading, "loaded", func(tx *store.Tx, x *Shipment) (string, error) {
		l, err := s.take(tx, lotID, kg, x.Date)
		if err != nil {
			return "", err
		}
		if old, ok := s.shipLines.First(tx, func(v ShipLine) bool { return v.ShipmentID == id && v.LotID == lotID }); ok {
			old.Kg, old.Packs = round2(old.Kg+kg), old.Packs+packs
			err = s.shipLines.Update(tx, &old)
		} else {
			err = s.shipLines.Insert(tx, &ShipLine{ShipmentID: id, LotID: lotID, Kg: kg, Packs: packs})
		}
		return fmt.Sprintf("%g kg of %s, %d packs", kg, l.Number, packs), err
	})
}

// Unload takes a line off a shipment.
func (s *Service) Unload(actor string, id, line int64) error {
	return s.changeShipment(actor, id, ShipLoading, "unloaded", func(tx *store.Tx, _ *Shipment) (string, error) {
		l, err := s.shipLines.Get(tx, line)
		if err != nil || l.ShipmentID != id {
			return "", store.ErrNotFound
		}
		if err := s.giveBack(tx, l.LotID, l.Kg); err != nil {
			return "", err
		}
		lot, err := s.lots.Get(tx, l.LotID)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%g kg of %s", l.Kg, lot.Number), s.shipLines.Delete(tx, line)
	})
}

// Dispatch sends a shipment. A lot that was put on hold after loading stops it.
func (s *Service) Dispatch(actor string, id int64, vehicle string, temp float64, remark string, supervisor bool) error {
	return s.changeShipment(actor, id, ShipLoading, "dispatched", func(tx *store.Tx, x *Shipment) (string, error) {
		lines := s.shipLines.List(tx, func(l ShipLine) bool { return l.ShipmentID == id })
		if len(lines) == 0 {
			return "", fault.Invalid("", "Nothing is loaded.")
		}
		for _, l := range lines {
			lot, err := s.lots.Get(tx, l.LotID)
			if err != nil {
				return "", err
			}
			if lot.Hold != "" {
				return "", fault.Invalid("", "Lot %s was put on hold: %s. Unload it.", lot.Number, lot.Hold)
			}
		}
		if limit := s.config(tx).MaxTemp; temp > limit && (!supervisor || remark == "") {
			return "", fault.Invalid("", "The meat is %g °C, at most %g °C are allowed. The quality manager may decide otherwise with a remark.", temp, limit)
		}
		x.Status, x.Vehicle, x.Temp, x.Remark, x.DispatchedAt = ShipDispatched, code(vehicle), temp, remark, time.Now().UTC()
		return fmt.Sprintf("%s, %g °C, lots: %d", x.Vehicle, temp, len(lines)), nil
	})
}

// Recall opens a dispatched shipment again, for example when the truck came back.
func (s *Service) Recall(actor string, id int64, reason string) error {
	return s.changeShipment(actor, id, ShipDispatched, "dispatch undone", func(tx *store.Tx, x *Shipment) (string, error) {
		if s.shipLines.Count(tx, func(l ShipLine) bool { return l.ShipmentID == id && l.Returned > 0 }) > 0 {
			return "", fault.Invalid("", "Returned goods are recorded. The dispatch cannot be undone.")
		}
		x.Status, x.DispatchedAt = ShipLoading, time.Time{}
		return reason, nil
	})
}

// CancelShipment puts everything back into stock.
func (s *Service) CancelShipment(actor string, id int64, reason string) error {
	return s.changeShipment(actor, id, ShipLoading, "cancelled", func(tx *store.Tx, x *Shipment) (string, error) {
		for _, l := range s.shipLines.List(tx, func(l ShipLine) bool { return l.ShipmentID == id }) {
			if err := s.giveBack(tx, l.LotID, l.Kg); err != nil {
				return "", err
			}
			if err := s.shipLines.Delete(tx, l.ID); err != nil {
				return "", err
			}
		}
		x.Status, x.Remark = ShipCancelled, reason
		return reason, nil
	})
}

// ReturnGoods records meat that a customer sent back. It is destroyed, never
// put into stock again.
func (s *Service) ReturnGoods(actor string, id, line int64, kg float64, note string) error {
	return s.changeShipment(actor, id, ShipDispatched, "goods returned", func(tx *store.Tx, _ *Shipment) (string, error) {
		l, err := s.shipLines.Get(tx, line)
		if err != nil || l.ShipmentID != id {
			return "", store.ErrNotFound
		}
		if round2(l.Returned+kg) > l.Kg {
			return "", fault.Invalid("", "The customer has only %g kg of this line.", round2(l.Kg-l.Returned))
		}
		l.Returned, l.ReturnNote = round2(l.Returned+kg), note
		return fmt.Sprintf("%g kg: %s", kg, note), s.shipLines.Update(tx, &l)
	})
}
