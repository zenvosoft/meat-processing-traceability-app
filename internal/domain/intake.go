package domain

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"zenvosoft.com/meat-processing-traceability-app/internal/platform/audit"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/fault"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/store"
)

// Species that can be delivered.
var Species = []string{"Cattle", "Pig", "Sheep", "Goat", "Horse", "Deer", "Poultry"}

// DeliveryRow is a delivery with its animals.
type DeliveryRow struct {
	Delivery
	Supplier Supplier
	Animals  []Animal
}

// Heads counts the animals.
func (d DeliveryRow) Heads() int64 {
	n := int64(0)
	for _, a := range d.Animals {
		n += a.Heads
	}
	return n
}

// Waiting counts records that are not inspected yet.
func (d DeliveryRow) Waiting() int {
	n := 0
	for _, a := range d.Animals {
		if a.Status == AnimalWaiting {
			n++
		}
	}
	return n
}

func (s *Service) deliveryRows(tx *store.Tx, keep func(Delivery) bool) []DeliveryRow {
	suppliers := index(tx, s.suppliers)
	byDelivery := map[int64][]Animal{}
	for _, a := range s.animals.List(tx, nil) {
		byDelivery[a.DeliveryID] = append(byDelivery[a.DeliveryID], a)
	}
	var out []DeliveryRow
	for _, d := range slices.Backward(s.deliveries.List(tx, keep)) {
		out = append(out, DeliveryRow{d, suppliers[d.SupplierID], byDelivery[d.ID]})
	}
	return out
}

// Deliveries lists deliveries, newest first.
func (s *Service) Deliveries(q string, from, to time.Time) ([]DeliveryRow, error) {
	var out []DeliveryRow
	err := s.db.View(func(tx *store.Tx) error {
		for _, d := range s.deliveryRows(tx, func(d Delivery) bool { return within(d.ArrivedAt, from, to) }) {
			if has(d.Number()+" "+d.Document+" "+d.Vehicle+" "+d.Supplier.Label(), q) {
				out = append(out, d)
			}
		}
		return nil
	})
	return out, err
}

// DeliveryView is a delivery with its history.
type DeliveryView struct {
	DeliveryRow
	History []audit.Entry
}

// DeliveryByID returns one delivery.
func (s *Service) DeliveryByID(id int64) (DeliveryView, error) {
	var v DeliveryView
	err := s.db.View(func(tx *store.Tx) error {
		rows := s.deliveryRows(tx, func(d Delivery) bool { return d.ID == id })
		if len(rows) == 0 {
			return store.ErrNotFound
		}
		v.DeliveryRow, v.History = rows[0], s.audit.For(tx, "delivery", id)
		return nil
	})
	return v, err
}

// AddDelivery books the arrival of live animals from an approved supplier.
func (s *Service) AddDelivery(actor string, in Delivery) (int64, error) {
	in.Document, in.Vehicle = code(in.Document), code(in.Vehicle)
	err := s.db.Update(func(tx *store.Tx) error {
		p, err := s.suppliers.Get(tx, in.SupplierID)
		if err != nil {
			return err
		}
		if in.ArrivedAt.After(time.Now()) {
			return fault.Invalid("arrived_at", "The arrival is in the future.")
		}
		if p.Kind == "plant" {
			return fault.Invalid("supplier_id", "%s is a meat plant. Book its meat under Lots in stock.", p.Label())
		}
		if !p.Approved(in.ArrivedAt) {
			return fault.Invalid("supplier_id", "%s is not approved on this day (approved until %s).", p.Label(), day(p.ApprovedUntil))
		}
		if _, dup := s.deliveries.First(tx, func(d Delivery) bool { return d.Document == in.Document && d.SupplierID == in.SupplierID }); dup {
			return fault.Invalid("document", "Document %s of this supplier is already booked.", in.Document)
		}
		return save(s, tx, s.deliveries, &in, actor, "delivery", fmt.Sprintf("%s, document %s, vehicle %s", p.Label(), in.Document, in.Vehicle))
	})
	return in.ID, err
}

