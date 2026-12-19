package inboundshipment

import (
	"errors"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/seller-inbound/internal/domain/inboundplan"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
	"github.com/claudioed/seller-inbound/internal/domain/shared/gs1"
)

// The model fixtures: three plan items with one GTIN each, a pool of SSCCs
// (serial 0 is the malformed one), a plan of 40/30/20 eaches.
var (
	propPlan  = map[string]int{"item-1": 40, "item-2": 30, "item-3": 20}
	propItems = []string{"item-1", "item-2", "item-3", "item-off-plan"}
)

const propMaxWeight = 5000

func propGTIN(t *rapid.T, i int) string {
	g, err := gs1.NewGTIN("006141410000" + strconv.Itoa(i+1))
	if err != nil {
		t.Fatalf("gtin %d: %v", i, err)
	}
	return g.String()
}

func propSSCC(t *rapid.T, serial int) string {
	if serial == 0 {
		return "12345"
	}
	s, err := gs1.NewSSCC("0061414100000" + strconv.Itoa(1000+serial))
	if err != nil {
		t.Fatalf("sscc %d: %v", serial, err)
	}
	return s.String()
}

// propCarton is the model's view of one manifest carton (one content line).
type propCarton struct {
	sscc    string
	gtin    string
	item    int
	qty     int
	receipt ReceiptStatus
	counted []ReceiptItem
}

// shipmentModel is the oracle: the documented lifecycle of a shipment
// (DRAFT -> LABELLED -> SHIPPED -> RECEIVING -> CLOSED / CLOSED_WITH_DISCREPANCY), its cartons,
// the version, the instants and the discrepancy events raised so far.
type shipmentModel struct {
	s          *Shipment
	cov        *modelCoverage
	state      State
	single     bool
	cartons    []propCarton
	unexpected []string
	discrepant bool
	events     int // InboundDiscrepancyRecorded raised so far
	version    int64
	now        time.Time
	shippedAt  time.Time
	lastAt     time.Time
	stalledAt  time.Time
	overdueAt  time.Time
	receivedAt time.Time
	minCartons int
}

func (m *shipmentModel) have() map[string]int {
	out := map[string]int{}
	for _, c := range m.cartons {
		out[propItems[c.item]] += c.qty
	}
	return out
}

func (m *shipmentModel) find(sscc string) int {
	return slices.IndexFunc(m.cartons, func(c propCarton) bool { return c.sscc == sscc })
}

func (m *shipmentModel) tick(t *rapid.T) {
	m.now = m.now.Add(time.Duration(rapid.Int64Range(0, int64(100*time.Hour)).Draw(t, "advance")))
}

// refused asserts a refused action changed nothing and left no event.
func (m *shipmentModel) refused(t *rapid.T, what string, evs []shared.Event, err error) {
	if len(evs) != 0 {
		t.Fatalf("%s refused (%v) but returned events %v", what, err, evs)
	}
	if m.s.Version() != m.version || m.s.State() != m.state {
		t.Fatalf("%s refused (%v) but version %d state %s, want %d %s", what, err, m.s.Version(), m.s.State(), m.version, m.state)
	}
}

// cartonDraw is one drawn AddCarton input.
type cartonDraw struct{ serial, item, qty, weight, edge, maxW int }

// refusalName is the sentinel's text: an outcome label for the coverage counters.
func refusalName(err error) string { return err.Error() }

// cartonRefusal is the documented answer of AddCarton, in the order the rules are checked: the state, the sscc
// (malformed, then repeated), the contents, the weight, the dims, the node limit, then the plan.
func (m *shipmentModel) cartonRefusal(t *rapid.T, d cartonDraw) error {
	planned, onPlan := propPlan[propItems[d.item]]
	switch {
	case m.state != Draft:
		return shared.ErrIllegalTransition
	case d.serial == 0:
		return ErrInvalidSscc
	case m.find(propSSCC(t, d.serial)) >= 0:
		return ErrSsccNotUnique
	case d.qty < 1, d.weight < 1, d.edge < 1:
		return shared.ErrValidation
	case d.maxW != 0 && d.weight > d.maxW:
		return ErrCartonOverweight
	case !onPlan || m.have()[propItems[d.item]]+d.qty > planned:
		return ErrCartonContentsMismatchPlan
	}
	return nil
}

