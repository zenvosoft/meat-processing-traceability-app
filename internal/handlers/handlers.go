// Package handlers connects the web pages and the API to the domain.
package handlers

import (
	"zenvosoft.com/meat-processing-traceability-app/internal/domain"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/auth"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/web"
)

type server struct {
	svc *domain.Service
}

// Register adds every route of the application.
func Register(app *web.App, svc *domain.Service) {
	s := &server{svc: svc}

	app.Page("GET /dashboard", auth.Viewer, s.dashboard)

	app.Page("GET /trace", auth.Viewer, s.trace)
	app.Page("GET /trace/export.csv", auth.Viewer, s.traceExport)
	app.Page("POST /trace/hold", auth.Supervisor, s.traceHold)

	app.Page("GET /deliveries", auth.Viewer, s.deliveryList)
	app.Page("GET /deliveries/new", auth.Operator, s.deliveryNew)
	app.Page("POST /deliveries/new", auth.Operator, s.deliveryCreate)
	app.Page("GET /deliveries/{id}", auth.Viewer, s.deliveryView)
	app.Page("GET /deliveries/{id}/animals", auth.Operator, s.animalNew)
	app.Page("POST /deliveries/{id}/animals", auth.Operator, s.animalCreate)
	app.Page("GET /deliveries/{id}/import", auth.Operator, s.animalImportForm)
	app.Page("POST /deliveries/{id}/import", auth.Operator, s.animalImport)
	app.Page("POST /deliveries/{id}/inspect", auth.Supervisor, s.deliveryInspect)

	app.Page("GET /animals", auth.Viewer, s.animalList)
	app.Page("GET /animals/export.csv", auth.Viewer, s.animalExport)
	app.Page("GET /animals/{id}", auth.Viewer, s.animalView)
	app.Page("GET /animals/{id}/edit", auth.Operator, s.animalEdit)
	app.Page("POST /animals/{id}/edit", auth.Operator, s.animalUpdate)
	app.Page("POST /animals/{id}/inspect", auth.Supervisor, s.animalInspect)
	app.Page("POST /animals/{id}/died", auth.Operator, s.animalDied)
	app.Page("POST /animals/{id}/slaughter", auth.Operator, s.animalKill)
	app.Page("POST /animals/{id}/regrade", auth.Supervisor, s.animalRegrade)
	app.Page("POST /animals/{id}/test", auth.Supervisor, s.animalTest)
	app.Page("POST /animals/{id}/release", auth.Supervisor, s.animalRelease)
	app.Page("POST /animals/{id}/condemn", auth.Supervisor, s.animalCondemn)
	app.Page("POST /animals/{id}/hold", auth.Operator, s.animalHold)
	app.Page("POST /animals/{id}/free", auth.Supervisor, s.animalFree)

	app.Page("GET /runs", auth.Viewer, s.runList)
	app.Page("GET /runs/new", auth.Operator, s.runNew)
	app.Page("POST /runs/new", auth.Operator, s.runCreate)
	app.Page("GET /runs/{id}", auth.Viewer, s.runView)
	app.Page("POST /runs/{id}/inputs", auth.Operator, s.runInput)
	app.Page("POST /runs/{id}/inputs/{line}/remove", auth.Operator, s.runPutBack)
	app.Page("POST /runs/{id}/other", auth.Operator, s.runOther)
	app.Page("POST /runs/{id}/outputs", auth.Operator, s.runOutput)
	app.Page("POST /runs/{id}/outputs/{line}/void", auth.Operator, s.runVoid)
	app.Page("POST /runs/{id}/close", auth.Operator, s.runClose)
	app.Page("POST /runs/{id}/reopen", auth.Supervisor, s.runReopen)
	app.Page("POST /runs/{id}/cancel", auth.Operator, s.runCancel)

	app.Page("GET /lots", auth.Viewer, s.lotList)
	app.Page("GET /lots/export.csv", auth.Viewer, s.lotExport)
	app.Page("GET /lots/new", auth.Operator, s.lotNew)
	app.Page("POST /lots/new", auth.Operator, s.lotReceive)
	app.Page("GET /lots/{id}", auth.Viewer, s.lotView)
	app.Page("GET /lots/{id}/label", auth.Viewer, s.lotLabel)
	app.Page("POST /lots/{id}/hold", auth.Operator, s.lotHold)
	app.Page("POST /lots/{id}/free", auth.Supervisor, s.lotFree)
	app.Page("POST /lots/{id}/count", auth.Supervisor, s.lotCount)
	app.Page("POST /lots/{id}/destroy", auth.Supervisor, s.lotDestroy)

	app.Page("GET /shipments", auth.Viewer, s.shipmentList)
	app.Page("GET /shipments/new", auth.Operator, s.shipmentNew)
	app.Page("POST /shipments/new", auth.Operator, s.shipmentCreate)
	app.Page("GET /shipments/{id}", auth.Viewer, s.shipmentView)
	app.Page("GET /shipments/{id}/note", auth.Viewer, s.shipmentNote)
	app.Page("POST /shipments/{id}/load", auth.Operator, s.shipmentLoad)
	app.Page("POST /shipments/{id}/lines/{line}/remove", auth.Operator, s.shipmentUnload)
	app.Page("POST /shipments/{id}/dispatch", auth.Operator, s.shipmentDispatch)
	app.Page("POST /shipments/{id}/lines/{line}/return", auth.Supervisor, s.shipmentReturn)
	app.Page("POST /shipments/{id}/back", auth.Supervisor, s.shipmentBack)
	app.Page("POST /shipments/{id}/cancel", auth.Operator, s.shipmentCancel)

	app.Page("GET /exercises", auth.Viewer, s.exerciseList)
	app.Page("GET /exercises/new", auth.Supervisor, s.exerciseNew)
	app.Page("POST /exercises/new", auth.Supervisor, s.exerciseStart)
	app.Page("GET /exercises/{id}", auth.Viewer, s.exerciseView)
	app.Page("POST /exercises/{id}/stop", auth.Supervisor, s.exerciseStop)

	app.Page("GET /suppliers", auth.Viewer, s.supplierList)
	app.Page("GET /suppliers/new", auth.Supervisor, s.supplierNew)
	app.Page("POST /suppliers/new", auth.Supervisor, s.supplierCreate)
	app.Page("GET /suppliers/{id}", auth.Viewer, s.supplierView)
	app.Page("GET /suppliers/{id}/edit", auth.Supervisor, s.supplierEdit)
	app.Page("POST /suppliers/{id}/edit", auth.Supervisor, s.supplierUpdate)
	app.Page("GET /customers", auth.Viewer, s.customerList)
	app.Page("GET /customers/new", auth.Operator, s.customerNew)
	app.Page("POST /customers/new", auth.Operator, s.customerCreate)
	app.Page("GET /customers/{id}", auth.Viewer, s.customerView)
	app.Page("GET /customers/{id}/edit", auth.Operator, s.customerEdit)
	app.Page("POST /customers/{id}/edit", auth.Operator, s.customerUpdate)
	app.Page("GET /products", auth.Viewer, s.productList)
	app.Page("GET /products/new", auth.Supervisor, s.productNew)
	app.Page("POST /products/new", auth.Supervisor, s.productCreate)
	app.Page("GET /products/{id}/edit", auth.Supervisor, s.productEdit)
	app.Page("POST /products/{id}/edit", auth.Supervisor, s.productUpdate)

	app.Page("GET /reports", auth.Viewer, s.report)
	app.Page("GET /reports/export.csv", auth.Viewer, s.reportExport)
	app.Page("GET /settings", auth.Supervisor, s.settingsForm)
	app.Page("POST /settings", auth.Supervisor, s.settingsSave)

	app.API("GET /api/v1/trace", auth.Viewer, s.apiTrace)
	app.API("GET /api/v1/lots/{number}", auth.Viewer, s.apiLot)
	app.API("POST /api/v1/carcasses", auth.Operator, s.apiCarcass)
	app.API("POST /api/v1/outputs", auth.Operator, s.apiOutput)
}

