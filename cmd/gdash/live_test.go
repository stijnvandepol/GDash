//go:build live

package main

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stijnvandepol/gdash/internal/airquality"
	"github.com/stijnvandepol/gdash/internal/departures"
	"github.com/stijnvandepol/gdash/internal/energyprice"
	"github.com/stijnvandepol/gdash/internal/holidays"
	"github.com/stijnvandepol/gdash/internal/news"
	"github.com/stijnvandepol/gdash/internal/outbound"
	"github.com/stijnvandepol/gdash/internal/p2000"
	"github.com/stijnvandepol/gdash/internal/rain"
	"github.com/stijnvandepol/gdash/internal/solar"
	"github.com/stijnvandepol/gdash/internal/warnings"
	"github.com/stijnvandepol/gdash/internal/weather"
)

const (
	liveTries      = 3
	liveRetryAfter = 10 * time.Second
	// Some publishers refuse the addresses of data centres, where CI runs.
	// Only when more feeds than this fail is something else wrong.
	liveFailingFeeds = 15
)

// TestLiveSources asks the public sources of the widgets that need no key,
// with the clients and limits the server uses. The other tests read recorded
// answers and cannot tell that a source moved, changed or outgrew a limit.
// It runs with -tags live, once a day in .github/workflows/live-sources.yml.
// The fixed cameras (Overpass) are left out: that query is heavy and the
// server asks it only once in a while.
func TestLiveSources(t *testing.T) {
	dutch, err := time.LoadLocation(dutchTimeZone)
	if err != nil {
		t.Fatal(err)
	}
	client, agent := outbound.NewClient(upstreamTimeout), userAgent()
	oss := weather.Location{Latitude: 51.765, Longitude: 5.518}
	transit := departures.Client{BaseURL: departures.DefaultBaseURL, HTTP: client, UserAgent: agent, Now: time.Now}

	checks := map[string]func(ctx context.Context) error{
		"weather": func(ctx context.Context) error {
			got, err := weather.Client{BaseURL: weather.DefaultBaseURL, HTTP: client}.Current(ctx, oss)
			return orEmpty(err, len(got.Days))
		},
		"air quality": func(ctx context.Context) error {
			got, err := airquality.Client{BaseURL: airquality.DefaultBaseURL, HTTP: client}.Current(ctx, oss)
			return orEmpty(err, len(got.ObservedAt))
		},
		"rain": func(ctx context.Context) error {
			got, err := rain.Client{
				BuienradarURL: rain.DefaultBuienradarURL, OpenMeteoURL: rain.DefaultOpenMeteoURL,
				HTTP: client, UserAgent: agent, Location: dutch, Now: time.Now,
			}.Forecasts(ctx, []rain.Query{{Latitude: oss.Latitude, Longitude: oss.Longitude}})
			if err != nil {
				return err
			}
			for _, forecast := range got {
				if forecast.Source != rain.SourceBuienradar {
					return fmt.Errorf("the forecast came from %s, so Buienradar failed", forecast.Source)
				}
			}
			return orEmpty(nil, len(got))
		},
		"warnings": func(ctx context.Context) error {
			var all []warnings.Query
			for _, region := range warnings.Regions {
				all = append(all, warnings.Query{Region: region})
			}
			got, err := warnings.Client{BaseURL: warnings.DefaultBaseURL, HTTP: client, UserAgent: agent, Now: time.Now}.ForRegions(ctx, all)
			return orEmpty(err, len(got))
		},
		"energy price": func(ctx context.Context) error {
			got, err := energyprice.Client{BaseURL: energyprice.DefaultBaseURL, HTTP: client, Location: dutch, Now: time.Now}.Prices(ctx)
			return orEmpty(err, len(got.Days))
		},
		"school holidays": func(ctx context.Context) error {
			got, err := holidays.Client{SchoolURL: holidays.DefaultSchoolURL, HTTP: client, UserAgent: agent, Location: dutch, Now: time.Now}.Report(ctx, true)
			return orEmpty(err, len(got.South))
		},
		"stops": func(ctx context.Context) error {
			got, err := transit.Stops(ctx)
			return orEmpty(err, len(got))
		},
		"departures": func(ctx context.Context) error {
			// Busy stops of three companies: one of them always has a departure by day.
			got, err := transit.Boards(ctx, []string{"utrbus", "HbCS", "OssCS"})
			boards := 0
			for _, board := range got {
				boards += len(board)
			}
			return orEmpty(err, boards)
		},
		"p2000": func(ctx context.Context) error {
			c := p2000.Client{BaseURL: p2000.DefaultBaseURL, HTTP: client, UserAgent: agent}
			got, err := c.Alerts(ctx, []p2000.Feed{{Region: "brabant-noord", Discipline: "ambulance"}})
			return orEmpty(err, len(got))
		},
		"solar": func(ctx context.Context) error {
			got, err := solar.Client{
				OpenMeteo:     solar.OpenMeteo{BaseURL: solar.DefaultOpenMeteoURL, HTTP: client},
				ForecastSolar: solar.ForecastSolar{BaseURL: solar.DefaultForecastSolarURL, HTTP: client},
			}.Forecast(ctx, solar.Setup{
				Location: oss, Arrays: []solar.Array{{Tilt: 35, PeakKW: 4}}, PerformanceRatio: 0.8, Source: solar.SourceOpenMeteo,
			})
			return orEmpty(err, len(got.Days))
		},
	}
	for name, check := range checks {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if err := tryLive(t.Context(), check); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestLiveNewsCatalogue(t *testing.T) {
	c := news.Client{HTTP: outbound.NewClient(upstreamTimeout)}
	failing := make(chan string, len(news.Catalogue()))
	t.Run("feeds", func(t *testing.T) {
		for _, entry := range news.Catalogue() {
			t.Run(entry.ID, func(t *testing.T) {
				t.Parallel()
				err := tryLive(t.Context(), func(ctx context.Context) error {
					got, err := c.Fetch(ctx, entry.URL, 1)
					return orEmpty(err, len(got.Items))
				})
				if err != nil {
					t.Log(err)
					failing <- entry.ID
				}
			})
		}
	})
	close(failing)
	var ids []string
	for id := range failing {
		ids = append(ids, id)
	}
	t.Logf("%d feeds of the news catalogue failed: %v", len(ids), ids)
	if len(ids) > liveFailingFeeds {
		t.Errorf("more than %d feeds of the news catalogue failed", liveFailingFeeds)
	}
}

// tryLive runs check a few times, so a hiccup of the network is no alarm.
func tryLive(ctx context.Context, check func(ctx context.Context) error) error {
	var err error
	for try := range liveTries {
		if try > 0 {
			time.Sleep(liveRetryAfter)
		}
		attempt, cancel := context.WithTimeout(ctx, warningsTimeout)
		err = check(attempt)
		cancel()
		if err == nil {
			return nil
		}
	}
	return err
}

// orEmpty turns an answer without anything in it into an error.
func orEmpty(err error, n int) error {
	if err == nil && n == 0 {
		return errors.New("the answer holds nothing")
	}
	return err
}
