package usecases_test

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/seller-inbound/internal/adapters/kafka/cloudevents"
	"github.com/claudioed/seller-inbound/internal/adapters/outbound/kafka"
	"github.com/claudioed/seller-inbound/internal/adapters/outbound/memory"
	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
	"github.com/claudioed/seller-inbound/internal/domain/inboundshipment"
	"github.com/claudioed/seller-inbound/internal/domain/seller"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
	"github.com/claudioed/seller-inbound/internal/domain/shared/gs1"
)

// svcEventPrefix is the documented CloudEvents type prefix of this context (contracts:
// com.retailnetwork.<tier>.<context>.<entity>.<EventName>), written out by hand.
const svcEventPrefix = "com.retailnetwork.partner.seller-inbound."

// svcEvent is one event the model expects on the outbox: its CloudEvents type and subject.
type svcEvent struct{ ceType, subject string }

type svcPlan struct {
	id    string
	state string
	qty   int
}

type svcShipment struct {
	id      string
	plan    int
	state   string
	cartons []string // the SSCCs, each carrying svcCartonQty... see qty
	qty     int      // eaches carried
}

// svcModel is the oracle of the seller-inbound service over the in-memory adapters: one seller
// (S-1), its plans for item-1 (INDIVIDUAL packing) at node n-1, their shipments, and the log
// of events the outbox must hold, in order.
type svcModel struct {
	svc   *usecases.Service
	store *memory.Store
	cov   *modelCoverage
	ctx   context.Context

	eachGTIN    string
	suspended   bool
	plans       []svcPlan
	ships       []svcShipment
	log         []svcEvent
	serial      int
	receipts    int
	lastRcpt    *svcReceipt
	refusedRcpt *svcReceipt
}

type svcReceipt struct {
	eventID string
	in      requests.InboundReceipt
}

func (m *svcModel) expect(entity, name, subject string) {
	m.log = append(m.log, svcEvent{svcEventPrefix + entity + "." + name, subject})
}

// outcome asserts err is want (nil = success) and records the outcome for the coverage test.
func (m *svcModel) outcome(t *rapid.T, what string, err, want error) bool {
	switch {
	case want != nil && !errors.Is(err, want):
		t.Fatalf("%s: %v, want %v", what, err, want)
	case want == nil && err != nil:
		t.Fatalf("%s: %v, want success", what, err)
	case want != nil:
		m.cov.hit(what + "-refused-" + want.Error())
		return false
	}
	m.cov.hit(what)
	return true
}

func (m *svcModel) suspend(t *rapid.T) {
	v, err := m.svc.SuspendSeller(m.ctx, requests.SuspendSeller{SellerID: "S-1", Reason: "late"})
	if m.outcome(t, "suspend", err, nil) && !m.suspended { // suspending a suspended seller is a no-op without event
		m.expect("seller", "SellerSuspended", "S-1")
		m.suspended = true
	}
	if v.State != "SUSPENDED" {
		t.Fatalf("suspend: state %s", v.State)
	}
}

func (m *svcModel) reinstate(t *rapid.T) {
	v, err := m.svc.ReinstateSeller(m.ctx, "S-1")
	if m.outcome(t, "reinstate", err, nil) && m.suspended {
		m.expect("seller", "SellerReinstated", "S-1")
		m.suspended = false
	}
	if v.State != "ACTIVE" {
		t.Fatalf("reinstate: state %s", v.State)
	}
}

// onboardAgain: the same sellerId again is ErrSellerExists and publishes nothing.
func (m *svcModel) onboardAgain(t *rapid.T) {
	_, err := m.svc.OnboardSeller(m.ctx, requests.OnboardSeller{SellerID: "S-1", Name: "Other"})
	m.outcome(t, "onboard", err, seller.ErrSellerExists)
}

func (m *svcModel) activeSeller() error {
	if m.suspended {
		return seller.ErrSellerSuspended
	}
	return nil
}

func (m *svcModel) createPlan(t *rapid.T) {
	qty := rapid.IntRange(1, 30).Draw(t, "plan qty")
	v, err := m.svc.CreateInboundPlan(m.ctx, requests.CreateInboundPlan{SellerID: "S-1", DestinationNodeID: "n-1", PackingOption: "INDIVIDUAL",
		Lines: []requests.PlanLine{{CatalogItemID: "item-1", GTIN: m.eachGTIN, QtyEaches: qty}}})
	if !m.outcome(t, "createPlan", err, m.activeSeller()) {
		return
	}
	for _, p := range m.plans {
		if p.id == v.PlanID {
			t.Fatalf("CreateInboundPlan returned the id %s of an existing plan", v.PlanID)
		}
	}
	if v.State != "DRAFT" {
		t.Fatalf("new plan is %s", v.State)
	}
	m.plans = append(m.plans, svcPlan{id: v.PlanID, state: "DRAFT", qty: qty})
}

