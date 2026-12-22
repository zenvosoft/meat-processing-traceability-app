package domain

import (
	"cmp"
	"slices"
	"time"

	"zenvosoft.com/meat-processing-traceability-app/internal/platform/store"
)

// SupplierStats sums the animals of a supplier.
type SupplierStats struct {
	Supplier  Supplier
	Heads     int64
	Killed    int64
	Condemned int64
	Dead      int64
	HotKg     float64
	TrimKg    float64
	LiveKg    float64 // of slaughtered animals with a live weight
	HotOfLive float64
}

func (x *SupplierStats) count(a Animal) {
	x.Heads += a.Heads
	switch a.Status {
	case AnimalDead:
		x.Dead += a.Heads
	case AnimalCondemned:
		x.Condemned += a.Heads
	}
	if a.KillNo > 0 {
		x.Killed += a.Heads
		x.HotKg = round2(x.HotKg + a.HotKg)
		x.TrimKg = round2(x.TrimKg + a.TrimKg)
		if a.LiveKg > 0 {
			x.LiveKg += a.LiveKg
			x.HotOfLive += a.HotKg
		}
	}
}

// Mean is the average hot carcass weight.
func (x SupplierStats) Mean() float64 { return ratio(x.HotKg, float64(x.Killed)) }

// Dressing is hot weight / live weight x 100, of animals with a live weight.
func (x SupplierStats) Dressing() float64 { return ratio(x.HotOfLive, x.LiveKg) * 100 }

// LossPct is the share of animals that died or were condemned.
func (x SupplierStats) LossPct() float64 {
	return ratio(float64(x.Condemned+x.Dead), float64(x.Heads)) * 100
}

// SupplierReport sums animals by supplier for arrivals in a period.
func (s *Service) SupplierReport(from, to time.Time) ([]SupplierStats, error) {
	var out []SupplierStats
	err := s.db.View(func(tx *store.Tx) error {
		rows := map[int64]*SupplierStats{}
		for _, d := range s.deliveryRows(tx, func(d Delivery) bool { return within(d.ArrivedAt, from, to) }) {
			if rows[d.SupplierID] == nil {
				rows[d.SupplierID] = &SupplierStats{Supplier: d.Supplier}
			}
			for _, a := range d.Animals {
				rows[d.SupplierID].count(a)
			}
		}
		for _, r := range rows {
			out = append(out, *r)
		}
		slices.SortFunc(out, func(a, b SupplierStats) int { return cmp.Compare(a.Supplier.Code, b.Supplier.Code) })
		return nil
	})
	return out, err
}

// GradeRow counts carcasses of one class.
type GradeRow struct {
	Species, Grade, Fat string
	Heads               int64
	HotKg               float64
}

// GradeReport counts classes of animals slaughtered in a period.
func (s *Service) GradeReport(from, to time.Time) ([]GradeRow, error) {
	var out []GradeRow
	err := s.db.View(func(tx *store.Tx) error {
		for _, a := range s.animals.List(tx, func(a Animal) bool { return a.KillNo > 0 && within(a.KilledAt, from, to) }) {
			i := slices.IndexFunc(out, func(r GradeRow) bool { return r.Species == a.Species && r.Grade == a.Grade && r.Fat == a.Fat })
			if i < 0 {
				out, i = append(out, GradeRow{Species: a.Species, Grade: a.Grade, Fat: a.Fat}), len(out)
			}
			out[i].Heads += a.Heads
			out[i].HotKg = round2(out[i].HotKg + a.HotKg)
		}
		slices.SortFunc(out, func(a, b GradeRow) int {
			return cmp.Or(cmp.Compare(a.Species, b.Species), cmp.Compare(a.Grade, b.Grade), cmp.Compare(a.Fat, b.Fat))
		})
		return nil
	})
	return out, err
}

// YieldRow is a product with its share of the meat of the closed runs.
type YieldRow struct {
	Product Product
	Lots    int
	Kg      float64
	Share   float64
}

// YieldReport sums the output of closed runs. The total covers all of them.
func (s *Service) YieldReport(kind string, from, to time.Time) (rows []YieldRow, total RunRow, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		for _, r := range s.runRows(tx, s.load(tx), func(r Run) bool { return r.Status == RunClosed && r.Kind == kind && within(r.ClosedAt, from, to) }) {
			total.In = round2(total.In + r.In)
			total.OtherKg = round2(total.OtherKg + r.OtherKg)
			total.Out = round2(total.Out + r.Out)
			total.WasteKg = round2(total.WasteKg + r.WasteKg)
			for _, l := range r.Got {
				i := slices.IndexFunc(rows, func(y YieldRow) bool { return y.Product.ID == l.ProductID })
				if i < 0 {
					rows, i = append(rows, YieldRow{Product: l.Product}), len(rows)
				}
				rows[i].Lots++
				rows[i].Kg = round2(rows[i].Kg + l.Kg)
			}
		}
		for i := range rows {
			rows[i].Share = total.Share(rows[i].Kg)
		}
		slices.SortFunc(rows, func(a, b YieldRow) int { return cmp.Compare(b.Kg, a.Kg) })
		return nil
	})
	return rows, total, err
}

// SoldRow is what a customer received of a product.
type SoldRow struct {
	Customer Customer
	Name     string
	Lots     int
	Kg       float64
	Returned float64
}

