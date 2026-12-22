package handlers

import (
	"fmt"
	"time"

	"zenvosoft.com/meat-processing-traceability-app/internal/domain"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/web"
)

func nowMinute() time.Time { return time.Now().Truncate(time.Minute) }

var (
	lotStates = []web.Option{{Value: "hold", Label: "On hold"}, {Value: "due", Label: "Near the use-by date"}, {Value: "all", Label: "Also used-up lots"}}
	lotKinds  = []web.Option{{Value: domain.LotCarcass, Label: "Carcasses"}, {Value: domain.LotMade, Label: "Packed here"}, {Value: domain.LotReceived, Label: "Bought meat"}}
)

type lotListPage struct {
	listPage[domain.LotRow]
	States   []web.Option
	Kinds    []web.Option
	Products []web.Option
	Export   string
	Stock    float64
}

func (s *server) lotRows(c *web.Ctx) ([]domain.LotRow, error) {
	return s.svc.Lots(domain.LotFilter{Q: c.Query("q"), State: c.Query("state"), Kind: c.Query("kind"), Product: queryID(c, "product")})
}

func (s *server) lotList(c *web.Ctx) error {
	rows, err := s.lotRows(c)
	if err != nil {
		return err
	}
	d := lotListPage{States: lotStates, Kinds: lotKinds, Export: exportLink(c, "/lots/export.csv")}
	if d.Products, err = s.productOptions(); err != nil {
		return err
	}
	d.F = queryForm(c, "q", "state", "kind", "product")
	for _, l := range rows {
		d.Stock += l.Stock
	}
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("lots", "Lots in stock", d)
}

func (s *server) lotExport(c *web.Ctx) error {
	rows, err := s.lotRows(c)
	if err != nil {
		return err
	}
	var out [][]string
	for _, l := range rows {
		out = append(out, []string{
			l.Number, l.Kind, l.Product.Code, l.Name(), l.Tag, l.Supplier.Code, l.TheirLot, web.FormatDate(l.MadeOn), web.FormatDate(l.UseBy), fixed(l.Kg, 2), fixed(l.Stock, 2), l.Place, l.Hold,
			text(l.Origin.Born), text(l.Origin.Reared), text(l.Origin.Slaughtered), text(l.Origin.Cut), web.FormatDate(l.Origin.KilledFrom), web.FormatDate(l.Origin.KilledTo),
		})
	}
	return c.CSV("lots.csv", []string{
		"lot", "kind", "product", "name", "ear_tag", "supplier", "supplier_lot", "made_on", "use_by", "kg", "stock_kg", "place", "hold", "born_in", "reared_in", "slaughtered_in", "cut_in",
		"slaughtered_from", "slaughtered_to",
	}, out)
}

func (s *server) lotPage(f *web.Form) (formPage, error) {
	p := formPage{F: f, Title: "Book meat from another plant", Action: "/lots/new", Back: "/lots", Label: "Book the meat",
		Hint: "Copy the origin from the label or the delivery note of the supplier. Several countries or plants are separated with commas."}
	suppliers, err := s.supplierOptions(func(x domain.Supplier) bool { return x.Kind == "plant" })
	if err != nil {
		return p, err
	}
	products, err := s.productOptions()
	p.Fields = []field{
		{Name: "supplier_id", Label: "Meat plant", Kind: "choose", Options: suppliers, A: "required"},
		{Name: "product_id", Label: "Product", Kind: "choose", Options: products, A: "required"},
		{Name: "their_lot", Label: "Lot number of the supplier", Kind: "text", A: "required", B: "maxlength=40"},
		number("kg", "Weight, kg", "required"),
		{Name: "packs", Label: "Packages", Kind: "number", A: "min=0"},
		{Name: "born", Label: "Born in", Kind: "text", A: "required", B: "maxlength=60"},
		{Name: "reared", Label: "Reared in", Kind: "text", A: "required", B: "maxlength=60"},
		{Name: "slaughtered", Label: "Slaughtered in: country and number", Kind: "text", A: "required", B: "maxlength=100"},
		{Name: "cut", Label: "Cut in: country and number", Kind: "text", B: "maxlength=100"},
		{Name: "killed_on", Label: "Slaughtered on (oldest)", Kind: "date", A: "required"},
		{Name: "use_by", Label: "Use by", Kind: "date"},
		{Name: "place", Label: "Stored in", Kind: "text", B: "maxlength=40"},
	}
	return p, err
}

func (s *server) lotNew(c *web.Ctx) error {
	p, err := s.lotPage(web.NewForm(map[string]string{"supplier_id": c.Query("supplier")}))
	if err != nil {
		return err
	}
	return p.show(c)
}

func (s *server) lotReceive(c *web.Ctx) error {
	f := c.Form()
	in := domain.Lot{
		SupplierID: f.ID("supplier_id", "Meat plant", true),
		ProductID:  f.ID("product_id", "Product", true),
		TheirLot:   f.Text("their_lot", "Lot number of the supplier", 40, true),
		Kg:         f.Float("kg", "Weight", 0.01, 1_000_000, true),
		Packs:      f.Int("packs", "Packages", 0, 1_000_000, false),
		KilledOn:   f.Date("killed_on", "Slaughtered on", true),
		UseBy:      f.Date("use_by", "Use by", false),
		Place:      f.Text("place", "Place", 40, false),
	}
	born, reared := f.Text("born", "Born in", 60, true), f.Text("reared", "Reared in", 60, true)
	slaughtered, cut := f.Text("slaughtered", "Slaughtered in", 100, true), f.Text("cut", "Cut in", 100, false)
	return submit(c, f, s.lotPage, func() (string, string, error) {
		id, err := s.svc.ReceiveLot(c.Actor(), in, born, reared, slaughtered, cut)
		return fmt.Sprintf("/lots/%d", id), "Meat booked.", err
	})
}

func (s *server) lotView(c *web.Ctx) error { return s.lotShow(c, "lot") }

func (s *server) lotLabel(c *web.Ctx) error { return s.lotShow(c, "label") }

type lotData struct {
	domain.LotView
	Settings domain.Settings
}

func (s *server) lotShow(c *web.Ctx, page string) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.LotByID(id)
	if err != nil {
		return err
	}
	cfg, err := s.svc.Config()
	if err != nil {
		return err
	}
	return c.Render(page, v.Number, lotData{v, cfg})
}

func (s *server) lotHold(c *web.Ctx) error {
	return withReason(c, "/lots/%d", "Lot put on hold.", func(id int64, why string) error { return s.svc.HoldLot(c.Actor(), id, true, why) })
}

func (s *server) lotFree(c *web.Ctx) error {
	return withReason(c, "/lots/%d", "Hold lifted.", func(id int64, why string) error { return s.svc.HoldLot(c.Actor(), id, false, why) })
}

func (s *server) lotCount(c *web.Ctx) error {
	f := c.Form()
	kg := f.Float("kg", "Weight found", 0, 1_000_000, true)
	place := f.Text("place", "Place", 40, false)
	if err := formFault(f); err != nil {
		return err
	}
	return withReason(c, "/lots/%d", "Stock corrected.", func(id int64, why string) error { return s.svc.CountLot(c.Actor(), id, kg, place, why) })
}

func (s *server) lotDestroy(c *web.Ctx) error {
	f := c.Form()
	kg := f.Float("kg", "Weight", 0.01, 1_000_000, true)
	if err := formFault(f); err != nil {
		return err
	}
	return withReason(c, "/lots/%d", "Destruction recorded.", func(id int64, why string) error { return s.svc.DestroyLot(c.Actor(), id, kg, why) })
}
