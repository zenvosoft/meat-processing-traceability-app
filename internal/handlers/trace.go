package handlers

import (
	"fmt"
	"net/url"

	"zenvosoft.com/meat-processing-traceability-app/internal/domain"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/web"
)

type tracePage struct {
	domain.Trace
	F      *web.Form
	Export string
}

func (s *server) trace(c *web.Ctx) error {
	t, err := s.svc.TraceCode(c.Query("q"))
	if err != nil {
		return err
	}
	return c.Render("trace", "Trace", tracePage{t, queryForm(c, "q"), exportLink(c, "/trace/export.csv")})
}

// traceExport is the list for calling customers.
func (s *server) traceExport(c *web.Ctx) error {
	t, err := s.svc.TraceCode(c.Query("q"))
	if err != nil {
		return err
	}
	var out [][]string
	for _, x := range t.Sales {
		out = append(out, []string{
			x.Customer.Code, x.Customer.Name, x.Customer.Phone, x.Customer.Address, x.Shipment.Number(), x.Shipment.Ref, x.Shipment.StatusText(),
			web.FormatDateTime(x.Shipment.DispatchedAt), x.Lot.Number, x.Lot.Name(), web.FormatDate(x.Lot.UseBy), fixed(x.Kg, 2), whole(x.Packs), fixed(x.Returned, 2),
		})
	}
	return c.CSV("trace.csv", []string{"customer", "name", "phone", "address", "shipment", "order", "status", "dispatched", "lot", "product", "use_by", "kg", "packs", "returned_kg"}, out)
}

func (s *server) traceHold(c *web.Ctx) error {
	f := c.Form()
	q, reason := f.Text("q", "Code", 100, true), f.Text("reason", "Reason", 200, true)
	if err := formFault(f); err != nil {
		return err
	}
	lots, animals, err := s.svc.HoldTrace(c.Actor(), q, reason)
	if err != nil {
		return err
	}
	return c.Redirect("/trace?q="+url.QueryEscape(q), "ok", fmt.Sprintf("Put on hold: %d lots and %d animals before release.", lots, animals))
}

func (s *server) exerciseList(c *web.Ctx) error {
	rows, err := s.svc.Exercises()
	if err != nil {
		return err
	}
	d := listPage[domain.Exercise]{F: queryForm(c)}
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("exercises", "Trace exercises", d)
}

func exercisePage(f *web.Form) (formPage, error) {
	return formPage{F: f, Title: "Start a trace exercise", Action: "/exercises/new", Back: "/exercises", Label: "Start the clock",
		Hint: "Take a pack or a delivery note at random and enter its code. The clock runs until you have the origin, the customers and the weight counted in the store.",
		Fields: []field{
			{Name: "code", Label: "Lot, ear tag, delivery, supplier or shipment", Kind: "text", A: "required", B: "maxlength=60"},
			{Name: "reason", Label: "Occasion", Kind: "text", A: "required", B: "maxlength=200"},
		}}, nil
}

func (s *server) exerciseNew(c *web.Ctx) error {
	p, _ := exercisePage(queryForm(c, "code"))
	return p.show(c)
}

func (s *server) exerciseStart(c *web.Ctx) error {
	f := c.Form()
	code, reason := f.Text("code", "Code", 60, true), f.Text("reason", "Occasion", 200, true)
	return submit(c, f, exercisePage, func() (string, string, error) {
		id, err := s.svc.StartExercise(c.Actor(), code, reason)
		return fmt.Sprintf("/exercises/%d", id), "The clock is running.", err
	})
}

type exerciseData struct {
	domain.Exercise
	Trace domain.Trace
}

func (s *server) exerciseView(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	e, err := s.svc.ExerciseByID(id)
	if err != nil {
		return err
	}
	t, err := s.svc.TraceCode(e.Code)
	if err != nil {
		return err
	}
	return c.Render("exercise", e.Number(), exerciseData{e, t})
}

func (s *server) exerciseStop(c *web.Ctx) error {
	f := c.Form()
	found := f.Float("found", "Weight counted", 0, 10_000_000, true)
	note := f.Text("note", "Note", 300, false)
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/exercises/%d", "Exercise finished.", func(id int64) error { return s.svc.StopExercise(c.Actor(), id, found, note) })
}
