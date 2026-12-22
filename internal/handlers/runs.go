package handlers

import (
	"fmt"

	"zenvosoft.com/meat-processing-traceability-app/internal/domain"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/web"
)

var (
	runKinds  = []web.Option{{Value: domain.RunCutting, Label: "Cutting"}, {Value: domain.RunProcessing, Label: "Processing"}}
	runStates = []web.Option{{Value: domain.RunOpen, Label: "Open"}, {Value: domain.RunClosed, Label: "Closed"}, {Value: domain.RunCancelled, Label: "Cancelled"}}
	parts     = []string{"whole", "side", "forequarter", "hindquarter", "rest"}
)

type runListPage struct {
	listPage[domain.RunRow]
	Kinds, States []web.Option
}

func (s *server) runList(c *web.Ctx) error {
	rows, err := s.svc.Runs(c.Query("q"), c.Query("kind"), c.Query("status"), queryDate(c, "from"), dayAfter(queryDate(c, "to")))
	if err != nil {
		return err
	}
	d := runListPage{Kinds: runKinds, States: runStates}
	d.F = queryForm(c, "q", "kind", "status", "from", "to")
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("runs", "Cutting and processing", d)
}

func runPage(f *web.Form) (formPage, error) {
	return formPage{F: f, Title: "Start a run", Action: "/runs/new", Back: "/runs", Label: "Start",
		Hint: "Everything packed in a run is linked to everything that went into it. Shorter runs give a smaller recall.",
		Fields: []field{
			{Name: "kind", Label: "Kind", Kind: "choose", Options: runKinds, A: "required"},
			{Name: "room", Label: "Room or line", Kind: "text", A: "required", B: "maxlength=40"},
			{Name: "note", Label: "Note", Kind: "text", B: "maxlength=200"},
		}}, nil
}

func (s *server) runNew(c *web.Ctx) error {
	p, _ := runPage(web.NewForm(map[string]string{"kind": domain.RunCutting}))
	return p.show(c)
}

func (s *server) runCreate(c *web.Ctx) error {
	f := c.Form()
	in := domain.Run{Kind: f.Choice("kind", "Kind", runKinds, true), Room: f.Text("room", "Room or line", 40, true), Note: f.Text("note", "Note", 200, false)}
	return submit(c, f, runPage, func() (string, string, error) {
		id, err := s.svc.StartRun(c.Actor(), in)
		return fmt.Sprintf("/runs/%d", id), "Run started. Take meat in.", err
	})
}

type runData struct {
	domain.RunView
	Parts    []string
	Settings domain.Settings
}

func (s *server) runView(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.RunByID(id)
	if err != nil {
		return err
	}
	cfg, err := s.svc.Config()
	if err != nil {
		return err
	}
	return c.Render("run", v.Number(), runData{v, parts, cfg})
}

func (s *server) runInput(c *web.Ctx) error {
	f := c.Form()
	lot := f.ID("lot_id", "Lot", true)
	kg := f.Float("kg", "Weight", 0.01, 1_000_000, true)
	part := f.Choice("part", "Part", options(parts), false)
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/runs/%d", "Meat taken in.", func(id int64) error { return s.svc.AddInput(c.Actor(), id, lot, part, kg) })
}

func (s *server) runPutBack(c *web.Ctx) error {
	line, err := lineID(c)
	if err != nil {
		return err
	}
	return act(c, "/runs/%d", "Meat put back into stock.", func(id int64) error { return s.svc.RemoveInput(c.Actor(), id, line) })
}

func (s *server) runOther(c *web.Ctx) error {
	f := c.Form()
	kg := f.Float("kg", "Weight", 0, 1_000_000, true)
	what := f.Text("what", "Ingredients", 300, false)
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/runs/%d", "Ingredients recorded.", func(id int64) error { return s.svc.SetOther(c.Actor(), id, kg, what) })
}

func (s *server) runOutput(c *web.Ctx) error {
	f := c.Form()
	in := domain.Lot{
		ProductID: f.ID("product_id", "Product", true),
		Kg:        f.Float("kg", "Weight", 0.01, 1_000_000, true),
		Packs:     f.Int("packs", "Packages", 0, 1_000_000, false),
		UseBy:     f.Date("use_by", "Use by", false),
		Place:     f.Text("place", "Place", 40, false),
	}
	if err := formFault(f); err != nil {
		return err
	}
	var lot domain.Lot
	id, err := c.PathID()
	if err != nil {
		return err
	}
	if lot, _, err = s.svc.AddOutput(c.Actor(), id, in); err != nil {
		return err
	}
	return c.Redirect(fmt.Sprintf("/runs/%d", id), "ok", "Lot "+lot.Number+" packed.")
}

func (s *server) runVoid(c *web.Ctx) error {
	line, err := lineID(c)
	if err != nil {
		return err
	}
	return act(c, "/runs/%d", "Lot cancelled.", func(id int64) error { return s.svc.VoidOutput(c.Actor(), id, line) })
}

func (s *server) runClose(c *web.Ctx) error {
	f := c.Form()
	waste := f.Float("waste", "Waste", 0, 1_000_000, false)
	doc, remark := f.Text("waste_doc", "Collection document", 60, false), f.Text("remark", "Remark", 200, false)
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/runs/%d", "Run closed.", func(id int64) error { return s.svc.CloseRun(c.Actor(), id, waste, doc, remark) })
}

func (s *server) runReopen(c *web.Ctx) error {
	return withReason(c, "/runs/%d", "Run is open again.", func(id int64, why string) error { return s.svc.ReopenRun(c.Actor(), id, why) })
}

func (s *server) runCancel(c *web.Ctx) error {
	return withReason(c, "/runs/%d", "Run cancelled, the meat is back in stock.", func(id int64, why string) error { return s.svc.CancelRun(c.Actor(), id, why) })
}
