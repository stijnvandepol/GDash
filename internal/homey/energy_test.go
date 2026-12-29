package homey

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// energyHomey answers with the two energy reports; an empty answer is a 404.
func energyHomey(t *testing.T, live, day string) Connection {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := map[string]string{energyLivePath: live, energyDayPath: day}[r.URL.Path]
		if answer == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Path == energyDayPath && r.URL.Query().Get("date") != "2026-04-14" {
			t.Errorf("date = %q", r.URL.Query().Get("date"))
		}
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(srv.Close)
	return Connection{URL: srv.URL, Key: testKey}
}

// The numbers are of two homes whose owners posted them on Homey's forum.
func TestEnergyPutsTheTotalsTogether(t *testing.T) {
	tests := map[string]struct{ live, day, want string }{
		"solar panels": {
			`{"totalConsumed": {"W": 450}, "totalGenerated": {"W": 470}, "totalCumulative": {"W": 430}}`,
			`{"electricity": {"importedPeriod": 2.9, "exportedPeriod": 0, "generatedPeriod": 2.25, "batteryChargedPeriod": 0, "batteryDischargedPeriod": 0, "consumedPeriod": 0}}`,
			`{"gridW":430,"solarW":470,"homeW":900,"today":{"importedKWh":2.9,"exportedKWh":0,"solarKWh":2.25,"homeKWh":5.15}}`,
		},
		"sending power back": {
			`{"totalGenerated": {"W": 1500}, "totalCumulative": {"W": -1100}}`,
			"",
			`{"gridW":-1100,"solarW":1500,"homeW":400}`,
		},
		"a battery, without panels": {
			`{"totalConsumed": {"W": -300}, "totalGenerated": {"W": null}, "totalCumulative": {"W": 120}}`,
			`{"electricity": {"importedPeriod": 8, "exportedPeriod": 0, "generatedPeriod": null, "batteryChargedPeriod": 2.5, "batteryDischargedPeriod": 3}}`,
			`{"gridW":120,"today":{"importedKWh":8,"exportedKWh":0,"homeKWh":8.5}}`,
		},
		"no smart meter": {
			`{"totalConsumed": {"W": 210.5}, "totalGenerated": {"W": null}, "totalCumulative": {"W": null}}`,
			`{"electricity": {"importedPeriod": null}}`,
			`{"devicesW":210.5,"today":{}}`,
		},
		"nothing measured": {`{}`, `{}`, `{"today":{}}`},
	}
	for name, tt := range tests {
		got, err := client().Energy(context.Background(), energyHomey(t, tt.live, tt.day), "2026-04-14")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if raw, _ := json.Marshal(got); string(raw) != tt.want {
			t.Errorf("%s = %s, want %s", name, raw, tt.want)
		}
	}
}

func TestEnergyFailsWithoutThePermission(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	t.Cleanup(srv.Close)
	if _, err := client().Energy(context.Background(), Connection{URL: srv.URL, Key: testKey}, "2026-04-14"); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("error = %v, want ErrUnauthorized", err)
	}
}

func TestSnapshotEnergy(t *testing.T) {
	tests := map[string]string{
		`{"devices": []}`:                   `{}`,
		`{"devices": [], "energy": null}`:   `{}`,
		`{"devices": [], "energy": "none"}`: `{}`,
		`{"devices": [], "energy": {"gridW": 300, "solarW": null, "devicesW": 90, "battery": false}}`: `{"gridW":300,"homeW":300}`,
		`{"devices": [], "energy": {"gridW": 300, "solarW": 200, "battery": true}}`:                   `{"gridW":300,"solarW":200}`,
	}
	for body, want := range tests {
		snapshot, err := ParseSnapshot([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		// The stored snapshot is read again after a restart.
		stored, err := json.Marshal(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		again, err := ParseSnapshot(stored)
		if err != nil {
			t.Fatal(err)
		}
		if raw, _ := json.Marshal(again.EnergyNow()); string(raw) != want {
			t.Errorf("%s = %s, want %s", body, raw, want)
		}
	}
}
