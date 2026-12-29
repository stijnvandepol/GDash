package homey

import (
	"context"
	"errors"
	"net/url"
)

const (
	energyLivePath = "/api/manager/energy/live"
	energyDayPath  = "/api/manager/energy/report/day"
)

// Energy is the electricity of the home as Homey's Energy tab knows it. A
// value that Homey does not have, such as the solar power of a home without
// panels, is left out.
type Energy struct {
	// GridW is the power from the grid now by the smart meter, negative
	// while the home sends power back.
	GridW  *float64 `json:"gridW,omitempty"`
	SolarW *float64 `json:"solarW,omitempty"`
	// HomeW is what the home uses now: the grid and the panels together.
	// It is left out without a smart meter, and with a home battery, whose
	// power Homey's totals do not tell apart.
	HomeW *float64 `json:"homeW,omitempty"`
	// DevicesW is the power of the devices Homey measures. It is given
	// only without a smart meter, as it is then the best there is.
	DevicesW *float64 `json:"devicesW,omitempty"`
	// Today is nil when Homey keeps no daily report, as before 2023.
	Today *EnergyDay `json:"today,omitempty"`
}

// EnergyDay is the energy of a day so far, in kWh.
type EnergyDay struct {
	ImportedKWh *float64 `json:"importedKWh,omitempty"`
	ExportedKWh *float64 `json:"exportedKWh,omitempty"`
	SolarKWh    *float64 `json:"solarKWh,omitempty"`
	HomeKWh     *float64 `json:"homeKWh,omitempty"`
}

// The parts of Homey's answers that GDash reads. Athom documents the paths
// but not the answers; the names are those that owners of a Homey Pro
// posted and that other dashboards read.
type (
	apiWatts struct {
		W number `json:"W"`
	}
	apiEnergyLive struct {
		// Cumulative is the smart meter, Consumed the sum of the devices.
		Cumulative apiWatts `json:"totalCumulative"`
		Generated  apiWatts `json:"totalGenerated"`
		Consumed   apiWatts `json:"totalConsumed"`
	}
	apiEnergyDay struct {
		Electricity struct {
			Imported          number `json:"importedPeriod"`
			Exported          number `json:"exportedPeriod"`
			Generated         number `json:"generatedPeriod"`
			BatteryCharged    number `json:"batteryChargedPeriod"`
			BatteryDischarged number `json:"batteryDischargedPeriod"`
		} `json:"electricity"`
	}
)

// Energy returns the power now and the energy of the day named by date, a
// local date such as "2026-12-29". A Homey without a daily report gives the
// power alone.
func (c *Client) Energy(ctx context.Context, conn Connection, date string) (Energy, error) {
	var live apiEnergyLive
	if err := c.get(ctx, conn, energyLivePath, &live); err != nil {
		return Energy{}, err
	}
	var day *apiEnergyDay
	var report apiEnergyDay
	switch err := c.get(ctx, conn, energyDayPath+"?date="+url.QueryEscape(date), &report); {
	case err == nil:
		day = &report
	case !errors.Is(err, ErrNotHomey):
		return Energy{}, err
	}
	battery := day != nil && (day.Electricity.BatteryCharged.value != 0 || day.Electricity.BatteryDischarged.value != 0)
	out := energyNow(live.Cumulative.W.pointer(), live.Generated.W.pointer(), live.Consumed.W.pointer(), battery)
	if day != nil {
		out.Today = day.today()
	}
	return out, nil
}

// energyNow puts Homey's three totals together.
func energyNow(grid, solar, devices *float64, battery bool) Energy {
	out := Energy{GridW: grid, SolarW: solar}
	switch {
	case grid == nil:
		out.DevicesW = devices
	case !battery:
		home := *grid
		if solar != nil {
			home += *solar
		}
		// The meter and the panels are not read at the same moment.
		home = max(home, 0)
		out.HomeW = &home
	}
	return out
}

func (d apiEnergyDay) today() *EnergyDay {
	e := d.Electricity
	out := EnergyDay{ImportedKWh: e.Imported.pointer(), ExportedKWh: e.Exported.pointer(), SolarKWh: e.Generated.pointer()}
	if e.Imported.set {
		home := max(e.Imported.value-e.Exported.value+e.Generated.value+e.BatteryDischarged.value-e.BatteryCharged.value, 0)
		out.HomeKWh = &home
	}
	return &out
}