// pickPlan draws one of the plans, or (index -1) an id no plan has.
func (m *svcModel) pickPlan(t *rapid.T) (int, string) {
	i := rapid.IntRange(-1, len(m.plans)-1).Draw(t, "plan")
	if i < 0 {
		return -1, "pln-unknown"
	}
	return i, m.plans[i].id
}

func (m *svcModel) confirmPlan(t *rapid.T) {
	i, id := m.pickPlan(t)
	m.confirmPlanAt(t, i, id)
}

func (m *svcModel) confirmPlanAt(t *rapid.T, i int, id string) {
	var want error
	switch {
	case i < 0:
		want = ports.ErrNotFound
	case m.suspended:
		want = seller.ErrSellerSuspended
	case m.plans[i].state != "DRAFT":
		want = shared.ErrIllegalTransition
	}
	v, err := m.svc.ConfirmInboundPlan(m.ctx, id)
	if m.outcome(t, "confirmPlan", err, want) {
		m.plans[i].state = "CONFIRMED"
		m.expect("inboundplan", "InboundPlanConfirmed", id)
		if v.State != "CONFIRMED" {
			t.Fatalf("confirmed plan reads %s", v.State)
		}
	}
}

func (m *svcModel) cancelPlan(t *rapid.T) {
	i, id := m.pickPlan(t)
	var want error
	switch {
	case i < 0:
		want = ports.ErrNotFound
	case m.plans[i].state != "DRAFT":
		want = shared.ErrIllegalTransition
	}
	if _, err := m.svc.CancelInboundPlan(m.ctx, id); m.outcome(t, "cancelPlan", err, want) {
		m.plans[i].state = "CANCELLED" // cancelling publishes nothing
	}
}

func (m *svcModel) createShipment(t *rapid.T) {
	i, id := m.pickPlan(t)
	m.createShipmentFor(t, i, id)
}

func (m *svcModel) createShipmentFor(t *rapid.T, i int, id string) {
	var want error
	switch {
	case i < 0:
		want = ports.ErrNotFound
	case m.suspended:
		want = seller.ErrSellerSuspended
	case m.plans[i].state != "CONFIRMED":
		want = shared.ErrIllegalTransition
	}
	v, err := m.svc.CreateInboundShipment(m.ctx, id)
	if !m.outcome(t, "createShipment", err, want) {
		return
	}
	if v.State != "DRAFT" || v.PlanID != id {
		t.Fatalf("new shipment %+v", v)
	}
	m.ships = append(m.ships, svcShipment{id: v.ShipmentID, plan: i, state: "DRAFT"})
}

// planned is what the plan still allows across all its shipments.
func (m *svcModel) left(plan int) int {
	used := 0
	for _, s := range m.ships {
		if s.plan == plan {
			used += s.qty
		}
	}
	return m.plans[plan].qty - used
}

func (m *svcModel) shipmentsOf(plan int) int {
	n := 0
	for _, s := range m.ships {
		if s.plan == plan {
			n++
		}
	}
	return n
}

func (m *svcModel) pickShipment(t *rapid.T) (int, string) {
	i := rapid.IntRange(-1, len(m.ships)-1).Draw(t, "shipment")
	if i < 0 {
		return -1, "shp-unknown"
	}
	return i, m.ships[i].id
}

func (m *svcModel) addCarton(t *rapid.T) {
	i, id := m.pickShipment(t)
	qty := 1
	if i >= 0 {
		left := m.left(m.ships[i].plan)
		qty = rapid.OneOf(rapid.IntRange(1, max(1, left)), rapid.Just(left+1)).Draw(t, "carton qty") // one past the edge refuses
	}
	m.addCartonTo(t, i, id, qty)
}

