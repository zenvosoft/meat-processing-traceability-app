package handlers

import (
	"fmt"

	"zenvosoft.com/meat-processing-traceability-app/internal/domain"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/auth"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/web"
)

var shipStates = []web.Option{{Value: domain.ShipLoading, Label: "Loading"}, {Value: domain.ShipDispatched, Label: "Dispatched"}, {Value: domain.ShipCancelled, Label: "Cancelled"}}

type shipListPage struct {
	listPage[domain.ShipmentRow]
	States []web.Option
}

func (s *server) shipmentList(c *web.Ctx) error {
	rows, err := s.svc.Shipments(c.Query("q"), c.Query("status"), queryDate(c, "from"), dayAfter(queryDate(c, "to")))
	if err != nil {
		return err
	}
	d := shipListPage{States: shipStates}
	d.F = queryForm(c, "q", "status", "from", "to")
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("shipments", "Shipments", d)
}

func (s *server) shipmentPage(f *web.Form) (formPage, error) {
	rows, err := s.svc.Customers("", true)
	var customers []web.Option
	for _, x := range rows {
		customers = append(customers, web.Option{Value: web.IDString(x.ID), Label: x.Label()})
	}
	return formPage{F: f, Title: "Start a shipment", Action: "/shipments/new", Back: "/shipments", Label: "Start loading", Fields: []field{
		{Name: "customer_id", Label: "Customer", Kind: "choose", Options: customers, A: "required"},
		{Name: "date", Label: "Day", Kind: "date", A: "required"},
		{Name: "ref", Label: "Order number of the customer", Kind: "text", B: "maxlength=60"},
	}}, err
}

func (s *server) shipmentNew(c *web.Ctx) error {
	p, err := s.shipmentPage(web.NewForm(map[string]string{"customer_id": c.Query("customer"), "date": web.FormatDate(domain.Today())}))
	if err != nil {
		return err
	}
	return p.show(c)
}

func (s *server) shipmentCreate(c *web.Ctx) error {
	f := c.Form()
	in := domain.Shipment{CustomerID: f.ID("customer_id", "Customer", true), Date: f.Date("date", "Day", true), Ref: f.Text("ref", "Order number", 60, false)}
	return submit(c, f, s.shipmentPage, func() (string, string, error) {
		id, err := s.svc.StartShipment(c.Actor(), in)
		return fmt.Sprintf("/shipments/%d", id), "Shipment started. Load the lots.", err
	})
}

func (s *server) shipmentView(c *web.Ctx) error { return s.shipmentShow(c, "shipment") }

func (s *server) shipmentNote(c *web.Ctx) error { return s.shipmentShow(c, "note") }

type shipmentData struct {
	domain.ShipmentView
	Settings domain.Settings
}

func (s *server) shipmentShow(c *web.Ctx, page string) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.ShipmentByID(id)
	if err != nil {
		return err
	}
	cfg, err := s.svc.Config()
	if err != nil {
		return err
	}
	return c.Render(page, v.Number(), shipmentData{v, cfg})
}

func (s *server) shipmentLoad(c *web.Ctx) error {
	f := c.Form()
	lot := f.ID("lot_id", "Lot", true)
	kg := f.Float("kg", "Weight", 0.01, 1_000_000, true)
	packs := f.Int("packs", "Packages", 0, 1_000_000, false)
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/shipments/%d", "Loaded.", func(id int64) error { return s.svc.Load(c.Actor(), id, lot, kg, packs) })
}

func (s *server) shipmentUnload(c *web.Ctx) error {
	line, err := lineID(c)
	if err != nil {
		return err
	}
	return act(c, "/shipments/%d", "Unloaded.", func(id int64) error { return s.svc.Unload(c.Actor(), id, line) })
}

func (s *server) shipmentDispatch(c *web.Ctx) error {
	f := c.Form()
	vehicle := f.Text("vehicle", "Vehicle", 20, true)
	temp := f.Float("temp", "Temperature", -40, 40, true)
	remark := f.Text("remark", "Remark", 200, false)
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/shipments/%d", "Shipment dispatched.", func(id int64) error {
		return s.svc.Dispatch(c.Actor(), id, vehicle, temp, remark, c.User.Can(auth.Supervisor))
	})
}

func (s *server) shipmentReturn(c *web.Ctx) error {
	line, err := lineID(c)
	if err != nil {
		return err
	}
	f := c.Form()
	kg := f.Float("kg", "Weight", 0.01, 1_000_000, true)
	if err := formFault(f); err != nil {
		return err
	}
	return withReason(c, "/shipments/%d", "Return recorded.", func(id int64, why string) error {
		return s.svc.ReturnGoods(c.Actor(), id, line, kg, why)
	})
}

func (s *server) shipmentBack(c *web.Ctx) error {
	return withReason(c, "/shipments/%d", "Shipment is loading again.", func(id int64, why string) error { return s.svc.Recall(c.Actor(), id, why) })
}

func (s *server) shipmentCancel(c *web.Ctx) error {
	return withReason(c, "/shipments/%d", "Shipment cancelled, the meat is back in stock.", func(id int64, why string) error { return s.svc.CancelShipment(c.Actor(), id, why) })
}
