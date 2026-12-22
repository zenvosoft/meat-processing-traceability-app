package domain

import (
	"cmp"
	"fmt"
	"slices"

	"zenvosoft.com/meat-processing-traceability-app/internal/platform/audit"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/fault"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/store"
)

func (s *Service) config(tx *store.Tx) Settings {
	if x, ok := s.settings.First(tx, nil); ok {
		return x
	}
	return Settings{Grades: "E,U,R,O,P", Fats: "1,2,3,4,5", MaxTemp: 7, OneOrigin: true, Tolerance: 2, WarnDays: 3, TraceMinutes: 240}
}

// Config returns the settings of the plant.
func (s *Service) Config() (Settings, error) {
	var x Settings
	err := s.db.View(func(tx *store.Tx) error { x = s.config(tx); return nil })
	return x, err
}

// SaveConfig changes the settings.
func (s *Service) SaveConfig(actor string, in Settings) error {
	return s.db.Update(func(tx *store.Tx) error {
		in.Meta = s.config(tx).Meta
		in.Country = code(in.Country)
		if len(list(in.Grades)) == 0 || len(list(in.Fats)) == 0 {
			return fault.Invalid("grades", "Enter at least one conformation and one fat class.")
		}
		return save(s, tx, s.settings, &in, actor, "settings", fmt.Sprintf("slaughter %s, cutting %s, test from %d months, highest temperature %g °C, one origin %t, at most %d carcasses, tolerance %g %%",
			in.SlaughterNo, in.CutNo, in.TestMonths, in.MaxTemp, in.OneOrigin, in.MaxCarcasses, in.Tolerance))
	})
}

// GradeLists returns the classes that can be chosen for a carcass.
func (x Settings) GradeLists() (grades, fats []string) { return list(x.Grades), list(x.Fats) }

// Suppliers lists suppliers by code.
func (s *Service) Suppliers(q string, activeOnly bool) ([]Supplier, error) {
	var out []Supplier
	err := s.db.View(func(tx *store.Tx) error {
		out = s.suppliers.List(tx, func(x Supplier) bool {
			return (x.Active || !activeOnly) && has(x.Label()+" "+x.Holding+" "+x.Country, q)
		})
		slices.SortStableFunc(out, func(a, b Supplier) int { return cmp.Compare(a.Code, b.Code) })
		return nil
	})
	return out, err
}

// SupplierView is a supplier with its record.
type SupplierView struct {
	Supplier
	Stats      SupplierStats
	Deliveries []DeliveryRow
	Received   []LotRow
	History    []audit.Entry
}

// SupplierByID returns one supplier with deliveries and results.
func (s *Service) SupplierByID(id int64) (SupplierView, error) {
	var v SupplierView
	err := s.db.View(func(tx *store.Tx) error {
		var err error
		if v.Supplier, err = s.suppliers.Get(tx, id); err != nil {
			return err
		}
		v.Deliveries = s.deliveryRows(tx, func(d Delivery) bool { return d.SupplierID == id })
		v.Stats = SupplierStats{Supplier: v.Supplier}
		for _, d := range v.Deliveries {
			for _, a := range d.Animals {
				v.Stats.count(a)
			}
		}
		v.Received = s.lotRows(tx, s.load(tx), func(l Lot) bool { return l.SupplierID == id })
		v.History = s.audit.For(tx, "supplier", id)
		return nil
	})
	return v, err
}

// SaveSupplier adds (id 0) or changes a supplier.
func (s *Service) SaveSupplier(actor string, id int64, in Supplier) (int64, error) {
	in.Code, in.Country, in.Holding = code(in.Code), code(in.Country), code(in.Holding)
	err := s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.suppliers.First(tx, func(x Supplier) bool { return x.Code == in.Code && x.ID != id }); dup {
			return fault.Invalid("code", "The code %s is already used.", in.Code)
		}
		if o, dup := s.suppliers.First(tx, func(x Supplier) bool { return x.Holding == in.Holding && x.ID != id }); dup {
			return fault.Invalid("holding", "The number %s belongs to %s.", in.Holding, o.Label())
		}
		if id != 0 {
			old, err := s.suppliers.Get(tx, id)
			if err != nil {
				return err
			}
			in.Meta = old.Meta
		}
		err := save(s, tx, s.suppliers, &in, actor, "supplier", fmt.Sprintf("%s, %s, approved until %s, active %t", in.Label(), in.Holding, day(in.ApprovedUntil), in.Active))
		id = in.ID
		return err
	})
	return id, err
}

