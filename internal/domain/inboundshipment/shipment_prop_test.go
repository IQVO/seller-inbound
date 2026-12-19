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

// accepted is the documented rule set of AddCarton for an INDIVIDUAL plan: DRAFT, a fresh valid sscc, positive
// quantity within the plan line, weight and edge in range and under the node limit.
func (m *shipmentModel) accepted(t *rapid.T, d cartonDraw) bool {
	planned, onPlan := propPlan[propItems[d.item]]
	return m.state == Draft && d.serial != 0 && m.find(propSSCC(t, d.serial)) < 0 && d.qty >= 1 && d.weight >= 1 && d.edge >= 1 &&
		(d.maxW == 0 || d.weight <= d.maxW) && onPlan && m.have()[propItems[d.item]]+d.qty <= planned
}

func (m *shipmentModel) addCarton(t *rapid.T) {
	d := cartonDraw{
		serial: rapid.IntRange(0, 8).Draw(t, "serial"), item: rapid.IntRange(0, 3).Draw(t, "item"), qty: rapid.IntRange(0, 45).Draw(t, "qty"),
		weight: rapid.OneOf(rapid.IntRange(0, propMaxWeight+500), rapid.SampledFrom([]int{propMaxWeight - 1, propMaxWeight, propMaxWeight + 1})).Draw(t, "weight"), edge: rapid.IntRange(0, 400).Draw(t, "edge"),
		maxW: rapid.SampledFrom([]int{0, propMaxWeight}).Draw(t, "limit"),
	}
	sscc := propSSCC(t, d.serial)
	want := m.accepted(t, d)
	rules := CartonRules{PlanRules: PlanRules{Packing: inboundplan.Individual, PlanQty: propPlan, SingleShipment: m.single},
		Limits: Limits{MaxCartonWeightG: d.maxW}, CaseUnits: func(string, string) (int, bool) { return 0, false }}
	got, err := m.s.AddCarton(NewCarton{SSCC: sscc, GrossWeightG: d.weight, Dims: Dims{L: d.edge, W: 100, H: 100},
		Contents: []Content{{CatalogItemID: propItems[d.item], GTIN: propGTIN(t, d.item), QtyEaches: d.qty}}}, rules)
	if (err == nil) != want {
		t.Fatalf("AddCarton(%+v) in %s: err=%v, want success=%v", d, m.state, err, want)
	}
	if err != nil {
		m.refused(t, "AddCarton", nil, err)
		if m.state != Draft && !errors.Is(err, shared.ErrIllegalTransition) {
			t.Fatalf("AddCarton on %s: %v, want ErrIllegalTransition", m.state, err)
		}
		return
	}
	if got.SSCC != sscc || got.Kind != Mixed || got.Sealed || got.TotalEaches() != d.qty {
		t.Fatalf("carton returned %+v", got)
	}
	m.cartons = append(m.cartons, propCarton{sscc: sscc, gtin: propGTIN(t, d.item), item: d.item, qty: d.qty})
	m.version++
}

func (m *shipmentModel) label(t *rapid.T) {
	want := m.state == Draft && len(m.cartons) > 0
	if want && m.single {
		for item, planned := range propPlan {
			want = want && m.have()[item] == planned
		}
	}
	rules := PlanRules{Packing: inboundplan.Individual, PlanQty: propPlan, SingleShipment: m.single}
	evs, err := m.s.Label(rules, m.now)
	if (err == nil) != want {
		t.Fatalf("Label in %s (%d cartons, single=%v): err=%v, want success=%v", m.state, len(m.cartons), m.single, err, want)
	}
	if err != nil {
		m.refused(t, "Label", evs, err)
		return
	}
	if _, ok := evs[0].(InboundShipmentLabelled); !ok || len(evs) != 1 {
		t.Fatalf("Label events %v", evs)
	}
	m.state, m.version = Labelled, m.version+1
}

// advance labels a DRAFT shipment that has minCartons cartons (a run draws it: several cartons are what make RECEIVING reachable) and ships a LABELLED one; both steps are checked as usual.
func (m *shipmentModel) advance(t *rapid.T) {
	if m.state == Draft && len(m.cartons) >= m.minCartons {
		m.label(t)
	}
	if m.state == Labelled {
		m.ship(t)
	}
}