// headers checks the envelope of every event a command raised: the version after the change, the UTC instant,
// the shipment as subject and the inboundshipment entity (a compliance violation is the seller's fact: seller entity,
// seller id as subject).
func (m *shipmentModel) headers(t *rapid.T, what string, evs []shared.Event, at time.Time) {
	for _, e := range evs {
		entity, subject := Entity, "shp-1"
		if _, ok := e.(SellerComplianceViolationRecorded); ok {
			entity, subject = SellerEntity, "seller-1"
		}
		if e.Entity() != entity || e.SubjectID() != subject || e.AggregateVersion() != m.version || !e.OccurredAt().Equal(at) || e.OccurredAt().Location() != time.UTC {
			t.Fatalf("%s: event %s/%s subject %s v%d at %v, want %s %s v%d at %v UTC",
				what, e.EventName(), e.Entity(), e.SubjectID(), e.AggregateVersion(), e.OccurredAt(), entity, subject, m.version, at)
		}
	}
}

// expectRefusal asserts the command answered exactly want and changed nothing.
func (m *shipmentModel) expectRefusal(t *rapid.T, what string, evs []shared.Event, err, want error) {
	if !errors.Is(err, want) {
		t.Fatalf("%s in %s: %v, want %v", what, m.state, err, want)
	}
	m.refused(t, what, evs, err)
}

func (m *shipmentModel) addCarton(t *rapid.T) {
	m.addCartonWith(t, cartonDraw{
		serial: rapid.IntRange(0, 8).Draw(t, "serial"), item: rapid.IntRange(0, 3).Draw(t, "item"), qty: rapid.IntRange(0, 45).Draw(t, "qty"),
		weight: rapid.OneOf(rapid.IntRange(0, propMaxWeight+500), rapid.SampledFrom([]int{propMaxWeight - 1, propMaxWeight, propMaxWeight + 1})).Draw(t, "weight"), edge: rapid.IntRange(0, 400).Draw(t, "edge"),
		maxW: rapid.SampledFrom([]int{0, propMaxWeight}).Draw(t, "limit"),
	})
}

func (m *shipmentModel) addCartonWith(t *rapid.T, d cartonDraw) {
	sscc := propSSCC(t, d.serial)
	want := m.cartonRefusal(t, d)
	rules := CartonRules{PlanRules: PlanRules{Packing: inboundplan.Individual, PlanQty: propPlan, SingleShipment: m.single},
		Limits: Limits{MaxCartonWeightG: d.maxW}, CaseUnits: func(string, string) (int, bool) { return 0, false }}
	got, err := m.s.AddCarton(NewCarton{SSCC: sscc, GrossWeightG: d.weight, Dims: Dims{L: d.edge, W: 100, H: 100},
		Contents: []Content{{CatalogItemID: propItems[d.item], GTIN: propGTIN(t, d.item), QtyEaches: d.qty}}}, rules)
	if want != nil {
		m.cov.hit("addCarton-refused-" + refusalName(want))
		m.expectRefusal(t, "AddCarton", nil, err, want)
		return
	}
	m.cov.hit("addCarton")
	if err != nil {
		t.Fatalf("AddCarton(%+v) in %s: %v, want success", d, m.state, err)
	}
	if got.SSCC != sscc || got.Kind != Mixed || got.Sealed || got.TotalEaches() != d.qty {
		t.Fatalf("carton returned %+v", got)
	}
	m.cartons = append(m.cartons, propCarton{sscc: sscc, gtin: propGTIN(t, d.item), item: d.item, qty: d.qty})
	m.version++
}

// labelRefusal is the documented answer of Label: the state, an empty shipment, then (single-shipment plan) the
// cartons must carry every plan line exactly.
func (m *shipmentModel) labelRefusal() error {
	switch {
	case m.state != Draft:
		return shared.ErrIllegalTransition
	case len(m.cartons) == 0:
		return shared.ErrValidation
	case m.single:
		for item, planned := range propPlan {
			if m.have()[item] != planned {
				return ErrCartonContentsMismatchPlan
			}
		}
	}
	return nil
}

func (m *shipmentModel) label(t *rapid.T) {
	want := m.labelRefusal()
	rules := PlanRules{Packing: inboundplan.Individual, PlanQty: propPlan, SingleShipment: m.single}
	evs, err := m.s.Label(rules, m.now)
	if want != nil {
		m.cov.hit("label-refused-" + refusalName(want))
		m.expectRefusal(t, "Label", evs, err, want)
		return
	}
	m.cov.hit("label")
	if err != nil || len(evs) != 1 {
		t.Fatalf("Label in %s (%d cartons, single=%v): %v %v, want success", m.state, len(m.cartons), m.single, evs, err)
	}
	m.state, m.version = Labelled, m.version+1
	m.headers(t, "Label", evs, m.now)
	m.checkLabelled(t, evs[0])
}

