package handlers

import (
	"fmt"

	"zenvosoft.com/meat-processing-traceability-app/internal/domain"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/web"
)

var supplierKinds = []web.Option{{Value: "farm", Label: "Farm"}, {Value: "market", Label: "Market or dealer"}, {Value: "plant", Label: "Meat plant"}}

type listPage[T any] struct {
	F     *web.Form
	Rows  []T
	Pager web.Pager
}

// target returns the action and the title of an add (id 0) or edit page.
func target(base, noun string, id int64) (action, title string) {
	if id == 0 {
		return base + "/new", "Add " + noun
	}
	return fmt.Sprintf("%s/%d/edit", base, id), "Edit " + noun
}

func (s *server) supplierList(c *web.Ctx) error {
	rows, err := s.svc.Suppliers(c.Query("q"), false)
	if err != nil {
		return err
	}
	d := listPage[domain.Supplier]{F: queryForm(c, "q")}
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("suppliers", "Suppliers", d)
}

func (s *server) supplierView(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.SupplierByID(id)
	if err != nil {
		return err
	}
	return c.Render("supplier", v.Label(), v)
}

func supplierPage(id int64) func(*web.Form) (formPage, error) {
	return func(f *web.Form) (formPage, error) {
		action, title := target("/suppliers", "supplier", id)
		return formPage{F: f, Title: title, Action: action, Back: "/suppliers", Label: "Save", Fields: []field{
			{Name: "code", Label: "Code", Kind: "text", A: "required", B: "maxlength=20"},
			{Name: "name", Label: "Name", Kind: "text", A: "required", B: "maxlength=100"},
			{Name: "kind", Label: "Kind", Kind: "choose", Options: supplierKinds, A: "required"},
			{Name: "holding", Label: "Holding or approval number", Kind: "text", A: "required", B: "maxlength=40"},
			{Name: "country", Label: "Country code", Kind: "text", A: "required", B: "maxlength=3"},
			{Name: "phone", Label: "Phone", Kind: "text", B: "maxlength=40"},
			{Name: "approved_until", Label: "Approved until", Kind: "date", A: "required"},
			{Name: "active", Label: "In use", Kind: "check"},
		}}, nil
	}
}

func (s *server) supplierNew(c *web.Ctx) error {
	p, _ := supplierPage(0)(web.NewForm(map[string]string{"active": "on", "kind": "farm"}))
	return p.show(c)
}

func (s *server) supplierEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	x, err := s.svc.SupplierByID(id)
	if err != nil {
		return err
	}
	p, _ := supplierPage(id)(web.NewForm(map[string]string{
		"code": x.Code, "name": x.Name, "kind": x.Kind, "holding": x.Holding, "country": x.Country, "phone": x.Phone,
		"approved_until": web.FormatDate(x.ApprovedUntil), "active": web.Checked(x.Active),
	}))
	return p.show(c)
}

func (s *server) supplierSave(c *web.Ctx, id int64) error {
	f := c.Form()
	in := domain.Supplier{
		Code:          f.Text("code", "Code", 20, true),
		Name:          f.Text("name", "Name", 100, true),
		Kind:          f.Choice("kind", "Kind", supplierKinds, true),
		Holding:       f.Text("holding", "Holding or approval number", 40, true),
		Country:       f.Text("country", "Country code", 3, true),
		Phone:         f.Text("phone", "Phone", 40, false),
		ApprovedUntil: f.Date("approved_until", "Approved until", true),
		Active:        f.Bool("active"),
	}
	return submit(c, f, supplierPage(id), func() (string, string, error) {
		id, err := s.svc.SaveSupplier(c.Actor(), id, in)
		return fmt.Sprintf("/suppliers/%d", id), "Supplier saved.", err
	})
}

func (s *server) supplierCreate(c *web.Ctx) error { return s.supplierSave(c, 0) }

func (s *server) supplierUpdate(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	return s.supplierSave(c, id)
}

func (s *server) customerList(c *web.Ctx) error {
	rows, err := s.svc.Customers(c.Query("q"), false)
	if err != nil {
		return err
	}
	d := listPage[domain.Customer]{F: queryForm(c, "q")}
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("customers", "Customers", d)
}

func (s *server) customerView(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.CustomerByID(id)
	if err != nil {
		return err
	}
	return c.Render("customer", v.Label(), v)
}

func customerPage(id int64) func(*web.Form) (formPage, error) {
	return func(f *web.Form) (formPage, error) {
		action, title := target("/customers", "customer", id)
		return formPage{F: f, Title: title, Action: action, Back: "/customers", Label: "Save", Fields: []field{
			{Name: "code", Label: "Code", Kind: "text", A: "required", B: "maxlength=20"},
			{Name: "name", Label: "Name", Kind: "text", A: "required", B: "maxlength=100"},
			{Name: "address", Label: "Address", Kind: "text", B: "maxlength=200"},
			{Name: "country", Label: "Country code", Kind: "text", B: "maxlength=3"},
			{Name: "phone", Label: "Phone for a recall", Kind: "text", A: "required", B: "maxlength=40"},
			{Name: "active", Label: "In use", Kind: "check"},
		}}, nil
	}
}

