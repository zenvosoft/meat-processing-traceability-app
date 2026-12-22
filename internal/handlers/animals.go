package handlers

import (
	"fmt"

	"zenvosoft.com/meat-processing-traceability-app/internal/domain"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/fault"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/web"
)

func (s *server) deliveryList(c *web.Ctx) error {
	rows, err := s.svc.Deliveries(c.Query("q"), queryDate(c, "from"), dayAfter(queryDate(c, "to")))
	if err != nil {
		return err
	}
	d := listPage[domain.DeliveryRow]{F: queryForm(c, "q", "from", "to")}
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("deliveries", "Deliveries", d)
}

func (s *server) deliveryPage(f *web.Form) (formPage, error) {
	suppliers, err := s.supplierOptions(func(x domain.Supplier) bool { return x.Kind != "plant" })
	return formPage{F: f, Title: "Book a delivery of animals", Action: "/deliveries/new", Back: "/deliveries", Label: "Book the delivery",
		Hint: "Only suppliers that are approved on the day of arrival can deliver.",
		Fields: []field{
			{Name: "supplier_id", Label: "Supplier", Kind: "choose", Options: suppliers, A: "required"},
			{Name: "arrived_at", Label: "Arrived", Kind: "datetime-local", A: "required"},
			{Name: "document", Label: "Movement document", Kind: "text", A: "required", B: "maxlength=40"},
			{Name: "vehicle", Label: "Vehicle", Kind: "text", B: "maxlength=20"},
			{Name: "note", Label: "Note", Kind: "text", B: "maxlength=200"},
		}}, err
}

func (s *server) deliveryNew(c *web.Ctx) error {
	p, err := s.deliveryPage(web.NewForm(map[string]string{"supplier_id": c.Query("supplier"), "arrived_at": web.FormatDateTime(nowMinute())}))
	if err != nil {
		return err
	}
	return p.show(c)
}

func (s *server) deliveryCreate(c *web.Ctx) error {
	f := c.Form()
	in := domain.Delivery{
		SupplierID: f.ID("supplier_id", "Supplier", true),
		ArrivedAt:  f.DateTime("arrived_at", "Arrived", true).UTC(),
		Document:   f.Text("document", "Movement document", 40, true),
		Vehicle:    f.Text("vehicle", "Vehicle", 20, false),
		Note:       f.Text("note", "Note", 200, false),
	}
	return submit(c, f, s.deliveryPage, func() (string, string, error) {
		id, err := s.svc.AddDelivery(c.Actor(), in)
		return fmt.Sprintf("/deliveries/%d", id), "Delivery booked. Add its animals.", err
	})
}

func (s *server) deliveryView(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.DeliveryByID(id)
	if err != nil {
		return err
	}
	return c.Render("delivery", v.Number(), v)
}

func (s *server) deliveryInspect(c *web.Ctx) error {
	return act(c, "/deliveries/%d", "Animals found fit for slaughter.", func(id int64) error {
		_, err := s.svc.InspectAll(c.Actor(), id)
		return err
	})
}

var sexes = options([]string{"Female", "Male", "Castrated"})

func animalPage(action, back, title string) func(*web.Form) (formPage, error) {
	return func(f *web.Form) (formPage, error) {
		return formPage{F: f, Title: title, Action: action, Back: back, Label: "Save",
			Hint: "Cattle are entered one by one. Pigs, sheep and poultry can be entered as a group from one holding: the group then stays together as one lot.",
			Fields: []field{
				{Name: "tag", Label: "Ear tag or group mark", Kind: "text", A: "required", B: "maxlength=40"},
				{Name: "species", Label: "Species", Kind: "choose", Options: options(domain.Species), A: "required"},
				{Name: "heads", Label: "Number of animals", Kind: "number", A: "required", B: "min=1", C: "max=100000"},
				{Name: "sex", Label: "Sex", Kind: "choose", Options: sexes},
				{Name: "born_on", Label: "Born on", Kind: "date"},
				{Name: "born_in", Label: "Born in (country code)", Kind: "text", A: "required", B: "maxlength=3"},
				{Name: "reared_in", Label: "Reared in (country codes with commas)", Kind: "text", A: "required", B: "maxlength=60"},
				number("live_kg", "Live weight, kg"),
				{Name: "wait_until", Label: "Withdrawal period of medicine until", Kind: "date"},
			}}, nil
	}
}

func readAnimal(f *web.Form) domain.Animal {
	return domain.Animal{
		Tag:       f.Text("tag", "Ear tag or group mark", 40, true),
		Species:   f.Choice("species", "Species", options(domain.Species), true),
		Heads:     f.Int("heads", "Number of animals", 1, 100_000, true),
		Sex:       f.Choice("sex", "Sex", sexes, false),
		BornOn:    f.Date("born_on", "Born on", false),
		BornIn:    f.Text("born_in", "Born in", 3, true),
		RearedIn:  f.Text("reared_in", "Reared in", 60, true),
		LiveKg:    f.Float("live_kg", "Live weight", 0, 1_000_000, false),
		WaitUntil: f.Date("wait_until", "Withdrawal period", false),
	}
}