func (m *shipmentModel) ship(t *rapid.T) {
	evs, err := m.s.Ship(m.now)
	if (err == nil) != (m.state == Labelled) {
		t.Fatalf("Ship in %s: err=%v", m.state, err)
	}
	if err != nil {
		m.refused(t, "Ship", evs, err)
		if m.state == Draft && !errors.Is(err, ErrShipmentNotLabelled) {
			t.Fatalf("Ship on DRAFT: %v, want ErrShipmentNotLabelled", err)
		}
		return
	}
	m.state, m.version, m.shippedAt = Shipped, m.version+1, m.now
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

func (m *shipmentModel) receipt(t *rapid.T) {
	in := m.drawReceipt(t)
	closed := m.state == Closed || m.state == ClosedWithDiscrepancy
	evs, err := m.s.RecordReceipt(in.r, m.now)
	switch {
	case closed:
		if err != nil || len(evs) != 0 || m.s.Version() != m.version {
			t.Fatalf("receipt on a closed shipment must be a silent no-op: err=%v events=%v version=%d", err, evs, m.s.Version())
		}
		return
	case m.state != Shipped && m.state != Receiving:
		if !errors.Is(err, shared.ErrIllegalTransition) {
			t.Fatalf("receipt in %s: %v, want ErrIllegalTransition", m.state, err)
		}
		m.refused(t, "receipt", evs, err)
		return
	case !in.valid:
		if !errors.Is(err, shared.ErrValidation) {
			t.Fatalf("invalid receipt: %v, want ErrValidation", err)
		}
		m.refused(t, "receipt", evs, err)
		return
	}
	if err != nil {
		t.Fatalf("valid receipt refused: %v", err)
	}
	m.applyReceipt(t, in.r, evs)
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

// drawGrace is a grace period, often exactly the time elapsed since from (the boundary of "strictly after").
func (m *shipmentModel) drawGrace(t *rapid.T, from time.Time) time.Duration {
	elapsed := int64(m.now.Sub(from))
	return time.Duration(rapid.OneOf(rapid.Int64Range(-int64(time.Hour), int64(150*time.Hour)),
		rapid.SampledFrom([]int64{elapsed - 1, elapsed, elapsed + 1})).Draw(t, "grace"))
}

func (m *shipmentModel) markOverdue(t *rapid.T) {
	grace := m.drawGrace(t, m.shippedAt)
	want := m.state == Shipped && m.overdueAt.IsZero() && grace > 0 && m.now.After(m.shippedAt.Add(grace))
	evs, err := m.s.MarkArrivalOverdue(grace, m.now)
	if (err == nil) != want {
		t.Fatalf("MarkArrivalOverdue(%s) in %s shipped %s now %s overdue=%v: err=%v, want success=%v", grace, m.state, m.shippedAt, m.now, m.overdueAt, err, want)
	}
	if err != nil {
		m.refused(t, "MarkArrivalOverdue", evs, err)
		return
	}
	ev, ok := evs[0].(InboundShipmentArrivalOverdue)
	if !ok || len(evs) != 1 || ev.Phase != PhaseInTransit || !ev.ExpectedBy.Equal(m.shippedAt.Add(grace)) || ev.Outstanding.OpenCartons != len(m.cartons) {
		t.Fatalf("overdue event %+v", evs)
	}
	m.overdueAt, m.version = m.now, m.version+1
}

func (m *shipmentModel) markStalled(t *rapid.T) {
	grace := m.drawGrace(t, m.lastAt)
	want := m.state == Receiving && m.stalledAt.IsZero() && grace > 0 && !m.lastAt.IsZero() && m.now.After(m.lastAt.Add(grace))
	evs, err := m.s.MarkReceiptStalled(grace, m.now)
	if (err == nil) != want {
		t.Fatalf("MarkReceiptStalled(%s) in %s last %s now %s stalled=%v: err=%v, want success=%v", grace, m.state, m.lastAt, m.now, m.stalledAt, err, want)
	}
	if err != nil {
		m.refused(t, "MarkReceiptStalled", evs, err)
		return
	}
	ev, ok := evs[0].(InboundShipmentArrivalOverdue)
	if !ok || len(evs) != 1 || ev.Phase != PhaseReceiving || !ev.LastReceiptAt.Equal(m.lastAt) || ev.Outstanding.OpenCartons != len(m.cartons)-m.answered() {
		t.Fatalf("stall event %+v", evs)
	}
	m.stalledAt, m.version = m.now, m.version+1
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
// sequences keep the shipment equal to its model: refused actions change nothing, the version
// rises by one per accepted change, a closed shipment ignores later receipts, the closing event
// carries exactly the received eaches, and every reachable state restores from its snapshot.
func TestShipmentLifecycleProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s, err := Create(NewShipment{ID: "shp-1", PlanID: "pln-1", SellerID: "seller-1", NodeID: "node-1"}, t0)
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		m := &shipmentModel{s: s, state: Draft, version: 1, now: t0, single: rapid.Bool().Draw(t, "single"), minCartons: rapid.IntRange(1, 4).Draw(t, "minCartons")}
		// receipts and the stall check are listed several times and "advance" labels then ships when it can: most of the interesting
		// state (RECEIVING, the closings, the stall clock) only exists once the shipment shipped.
		t.Repeat(map[string]func(*rapid.T){
			"addCarton": m.addCarton, "label": m.label, "ship": m.ship, "advance": m.advance,
			"receipt": m.receipt, "receipt again": m.receipt, "receipt more": m.receipt,
			"overdue": m.markOverdue, "stalled": m.markStalled, "stalled again": m.markStalled, "stalled more": m.markStalled,
			"tick": m.tick, "": m.check,
		})
	})
}