// SoldReport sums dispatched meat by customer and product.
func (s *Service) SoldReport(from, to time.Time) ([]SoldRow, error) {
	var out []SoldRow
	err := s.db.View(func(tx *store.Tx) error {
		for _, x := range s.shipmentRows(tx, func(x Shipment) bool { return x.Status == ShipDispatched && within(x.DispatchedAt, from, to) }) {
			for _, l := range x.Lines {
				i := slices.IndexFunc(out, func(r SoldRow) bool { return r.Customer.ID == x.CustomerID && r.Name == l.Lot.Name() })
				if i < 0 {
					out, i = append(out, SoldRow{Customer: x.Customer, Name: l.Lot.Name()}), len(out)
				}
				out[i].Lots++
				out[i].Kg, out[i].Returned = round2(out[i].Kg+l.Kg), round2(out[i].Returned+l.Returned)
			}
		}
		slices.SortFunc(out, func(a, b SoldRow) int {
			return cmp.Or(cmp.Compare(a.Customer.Code, b.Customer.Code), cmp.Compare(a.Name, b.Name))
		})
		return nil
	})
	return out, err
}

// LossRow is an animal, or part of one, that did not become food.
type LossRow struct {
	At     time.Time
	What   string
	From   string
	Kg     float64
	Reason string
}

// LossReport lists dead and condemned animals, parts cut off by the inspection
// and destroyed meat.
func (s *Service) LossReport(from, to time.Time) ([]LossRow, error) {
	var out []LossRow
	err := s.db.View(func(tx *store.Tx) error {
		for _, a := range s.animalRows(tx, func(a Animal) bool {
			return a.Status == AnimalDead || a.Status == AnimalCondemned || a.TrimKg > 0
		}) {
			r := LossRow{At: a.UpdatedAt, What: a.StatusText() + ": " + a.Species + " " + a.Tag, From: a.Supplier.Label(), Kg: a.HotKg, Reason: a.Reason}
			if a.TrimKg > 0 {
				r.At, r.What, r.Kg, r.Reason = a.ReleasedAt, "Cut off: "+a.CarcassNumber(), a.TrimKg, "Inspection after slaughter"
			}
			if within(r.At, from, to) {
				out = append(out, r)
			}
		}
		g := s.load(tx)
		for _, c := range s.changes.List(tx, func(c Change) bool { return c.Disposal && within(c.CreatedAt, from, to) }) {
			l := g.row(g.lots[c.LotID])
			out = append(out, LossRow{At: c.CreatedAt, What: "Destroyed: " + l.Name(), From: l.Number, Kg: -c.Kg, Reason: c.Reason})
		}
		slices.SortStableFunc(out, func(a, b LossRow) int { return b.At.Compare(a.At) })
		return nil
	})
	return out, err
}

// Dashboard is the state of the plant now.
type Dashboard struct {
	Settings  Settings
	Ready     bool // suppliers, products and plant numbers exist
	ToInspect []DeliveryRow
	Fit       int64
	Chiller   []AnimalRow
	Blocked   int
	Carcasses float64
	Meat      float64
	Holds     []LotRow
	HeldKg    float64
	Due       []LotRow
	Open      []RunRow
	Loading   []ShipmentRow
	Expiring  []Supplier
	Exercise  Exercise // the last finished one
	Running   []Exercise
}

// DashboardData collects the dashboard.
func (s *Service) DashboardData() (Dashboard, error) {
	var d Dashboard
	err := s.db.View(func(tx *store.Tx) error {
		cfg, now := s.config(tx), time.Now()
		d.Settings = cfg
		d.Ready = cfg.SlaughterNo != "" && s.suppliers.Count(tx, nil) > 0 && s.products.Count(tx, nil) > 0
		for _, r := range s.deliveryRows(tx, nil) {
			if r.Waiting() > 0 {
				d.ToInspect = append(d.ToInspect, r)
			}
			for _, a := range r.Animals {
				if a.Status == AnimalFit {
					d.Fit += a.Heads
				}
			}
		}
		d.Chiller = s.animalRows(tx, func(a Animal) bool { return a.Status == AnimalKilled })
		slices.Reverse(d.Chiller)
		for _, a := range d.Chiller {
			if len(blocks(cfg, a.Animal, now)) > 0 {
				d.Blocked++
			}
		}
		g := s.load(tx)
		for _, l := range s.lotRows(tx, g, func(l Lot) bool { return l.Stock > 0 }) {
			if l.Kind == LotCarcass {
				d.Carcasses = round2(d.Carcasses + l.Stock)
			} else {
				d.Meat = round2(d.Meat + l.Stock)
			}
			if l.Hold != "" {
				d.Holds, d.HeldKg = append(d.Holds, l), round2(d.HeldKg+l.Stock)
			}
			if l.Warn {
				d.Due = append(d.Due, l)
			}
		}
		slices.SortStableFunc(d.Due, func(a, b LotRow) int { return a.UseBy.Compare(b.UseBy) })
		d.Open = s.runRows(tx, g, func(r Run) bool { return r.Status == RunOpen })
		d.Loading = s.shipmentRows(tx, func(x Shipment) bool { return x.Status == ShipLoading })
		d.Expiring = s.suppliers.List(tx, func(x Supplier) bool { return x.Active && x.ApprovedUntil.Before(Today().AddDate(0, 0, 30)) })
		for _, e := range s.exercises.List(tx, nil) {
			if e.Open() {
				d.Running = append(d.Running, e)
			} else {
				d.Exercise = e
			}
		}
		return nil
	})
	return d, err
}