func newAnimalPage(id int64) func(*web.Form) (formPage, error) {
	return animalPage(fmt.Sprintf("/deliveries/%d/animals", id), fmt.Sprintf("/deliveries/%d", id), fmt.Sprintf("Add an animal to D-%05d", id))
}

func (s *server) animalNew(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	d, err := s.svc.DeliveryByID(id)
	if err != nil {
		return err
	}
	values := map[string]string{"heads": "1", "born_in": d.Supplier.Country, "reared_in": d.Supplier.Country}
	if n := len(d.Animals); n > 0 {
		values["species"] = d.Animals[n-1].Species
	}
	p, _ := newAnimalPage(id)(web.NewForm(values))
	return p.show(c)
}

func (s *server) animalCreate(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	in := readAnimal(f)
	return submit(c, f, newAnimalPage(id), func() (string, string, error) {
		_, err := s.svc.SaveAnimal(c.Actor(), id, 0, in)
		return fmt.Sprintf("/deliveries/%d", id), in.Tag + " added.", err
	})
}

func editAnimalPage(id int64) func(*web.Form) (formPage, error) {
	page := fmt.Sprintf("/animals/%d", id)
	return animalPage(page+"/edit", page, "Correct the identity")
}

func (s *server) animalEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	x, err := s.svc.AnimalByID(id)
	if err != nil {
		return err
	}
	live := ""
	if x.LiveKg > 0 {
		live = web.FormatFloat(x.LiveKg)
	}
	p, _ := editAnimalPage(id)(web.NewForm(map[string]string{
		"tag": x.Tag, "species": x.Species, "heads": whole(x.Heads), "sex": x.Sex, "born_on": web.FormatDate(x.BornOn), "born_in": x.BornIn,
		"reared_in": x.RearedIn, "live_kg": live, "wait_until": web.FormatDate(x.WaitUntil),
	}))
	return p.show(c)
}

func (s *server) animalUpdate(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	in := readAnimal(f)
	return submit(c, f, editAnimalPage(id), func() (string, string, error) {
		_, err := s.svc.SaveAnimal(c.Actor(), 0, id, in)
		return fmt.Sprintf("/animals/%d", id), "Identity corrected.", err
	})
}

type importPage struct {
	F        *web.Form
	Delivery domain.DeliveryView
}

func (s *server) animalImportForm(c *web.Ctx) error {
	return s.importShow(c, web.NewForm(nil))
}

func (s *server) importShow(c *web.Ctx, f *web.Form) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	d, err := s.svc.DeliveryByID(id)
	if err != nil {
		return err
	}
	if f.OK() {
		return c.Render("import", "Import animals", importPage{f, d})
	}
	return c.RenderInvalid("import", "Import animals", importPage{f, d})
}

