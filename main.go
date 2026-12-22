// Command meat-processing-traceability-app links every cut of meat to the
// animals and suppliers it came from, and to the customers it went to.
package main

import (
	"log"

	"zenvosoft.com/meat-processing-traceability-app/internal/domain"
	"zenvosoft.com/meat-processing-traceability-app/internal/handlers"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/auth"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/web"
	"zenvosoft.com/meat-processing-traceability-app/ui"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	app, err := web.New(web.Config{
		Name:      "Meat Traceability",
		Tagline:   "From the ear tag to the label on the pack, and back again in minutes.",
		Accent:    "#9f2d2d",
		Port:      8082,
		RoleNames: map[string]string{auth.Operator: "Line operator", auth.Supervisor: "Quality manager"},
		Nav: []web.NavItem{
			{Label: "Dashboard", Path: "/dashboard", Role: auth.Viewer},
			{Label: "Trace", Path: "/trace", Role: auth.Viewer},
			{Label: "Deliveries", Path: "/deliveries", Role: auth.Viewer},
			{Label: "Animals", Path: "/animals", Role: auth.Viewer},
			{Label: "Cutting and processing", Path: "/runs", Role: auth.Viewer},
			{Label: "Lots in stock", Path: "/lots", Role: auth.Viewer},
			{Label: "Shipments", Path: "/shipments", Role: auth.Viewer},
			{Label: "Trace exercises", Path: "/exercises", Role: auth.Viewer},
			{Label: "Suppliers", Path: "/suppliers", Role: auth.Viewer},
			{Label: "Customers", Path: "/customers", Role: auth.Viewer},
			{Label: "Products", Path: "/products", Role: auth.Viewer},
			{Label: "Reports", Path: "/reports", Role: auth.Viewer},
			{Label: "Settings", Path: "/settings", Role: auth.Supervisor},
		},
		Templates: ui.Templates,
		Static:    ui.Static,
	})
	if err != nil {
		return err
	}
	handlers.Register(app, domain.New(app.DB, app.Audit))
	return app.Run()
}
