// Package domain holds the records and rules of meat traceability: intake,
// slaughter, cutting, dispatch and the links between them.
package domain

import (
	"fmt"
	"strings"
	"time"

	"zenvosoft.com/meat-processing-traceability-app/internal/platform/audit"
	"zenvosoft.com/meat-processing-traceability-app/internal/platform/store"
)

// Supplier is a farm, a market or another meat plant.
type Supplier struct {
	store.Meta
	Code          string    `json:"code"`
	Name          string    `json:"name"`
	Kind          string    `json:"kind"`
	Holding       string    `json:"holding"` // holding, herd or plant approval number
	Country       string    `json:"country"`
	Phone         string    `json:"phone"`
	ApprovedUntil time.Time `json:"approved_until"`
	Active        bool      `json:"active"`
}

// Label is the code with the name.
func (x Supplier) Label() string { return x.Code + " " + x.Name }

// Approved reports whether the supplier may deliver on a day.
func (x Supplier) Approved(on time.Time) bool {
	return x.Active && !x.ApprovedUntil.IsZero() && !Midnight(on).After(x.ApprovedUntil)
}

// ApprovedToday reports whether the supplier may deliver now.
func (x Supplier) ApprovedToday() bool { return x.Approved(time.Now()) }

// KindText names the kind of supplier.
func (x Supplier) KindText() string {
	return map[string]string{"farm": "Farm", "market": "Market or dealer", "plant": "Meat plant"}[x.Kind]
}

// Customer receives shipments.
type Customer struct {
	store.Meta
	Code    string `json:"code"`
	Name    string `json:"name"`
	Country string `json:"country"`
	Address string `json:"address"`
	Phone   string `json:"phone"` // for a recall, day and night
	Active  bool   `json:"active"`
}

// Label is the code with the name.
func (x Customer) Label() string { return x.Code + " " + x.Name }

// Product is something that comes out of a run.
type Product struct {
	store.Meta
	Code      string `json:"code"`
	Name      string `json:"name"`
	Species   string `json:"species"` // empty = any or mixed
	Kind      string `json:"kind"`
	ShelfDays int64  `json:"shelf_days"`
	MaxAge    int64  `json:"max_age"` // days from slaughter to production, 0 = no limit
	Storage   string `json:"storage"`
	Active    bool   `json:"active"`
}

// Label is the code with the name.
func (x Product) Label() string { return x.Code + " " + x.Name }

// Settings are the figures of the plant.
type Settings struct {
	store.Meta
	Plant        string  `json:"plant"`
	Country      string  `json:"country"`
	SlaughterNo  string  `json:"slaughter_no"` // as printed on the label, with the country
	CutNo        string  `json:"cut_no"`
	Grades       string  `json:"grades"`
	Fats         string  `json:"fats"`
	TestMonths   int64   `json:"test_months"` // cattle of this age need a test, 0 = none
	MaxTemp      float64 `json:"max_temp"`    // °C at release and at loading
	OneOrigin    bool    `json:"one_origin"`
	MaxCarcasses int64   `json:"max_carcasses"`
	Tolerance    float64 `json:"tolerance"` // % of a run that may be missing without a remark
	WarnDays     int64   `json:"warn_days"`
	TraceMinutes int64   `json:"trace_minutes"`
}

// Delivery is one load of live animals.
type Delivery struct {
	store.Meta
	SupplierID int64     `json:"supplier_id"`
	ArrivedAt  time.Time `json:"arrived_at"`
	Document   string    `json:"document"` // movement document
	Vehicle    string    `json:"vehicle"`
	Note       string    `json:"note"`
}

// Number is the delivery number.
func (d Delivery) Number() string { return fmt.Sprintf("D-%05d", d.ID) }

// States of an animal.
const (
	AnimalWaiting   = "waiting"  // in the lairage, not inspected
	AnimalFit       = "fit"      // passed the inspection before slaughter
	AnimalKilled    = "killed"   // carcass hangs in the chiller, not released
	AnimalReleased  = "released" // carcass is a lot
	AnimalCondemned = "condemned"
	AnimalDead      = "dead" // died before slaughter
)