// checkLabelled: InboundShipmentLabelled carries the plan, seller and node and every carton, sealed, in order.
func (m *shipmentModel) checkLabelled(t *rapid.T, e shared.Event) {
	ev, ok := e.(InboundShipmentLabelled)
	if !ok || ev.EventName() != "InboundShipmentLabelled" || ev.PlanID != "pln-1" || ev.SellerID != "seller-1" || ev.NodeID != "node-1" || len(ev.Cartons) != len(m.cartons) {
		t.Fatalf("Label event %+v", e)
	}
	for i, c := range ev.Cartons {
		if c.SSCC != m.cartons[i].sscc || !c.Sealed || c.TotalEaches() != m.cartons[i].qty {
			t.Fatalf("Label event carton %d = %+v, model %+v (sealed)", i, c, m.cartons[i])
		}
	}
}

// advance runs the REAL next legal command, checked as usual: in DRAFT it adds a valid carton (a fresh sscc, part
// or all of an item's remaining plan quantity) until the shipment has minCartons cartons and, for a single-shipment
// plan, carries the plan exactly, then labels; it ships a LABELLED shipment and answers one open carton of a
// SHIPPED or RECEIVING one. A uniform choice of commands rarely gets this far (RECEIVING needs several cartons and a
// partial receipt), so the explicit loop weights it.
func (m *shipmentModel) advance(t *rapid.T) {
	switch m.state {
	case Draft:
		if d, ok := m.nextCarton(t); ok {
			m.addCartonWith(t, d)
			return
		}
		m.label(t)
	case Labelled:
		m.ship(t)
	case Shipped, Receiving:
		// the in-transit and receiving clocks are checked while they can still run out
		if m.state == Shipped && m.overdueAt.IsZero() && rapid.Bool().Draw(t, "check transit clock") {
			m.markOverdue(t)
			return
		}
		if m.state == Receiving && m.stalledAt.IsZero() && rapid.Bool().Draw(t, "check receipt clock") {
			m.markStalled(t)
			return
		}
		in := receiptInput{r: Receipt{NodeID: "node-1", ReceivedAt: m.now}, valid: true}
		m.drawPartial(t, &in)
		m.receiptWith(t, in)
	}
}

// nextCarton is a valid carton the shipment still needs before it can be labelled, if any.
func (m *shipmentModel) nextCarton(t *rapid.T) (cartonDraw, bool) {
	exact := true
	for _, item := range propItems[:3] {
		exact = exact && m.have()[item] == propPlan[item]
	}
	if len(m.cartons) >= m.minCartons && (!m.single || exact) {
		return cartonDraw{}, false
	}
	serial := 1
	for serial <= 8 && m.find(propSSCC(t, serial)) >= 0 {
		serial++
	}
	var open []int
	for i, item := range propItems[:3] {
		if m.have()[item] < propPlan[item] {
			open = append(open, i)
		}
	}
	if serial > 8 || len(open) == 0 {
		return cartonDraw{}, false
	}
	item := rapid.SampledFrom(open).Draw(t, "next item")
	left := propPlan[propItems[item]] - m.have()[propItems[item]]
	qty := left // a single-shipment plan fills each line in one carton: the sscc pool stays enough to label
	if !m.single {
		qty = rapid.IntRange(1, left).Draw(t, "next qty")
	}
	return cartonDraw{serial: serial, item: item, qty: qty, weight: 100, edge: 100}, true
}

func (m *shipmentModel) ship(t *rapid.T) {
	evs, err := m.s.Ship(m.now)
	switch m.state {
	case Labelled:
	case Draft:
		m.cov.hit("ship-refused-draft")
		m.expectRefusal(t, "Ship", evs, err, ErrShipmentNotLabelled)
		return
	default:
		m.cov.hit("ship-refused-illegal")
		m.expectRefusal(t, "Ship", evs, err, shared.ErrIllegalTransition)
		return
	}
	m.cov.hit("ship")
	if err != nil || len(evs) != 1 {
		t.Fatalf("Ship a LABELLED shipment: %v %v", evs, err)
	}
	m.state, m.version, m.shippedAt = Shipped, m.version+1, m.now
	m.headers(t, "Ship", evs, m.now)
	if ev, ok := evs[0].(InboundShipmentShipped); !ok || ev.EventName() != "InboundShipmentShipped" || ev.PlanID != "pln-1" || ev.SellerID != "seller-1" || ev.NodeID != "node-1" {
		t.Fatalf("Ship event %+v", evs[0])
	}
}

