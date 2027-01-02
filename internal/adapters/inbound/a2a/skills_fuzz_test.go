package a2a

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"

	"github.com/claudioed/seller-inbound/internal/adapters/outbound/memory"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
)

// fuzzSkillDeps is the read-only Reads over the memory doubles (an empty world: every id is unknown).
func fuzzSkillDeps() Deps {
	store := memory.NewStore()
	svc := usecases.New(usecases.Deps{
		UoW: store.UnitOfWork(), Sellers: store.Sellers(), Plans: store.Plans(), Shipments: store.Shipments(),
		Nodes: store.Nodes(), Scorecard: store.Scorecard(), Capacity: store.Capacity(), Packaging: store.Packaging(), Items: store.CatalogItems(),
		Outbox: store.Outbox(), Inbox: store.Inbox(), Clock: memory.NewClock(now), IDs: &memory.SequentialIDs{}, SSCC: &memory.SsccIssuer{},
	}, usecases.Config{})
	return Deps{Reads: svc}
}

// checkSkillAnswer: the reply is always one message of a data part (the envelope) and a text part, and
// the envelope carries exactly one of data or a problem; with a Reads that never fails the problem is a
// request or domain answer (400, 404, 422), never a 500.
func checkSkillAnswer(t *testing.T, ev a2a.Event, input []byte) {
	t.Helper()
	msg, ok := ev.(*a2a.Message)
	if !ok || len(msg.Parts) != 2 {
		t.Fatalf("reply = %T, want a message with a data part and a text part (input %q)", ev, input)
	}
	data, ok := msg.Parts[0].Content.(a2a.Data)
	if !ok {
		t.Fatalf("first reply part is %T, want data (input %q)", msg.Parts[0].Content, input)
	}
	raw, err := json.Marshal(data.Value)
	if err != nil {
		t.Fatalf("reply data does not marshal: %v", err)
	}
	var wire struct {
		Data    json.RawMessage `json:"data"`
		Problem *problem        `json:"problem"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatalf("reply is not the skill envelope: %v (%s)", err, raw)
	}
	hasData := len(wire.Data) > 0 && string(wire.Data) != "{}" && string(wire.Data) != "null"
	if hasData == (wire.Problem != nil) {
		t.Fatalf("envelope must carry exactly one of data or problem: %s (input %q)", raw, input)
	}
	if wire.Problem != nil {
		switch wire.Problem.Status {
		case 400, 404, 422:
		default:
			t.Fatalf("problem %+v for input %q, want a 400, 404 or 422 answer", wire.Problem, input)
		}
	}
}

func fuzzExecutorContext(part *a2a.Part) *a2asrv.ExecutorContext {
	return &a2asrv.ExecutorContext{Message: a2a.NewMessage(a2a.MessageRoleUser, part)}
}

// FuzzAnswerTextPart: any text in the first part of a skill request is answered with a well-formed
// envelope (a malformed request is a business answer, not a transport failure) and never panics.
func FuzzAnswerTextPart(f *testing.F) {
	for _, s := range []string{
		``, `{}`, `{"skill":"seller_compliance","arguments":{"sellerId":"seller-1","window":"7d"}}`,
		`{"skill":"seller_compliance","arguments":{"sellerId":"seller-1","window":"1y"}}`,
		`{"skill":"inbound_status","arguments":{"planId":"pln-1"}}`, `{"skill":"inbound_status","arguments":{"shipmentId":"shp-1"}}`,
		`{"skill":"inbound_status","arguments":{"planId":"p","shipmentId":"s"}}`, `{"skill":"nope"}`, `{"skill":"inbound_status","arguments":null}`,
		`{"skill":"x"}}`, `[]`, `null`, `"text"`,
	} {
		f.Add([]byte(s))
	}
	deps := fuzzSkillDeps()
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.Cleanup(func() { slog.SetDefault(prev) })
	f.Fuzz(func(t *testing.T, raw []byte) {
		ev := answer(context.Background(), deps, fuzzExecutorContext(a2a.NewTextPart(string(raw))))
		checkSkillAnswer(t, ev, raw)
	})
}

// FuzzAnswerSkillArguments: any skill name and any arguments bytes inside a well-formed request.
func FuzzAnswerSkillArguments(f *testing.F) {
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.Cleanup(func() { slog.SetDefault(prev) })
	f.Add(true, `{"sellerId":"seller-1","window":"30d"}`)
	f.Add(false, `{"planId":"pln-1"}`)
	f.Add(false, `{"shipmentId":"shp-1"}`)
	f.Add(true, `{"sellerid":"s","windows":"7d"}`)
	f.Add(false, `{"planId":" ","shipmentId":""}`)
	deps := fuzzSkillDeps()
	f.Fuzz(func(t *testing.T, compliance bool, args string) {
		skill := skillInboundStatus
		if compliance {
			skill = skillSellerCompliance
		}
		part := a2a.NewTextPart(`{"skill":"` + skill + `","arguments":` + argsOrNull(args) + `}`)
		checkSkillAnswer(t, answer(context.Background(), deps, fuzzExecutorContext(part)), []byte(args))
	})
}

// argsOrNull keeps the request one JSON document: arguments that are not valid JSON are sent as a string.
func argsOrNull(args string) string {
	if json.Valid([]byte(args)) {
		return args
	}
	b, _ := json.Marshal(args)
	return string(b)
}