func (m *svcModel) addCartonTo(t *rapid.T, i int, id string, qty int) {
	var want error
	switch {
	case i < 0:
		want = ports.ErrNotFound
	case m.suspended:
		want = seller.ErrSellerSuspended
	case m.ships[i].state != "DRAFT":
		want = shared.ErrIllegalTransition
	case qty > m.left(m.ships[i].plan):
		want = inboundshipment.ErrCartonContentsMismatchPlan
	}
	m.serial++
	code := svcSSCC(t, m.serial)
	v, err := m.svc.AddCarton(m.ctx, requests.AddCarton{ShipmentID: id, SSCC: code,
		Contents: []requests.Content{{CatalogItemID: "item-1", GTIN: m.eachGTIN, QtyEaches: qty}}, GrossWeightG: 5000, DimsL: 400, DimsW: 300, DimsH: 200})
	if !m.outcome(t, "addCarton", err, want) {
		return
	}
	if v.Issued || v.Carton.SSCC != code {
		t.Fatalf("carton %+v: want the supplied sscc %s", v, code)
	}
	m.ships[i].cartons = append(m.ships[i].cartons, code)
	m.ships[i].qty += qty
}

func (m *svcModel) label(t *rapid.T) {
	i, id := m.pickShipment(t)
	m.labelAt(t, i, id)
}

func (m *svcModel) labelAt(t *rapid.T, i int, id string) {
	var want error
	switch {
	case i < 0:
		want = ports.ErrNotFound
	case m.suspended:
		want = seller.ErrSellerSuspended
	case m.ships[i].state != "DRAFT":
		want = shared.ErrIllegalTransition
	case len(m.ships[i].cartons) == 0:
		want = shared.ErrValidation
	case m.shipmentsOf(m.ships[i].plan) == 1 && m.ships[i].qty != m.plans[m.ships[i].plan].qty: // a plan's only shipment carries it all
		want = inboundshipment.ErrCartonContentsMismatchPlan
	}
	if _, err := m.svc.LabelShipment(m.ctx, id); m.outcome(t, "label", err, want) {
		m.ships[i].state = "LABELLED"
		m.expect("inboundshipment", "InboundShipmentLabelled", id)
	}
}

func (m *svcModel) ship(t *rapid.T) {
	i, id := m.pickShipment(t)
	m.shipAt(t, i, id)
}

func (m *svcModel) shipAt(t *rapid.T, i int, id string) {
	var want error
	switch {
	case i < 0:
		want = ports.ErrNotFound
	case m.suspended:
		want = seller.ErrSellerSuspended
	case m.ships[i].state == "DRAFT":
		want = inboundshipment.ErrShipmentNotLabelled
	case m.ships[i].state != "LABELLED":
		want = shared.ErrIllegalTransition
	}
	if _, err := m.svc.ShipInboundShipment(m.ctx, id); m.outcome(t, "ship", err, want) {
		m.ships[i].state = "SHIPPED"
		m.expect("inboundshipment", "InboundShipmentShipped", id)
	}
}

func (m *svcModel) receipt(t *rapid.T) {
	if i, _ := m.pickShipment(t); i >= 0 {
		m.receiptFor(t, i)
	}
}

// receiptFor consumes a fresh InboundReceiptSubmitted answering every carton RECEIVED as
// listed: it closes a SHIPPED shipment (one InboundShipmentReceived), changes nothing on a
// closed one, and is refused on a shipment that has not shipped.
func (m *svcModel) receiptFor(t *rapid.T, i int) {
	s := &m.ships[i]
	in := requests.InboundReceipt{ShipmentID: s.id, NodeID: "n-1", ReceivedAt: t0}
	for _, c := range s.cartons {
		in.Cartons = append(in.Cartons, requests.ReceiptCarton{SSCC: c, Status: "RECEIVED"})
	}
	m.receipts++
	r := &svcReceipt{eventID: "ev-rcpt-" + strconv.Itoa(m.receipts), in: in}
	err := m.svc.ApplyInboundReceipt(m.ctx, r.eventID, in)
	switch s.state {
	case "SHIPPED", "RECEIVING": // the answers so far are final, the rest close the shipment
		m.outcome(t, "receipt", err, nil)
		s.state = "CLOSED"
		m.expect("inboundshipment", "InboundShipmentReceived", s.id)
		m.lastRcpt = r
	case "CLOSED":
		m.outcome(t, "receipt-late", err, nil)
	default:
		m.outcome(t, "receipt", err, shared.ErrIllegalTransition)
		m.refusedRcpt = r
	}
}