// receiptInput is one drawn vendor receipt and whether the domain must accept it.
type receiptInput struct {
	r     Receipt
	valid bool
}

// drawEntry is one free-form receipt entry and whether it is well-formed on its own: a second answer, a faithful
// one, or any sscc (listed, unlisted or malformed) with any status and any counts.
func (m *shipmentModel) drawEntry(t *rapid.T) (ReceiptCarton, bool) {
	if answered := m.answeredSSCCs(); len(answered) > 0 && rapid.Bool().Draw(t, "again") {
		return m.drawSecondAnswer(t, answered), true
	}
	if len(m.cartons) > 0 && rapid.Bool().Draw(t, "faithful") {
		// the vendor answers a listed carton exactly as the manifest says
		c := m.cartons[rapid.IntRange(0, len(m.cartons)-1).Draw(t, "which")]
		return ReceiptCarton{SSCC: c.sscc, Status: StatusReceived, Items: []ReceiptItem{{GTIN: c.gtin, QtyEaches: c.qty}}}, true
	}
	serial := rapid.IntRange(0, 12).Draw(t, "rserial") // 9..12 are not on any manifest
	status := rapid.SampledFrom([]ReceiptStatus{StatusReceived, StatusReceived, StatusMissing, StatusUnexpected, StatusDamaged, StatusDamaged, "BOGUS"}).Draw(t, "status")
	rc := ReceiptCarton{SSCC: propSSCC(t, serial), Status: status}
	ok := serial != 0 && status.Valid()
	for range rapid.IntRange(0, 2).Draw(t, "counted") {
		gi := rapid.IntRange(0, 4).Draw(t, "cgtin") // 4 is a valid GTIN no carton lists
		q := rapid.OneOf(rapid.IntRange(-1, 45), rapid.Just(0), rapid.Just(12)).Draw(t, "cqty")
		ok = ok && q >= 0
		rc.Items = append(rc.Items, ReceiptItem{GTIN: propGTIN(t, gi), QtyEaches: q})
	}
	return rc, ok
}

func (m *shipmentModel) drawReceipt(t *rapid.T) receiptInput {
	node := rapid.SampledFrom([]string{"node-1", "node-1", "node-1", "node-2"}).Draw(t, "node")
	in := receiptInput{r: Receipt{NodeID: node, ReceivedAt: m.now}, valid: node == "node-1"}
	seen := map[string]bool{}
	switch mode := rapid.Float64Range(0, 1).Draw(t, "mode"); {
	case mode < 0.2:
		m.drawSweep(t, &in)
		return in
	case mode < 0.4:
		m.drawPartial(t, &in)
		return in
	case mode < 0.55:
		if answered := m.answeredSSCCs(); len(answered) > 0 {
			in.r.Cartons = append(in.r.Cartons, m.drawSecondAnswer(t, answered))
			return in
		}
	}
	n := rapid.IntRange(0, 4).Draw(t, "entries")
	for range n {
		rc, ok := m.drawEntry(t)
		in.valid = in.valid && ok && !seen[rc.SSCC]
		seen[rc.SSCC] = true
		in.r.Cartons = append(in.r.Cartons, rc)
	}
	return in
}

// drawSweep answers every carton still open, each with its own status and either no count or the manifest count:
// the receipt that closes the shipment.
func (m *shipmentModel) drawSweep(t *rapid.T, in *receiptInput) {
	for _, c := range m.cartons {
		if c.receipt != "" {
			continue
		}
		rc := ReceiptCarton{SSCC: c.sscc, Status: rapid.SampledFrom([]ReceiptStatus{StatusReceived, StatusReceived, StatusDamaged, StatusMissing}).Draw(t, "sweep status")}
		switch rapid.SampledFrom([]string{"none", "faithful", "short", "over"}).Draw(t, "sweep count") {
		case "faithful":
			rc.Items = []ReceiptItem{{GTIN: c.gtin, QtyEaches: c.qty}}
		case "short":
			rc.Items = []ReceiptItem{{GTIN: c.gtin, QtyEaches: c.qty - 1}}
		case "over":
			rc.Items = []ReceiptItem{{GTIN: c.gtin, QtyEaches: c.qty + 1}}
		}
		in.r.Cartons = append(in.r.Cartons, rc)
	}
}