func (s *server) dashboard(c *web.Ctx) error {
	d, err := s.svc.DashboardData()
	if err != nil {
		return err
	}
	return c.Render("dashboard", "Dashboard", d)
}

func settingsPage(f *web.Form) (formPage, error) {
	return formPage{F: f, Title: "Settings", Action: "/settings", Back: "/dashboard", Label: "Save",
		Hint: "Temperatures, ages, group sizes and label wording are fixed by law in many countries. The start values are examples. Take yours from the current rules of your food authority.",
		Fields: []field{
			{Kind: "head", Label: "Plant and label"},
			{Name: "plant", Label: "Name of the plant", Kind: "text", A: "required", B: "maxlength=100"},
			{Name: "country", Label: "Country code", Kind: "text", A: "required", B: "maxlength=3"},
			{Name: "slaughter_no", Label: "Slaughtered in: country and approval number", Kind: "text", A: "required", B: "maxlength=40"},
			{Name: "cut_no", Label: "Cut in: country and approval number", Kind: "text", A: "required", B: "maxlength=40"},
			{Kind: "head", Label: "Slaughter"},
			{Name: "grades", Label: "Conformation classes, best first", Kind: "text", A: "required", B: "maxlength=100"},
			{Name: "fats", Label: "Fat classes", Kind: "text", A: "required", B: "maxlength=100"},
			{Name: "test_months", Label: "Cattle need a laboratory test from this age, months (0 = none)", Kind: "number", A: "min=0", B: "max=600"},
			{Name: "max_temp", Label: "Highest temperature at release and loading, °C", Kind: "number", A: "required", B: "step=any"},
			{Kind: "head", Label: "Cutting and processing"},
			{Name: "one_origin", Label: "A cutting run takes only meat of the same origin", Kind: "check"},
			{Name: "max_carcasses", Label: "Most carcasses in one run (0 = no limit)", Kind: "number", A: "min=0", B: "max=10000"},
			number("tolerance", "Missing weight without a remark, %", "max=100"),
			{Kind: "head", Label: "Store and trace"},
			{Name: "warn_days", Label: "Warn this many days before the use-by date", Kind: "number", A: "min=0", B: "max=365"},
			{Name: "trace_minutes", Label: "Target for a trace exercise, minutes", Kind: "number", A: "required", B: "min=1", C: "max=10000"},
		}}, nil
}

