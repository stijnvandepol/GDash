//go:build live

package warnings

import (
	"encoding/xml"
	"net/http"
	"slices"
	"testing"
	"time"
)

// TestLiveAlertCanBeRead checks every entry of MeteoAlarm's list and reads
// one alert, whatever its region: on a calm day the regions of GDash have
// none, and a list in another shape would then look like no warnings.
func TestLiveAlertCanBeRead(t *testing.T) {
	c := Client{BaseURL: DefaultBaseURL, HTTP: &http.Client{Timeout: 15 * time.Second}, UserAgent: "GDash", Now: time.Now}
	list, err := c.get(t.Context(), listPath, maxListBytes)
	if err != nil {
		t.Fatal(err)
	}
	var f atomFeed
	if err := xml.Unmarshal(list, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Entries) == 0 {
		t.Skip("MeteoAlarm lists no alerts now")
	}
	id := ""
	// An alert has an entry with the code of its area and one with a polygon.
	coded := map[string]bool{}
	for i, e := range f.Entries {
		if _, err := time.Parse(time.RFC3339, e.Expires); err != nil || e.Status == "" || e.MsgType == "" || e.AreaDesc == "" {
			t.Errorf("entry %d = %+v, want a status, type, area and end", i, e)
		}
		found := e.alertIDs()
		if len(found) != 1 {
			t.Fatalf("entry %d links to alerts %v, want one", i, found)
		}
		id = found[0]
		coded[id] = coded[id] || slices.ContainsFunc(e.Geocode, func(g capValue) bool { return g.ValueName == "EMMA_ID" && g.Value != "" })
	}
	for id, ok := range coded {
		if !ok {
			t.Errorf("no entry of alert %s has an EMMA_ID", id)
		}
	}
	body, err := c.get(t.Context(), alertPath+id, maxAlertBytes)
	if err != nil {
		t.Fatal(err)
	}
	var a capAlert
	if err := xml.Unmarshal(body, &a); err != nil {
		t.Fatal(err)
	}
	if a.Identifier == "" || a.Status == "" || a.MsgType == "" || len(a.Info) == 0 {
		t.Fatalf("alert = %+v, want an identifier, status, type and text", a)
	}
	info := a.Info[0]
	if info.Expires == "" || info.Headline == "" || len(info.Parameter) == 0 || len(info.Area) == 0 || len(info.Area[0].Geocode) == 0 {
		t.Errorf("text of the alert = %+v, want an end, a headline, a level and an area with a code", info)
	}
	t.Logf("%d entries; read %s: %s in %s", len(f.Entries), a.Identifier, info.Headline, info.Area[0].AreaDesc)
}