// Animal is one animal, or a group from one holding that is kept together.
type Animal struct {
	store.Meta
	DeliveryID int64     `json:"delivery_id"`
	Tag        string    `json:"tag"`
	Heads      int64     `json:"heads"`
	Species    string    `json:"species"`
	Sex        string    `json:"sex"`
	BornOn     time.Time `json:"born_on"`
	BornIn     string    `json:"born_in"`
	RearedIn   string    `json:"reared_in"`
	LiveKg     float64   `json:"live_kg"`
	WaitUntil  time.Time `json:"wait_until"` // last day of a medicine withdrawal period
	Status     string    `json:"status"`
	Hold       string    `json:"hold"` // reason, empty = no hold
	Reason     string    `json:"reason"`

	KillNo     int64     `json:"kill_no"`
	KilledAt   time.Time `json:"killed_at"`
	HotKg      float64   `json:"hot_kg"`
	Grade      string    `json:"grade"`
	Fat        string    `json:"fat"`
	Test       string    `json:"test"` // "", negative, positive
	TestRef    string    `json:"test_ref"`
	TrimKg     float64   `json:"trim_kg"` // cut off by the inspection
	ColdKg     float64   `json:"cold_kg"`
	Temp       float64   `json:"temp"`
	ReleasedAt time.Time `json:"released_at"`
	LotID      int64     `json:"lot_id"`
}

// Group reports whether the record stands for several animals.
func (a Animal) Group() bool { return a.Heads > 1 }

// CarcassNumber is the number written on the carcass: day and kill number.
func (a Animal) CarcassNumber() string {
	if a.KillNo == 0 {
		return ""
	}
	return fmt.Sprintf("C%s-%03d", a.KilledAt.Local().Format("060102"), a.KillNo)
}

// Months is the age in completed months at a moment.
func (a Animal) Months(at time.Time) int64 {
	if a.BornOn.IsZero() {
		return 0
	}
	b, n := a.BornOn.Local(), at.Local()
	m := int64(n.Year()-b.Year())*12 + int64(n.Month()) - int64(b.Month())
	if n.Day() < b.Day() {
		m--
	}
	return max(m, 0)
}

// Dressing is hot carcass weight as a percentage of live weight.
func (a Animal) Dressing() float64 { return ratio(a.HotKg, a.LiveKg) * 100 }

// Chill is the weight lost in the chiller as a percentage of the hot weight.
func (a Animal) Chill() float64 {
	if a.ColdKg == 0 {
		return 0
	}
	return ratio(a.HotKg-a.TrimKg-a.ColdKg, a.HotKg) * 100
}

// StatusText names the state.
func (a Animal) StatusText() string {
	switch a.Status {
	case AnimalWaiting:
		return "To inspect"
	case AnimalFit:
		return "Fit for slaughter"
	case AnimalKilled:
		return "In the chiller"
	case AnimalReleased:
		return "Released"
	case AnimalDead:
		return "Died"
	}
	return "Condemned"
}

// StatusKind is the colour of the state.
func (a Animal) StatusKind() string {
	switch a.Status {
	case AnimalWaiting:
		return "warn"
	case AnimalFit, AnimalKilled:
		return "info"
	case AnimalReleased:
		return "good"
	}
	return "bad"
}

// Kinds of lots.
const (
	LotCarcass  = "carcass"
	LotReceived = "received"
	LotMade     = "made"
)