// redeliver hands a consumed receipt id to the consumer again. The inbox keys on the
// CloudEvents id: an id already applied is skipped whatever it carries (even a payload that
// would close another SHIPPED shipment), so nothing changes and nothing is published. An id
// whose first delivery was refused was rolled back with its unit, so retrying it applies
// normally once its shipment has shipped.
func (m *svcModel) redeliver(t *rapid.T) {
	if m.refusedRcpt != nil && rapid.Bool().Draw(t, "retry refused") {
		m.retryRefused(t)
		return
	}
	other := -1
	for i, s := range m.ships {
		if s.state != "CLOSED" && rapid.Bool().Draw(t, "other payload") {
			other = i
			break
		}
	}
	m.redeliverApplied(t, other)
}

// retryRefused re-sends the receipt whose first delivery was refused, with its id.
func (m *svcModel) retryRefused(t *rapid.T) {
	r := m.refusedRcpt
	s := &m.ships[slicesIndexShip(m.ships, r.in.ShipmentID)]
	err := m.svc.ApplyInboundReceipt(m.ctx, r.eventID, r.in)
	switch s.state {
	case "SHIPPED", "RECEIVING":
		m.outcome(t, "retry-applied", err, nil)
		m.lastRcpt, m.refusedRcpt = r, nil
		if len(r.in.Cartons) < len(s.cartons) { // sent before the last cartons were added: a partial answer
			s.state = "RECEIVING"
			return
		}
		s.state = "CLOSED"
		m.expect("inboundshipment", "InboundShipmentReceived", s.id)
	case "CLOSED":
		m.outcome(t, "retry-late", err, nil)
		m.refusedRcpt = nil
	default:
		m.outcome(t, "retry", err, shared.ErrIllegalTransition)
	}
}

// redeliverApplied re-sends the id of the last applied receipt, with its own payload or (other
// >= 0) with a payload for another, open shipment (one that would close it if it has shipped,
// or be refused if not): either way the inbox skips it.
func (m *svcModel) redeliverApplied(t *rapid.T, other int) {
	if m.lastRcpt == nil {
		return
	}
	in := m.lastRcpt.in
	if other >= 0 {
		s := m.ships[other]
		in = requests.InboundReceipt{ShipmentID: s.id, NodeID: "n-1", ReceivedAt: t0}
		for _, c := range s.cartons {
			in.Cartons = append(in.Cartons, requests.ReceiptCarton{SSCC: c, Status: "RECEIVED"})
		}
		m.cov.hit("redeliver-other-payload")
	}
	err := m.svc.ApplyInboundReceipt(m.ctx, m.lastRcpt.eventID, in)
	m.outcome(t, "redeliver", err, nil)
}

func slicesIndexShip(ships []svcShipment, id string) int {
	for i, s := range ships {
		if s.id == id {
			return i
		}
	}
	return -1
}

// lateReceipt sends a fresh receipt (a new CloudEvents id) for a shipment that already closed:
// the domain ignores it, so nothing changes and nothing is published.
func (m *svcModel) lateReceipt(t *rapid.T) {
	for i := len(m.ships) - 1; i >= 0; i-- {
		if m.ships[i].state == "CLOSED" {
			m.receiptFor(t, i)
			return
		}
	}
}

// advance runs the real next legal command of the furthest-behind piece of work, so deep
// states (a CLOSED shipment) are reached in short runs.
func (m *svcModel) advance(t *rapid.T) {
	if m.suspended {
		m.reinstate(t)
		return
	}
	for i := range m.ships {
		if m.advanceShipment(t, i) {
			return
		}
	}
	for i, p := range m.plans {
		switch {
		case p.state == "DRAFT":
			m.confirmPlanAt(t, i, p.id)
			return
		case p.state == "CONFIRMED" && m.shipmentsOf(i) == 0:
			m.createShipmentFor(t, i, p.id)
			return
		}
	}
	m.createPlan(t)
}

// advanceShipment runs the next legal command of shipment i, if it has one.
func (m *svcModel) advanceShipment(t *rapid.T, i int) bool {
	s := m.ships[i]
	switch {
	case s.state == "DRAFT" && m.left(s.plan) > 0 && (len(s.cartons) == 0 || rapid.Bool().Draw(t, "fill")):
		m.addCartonTo(t, i, s.id, rapid.IntRange(1, m.left(s.plan)).Draw(t, "fill qty"))
	case s.state == "DRAFT" && len(s.cartons) > 0: // labels early half the time: the plan is not yet all on board
		m.labelAt(t, i, s.id)
	case s.state == "LABELLED" && m.refusedRcpt == nil && rapid.Bool().Draw(t, "early receipt"): // the receipt overtakes the ship event
		m.receiptFor(t, i)
	case s.state == "LABELLED":
		m.shipAt(t, i, s.id)
	case s.state == "SHIPPED" || s.state == "RECEIVING":
		m.advanceReceipt(t, i)
	default:
		return false
	}
	return true
}

