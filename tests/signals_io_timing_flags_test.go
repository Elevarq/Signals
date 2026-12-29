package tests

import (
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/pgqueries"
)

// io_timing_flags_v1 (IOTF-R001, #825): the I/O-timing instrumentation flags
// are an explicit collector in the io category on every supported major —
// consumers of pg_stat_io_v1 must not fish them out of the generic
// pg_settings dump to know whether a zero timing means "fast" or
// "not measured".
func TestIoTimingFlagsRegisteredAllMajors(t *testing.T) {
	for _, major := range []int{14, 16, 18, 19} {
		out := pgqueries.Filter(pgqueries.FilterParams{
			PGMajorVersion:         major,
			HighSensitivityEnabled: false, // boundary: no sensitivity gate
		})
		q := findQueryByID(out, "io_timing_flags_v1")
		if q == nil {
			t.Errorf("io_timing_flags_v1 missing from PG %d filter result", major)
			continue
		}
		if q.Category != "io" {
			t.Errorf("PG %d: category = %q, want io", major, q.Category)
		}
		for _, mustInclude := range []string{"track_io_timing", "track_wal_io_timing", "pg_settings", "name", "setting", "source", "ORDER BY"} {
			if !strings.Contains(q.SQL, mustInclude) {
				t.Errorf("PG %d: io_timing_flags_v1 SQL missing %q", major, mustInclude)
			}
		}
	}
}