// drawSecondAnswer answers a carton that was already answered: the first answer is final.
func (m *shipmentModel) drawSecondAnswer(t *rapid.T, answered []string) ReceiptCarton {
	return ReceiptCarton{SSCC: rapid.SampledFrom(answered).Draw(t, "answered"),
		Status: rapid.SampledFrom([]ReceiptStatus{StatusReceived, StatusMissing, StatusDamaged}).Draw(t, "again status"),
		Items:  []ReceiptItem{{GTIN: propGTIN(t, 4), QtyEaches: 3}}}
}

// drawPartial answers one open carton faithfully: progress that leaves the shipment RECEIVING.
func (m *shipmentModel) drawPartial(t *rapid.T, in *receiptInput) {
	var open []propCarton
	for _, c := range m.cartons {
		if c.receipt == "" {
			open = append(open, c)
		}
	}
	if len(open) == 0 {
		return
	}
	c := rapid.SampledFrom(open).Draw(t, "open carton")
	in.r.Cartons = append(in.r.Cartons, ReceiptCarton{SSCC: c.sscc, Status: StatusReceived, Items: []ReceiptItem{{GTIN: c.gtin, QtyEaches: c.qty}}})
}

func (m *shipmentModel) receipt(t *rapid.T) { m.receiptWith(t, m.drawReceipt(t)) }

func (m *shipmentModel) receiptWith(t *rapid.T, in receiptInput) {
	closed := m.state == Closed || m.state == ClosedWithDiscrepancy
	evs, err := m.s.RecordReceipt(in.r, m.now)
	switch {
	case closed:
		m.cov.hit("receipt-closed-noop")
		if err != nil || len(evs) != 0 || m.s.Version() != m.version {
			t.Fatalf("receipt on a closed shipment must be a silent no-op: err=%v events=%v version=%d", err, evs, m.s.Version())
		}
		return
	case m.state != Shipped && m.state != Receiving:
		m.cov.hit("receipt-illegal")
		m.expectRefusal(t, "receipt", evs, err, shared.ErrIllegalTransition)
		return
	case !in.valid:
		m.cov.hit("receipt-invalid")
		m.expectRefusal(t, "receipt", evs, err, shared.ErrValidation)
		return
	}
	if err != nil {
		t.Fatalf("valid receipt refused: %v", err)
	}
	m.cov.hit("receipt")
	m.applyReceipt(t, in.r, evs)
	m.headers(t, "receipt", evs, m.now)
}

// applyReceipt updates the model with the documented effect of an accepted receipt
// and checks the events it raised.
func (m *shipmentModel) applyReceipt(t *rapid.T, r Receipt, evs []shared.Event) {
	answeredBefore := m.answered()
	wantEvents := 0
	for _, rc := range r.Cartons {
		i := m.find(rc.SSCC)
		switch {
		case i >= 0 && m.cartons[i].receipt == "":
			m.cartons[i].receipt, m.cartons[i].counted = rc.Status, rc.Items
			if rc.Status != StatusReceived {
				wantEvents++
			}
			wantEvents += m.countDiffers(m.cartons[i], rc)
		case i < 0 && rc.Status != StatusMissing && !slices.Contains(m.unexpected, rc.SSCC):
			m.unexpected = append(m.unexpected, rc.SSCC)
			wantEvents++
		}
	}
	if wantEvents > 0 {
		m.discrepant = true
	}
	if got := countDiscrepancyEvents(evs); got != wantEvents {
		t.Fatalf("receipt raised %d discrepancy events, want %d", got, wantEvents)
	}
	if m.answered() != answeredBefore || m.lastAt.IsZero() {
		m.lastAt, m.stalledAt = m.now, time.Time{}
	}
	m.version++
	m.state = Receiving
	if m.answered() == len(m.cartons) {
		m.state, m.receivedAt = Closed, r.ReceivedAt
		if m.discrepant {
			m.state = ClosedWithDiscrepancy
		}
	}
	m.events += countDiscrepancyEvents(evs)
	m.checkEvents(t, evs)
}

func countDiscrepancyEvents(evs []shared.Event) int {
	n := 0
	for _, e := range evs {
		if _, ok := e.(InboundDiscrepancyRecorded); ok {
			n++
		}
	}
	return n
}