func (s *server) customerNew(c *web.Ctx) error {
	p, _ := customerPage(0)(web.NewForm(map[string]string{"active": "on"}))
	return p.show(c)
}

func (s *server) customerEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	x, err := s.svc.CustomerByID(id)
	if err != nil {
		return err
	}
	p, _ := customerPage(id)(web.NewForm(map[string]string{
		"code": x.Code, "name": x.Name, "address": x.Address, "country": x.Country, "phone": x.Phone, "active": web.Checked(x.Active),
	}))
	return p.show(c)
}

func (s *server) customerSave(c *web.Ctx, id int64) error {
	f := c.Form()
	in := domain.Customer{
		Code:    f.Text("code", "Code", 20, true),
		Name:    f.Text("name", "Name", 100, true),
		Address: f.Text("address", "Address", 200, false),
		Country: f.Text("country", "Country code", 3, false),
		Phone:   f.Text("phone", "Phone for a recall", 40, true),
		Active:  f.Bool("active"),
	}
	return submit(c, f, customerPage(id), func() (string, string, error) {
		id, err := s.svc.SaveCustomer(c.Actor(), id, in)
		return fmt.Sprintf("/customers/%d", id), "Customer saved.", err
	})
}

func (s *server) customerCreate(c *web.Ctx) error { return s.customerSave(c, 0) }

func (s *server) customerUpdate(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	return s.customerSave(c, id)
}

var productKinds = options([]string{"Cut", "Trimmings", "Minced meat", "Meat product", "Offal", "Fat and bones"})

func (s *server) productList(c *web.Ctx) error {
	rows, err := s.svc.Products(c.Query("q"), false)
	if err != nil {
		return err
	}
	d := listPage[domain.ProductRow]{F: queryForm(c, "q")}
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("products", "Products", d)
}

func productPage(id int64) func(*web.Form) (formPage, error) {
	return func(f *web.Form) (formPage, error) {
		action, title := target("/products", "product", id)
		return formPage{F: f, Title: title, Action: action, Back: "/products", Label: "Save",
			Hint: "Leave the species empty for products of mixed meat. Some countries limit the days between slaughter and mincing: enter that limit here.",
			Fields: []field{
				{Name: "code", Label: "Code", Kind: "text", A: "required", B: "maxlength=20"},
				{Name: "name", Label: "Name on the label", Kind: "text", A: "required", B: "maxlength=100"},
				{Name: "species", Label: "Species", Kind: "choose", Options: options(domain.Species)},
				{Name: "kind", Label: "Kind", Kind: "choose", Options: productKinds, A: "required"},
				{Name: "shelf_days", Label: "Shelf life, days (0 = no use-by date)", Kind: "number", A: "min=0", B: "max=3650"},
				{Name: "max_age", Label: "Most days from slaughter to production (0 = no limit)", Kind: "number", A: "min=0", B: "max=3650"},
				{Name: "storage", Label: "Storage line on the label", Kind: "text", B: "maxlength=100"},
				{Name: "active", Label: "In use", Kind: "check"},
			}}, nil
	}
}

func (s *server) productNew(c *web.Ctx) error {
	p, _ := productPage(0)(web.NewForm(map[string]string{"active": "on", "kind": "Cut"}))
	return p.show(c)
}

func (s *server) productEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	x, err := s.svc.ProductByID(id)
	if err != nil {
		return err
	}
	p, _ := productPage(id)(web.NewForm(map[string]string{
		"code": x.Code, "name": x.Name, "species": x.Species, "kind": x.Kind, "shelf_days": whole(x.ShelfDays), "max_age": whole(x.MaxAge),
		"storage": x.Storage, "active": web.Checked(x.Active),
	}))
	return p.show(c)
}

func (s *server) productSave(c *web.Ctx, id int64) error {
	f := c.Form()
	in := domain.Product{
		Code:      f.Text("code", "Code", 20, true),
		Name:      f.Text("name", "Name", 100, true),
		Species:   f.Choice("species", "Species", options(domain.Species), false),
		Kind:      f.Choice("kind", "Kind", productKinds, true),
		ShelfDays: f.Int("shelf_days", "Shelf life", 0, 3650, false),
		MaxAge:    f.Int("max_age", "Days from slaughter", 0, 3650, false),
		Storage:   f.Text("storage", "Storage line", 100, false),
		Active:    f.Bool("active"),
	}
	return submit(c, f, productPage(id), func() (string, string, error) {
		_, err := s.svc.SaveProduct(c.Actor(), id, in)
		return "/products", "Product saved.", err
	})
}

func (s *server) productCreate(c *web.Ctx) error { return s.productSave(c, 0) }

func (s *server) productUpdate(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	return s.productSave(c, id)
}

func (s *server) supplierOptions(match func(domain.Supplier) bool) ([]web.Option, error) {
	rows, err := s.svc.Suppliers("", true)
	var out []web.Option
	for _, x := range rows {
		if match(x) {
			out = append(out, web.Option{Value: web.IDString(x.ID), Label: x.Label()})
		}
	}
	return out, err
}

func (s *server) productOptions() ([]web.Option, error) {
	rows, err := s.svc.Products("", true)
	var out []web.Option
	for _, x := range rows {
		out = append(out, web.Option{Value: web.IDString(x.ID), Label: x.Label()})
	}
	return out, err
}
