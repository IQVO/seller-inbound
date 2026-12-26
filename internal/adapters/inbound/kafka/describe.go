package kafka

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/errdesc"

	ce "github.com/cloudevents/sdk-go/v2/event"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/claudioed/seller-inbound/internal/adapters/kafka/cloudevents"
	"github.com/claudioed/seller-inbound/internal/analytics/report"
	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// Decode, validation and Postgres error texts quote the message payload (the
// CloudEvents SDK's DataAs error prints ALL of it). Nothing of a payload may
// reach a log line or a span, so those errors are described by class here; the
// message itself is in the dead-letter topic.

// decodeError is a decode failure that names only the kind of problem, the
// field and the offset, so it is safe in logs, spans and x-dlq-error.
type decodeError struct{ reason string }

func (e decodeError) Error() string { return e.reason }

// describeDecode re-decodes e's data into dst to name what is wrong with it.
func describeDecode(e ce.Event, dst any) error {
	var (
		syntax *json.SyntaxError
		typ    *json.UnmarshalTypeError
		at     *time.ParseError
	)
	switch err := json.Unmarshal(e.Data(), dst); {
	case errors.As(err, &syntax):
		return decodeError{"data is not valid JSON at offset " + strconv.FormatInt(syntax.Offset, 10)}
	case errors.As(err, &typ):
		// typ.Value may carry the offending literal ("number 1e9"): keep the kind only.
		kind, _, _ := strings.Cut(typ.Value, " ")
		return decodeError{"data field " + typ.Field + " cannot hold a JSON " + kind}
	case errors.As(err, &at):
		return decodeError{"data holds an invalid timestamp"}
	default:
		return decodeError{"data cannot be decoded"}
	}
}

// invalidPayloadError marks an analytics event that can never be projected. Its
// Error is the full cause; describe (logs, spans, x-dlq-error) reports only
// the class.
type invalidPayloadError struct{ cause error }

func (e invalidPayloadError) Error() string { return e.cause.Error() }
func (e invalidPayloadError) Unwrap() error { return e.cause }

// describe is what a log line or a span may say about err.
func describe(err error) string {
	var (
		decode  decodeError
		invalid invalidPayloadError
		pg      *pgconn.PgError
	)
	switch {
	case errors.As(err, &decode):
		return decode.reason
	case errors.As(err, &pg):
		return "postgres error, SQLSTATE " + pg.Code
	case errors.As(err, &invalid):
		return "the event payload is invalid"
	case errors.Is(err, cloudevents.ErrNotCloudEvent):
		return "not a valid CloudEvents 1.0 event"
	case errors.Is(err, shared.ErrValidation):
		return "the event failed validation"
	case errors.Is(err, shared.ErrIllegalTransition):
		return "the event asks for an illegal transition"
	case errors.Is(err, ports.ErrNotFound):
		return "the event refers to an unknown aggregate"
	case errors.Is(err, report.ErrRejected):
		return "the analytical store rejected the event"
	default:
		return errdesc.Safe(err)
	}
}
