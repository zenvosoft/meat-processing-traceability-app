package handlers

import (
	"strings"
	"time"

	"zenvosoft.com/meat-processing-traceability-app/internal/domain"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/fault"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/web"
)

type apiLot struct {
	Number      string   `json:"number"`
	Product     string   `json:"product"`
	Name        string   `json:"name"`
	Kg          float64  `json:"kg"`
	Stock       float64  `json:"stock_kg"`
	MadeOn      string   `json:"made_on"`
	UseBy       string   `json:"use_by,omitempty"`
	Free        bool     `json:"free"` // may be used or shipped today
	Hold        string   `json:"hold,omitempty"`
	Born        []string `json:"born_in"`
	Reared      []string `json:"reared_in"`
	Slaughtered []string `json:"slaughtered_in"`
	Cut         []string `json:"cut_in"`
}

func lotJSON(l domain.LotRow) apiLot {
	return apiLot{
		Number: l.Number, Product: l.Product.Code, Name: l.Name(), Kg: l.Kg, Stock: l.Stock, MadeOn: web.FormatDate(l.MadeOn), UseBy: web.FormatDate(l.UseBy),
		Free: l.Hold == "" && l.Stock > 0 && !l.Expired(domain.Today()), Hold: l.Hold,
		Born: l.Origin.Born, Reared: l.Origin.Reared, Slaughtered: l.Origin.Slaughtered, Cut: l.Origin.Cut,
	}
}

func (s *server) apiLot(c *web.Ctx) error {
	id, err := s.svc.LotIDByNumber(c.R.PathValue("number"))
	if err != nil {
		return err
	}
	v, err := s.svc.LotByID(id)
	if err != nil {
		return err
	}
	return c.JSON(200, lotJSON(v.LotRow))
}

func (s *server) apiTrace(c *web.Ctx) error {
	t, err := s.svc.TraceCode(c.Query("code"))
	if err != nil {
		return err
	}
	type animal struct {
		Tag      string `json:"tag"`
		Species  string `json:"species"`
		Heads    int64  `json:"heads"`
		Holding  string `json:"holding"`
		Supplier string `json:"supplier"`
		Document string `json:"document"`
		Carcass  string `json:"carcass,omitempty"`
	}
	type customer struct {
		Code      string  `json:"code"`
		Name      string  `json:"name"`
		Phone     string  `json:"phone"`
		Kg        float64 `json:"kg"`
		Returned  float64 `json:"returned_kg"`
		Shipments int     `json:"shipments"`
	}
	animals, lots, customers := []animal{}, []apiLot{}, []customer{}
	for _, a := range t.Animals {
		animals = append(animals, animal{a.Tag, a.Species, a.Heads, a.Supplier.Holding, a.Supplier.Name, a.Delivery.Document, a.CarcassNumber()})
	}
	for _, l := range t.After {
		lots = append(lots, lotJSON(l))
	}
	for _, x := range t.Customers {
		customers = append(customers, customer{x.Customer.Code, x.Customer.Name, x.Customer.Phone, x.Kg, x.Returned, x.Shipments})
	}
	return c.JSON(200, map[string]any{
		"code": t.Query, "found": t.Found(), "animals": animals, "lots": lots, "customers": customers, "stock_kg": t.InStock, "held_kg": t.Held, "shipped_kg": t.Shipped,
	})
}

// apiCarcass books the hot weight from a scale behind the slaughter line. It
// answers 201, or 200 when the same weight was already booked for the animal.
func (s *server) apiCarcass(c *web.Ctx) error {
	var in struct {
		Tag   string  `json:"tag"`
		Kg    float64 `json:"hot_kg"`
		Grade string  `json:"conformation"`
		Fat   string  `json:"fat"`
	}
	if err := c.ReadJSON(&in); err != nil {
		return err
	}
	if in.Kg < 0.1 || in.Kg > 1_000_000 {
		return fault.Invalid("", "hot_kg must be between 0.1 and 1000000.")
	}
	rows, err := s.svc.Animals(domain.AnimalFilter{Q: in.Tag})
	if err != nil {
		return err
	}
	in.Tag = strings.ToUpper(strings.TrimSpace(in.Tag))
	for _, a := range rows { // newest first
		if in.Tag == "" || a.Tag != in.Tag {
			continue
		}
		x, repeated, err := s.svc.Kill(c.Actor(), a.ID, in.Kg, in.Grade, in.Fat)
		if err != nil {
			return err
		}
		out := map[string]any{"tag": x.Tag, "carcass": x.CarcassNumber(), "hot_kg": x.HotKg}
		if repeated {
			return c.JSON(200, out)
		}
		return c.JSON(201, out)
	}
	return fault.Invalid("", "No animal has the tag %q.", in.Tag)
}

// apiOutput books a weighed pack or crate into an open run. It answers 201, or
// 200 when the reference was already known.
func (s *server) apiOutput(c *web.Ctx) error {
	var in struct {
		Run     string  `json:"run"`
		Product string  `json:"product"`
		Kg      float64 `json:"kg"`
		Packs   int64   `json:"packs"`
		Ref     string  `json:"reference"`
	}
	if err := c.ReadJSON(&in); err != nil {
		return err
	}
	if in.Ref == "" || len(in.Ref) > 60 {
		return fault.Invalid("", "Send a reference of up to 60 characters that is different for each weighing.")
	}
	if in.Kg < 0.01 || in.Kg > 1_000_000 || in.Packs < 0 || in.Packs > 1_000_000 {
		return fault.Invalid("", "kg must be between 0.01 and 1000000, packs between 0 and 1000000.")
	}
	runs, err := s.svc.Runs(in.Run, "", "", time.Time{}, time.Time{})
	if err != nil {
		return err
	}
	products, err := s.svc.Products(in.Product, false)
	if err != nil {
		return err
	}
	var run, product int64
	for _, r := range runs {
		if r.Number() == in.Run {
			run = r.ID
		}
	}
	for _, p := range products {
		if p.Code == in.Product {
			product = p.ID
		}
	}
	if run == 0 || product == 0 {
		return fault.Invalid("", "Run %q or product %q is unknown.", in.Run, in.Product)
	}
	l, repeated, err := s.svc.AddOutput(c.Actor(), run, domain.Lot{ProductID: product, Kg: in.Kg, Packs: in.Packs, Ref: in.Ref})
	if err != nil {
		return err
	}
	out := map[string]any{"lot": l.Number, "kg": l.Kg, "use_by": web.FormatDate(l.UseBy), "reference": l.Ref}
	if repeated {
		return c.JSON(200, out)
	}
	return c.JSON(201, out)
}
