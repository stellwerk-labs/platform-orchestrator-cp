package model

import "testing"

func TestResolveMaintenance(t *testing.T) {
	for _, test := range []struct {
		name    string
		enabled bool
		level   string
		want    string
		invalid bool
	}{
		{"legacy running", false, "", MaintenanceOff, false},
		{"legacy paused", true, "", MaintenancePause, false},
		{"drain", true, MaintenanceDrain, MaintenanceDrain, false},
		{"pause", true, MaintenancePause, MaintenancePause, false},
		{"off", false, MaintenanceOff, MaintenanceOff, false},
		{"future enabled level pauses", true, "future", MaintenancePause, false},
		{"unknown disabled level", false, "future", "", true},
		{"contradictory drain", false, MaintenanceDrain, "", true},
		{"contradictory off", true, MaintenanceOff, "", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := ResolveMaintenance(test.enabled, test.level)
			if (err != nil) != test.invalid || got != test.want {
				t.Fatalf("ResolveMaintenance(%v, %q) = %q, %v; want %q, invalid=%v", test.enabled, test.level, got, err, test.want, test.invalid)
			}
		})
	}
}