func (s *server) animalImport(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	raw := []byte(f.Values.Get("data"))
	if len(f.Get("data")) == 0 {
		if raw, err = c.Upload("file"); err != nil && !f.Absorb(err) {
			return err
		}
	}
	if f.OK() {
		n, err := s.svc.ImportAnimals(c.Actor(), id, raw)
		if err == nil {
			return c.Redirect(fmt.Sprintf("/deliveries/%d", id), "ok", fmt.Sprintf("Lines imported: %d.", n))
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return s.importShow(c, f)
}

var animalStates = []web.Option{
	{Value: domain.AnimalWaiting, Label: "To inspect"}, {Value: domain.AnimalFit, Label: "Fit for slaughter"},
	{Value: domain.AnimalKilled, Label: "In the chiller"}, {Value: domain.AnimalReleased, Label: "Released"},
	{Value: "hold", Label: "On hold"}, {Value: domain.AnimalCondemned, Label: "Condemned"}, {Value: domain.AnimalDead, Label: "Died"},
}

type animalListPage struct {
	listPage[domain.AnimalRow]
	States  []web.Option
	Species []web.Option
	Export  string
	Heads   int64
}

func (s *server) animalRows(c *web.Ctx) ([]domain.AnimalRow, error) {
	return s.svc.Animals(domain.AnimalFilter{Q: c.Query("q"), Status: c.Query("status"), Species: c.Query("species"), From: queryDate(c, "from"), To: dayAfter(queryDate(c, "to"))})
}

func (s *server) animalList(c *web.Ctx) error {
	rows, err := s.animalRows(c)
	if err != nil {
		return err
	}
	d := animalListPage{States: animalStates, Species: options(domain.Species), Export: exportLink(c, "/animals/export.csv")}
	d.F = queryForm(c, "q", "status", "species", "from", "to")
	for _, a := range rows {
		d.Heads += a.Heads
	}
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("animals", "Animals", d)
}

func (s *server) animalExport(c *web.Ctx) error {
	rows, err := s.animalRows(c)
	if err != nil {
		return err
	}
	var out [][]string
	for _, a := range rows {
		out = append(out, []string{
			a.Tag, a.Species, whole(a.Heads), a.Sex, web.FormatDate(a.BornOn), a.BornIn, a.RearedIn, a.Delivery.Number(), a.Delivery.Document, web.FormatDate(a.Delivery.ArrivedAt),
			a.Supplier.Code, a.Supplier.Name, a.Supplier.Holding, a.StatusText(), a.CarcassNumber(), web.FormatDateTime(a.KilledAt),
			web.FormatFloat(a.LiveKg), web.FormatFloat(a.HotKg), web.FormatFloat(a.ColdKg), web.FormatFloat(a.TrimKg), a.Grade, a.Fat, a.Test, a.TestRef, a.Hold, a.Reason,
		})
	}
	return c.CSV("animals.csv", []string{
		"tag", "species", "heads", "sex", "born_on", "born_in", "reared_in", "delivery", "document", "arrived", "supplier", "supplier_name", "holding", "status", "carcass",
		"slaughtered", "live_kg", "hot_kg", "cold_kg", "cut_off_kg", "conformation", "fat", "test", "test_reference", "hold", "reason",
	}, out)
}

type animalData struct {
	domain.AnimalView
	Grades, Fats []string
	Settings     domain.Settings
}

func (s *server) animalView(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.AnimalByID(id)
	if err != nil {
		return err
	}
	d := animalData{AnimalView: v}
	if d.Settings, err = s.svc.Config(); err != nil {
		return err
	}
	d.Grades, d.Fats = d.Settings.GradeLists()
	return c.Render("animal", v.Tag, d)
}

func (s *server) animalInspect(c *web.Ctx) error {
	f := c.Form()
	fit, note := f.Get("result") == "fit", f.Text("note", "Note", 200, false)
	if v := f.Get("result"); v != "fit" && v != "unfit" {
		return fault.Invalid("", "Choose the result of the inspection.")
	}
	return act(c, "/animals/%d", "Inspection recorded.", func(id int64) error { return s.svc.Inspect(c.Actor(), id, fit, note) })
}

func (s *server) animalDied(c *web.Ctx) error {
	return withReason(c, "/animals/%d", "Recorded.", func(id int64, why string) error { return s.svc.Died(c.Actor(), id, why) })
}

func (s *server) animalKill(c *web.Ctx) error {
	f := c.Form()
	kg := f.Float("hot_kg", "Hot carcass weight", 0.1, 1_000_000, true)
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/animals/%d", "Slaughter recorded.", func(id int64) error {
		_, _, err := s.svc.Kill(c.Actor(), id, kg, f.Get("grade"), f.Get("fat"))
		return err
	})
}

func (s *server) animalRegrade(c *web.Ctx) error {
	f := c.Form()
	kg := f.Float("hot_kg", "Hot carcass weight", 0.1, 1_000_000, true)
	if err := formFault(f); err != nil {
		return err
	}
	return withReason(c, "/animals/%d", "Carcass corrected.", func(id int64, why string) error {
		return s.svc.Regrade(c.Actor(), id, kg, f.Get("grade"), f.Get("fat"), why)
	})
}

func (s *server) animalTest(c *web.Ctx) error {
	f := c.Form()
	result := f.Choice("result", "Result", options([]string{"negative", "positive"}), true)
	ref := f.Text("ref", "Number of the report", 60, true)
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/animals/%d", "Result recorded.", func(id int64) error { return s.svc.RecordTest(c.Actor(), id, result, ref) })
}

func (s *server) animalRelease(c *web.Ctx) error {
	f := c.Form()
	cold := f.Float("cold_kg", "Cold weight", 0.1, 1_000_000, true)
	temp := f.Float("temp", "Core temperature", -40, 45, true)
	trim := f.Float("trim_kg", "Weight cut off", 0, 1_000_000, false)
	place := f.Text("place", "Place", 40, false)
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, "/animals/%d", "Carcass released. It can be cut or shipped.", func(id int64) error {
		return s.svc.Release(c.Actor(), id, cold, temp, trim, place)
	})
}

func (s *server) animalCondemn(c *web.Ctx) error {
	return withReason(c, "/animals/%d", "Carcass condemned.", func(id int64, why string) error { return s.svc.Condemn(c.Actor(), id, why) })
}

func (s *server) animalHold(c *web.Ctx) error {
	return withReason(c, "/animals/%d", "Put on hold.", func(id int64, why string) error { return s.svc.HoldAnimal(c.Actor(), id, true, why) })
}

func (s *server) animalFree(c *web.Ctx) error {
	return withReason(c, "/animals/%d", "Hold lifted.", func(id int64, why string) error { return s.svc.HoldAnimal(c.Actor(), id, false, why) })
}
