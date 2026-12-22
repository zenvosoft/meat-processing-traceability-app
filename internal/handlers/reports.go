package handlers

import (
	"slices"
	"time"

	"zenvosoft.com/meat-processing-traceability-app/internal/platform/web"
)

var reportKinds = []web.Option{
	{Value: "supplier", Label: "Animals by supplier"}, {Value: "grade", Label: "Carcass classes"},
	{Value: "cutting", Label: "Yield of cutting"}, {Value: "processing", Label: "Yield of processing"},
	{Value: "sold", Label: "Meat by customer"}, {Value: "loss", Label: "Condemned and destroyed"},
}

// sheet is a report as text, the same on the page and in the file.
type sheet struct {
	Head  []string
	Left  int // columns with text, the others hold numbers
	Rows  [][]string
	Total []string
	Hint  string
}

// reportSheet works out one report. The limit to is exclusive.
func (s *server) reportSheet(kind string, from, to time.Time) (sheet, error) {
	switch kind {
	case "grade":
		rows, err := s.svc.GradeReport(from, to)
		x := sheet{Head: []string{"Species", "Conformation", "Fat", "Carcasses", "Hot kg", "Average kg"}, Left: 3, Hint: "Animals slaughtered in the period. Average = hot kg ÷ carcasses."}
		for _, r := range rows {
			x.Rows = append(x.Rows, []string{r.Species, r.Grade, r.Fat, whole(r.Heads), fixed(r.HotKg, 1), fixed(r.HotKg/float64(max(r.Heads, 1)), 1)})
		}
		return x, err
	case "cutting", "processing":
		rows, t, err := s.svc.YieldReport(kind, from, to)
		x := sheet{Head: []string{"Product", "Lots", "Kg", "% of input"}, Left: 1, Hint: "Runs closed in the period. Input = meat + other ingredients. Missing = input − output − waste."}
		for _, r := range rows {
			x.Rows = append(x.Rows, []string{r.Product.Label(), whole(r.Lots), fixed(r.Kg, 2), fixed(r.Share, 1)})
		}
		if t.Total() > 0 {
			x.Rows = append(x.Rows, []string{"Waste", "", fixed(t.WasteKg, 2), fixed(t.Share(t.WasteKg), 1)}, []string{"Missing", "", fixed(t.Missing(), 2), fixed(t.MissingPct(), 1)})
			x.Total = []string{"Input", "", fixed(t.Total(), 2), "100.0"}
		}
		return x, err
	case "sold":
		rows, err := s.svc.SoldReport(from, to)
		x := sheet{Head: []string{"Customer", "Product", "Lots", "Kg", "Returned kg"}, Left: 2, Hint: "Shipments dispatched in the period."}
		var kg, back float64
		for _, r := range rows {
			x.Rows = append(x.Rows, []string{r.Customer.Label(), r.Name, whole(r.Lots), fixed(r.Kg, 2), fixed(r.Returned, 2)})
			kg, back = kg+r.Kg, back+r.Returned
		}
		x.Total = []string{"Total", "", "", fixed(kg, 2), fixed(back, 2)}
		return x, err
	case "loss":
		rows, err := s.svc.LossReport(from, to)
		x := sheet{Head: []string{"Day", "What", "From", "Reason", "Kg"}, Left: 4, Hint: "Kilograms are carcass or meat weights. Animals that died or were condemned alive have no weight here."}
		kg := 0.0
		for _, r := range rows {
			x.Rows = append(x.Rows, []string{web.FormatDate(r.At), r.What, r.From, r.Reason, fixed(r.Kg, 2)})
			kg += r.Kg
		}
		x.Total = []string{"Total", "", "", "", fixed(kg, 2)}
		return x, err
	}
	rows, err := s.svc.SupplierReport(from, to)
	x := sheet{Head: []string{"Supplier", "Animals", "Slaughtered", "Condemned", "Died", "Lost %", "Hot kg", "Average kg", "Dressing %", "Cut off kg"}, Left: 1,
		Hint: "Animals that arrived in the period. Lost % = (condemned + died) ÷ animals × 100. Dressing % = hot weight ÷ live weight × 100, of animals with a live weight."}
	for _, r := range rows {
		x.Rows = append(x.Rows, []string{
			r.Supplier.Label(), whole(r.Heads), whole(r.Killed), whole(r.Condemned), whole(r.Dead), fixed(r.LossPct(), 1), fixed(r.HotKg, 1), fixed(r.Mean(), 1), fixed(r.Dressing(), 1), fixed(r.TrimKg, 1),
		})
	}
	return x, err
}

type reportPage struct {
	sheet
	F      *web.Form
	Kinds  []web.Option
	Export string
}

func reportKind(c *web.Ctx) string {
	kind := c.Query("kind")
	if !slices.ContainsFunc(reportKinds, func(o web.Option) bool { return o.Value == kind }) {
		return "supplier"
	}
	return kind
}

func (s *server) report(c *web.Ctx) error {
	from, to := period(c)
	kind := reportKind(c)
	x, err := s.reportSheet(kind, from, dayAfter(to))
	if err != nil {
		return err
	}
	f := web.NewForm(map[string]string{"kind": kind, "from": web.FormatDate(from), "to": web.FormatDate(to)})
	return c.Render("reports", "Reports", reportPage{x, f, reportKinds, exportLink(c, "/reports/export.csv")})
}

func (s *server) reportExport(c *web.Ctx) error {
	from, to := period(c)
	kind := reportKind(c)
	x, err := s.reportSheet(kind, from, dayAfter(to))
	if err != nil {
		return err
	}
	return c.CSV(kind+"-report.csv", x.Head, x.Rows)
}