// checkAnimal completes and checks the identity of an animal.
func (s *Service) checkAnimal(tx *store.Tx, d Delivery, a *Animal) error {
	a.Tag = code(a.Tag)
	a.BornIn, a.RearedIn = code(a.BornIn), strings.Join(list(a.RearedIn), ", ")
	if a.Tag == "" || len(a.Tag) > 40 {
		return fault.Invalid("tag", "Enter an ear tag or group mark of up to 40 characters.")
	}
	if a.Heads < 1 {
		a.Heads = 1
	}
	if !slices.Contains(Species, a.Species) {
		return fault.Invalid("species", "Species must be one of %s.", strings.Join(Species, ", "))
	}
	if a.BornIn == "" || a.RearedIn == "" {
		return fault.Invalid("born_in", "%s: enter the countries of birth and rearing.", a.Tag)
	}
	if a.BornOn.After(d.ArrivedAt) {
		return fault.Invalid("born_on", "%s: the birth is after the arrival.", a.Tag)
	}
	if a.Heads > 1 && a.Species == "Cattle" {
		return fault.Invalid("heads", "%s: cattle are entered one by one.", a.Tag)
	}
	// An ear tag is unique for life. A group mark may come back with a later delivery.
	other, dup := s.animals.First(tx, func(x Animal) bool {
		return x.Tag == a.Tag && x.ID != a.ID && (x.DeliveryID == d.ID || (x.Heads == 1 && a.Heads == 1))
	})
	if dup {
		return fault.Invalid("tag", "%s is already recorded in D-%05d.", a.Tag, other.DeliveryID)
	}
	return nil
}

// SaveAnimal adds (id 0) or corrects an animal that was not slaughtered.
func (s *Service) SaveAnimal(actor string, delivery, id int64, in Animal) (int64, error) {
	err := s.db.Update(func(tx *store.Tx) error {
		if id != 0 {
			old, err := s.animals.Get(tx, id)
			if err != nil {
				return err
			}
			if old.Status != AnimalWaiting {
				return fault.Invalid("", "The identity can be corrected only before the inspection.")
			}
			delivery = old.DeliveryID
			in.Meta, in.Hold = old.Meta, old.Hold
		}
		d, err := s.deliveries.Get(tx, delivery)
		if err != nil {
			return err
		}
		in.DeliveryID, in.Status = delivery, AnimalWaiting
		if err := s.checkAnimal(tx, d, &in); err != nil {
			return err
		}
		if err := save(s, tx, s.animals, &in, actor, "animal", in.describe()); err != nil {
			return err
		}
		id = in.ID
		return nil
	})
	return id, err
}

func (a Animal) describe() string {
	return fmt.Sprintf("%s, %d %s, born %s in %s, reared in %s, live %g kg, withdrawal until %s", a.Tag, a.Heads, a.Species, day(a.BornOn), a.BornIn, a.RearedIn, a.LiveKg, day(a.WaitUntil))
}

const animalColumns = "tag,species,born_in,reared_in,heads,sex,born_on,live_kg,wait_until"

