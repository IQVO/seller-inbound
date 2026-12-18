//go:build integration

package postgres

// EncodeCartons exposes the cartons column encoding to the integration tests
// that write rows the way the previous image does.
var EncodeCartons = encodeCartons