func (s *server) settingsForm(c *web.Ctx) error {
	x, err := s.svc.Config()
	if err != nil {
		return err
	}
	p, _ := settingsPage(web.NewForm(map[string]string{
		"plant": x.Plant, "country": x.Country, "slaughter_no": x.SlaughterNo, "cut_no": x.CutNo, "grades": x.Grades, "fats": x.Fats,
		"test_months": whole(x.TestMonths), "max_temp": web.FormatFloat(x.MaxTemp), "one_origin": web.Checked(x.OneOrigin), "max_carcasses": whole(x.MaxCarcasses),
		"tolerance": web.FormatFloat(x.Tolerance), "warn_days": whole(x.WarnDays), "trace_minutes": whole(x.TraceMinutes),
	}))
	return p.show(c)
}

func (s *server) settingsSave(c *web.Ctx) error {
	f := c.Form()
	in := domain.Settings{
		Plant:        f.Text("plant", "Name of the plant", 100, true),
		Country:      f.Text("country", "Country code", 3, true),
		SlaughterNo:  f.Text("slaughter_no", "Slaughterhouse number", 40, true),
		CutNo:        f.Text("cut_no", "Cutting plant number", 40, true),
		Grades:       f.Text("grades", "Conformation classes", 100, true),
		Fats:         f.Text("fats", "Fat classes", 100, true),
		TestMonths:   f.Int("test_months", "Age for the test", 0, 600, false),
		MaxTemp:      f.Float("max_temp", "Highest temperature", -40, 40, true),
		OneOrigin:    f.Bool("one_origin"),
		MaxCarcasses: f.Int("max_carcasses", "Most carcasses", 0, 10_000, false),
		Tolerance:    f.Float("tolerance", "Missing weight", 0, 100, false),
		WarnDays:     f.Int("warn_days", "Days before the use-by date", 0, 365, false),
		TraceMinutes: f.Int("trace_minutes", "Target", 1, 10_000, true),
	}
	return submit(c, f, settingsPage, func() (string, string, error) {
		return "/settings", "Settings saved. Labels of meat already released or cut keep their numbers.", s.svc.SaveConfig(c.Actor(), in)
	})
}