// ImportAnimals reads the animals of a delivery from a CSV file. All or none.
func (s *Service) ImportAnimals(actor string, delivery int64, raw []byte) (int, error) {
	rows, err := readCSV(raw, animalColumns, 4)
	if err != nil {
		return 0, err
	}
	err = s.db.Update(func(tx *store.Tx) error {
		d, err := s.deliveries.Get(tx, delivery)
		if err != nil {
			return err
		}
		for _, r := range rows {
			a := Animal{DeliveryID: delivery, Status: AnimalWaiting, Tag: r.get("tag"), Species: r.get("species"), Sex: r.get("sex"), BornIn: r.get("born_in"), RearedIn: strings.ReplaceAll(r.get("reared_in"), "/", ",")}
			bad := func(name string) error {
				return fault.Invalid("data", "Line %d: %s %q cannot be read. Nothing was imported.", r.line, name, r.get(name))
			}
			if v := r.get("heads"); v != "" {
				if a.Heads, err = strconv.ParseInt(v, 10, 64); err != nil || a.Heads < 1 || a.Heads > 100_000 {
					return bad("heads")
				}
			}
			if v := r.get("live_kg"); v != "" {
				if a.LiveKg, err = strconv.ParseFloat(v, 64); err != nil || !(a.LiveKg >= 0 && a.LiveKg <= 1_000_000) {
					return bad("live_kg")
				}
			}
			if a.BornOn, err = r.day("born_on"); err != nil {
				return bad("born_on")
			}
			if a.WaitUntil, err = r.day("wait_until"); err != nil {
				return bad("wait_until")
			}
			if a.Sex != "" && a.Sex != "Male" && a.Sex != "Female" && a.Sex != "Castrated" {
				return bad("sex")
			}
			if err := s.checkAnimal(tx, d, &a); err != nil {
				if f, ok := fault.As(err); ok {
					return fault.Invalid("data", "Line %d: %s Nothing was imported.", r.line, f.Message)
				}
				return err
			}
			if err := s.animals.Insert(tx, &a); err != nil {
				return err
			}
			if err := s.audit.Add(tx, actor, "imported", "animal", a.ID, a.describe()); err != nil {
				return err
			}
		}
		return s.audit.Add(tx, actor, "imported animals", "delivery", delivery, fmt.Sprintf("%d lines", len(rows)))
	})
	return len(rows), err
}

type csvRow struct {
	index map[string]int
	cells []string
	line  int
}

func (r csvRow) get(name string) string {
	if i, ok := r.index[name]; ok && i < len(r.cells) {
		return strings.TrimSpace(r.cells[i])
	}
	return ""
}

func (r csvRow) day(name string) (time.Time, error) {
	v := r.get(name)
	if v == "" {
		return time.Time{}, nil
	}
	return time.ParseInLocation("2006-01-02", v, time.Local)
}

// readCSV reads a file with a header line. Comma, semicolon and tab are
// recognised. The first columns, as many as required says, must be there.
func readCSV(raw []byte, columns string, required int) ([]csvRow, error) {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	raw = bytes.ReplaceAll(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")), []byte("\r"), []byte("\n"))
	first, _, _ := bytes.Cut(raw, []byte("\n"))
	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord, r.TrimLeadingSpace = -1, true
	for _, c := range []rune{';', '\t'} {
		if bytes.Count(first, []byte(string(c))) > bytes.Count(first, []byte(string(r.Comma))) {
			r.Comma = c
		}
	}
	head, err := r.Read()
	if err != nil {
		return nil, fault.Invalid("data", "The file is empty or is not a CSV file.")
	}
	known, at := strings.Split(columns, ","), map[string]int{}
	for i, h := range head {
		h = strings.ToLower(strings.TrimSpace(h))
		if _, dup := at[h]; dup || !slices.Contains(known, h) {
			return nil, fault.Invalid("data", "Column %q is unknown or appears twice. Columns: %s.", h, strings.Join(known, ", "))
		}
		at[h] = i
	}
	for _, need := range known[:required] {
		if _, ok := at[need]; !ok {
			return nil, fault.Invalid("data", "Column %q is missing.", need)
		}
	}
	var out []csvRow
	for {
		cells, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fault.Invalid("data", "The file cannot be read: %v", err)
		}
		if strings.TrimSpace(strings.Join(cells, "")) == "" {
			continue
		}
		line, _ := r.FieldPos(0)
		if out = append(out, csvRow{at, cells, line}); len(out) > 5000 {
			return nil, fault.Invalid("data", "One file may have at most 5000 lines.")
		}
	}
	if len(out) == 0 {
		return nil, fault.Invalid("data", "The file has a header but no data.")
	}
	return out, nil
}