func (m *svcModel) advanceReceipt(t *rapid.T, i int) {
	switch {
	case m.refusedRcpt != nil && m.refusedRcpt.in.ShipmentID == m.ships[i].id:
		m.retryRefused(t)
	case m.lastRcpt != nil && rapid.Bool().Draw(t, "replayed id"):
		m.redeliverApplied(t, i)
	default:
		m.receiptFor(t, i)
	}
}

// check: every plan and shipment reads as the model, and the outbox holds exactly the model's
// events, in order; encoded by the real Kafka encoder they are CloudEvents 1.0 with the
// model's type and subject.
func (m *svcModel) check(t *rapid.T) {
	for _, p := range m.plans {
		if v, err := m.svc.GetInboundPlan(m.ctx, p.id); err != nil || v.State != p.state {
			t.Fatalf("plan %s reads %s (%v), model %s", p.id, v.State, err, p.state)
		}
	}
	for _, s := range m.ships {
		if v, err := m.svc.GetInboundShipment(m.ctx, s.id); err != nil || v.State != s.state || len(v.Cartons) != len(s.cartons) {
			t.Fatalf("shipment %s reads %s with %d cartons (%v), model %s with %d", s.id, v.State, len(v.Cartons), err, s.state, len(s.cartons))
		}
	}
	m.checkOutbox(t)
}

func (m *svcModel) checkOutbox(t *rapid.T) {
	evs := m.store.Outbox().Events()
	if len(evs) != len(m.log) {
		t.Fatalf("outbox holds %d events %v, model %d %v", len(evs), eventNames(evs), len(m.log), m.log)
	}
	msgs, err := kafka.NewEncoder().Encode(evs...)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	for i, msg := range msgs {
		ev, err := cloudevents.Decode(msg.Value)
		if err != nil {
			t.Fatalf("event %d is not a CloudEvent: %v", i, err)
		}
		want := m.log[i]
		if ev.SpecVersion() != "1.0" || ev.Type() != want.ceType || ev.Subject() != want.subject || msg.Subject != want.subject || string(msg.Key) != want.subject {
			t.Fatalf("event %d is %s/%s (key %s), model %+v", i, ev.Type(), ev.Subject(), msg.Key, want)
		}
	}
}

func (m *svcModel) state() string {
	best := "none"
	for _, s := range m.ships {
		if s.state == "CLOSED" {
			return "shipment CLOSED"
		}
		best = "shipment " + s.state
	}
	return best
}

func svcSSCC(t *rapid.T, serial int) string {
	s, err := gs1.NewSSCC(fmt.Sprintf("0061414100%07d", serial))
	if err != nil {
		t.Fatalf("sscc %d: %v", serial, err)
	}
	return s.String()
}

func newSvcModel(t *rapid.T, cov *modelCoverage) *svcModel {
	store := memory.NewStore()
	deps := usecases.Deps{
		UoW: store.UnitOfWork(), Sellers: store.Sellers(), Plans: store.Plans(), Shipments: store.Shipments(), Nodes: store.Nodes(), Scorecard: store.Scorecard(), Capacity: store.Capacity(),
		Packaging: store.Packaging(), Items: store.CatalogItems(), DemandHeat: store.DemandHeat(), Listings: store.Listings(), PlacementPlans: store.PlacementPlans(),
		Outbox: store.Outbox(), Inbox: store.Inbox(), Clock: memory.NewClock(t0), IDs: &memory.SequentialIDs{}, SSCC: &memory.SsccIssuer{},
		Calendar: store.Calendar(), Forecasts: store.Forecasts(),
		FastPlans: store.FastAssortmentPlans(), Assortment: store.AssortmentFacts(), Cover: store.Cover(),
	}
	m := &svcModel{svc: usecases.New(deps, usecases.Config{}), store: store, cov: cov, ctx: context.Background()}
	g, err := gs1.NewGTIN("0614141000012")
	if err != nil {
		t.Fatalf("gtin: %v", err)
	}
	m.eachGTIN = g.String()
	if _, err := m.svc.OnboardSeller(m.ctx, requests.OnboardSeller{SellerID: "S-1", Name: "Acme Goods"}); err != nil {
		t.Fatalf("onboard: %v", err)
	}
	m.expect("seller", "SellerOnboarded", "S-1")
	if err := m.svc.ApplyNodeRegistered(m.ctx, "ev-reg-n-1", requests.NodeRegistered{NodeID: "n-1", NodeType: "FULFILLMENT_CENTER"}); err != nil {
		t.Fatalf("node: %v", err)
	}
	if err := m.svc.ApplyCatalogItemCreated(m.ctx, "ev-item-1", "item-1"); err != nil {
		t.Fatal(err)
	}
	if err := m.svc.ApplyNodeActivated(m.ctx, "ev-act-n-1", requests.NodeLifecycle{NodeID: "n-1"}); err != nil {
		t.Fatalf("node: %v", err)
	}
	return m
}

func runServiceModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		m := newSvcModel(t, cov)
		actions := map[string]func(*rapid.T){
			"suspend": m.suspend, "reinstate": m.reinstate, "onboardAgain": m.onboardAgain, "createPlan": m.createPlan,
			"confirmPlan": m.confirmPlan, "cancelPlan": m.cancelPlan, "createShipment": m.createShipment, "addCarton": m.addCarton,
			"label": m.label, "ship": m.ship, "receipt": m.receipt, "redeliver": m.redeliver, "lateReceipt": m.lateReceipt, "advance": m.advance,
		}
		// An explicit 5-80 step loop with a weighted menu: "advance" (the real next legal command) carries a plan through
		// to a CLOSED shipment, which a uniform choice over 14 commands rarely does.
		menu := []string{"suspend", "reinstate", "onboardAgain", "createPlan", "confirmPlan", "cancelPlan", "createShipment", "addCarton",
			"label", "label", "ship", "receipt", "redeliver", "redeliver", "lateReceipt", "advance", "advance", "advance", "advance", "advance", "advance", "advance"}
		m.check(t)
		for range rapid.IntRange(5, 80).Draw(t, "steps") {
			name := rapid.SampledFrom(menu).Draw(t, "action")
			actions[name](t)
			m.check(t)
			cov.step(name, m.state())
		}
	})
}

// TestServiceModelProp: random seller / plan / shipment / receipt commands through the
// use-case service over the in-memory adapters keep every plan and shipment equal to the model
// and the outbox equal to the model's event log: each refusal answers the documented error
// (unknown id, suspended seller, illegal transition, plan quantity) and publishes nothing, a
// command already in effect publishes nothing, a redelivered receipt (same CloudEvents id)
// changes nothing, and every published event is a CloudEvents 1.0 message whose type and
// subject are the model's.
func TestServiceModelProp(t *testing.T) { runServiceModel(t, nil) }

// TestServiceModelPropCoverage: the generator reaches a CLOSED shipment and every outcome.
func TestServiceModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runServiceModel(t, cov)
	cov.require(t, []string{"shipment DRAFT", "shipment LABELLED", "shipment SHIPPED", "shipment CLOSED"},
		"suspend", "reinstate", "onboard-refused-"+seller.ErrSellerExists.Error(),
		"createPlan", "createPlan-refused-"+seller.ErrSellerSuspended.Error(),
		"confirmPlan", "confirmPlan-refused-"+ports.ErrNotFound.Error(), "confirmPlan-refused-"+seller.ErrSellerSuspended.Error(),
		"confirmPlan-refused-"+shared.ErrIllegalTransition.Error(),
		"cancelPlan", "cancelPlan-refused-"+shared.ErrIllegalTransition.Error(),
		"createShipment", "createShipment-refused-"+shared.ErrIllegalTransition.Error(),
		"addCarton", "addCarton-refused-"+inboundshipment.ErrCartonContentsMismatchPlan.Error(), "addCarton-refused-"+shared.ErrIllegalTransition.Error(),
		"label", "label-refused-"+inboundshipment.ErrCartonContentsMismatchPlan.Error(), "label-refused-"+shared.ErrIllegalTransition.Error(),
		"ship", "ship-refused-"+inboundshipment.ErrShipmentNotLabelled.Error(),
		"receipt", "receipt-refused-"+shared.ErrIllegalTransition.Error(), "receipt-late", "redeliver", "redeliver-other-payload", "retry-applied")
}