// Lot is a quantity of meat with one history. A released carcass is a lot, and
// so is meat bought from another plant and everything packed in a run.
type Lot struct {
	store.Meta
	Number     string    `json:"number"`
	Kind       string    `json:"kind"`
	ProductID  int64     `json:"product_id"`
	AnimalID   int64     `json:"animal_id"`
	RunID      int64     `json:"run_id"`
	SupplierID int64     `json:"supplier_id"`
	TheirLot   string    `json:"their_lot"`
	Species    string    `json:"species"`
	Kg         float64   `json:"kg"`
	Stock      float64   `json:"stock"`
	Packs      int64     `json:"packs"`
	MadeOn     time.Time `json:"made_on"`
	UseBy      time.Time `json:"use_by"`
	Place      string    `json:"place"`
	Hold       string    `json:"hold"` // reason, empty = no hold
	Void       bool      `json:"void"`
	Ref        string    `json:"ref"`

	// Origin of carcasses and received lots. For lots made here it is worked
	// out from the lots that went into the run.
	Born        []string  `json:"born"`
	Reared      []string  `json:"reared"`
	Slaughtered []string  `json:"slaughtered"`
	Cut         []string  `json:"cut"`
	KilledOn    time.Time `json:"killed_on"`
}

// Expired reports whether the use-by date is before a day.
func (l Lot) Expired(on time.Time) bool { return !l.UseBy.IsZero() && l.UseBy.Before(Midnight(on)) }

// DaysLeft counts the days until the use-by date.
func (l Lot) DaysLeft() int64 { return days(time.Now(), l.UseBy) }

// Kinds of runs.
const (
	RunCutting    = "cutting"
	RunProcessing = "processing"
)

// States of a run.
const (
	RunOpen      = "open"
	RunClosed    = "closed"
	RunCancelled = "cancelled"
)

// Run is a cutting or processing batch. Everything that comes out is linked to
// everything that went in.
type Run struct {
	store.Meta
	Kind      string    `json:"kind"`
	Status    string    `json:"status"`
	Room      string    `json:"room"`
	Note      string    `json:"note"`
	StartedAt time.Time `json:"started_at"`
	ClosedAt  time.Time `json:"closed_at"`
	CutNo     string    `json:"cut_no"`
	OtherKg   float64   `json:"other_kg"` // salt, spices, water, casings
	Other     string    `json:"other"`    // what it was, with its lot numbers
	WasteKg   float64   `json:"waste_kg"`
	WasteDoc  string    `json:"waste_doc"`
	Remark    string    `json:"remark"`
}

// Number is the run number.
func (r Run) Number() string { return fmt.Sprintf("R-%05d", r.ID) }

// KindText names the kind of run.
func (r Run) KindText() string {
	if r.Kind == RunCutting {
		return "Cutting"
	}
	return "Processing"
}

// StatusText names the state.
func (r Run) StatusText() string { return strings.ToUpper(r.Status[:1]) + r.Status[1:] }

// StatusKind is the colour of the state.
func (r Run) StatusKind() string {
	return map[string]string{RunOpen: "info", RunClosed: "good", RunCancelled: "muted"}[r.Status]
}

// Input is meat taken into a run.
type Input struct {
	store.Meta
	RunID int64   `json:"run_id"`
	LotID int64   `json:"lot_id"`
	Part  string  `json:"part"` // whole, side, hindquarter ...
	Kg    float64 `json:"kg"`
}

// States of a shipment.
const (
	ShipLoading    = "loading"
	ShipDispatched = "dispatched"
	ShipCancelled  = "cancelled"
)

// Shipment is one delivery to a customer.
type Shipment struct {
	store.Meta
	CustomerID   int64     `json:"customer_id"`
	Date         time.Time `json:"date"`
	Ref          string    `json:"ref"`
	Status       string    `json:"status"`
	Vehicle      string    `json:"vehicle"`
	Temp         float64   `json:"temp"`
	DispatchedAt time.Time `json:"dispatched_at"`
	Remark       string    `json:"remark"`
}

// Number is the shipment number.
func (x Shipment) Number() string { return fmt.Sprintf("S-%05d", x.ID) }

// StatusText names the state.
func (x Shipment) StatusText() string { return strings.ToUpper(x.Status[:1]) + x.Status[1:] }

// StatusKind is the colour of the state.
func (x Shipment) StatusKind() string {
	return map[string]string{ShipLoading: "warn", ShipDispatched: "good", ShipCancelled: "muted"}[x.Status]
}

