package oracle

import (
	"errors"
	"strings"
	"testing"
)

// AC-OSC-04 (unit) — configuration sentinels refuse before any connection.
func TestOracle_ConfigSentinels(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
		want string
	}{
		{"no schemas", Config{Host: "h", Port: 1521, Service: "FREEPDB1", User: "u", Password: "p"}, "schemas"},
		{"no host", Config{Port: 1521, Service: "s", User: "u", Password: "p", Schemas: []string{"A"}}, "host"},
		{"no service", Config{Host: "h", Port: 1521, User: "u", Password: "p", Schemas: []string{"A"}}, "service"},
		{"no user", Config{Host: "h", Port: 1521, Service: "s", Password: "p", Schemas: []string{"A"}}, "user"},
	}
	for _, tc := range cases {
		_, _, err := Collect(tc.cfg)
		if !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("%s: err = %v, want ErrInvalidConfig", tc.name, err)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: error must name the field %q: %v", tc.name, tc.want, err)
		}
	}
}

// B2 — dictionary-canonical type rendering (the column-fidelity core, unit).
func TestOracle_RenderColumnType(t *testing.T) {
	i := func(n int) *int { return &n }
	cases := []struct {
		name string
		row  columnRow
		want string
	}{
		{"number precision+scale", columnRow{DataType: "NUMBER", Precision: i(10), Scale: i(0)}, "NUMBER(10,0)"},
		{"number decimal", columnRow{DataType: "NUMBER", Precision: i(5), Scale: i(2)}, "NUMBER(5,2)"},
		{"number bare", columnRow{DataType: "NUMBER"}, "NUMBER"},
		{"varchar2 char semantics", columnRow{DataType: "VARCHAR2", CharUsed: "C", CharLength: 120}, "VARCHAR2(120 CHAR)"},
		{"varchar2 byte semantics", columnRow{DataType: "VARCHAR2", CharUsed: "B", CharLength: 16}, "VARCHAR2(16 BYTE)"},
		{"timestamp with tz passthrough", columnRow{DataType: "TIMESTAMP(6) WITH TIME ZONE"}, "TIMESTAMP(6) WITH TIME ZONE"},
		{"float binary precision", columnRow{DataType: "FLOAT", Precision: i(126)}, "FLOAT(126)"},
		{"raw length", columnRow{DataType: "RAW", DataLength: 32}, "RAW(32)"},
		{"clob", columnRow{DataType: "CLOB"}, "CLOB"},
		{"char byte", columnRow{DataType: "CHAR", CharUsed: "B", CharLength: 8}, "CHAR(8 BYTE)"},
	}
	for _, tc := range cases {
		if got := renderColumnType(tc.row); got != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