// Customers lists customers by code.
func (s *Service) Customers(q string, activeOnly bool) ([]Customer, error) {
	var out []Customer
	err := s.db.View(func(tx *store.Tx) error {
		out = s.customers.List(tx, func(x Customer) bool {
			return (x.Active || !activeOnly) && has(x.Label()+" "+x.Address+" "+x.Phone, q)
		})
		slices.SortStableFunc(out, func(a, b Customer) int { return cmp.Compare(a.Code, b.Code) })
		return nil
	})
	return out, err
}

// CustomerView is a customer with shipments.
type CustomerView struct {
	Customer
	Shipments []ShipmentRow
	History   []audit.Entry
}

// CustomerByID returns one customer.
func (s *Service) CustomerByID(id int64) (CustomerView, error) {
	var v CustomerView
	err := s.db.View(func(tx *store.Tx) error {
		var err error
		if v.Customer, err = s.customers.Get(tx, id); err != nil {
			return err
		}
		v.Shipments = s.shipmentRows(tx, func(x Shipment) bool { return x.CustomerID == id })
		v.History = s.audit.For(tx, "customer", id)
		return nil
	})
	return v, err
}

// SaveCustomer adds (id 0) or changes a customer.
func (s *Service) SaveCustomer(actor string, id int64, in Customer) (int64, error) {
	in.Code, in.Country = code(in.Code), code(in.Country)
	err := s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.customers.First(tx, func(x Customer) bool { return x.Code == in.Code && x.ID != id }); dup {
			return fault.Invalid("code", "The code %s is already used.", in.Code)
		}
		if id != 0 {
			old, err := s.customers.Get(tx, id)
			if err != nil {
				return err
			}
			in.Meta = old.Meta
			if !in.Active && s.shipments.Count(tx, func(x Shipment) bool { return x.CustomerID == id && x.Status == ShipLoading }) > 0 {
				return fault.Invalid("active", "A shipment to this customer is being loaded.")
			}
		}
		err := save(s, tx, s.customers, &in, actor, "customer", fmt.Sprintf("%s, %s, active %t", in.Label(), in.Phone, in.Active))
		id = in.ID
		return err
	})
	return id, err
}

// ProductRow is a product with its stock.
type ProductRow struct {
	Product
	Stock float64
	Held  float64
	Lots  int
}

// Products lists products by code with the meat in stock.
func (s *Service) Products(q string, activeOnly bool) ([]ProductRow, error) {
	var out []ProductRow
	err := s.db.View(func(tx *store.Tx) error {
		for _, p := range s.products.List(tx, func(x Product) bool { return (x.Active || !activeOnly) && has(x.Label()+" "+x.Species, q) }) {
			r := ProductRow{Product: p}
			for _, l := range s.lots.List(tx, func(l Lot) bool { return l.ProductID == p.ID && l.Stock > 0 }) {
				r.Lots++
				r.Stock = round2(r.Stock + l.Stock)
				if l.Hold != "" {
					r.Held = round2(r.Held + l.Stock)
				}
			}
			out = append(out, r)
		}
		slices.SortStableFunc(out, func(a, b ProductRow) int { return cmp.Compare(a.Code, b.Code) })
		return nil
	})
	return out, err
}

// ProductByID returns one product.
func (s *Service) ProductByID(id int64) (Product, error) { return get(s, s.products, id) }

// SaveProduct adds (id 0) or changes a product.
func (s *Service) SaveProduct(actor string, id int64, in Product) (int64, error) {
	in.Code = code(in.Code)
	err := s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.products.First(tx, func(x Product) bool { return x.Code == in.Code && x.ID != id }); dup {
			return fault.Invalid("code", "The code %s is already used.", in.Code)
		}
		if id != 0 {
			old, err := s.products.Get(tx, id)
			if err != nil {
				return err
			}
			in.Meta = old.Meta
			used := s.lots.Count(tx, func(l Lot) bool { return l.ProductID == id && !l.Void }) > 0
			if used && (old.Species != in.Species || old.Kind != in.Kind) {
				return fault.Invalid("species", "Lots of this product exist. Add a new product for another species or kind.")
			}
			if !in.Active && s.lots.Count(tx, func(l Lot) bool { return l.ProductID == id && l.Stock > 0 }) > 0 {
				return fault.Invalid("active", "There is still stock of this product.")
			}
		}
		err := save(s, tx, s.products, &in, actor, "product", fmt.Sprintf("%s, shelf life %d days, at most %d days after slaughter, active %t", in.Label(), in.ShelfDays, in.MaxAge, in.Active))
		id = in.ID
		return err
	})
	return id, err
}