// countDiffers is the number of quantity discrepancies of a counted carton: its own gtin when not counted at
// the manifest quantity, plus one per other gtin with eaches.
func (m *shipmentModel) countDiffers(c propCarton, rc ReceiptCarton) int {
	if (rc.Status != StatusReceived && rc.Status != StatusDamaged) || len(rc.Items) == 0 {
		return 0
	}
	got := map[string]int{}
	for _, it := range rc.Items {
		got[it.GTIN] += it.QtyEaches
	}
	n := 0
	for g, q := range got {
		if g != c.gtin && q > 0 {
			n++
		}
	}
	if got[c.gtin] != c.qty {
		n++
	}
	return n
}

func (m *shipmentModel) answeredSSCCs() []string {
	var out []string
	for _, c := range m.cartons {
		if c.receipt != "" {
			out = append(out, c.sscc)
		}
	}
	return out
}

func (m *shipmentModel) answered() int {
	n := 0
	for _, c := range m.cartons {
		if c.receipt != "" {
			n++
		}
	}
	return n
}

// checkEvents: a closing receipt ends with InboundShipmentReceived whose eaches are exactly
// those of the cartons answered RECEIVED (counted when counted, else the manifest).
func (m *shipmentModel) checkEvents(t *rapid.T, evs []shared.Event) {
	closed := m.state == Closed || m.state == ClosedWithDiscrepancy
	var rec InboundShipmentReceived
	isReceived := false
	if len(evs) > 0 {
		rec, isReceived = evs[len(evs)-1].(InboundShipmentReceived)
	}
	if isReceived != closed {
		t.Fatalf("state %s but events %v", m.state, evs)
	}
	if !closed {
		return
	}
	got := 0
	for i, l := range rec.Received {
		got += l.QtyEaches
		if l.QtyEaches <= 0 || (i > 0 && rec.Received[i-1].GTIN >= l.GTIN) {
			t.Fatalf("received lines must be positive and sorted by gtin: %+v", rec.Received)
		}
	}
	if want := m.receivedEaches(); got != want || rec.Status != m.state || len(rec.Cartons) != len(m.cartons)+len(m.unexpected) {
		t.Fatalf("received event %+v: eaches %d, want %d; status %s want %s", rec, got, want, rec.Status, m.state)
	}
}

// receivedEaches is what the closing event must carry: the counted (else manifest) eaches of the RECEIVED cartons.
func (m *shipmentModel) receivedEaches() int {
	want := 0
	for _, c := range m.cartons {
		switch {
		case c.receipt != StatusReceived:
		case len(c.counted) == 0:
			want += c.qty
		default:
			for _, it := range c.counted {
				want += it.QtyEaches
			}
		}
	}
	return want
}

// drawGrace is a grace period, often exactly the time elapsed since from (the boundary of "strictly after"). Half
// the time the clock moves first, so the window has something to measure.
func (m *shipmentModel) drawGrace(t *rapid.T, from time.Time) time.Duration {
	if rapid.Bool().Draw(t, "clock moves") {
		m.tick(t)
	}
	elapsed := int64(m.now.Sub(from))
	return time.Duration(rapid.OneOf(rapid.Int64Range(-int64(time.Hour), int64(150*time.Hour)),
		rapid.SampledFrom([]int64{elapsed - 1, elapsed, elapsed + 1})).Draw(t, "grace"))
}

// windowRefusal is the documented answer of the overdue and stall checks, in order: the state, the flag already
// raised, a grace that is not positive, then the clock (not started, or not strictly past the grace).
func windowRefusal(stateOK, flagged bool, grace time.Duration, from, now time.Time, notYet error) error {
	switch {
	case !stateOK, flagged:
		return shared.ErrIllegalTransition
	case grace <= 0:
		return shared.ErrValidation
	case from.IsZero(), !now.After(from.Add(grace)):
		return notYet
	}
	return nil
}

func (m *shipmentModel) markOverdue(t *rapid.T) {
	grace := m.drawGrace(t, m.shippedAt)
	want := windowRefusal(m.state == Shipped, !m.overdueAt.IsZero(), grace, m.shippedAt, m.now, ErrArrivalNotOverdue)
	evs, err := m.s.MarkArrivalOverdue(grace, m.now)
	if want != nil {
		m.cov.hit("overdue-refused-" + refusalName(want))
		m.expectRefusal(t, "MarkArrivalOverdue", evs, err, want)
		return
	}
	m.cov.hit("overdue")
	if err != nil {
		t.Fatalf("MarkArrivalOverdue(%s) shipped %s now %s: %v, want success", grace, m.shippedAt, m.now, err)
	}
	ev, ok := evs[0].(InboundShipmentArrivalOverdue)
	if !ok || len(evs) != 1 || ev.Phase != PhaseInTransit || !ev.ExpectedBy.Equal(m.shippedAt.Add(grace)) || ev.Outstanding.OpenCartons != len(m.cartons) {
		t.Fatalf("overdue event %+v", evs)
	}
	m.overdueAt, m.version = m.now, m.version+1
	m.headers(t, "MarkArrivalOverdue", evs, m.now)
}

