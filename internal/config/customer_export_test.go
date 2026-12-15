package config

import (
	"strings"
	"testing"
)

// TC-CCF-13. Validation must happen before the installer provisions storage.
func TestCustomerExportMaxFiles(t *testing.T) {
	t.Setenv("SIGNALS_EXPORT_MAX_FILES", "")
	for _, tc := range []struct {
		field, override string
		want            int
	}{
		{"", "", 0}, {"export_max_files: 0", "", 0}, {"export_max_files: 168", "", 168},
		{"export_max_files: 168", "3", 3}, {"export_max_files: 168", "0", 0},
	} {
		data := tc.field + "\n" + kentFacade
		t.Setenv("SIGNALS_EXPORT_MAX_FILES", tc.override)
		if _, err := CustomerInstallPlan([]byte(data)); err != nil {
			t.Errorf("plan %q: %v", tc.field, err)
		}
		cfg, err := Load(writeFacade(t, data))
		if err != nil || cfg.Signals.ExportMaxFiles != tc.want {
			t.Errorf("%q with override %q: got %d err=%v want %d", tc.field, tc.override, cfg.Signals.ExportMaxFiles, err, tc.want)
		}
	}
	t.Setenv("SIGNALS_EXPORT_MAX_FILES", "")
	for _, invalid := range []string{"-1", "1.5", "2.0", "null", "true", "[]", "'3'", "9999999999999999999999"} {
		data := "export_max_files: " + invalid + "\n" + kentFacade
		_, planErr := CustomerInstallPlan([]byte(data))
		_, loadErr := Load(writeFacade(t, data))
		for _, err := range []error{planErr, loadErr} {
			if err == nil || !strings.Contains(err.Error(), "export_max_files") {
				t.Errorf("invalid count %q: %v", invalid, err)
			}
		}
	}
	t.Setenv("SIGNALS_EXPORT_MAX_FILES", "-1")
	if _, err := Load(writeFacade(t, kentFacade)); err == nil {
		t.Error("negative environment override must fail")
	}
}