// ShipLine is meat of one lot in a shipment. Returned goods are destroyed.
type ShipLine struct {
	store.Meta
	ShipmentID int64   `json:"shipment_id"`
	LotID      int64   `json:"lot_id"`
	Kg         float64 `json:"kg"`
	Packs      int64   `json:"packs"`
	Returned   float64 `json:"returned"`
	ReturnNote string  `json:"return_note"`
}

// Change is a correction of the stock of a lot, or meat that was destroyed.
type Change struct {
	store.Meta
	LotID    int64   `json:"lot_id"`
	Disposal bool    `json:"disposal"`
	Kg       float64 `json:"kg"` // below zero when meat left
	Reason   string  `json:"reason"`
	By       string  `json:"by"`
}

// Exercise is a timed trace test with a mass balance.
type Exercise struct {
	store.Meta
	Code      string    `json:"code"`
	Reason    string    `json:"reason"`
	StartedAt time.Time `json:"started_at"`
	StoppedAt time.Time `json:"stopped_at"`
	By        string    `json:"by"`
	Target    int64     `json:"target"` // minutes
	Made      float64   `json:"made"`
	Used      float64   `json:"used"`
	Shipped   float64   `json:"shipped"`
	Changed   float64   `json:"changed"` // destroyed or corrected
	Book      float64   `json:"book"`    // stock in the records
	Found     float64   `json:"found"`   // stock counted in the store
	Lots      int       `json:"lots"`
	Animals   int       `json:"animals"`
	Customers int       `json:"customers"`
	Note      string    `json:"note"`
}

// Number is the number of the exercise.
func (e Exercise) Number() string { return fmt.Sprintf("T-%04d", e.ID) }

// Open reports whether the clock is still running.
func (e Exercise) Open() bool { return e.StoppedAt.IsZero() }

// Took is the time needed so far.
func (e Exercise) Took() time.Duration {
	if e.Open() {
		return time.Since(e.StartedAt)
	}
	return e.StoppedAt.Sub(e.StartedAt)
}

// InTime reports whether the target was met.
func (e Exercise) InTime() bool { return e.Took() <= time.Duration(e.Target)*time.Minute }

// Accounted = (used + shipped + destroyed or corrected + counted) / made x 100.
func (e Exercise) Accounted() float64 {
	return ratio(e.Used+e.Shipped+e.Changed+e.Found, e.Made) * 100
}

// Service is the entry point of the domain.
type Service struct {
	db         *store.DB
	audit      *audit.Log
	settings   *store.Table[Settings, *Settings]
	suppliers  *store.Table[Supplier, *Supplier]
	customers  *store.Table[Customer, *Customer]
	products   *store.Table[Product, *Product]
	deliveries *store.Table[Delivery, *Delivery]
	animals    *store.Table[Animal, *Animal]
	lots       *store.Table[Lot, *Lot]
	runs       *store.Table[Run, *Run]
	inputs     *store.Table[Input, *Input]
	shipments  *store.Table[Shipment, *Shipment]
	shipLines  *store.Table[ShipLine, *ShipLine]
	changes    *store.Table[Change, *Change]
	exercises  *store.Table[Exercise, *Exercise]
}

// New registers the tables.
func New(db *store.DB, log *audit.Log) *Service {
	return &Service{
		db: db, audit: log,
		settings:   store.NewTable[Settings](db, "settings"),
		suppliers:  store.NewTable[Supplier](db, "suppliers"),
		customers:  store.NewTable[Customer](db, "customers"),
		products:   store.NewTable[Product](db, "products"),
		deliveries: store.NewTable[Delivery](db, "deliveries"),
		animals:    store.NewTable[Animal](db, "animals"),
		lots:       store.NewTable[Lot](db, "lots"),
		runs:       store.NewTable[Run](db, "runs"),
		inputs:     store.NewTable[Input](db, "inputs"),
		shipments:  store.NewTable[Shipment](db, "shipments"),
		shipLines:  store.NewTable[ShipLine](db, "ship_lines"),
		changes:    store.NewTable[Change](db, "changes"),
		exercises:  store.NewTable[Exercise](db, "exercises"),
	}
}