func (m *shipmentModel) markStalled(t *rapid.T) {
	grace := m.drawGrace(t, m.lastAt)
	want := windowRefusal(m.state == Receiving, !m.stalledAt.IsZero(), grace, m.lastAt, m.now, ErrReceiptNotStalled)
	evs, err := m.s.MarkReceiptStalled(grace, m.now)
	if want != nil {
		m.cov.hit("stall-refused-" + refusalName(want))
		m.expectRefusal(t, "MarkReceiptStalled", evs, err, want)
		return
	}
	m.cov.hit("stall")
	if err != nil {
		t.Fatalf("MarkReceiptStalled(%s) last %s now %s: %v, want success", grace, m.lastAt, m.now, err)
	}
	ev, ok := evs[0].(InboundShipmentArrivalOverdue)
	if !ok || len(evs) != 1 || ev.Phase != PhaseReceiving || !ev.LastReceiptAt.Equal(m.lastAt) || ev.Outstanding.OpenCartons != len(m.cartons)-m.answered() {
		t.Fatalf("stall event %+v", evs)
	}
	m.stalledAt, m.version = m.now, m.version+1
	m.headers(t, "MarkReceiptStalled", evs, m.now)
}

// check holds after every step: the aggregate equals the model, every reachable state
// restores from its own snapshot unchanged, and a closed shipment is discrepant exactly when a
// difference was raised.
func (m *shipmentModel) check(t *rapid.T) {
	snap := m.s.Snapshot()
	m.checkSnapshot(t, snap)
	back, err := Restore(snap)
	if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
		t.Fatalf("Restore(Snapshot()) in %s: err=%v, equal=%v", m.state, err, err == nil && reflect.DeepEqual(back.Snapshot(), snap))
	}
	m.checkCorruptSnapshotsRefused(t, snap)
	if closed := m.state == Closed || m.state == ClosedWithDiscrepancy; closed && (m.state == ClosedWithDiscrepancy) != (m.events > 0) {
		t.Fatalf("closed as %s with %d discrepancy events", m.state, m.events)
	}
}

func (m *shipmentModel) checkSnapshot(t *rapid.T, snap Snapshot) {
	if snap.State != m.state || snap.Version != m.version || len(snap.Cartons) != len(m.cartons) || len(snap.Unexpected) != len(m.unexpected) {
		t.Fatalf("snapshot state=%s version=%d cartons=%d unexpected=%d, model %s %d %d %d",
			snap.State, snap.Version, len(snap.Cartons), len(snap.Unexpected), m.state, m.version, len(m.cartons), len(m.unexpected))
	}
	for i, c := range snap.Cartons {
		mc := m.cartons[i]
		sameCount := len(c.Counted) == 0 && len(mc.counted) == 0 || slices.Equal(c.Counted, mc.counted)
		if c.SSCC != mc.sscc || c.Receipt != mc.receipt || c.Sealed != (m.state != Draft) || !sameCount {
			t.Fatalf("carton %d = %+v, model %+v (state %s)", i, c, mc, m.state)
		}
	}
	m.checkInstants(t, snap)
}

func (m *shipmentModel) checkInstants(t *rapid.T, snap Snapshot) {
	if !snap.LastReceiptAt.Equal(m.lastAt) || !snap.ReceiptStalledAt.Equal(m.stalledAt) || !snap.ArrivalOverdueAt.Equal(m.overdueAt) || !snap.ReceivedAt.Equal(m.receivedAt) {
		t.Fatalf("instants last=%s stalled=%s overdue=%s received=%s, model %s %s %s %s",
			snap.LastReceiptAt, snap.ReceiptStalledAt, snap.ArrivalOverdueAt, snap.ReceivedAt, m.lastAt, m.stalledAt, m.overdueAt, m.receivedAt)
	}
}

// checkCorruptSnapshotsRefused: a snapshot whose sealed flag contradicts its state, or that lacks the instant its state
// requires, is corrupt and Restore must say so.
func (m *shipmentModel) checkCorruptSnapshotsRefused(t *rapid.T, snap Snapshot) {
	if len(snap.Cartons) > 0 {
		bad := snap
		bad.Cartons = cloneCartons(snap.Cartons)
		bad.Cartons[0].Sealed = !bad.Cartons[0].Sealed
		if _, err := Restore(bad); !errors.Is(err, shared.ErrInvalidSnapshot) {
			t.Fatalf("Restore accepted a %s shipment with a carton sealed=%v: %v", snap.State, bad.Cartons[0].Sealed, err)
		}
	}
	bad := snap
	switch snap.State {
	case Labelled:
		bad.LabelledAt = time.Time{}
	case Shipped, Receiving:
		bad.ShippedAt = time.Time{}
	case Closed, ClosedWithDiscrepancy:
		bad.ReceivedAt = time.Time{}
	default:
		return
	}
	if _, err := Restore(bad); !errors.Is(err, shared.ErrInvalidSnapshot) {
		t.Fatalf("Restore accepted a %s shipment without its state instant: %v", snap.State, err)
	}
}

// TestShipmentLifecycleProp: random AddCarton / Label / Ship / receipt / overdue / stall
// sequences keep the shipment equal to its model: refused actions answer the documented error
// (errors.Is) and change nothing, the version rises by one per accepted change, every event
// carries the new version, the UTC instant and the shipment id, a closed shipment ignores later
// receipts, the closing event carries exactly the received eaches, and every reachable state
// restores from its snapshot.
func TestShipmentLifecycleProp(t *testing.T) { runShipmentModel(t, nil) }

// TestShipmentLifecyclePropCoverage: the generator reaches every state after DRAFT and every
// outcome of every command, refusals included (Hughes: test your generators).
func TestShipmentLifecyclePropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runShipmentModel(t, cov)
	cov.require(t, []string{string(Labelled), string(Shipped), string(Receiving), string(Closed), string(ClosedWithDiscrepancy)},
		"addCarton", "addCarton-refused-"+refusalName(shared.ErrIllegalTransition), "addCarton-refused-"+refusalName(ErrInvalidSscc),
		"addCarton-refused-"+refusalName(ErrSsccNotUnique), "addCarton-refused-"+refusalName(shared.ErrValidation),
		"addCarton-refused-"+refusalName(ErrCartonOverweight), "addCarton-refused-"+refusalName(ErrCartonContentsMismatchPlan),
		"label", "label-refused-"+refusalName(shared.ErrIllegalTransition), "label-refused-"+refusalName(shared.ErrValidation),
		"label-refused-"+refusalName(ErrCartonContentsMismatchPlan),
		"ship", "ship-refused-draft", "ship-refused-illegal",
		"receipt", "receipt-closed-noop", "receipt-illegal", "receipt-invalid",
		"overdue", "overdue-refused-"+refusalName(shared.ErrIllegalTransition), "overdue-refused-"+refusalName(shared.ErrValidation),
		"overdue-refused-"+refusalName(ErrArrivalNotOverdue),
		"stall", "stall-refused-"+refusalName(shared.ErrIllegalTransition), "stall-refused-"+refusalName(shared.ErrValidation),
		"stall-refused-"+refusalName(ErrReceiptNotStalled))
}

func runShipmentModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		s, err := Create(NewShipment{ID: "shp-1", PlanID: "pln-1", SellerID: "seller-1", NodeID: "node-1"}, t0)
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		m := &shipmentModel{s: s, cov: cov, state: Draft, version: 1, now: t0, single: rapid.Bool().Draw(t, "single"), minCartons: rapid.IntRange(1, 4).Draw(t, "minCartons")}
		// An explicit 5-80 step loop over a weighted menu, not t.Repeat: "advance" (the real next legal command) and the
		// receipt / stall checks are listed several times, because most of the interesting state (RECEIVING, the
		// closings, the stall clock) only exists after a label, a ship and a partial receipt.
		actions := map[string]func(*rapid.T){
			"addCarton": m.addCarton, "label": m.label, "ship": m.ship, "advance": m.advance,
			"receipt": m.receipt, "overdue": m.markOverdue, "stalled": m.markStalled, "tick": m.tick,
		}
		menu := []string{"addCarton", "addCarton", "label", "ship", "advance", "advance", "advance", "advance", "advance", "advance",
			"advance", "advance", "receipt", "receipt", "overdue", "overdue", "stalled", "stalled", "stalled", "tick"}
		m.check(t)
		for range rapid.IntRange(5, 80).Draw(t, "steps") {
			name := rapid.SampledFrom(menu).Draw(t, "action")
			actions[name](t)
			m.check(t)
			cov.step(name, string(m.state))
		}
	})
}
