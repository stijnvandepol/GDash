package warnings

import (
	"cmp"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL is where MeteoAlarm serves its feeds.
const DefaultBaseURL = "https://feeds.meteoalarm.org"

const (
	// listPath is the Atom feed of the alerts for the Netherlands that are
	// valid now: about 30 KB. The JSON feed under alertPath also keeps
	// every expired "no warnings" alert, and grew past 40 MB in two months.
	listPath = "/feeds/meteoalarm-legacy-atom-netherlands"
	// alertPath holds each alert as a CAP document under its UUID.
	alertPath = "/api/v1/warnings/feeds-netherlands/"

	maxListBytes  = 8 << 20
	maxAlertBytes = 2 << 20
	// maxAlerts bounds the requests of one refresh. A storm over every
	// region gives a few alerts per region.
	maxAlerts = 200
)

var validAlertID = regexp.MustCompile(`^[0-9A-Fa-f-]{36}$`)

// errGone means MeteoAlarm no longer has an alert that its list named.
var errGone = errors.New("meteoalarm no longer has the alert")

// Client reads the MeteoAlarm feed.
type Client struct {
	BaseURL string
	// HTTP must have a timeout; the caller owns that choice.
	HTTP *http.Client
	// UserAgent names GDash to MeteoAlarm.
	UserAgent string
	Now       func() time.Time
}

// ForRegions returns the warnings of each query's region, by the query's
// Key. The list is read once for all of them, and then only the alerts for
// those regions. A region without warnings has an empty list.
func (c Client) ForRegions(ctx context.Context, queries []Query) (map[string]Area, error) {
	var wanted []string
	for _, q := range queries {
		if !ValidRegion(q.Region) {
			return nil, fmt.Errorf("warnings query %q has no known region", q.Key())
		}
		wanted = append(wanted, q.Region)
	}
	body, err := c.get(ctx, listPath, maxListBytes)
	if err != nil {
		return nil, err
	}
	now := c.Now()
	ids, err := listed(body, wanted, now)
	if err != nil {
		return nil, err
	}
	if len(ids) > maxAlerts {
		return nil, fmt.Errorf("meteoalarm lists %d alerts, more than %d", len(ids), maxAlerts)
	}
	alerts := make([]capAlert, 0, len(ids))
	for _, id := range ids {
		body, err := c.get(ctx, alertPath+id, maxAlertBytes)
		if errors.Is(err, errGone) {
			// Replaced or withdrawn since the list was made.
			continue
		}
		if err != nil {
			return nil, err
		}
		var a capAlert
		if xml.Unmarshal(body, &a) == nil {
			alerts = append(alerts, a)
		}
	}
	all := byRegion(alerts, now)
	out := make(map[string]Area, len(queries))
	for _, q := range queries {
		// An empty list, not null: the screen tells "no warnings" from a
		// broken answer.
		list := all[q.Region]
		if list == nil {
			list = []Warning{}
		}
		out[q.Key()] = Area{Region: q.Region, Warnings: list}
	}
	return out, nil
}

func (c Client) get(ctx context.Context, path string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return nil, fmt.Errorf("build meteoalarm request: %w", err)
	}
	req.Header.Set("User-Agent", c.UserAgent)
	// MeteoAlarm answers 406 to a request for just the type it serves.
	req.Header.Set("Accept", "*/*")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request meteoalarm: %w", err)
	}
	defer resp.Body.Close()
	if path != listPath && (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone) {
		return nil, errGone
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("meteoalarm answered %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read meteoalarm answer: %w", err)
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("meteoalarm answer is larger than %d bytes", maxBytes)
	}
	return body, nil
}

// atomFeed is the part of the list that GDash reads. An alert has an entry
// per language and area.
type atomFeed struct {
	XMLName xml.Name    `xml:"feed"`
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	AreaDesc string     `xml:"areaDesc"`
	Geocode  []capValue `xml:"geocode"`
	Status   string     `xml:"status"`
	MsgType  string     `xml:"message_type"`
	Expires  string     `xml:"expires"`
	Links    []struct {
		Type string `xml:"type,attr"`
		Href string `xml:"href,attr"`
	} `xml:"link"`
}

// listed returns the UUIDs of the alerts in the list that are for one of
// the wanted regions and have not expired, each once. Only the UUID of a
// link is used, so the feed cannot send GDash to another address.
func listed(body []byte, wanted []string, now time.Time) ([]string, error) {
	var f atomFeed
	if err := xml.Unmarshal(body, &f); err != nil {
		return nil, fmt.Errorf("decode meteoalarm list: %w", err)
	}
	var ids []string
	for _, e := range f.Entries {
		if !counts(e.Status, e.MsgType) || !slices.ContainsFunc(regionsOf(e.AreaDesc, e.Geocode), func(name string) bool { return slices.Contains(wanted, name) }) {
			continue
		}
		if expires, err := time.Parse(time.RFC3339, e.Expires); err == nil && !now.Before(expires) {
			continue
		}
		for _, id := range e.alertIDs() {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	return ids, nil
}

// alertIDs returns the UUIDs of the CAP documents the entry links to.
func (e atomEntry) alertIDs() []string {
	var ids []string
	for _, link := range e.Links {
		id := link.Href[strings.LastIndex(link.Href, "/")+1:]
		if link.Type == "application/cap+xml" && validAlertID.MatchString(id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// counts reports whether an alert is a real one or its update, not a test,
// an exercise or a cancellation.
func counts(status, msgType string) bool {
	return status == "Actual" && (msgType == "Alert" || msgType == "Update")
}

// The part of a CAP alert that GDash reads.
type capAlert struct {
	XMLName    xml.Name  `xml:"alert"`
	Identifier string    `xml:"identifier"`
	Sent       string    `xml:"sent"`
	Status     string    `xml:"status"`
	MsgType    string    `xml:"msgType"`
	References string    `xml:"references"`
	Info       []capInfo `xml:"info"`
}

type capInfo struct {
	Language  string     `xml:"language"`
	Event     string     `xml:"event"`
	Headline  string     `xml:"headline"`
	Effective string     `xml:"effective"`
	Onset     string     `xml:"onset"`
	Expires   string     `xml:"expires"`
	Parameter []capValue `xml:"parameter"`
	Area      []struct {
		AreaDesc string     `xml:"areaDesc"`
		Geocode  []capValue `xml:"geocode"`
	} `xml:"area"`
}

// capValue is a named value: a parameter or a geocode.
type capValue struct {
	ValueName string `xml:"valueName"`
	Value     string `xml:"value"`
}

// byRegion sorts alerts into the warnings per region that have not expired
// at now, soonest first. It keeps real alerts and their updates only, at
// code yellow and up. An alert that cannot be read is left out, so one
// broken alert does not hide the rest.
func byRegion(alerts []capAlert, now time.Time) map[string][]Warning {
	latest := map[string]map[string]sentWarning{}
	for _, a := range alerts {
		if !counts(a.Status, a.MsgType) {
			continue
		}
		w, ok := readAlert(a)
		if !ok || !now.Before(w.Expires) {
			continue
		}
		// An alert without a readable sent time counts as the oldest.
		sent, err := time.Parse(time.RFC3339, a.Sent)
		if err != nil {
			sent = time.Time{}
		}
		for _, name := range alertRegions(a) {
			if latest[name] == nil {
				latest[name] = map[string]sentWarning{}
			}
			// An update that is still in the feed next to the alert it
			// replaced: the newest one counts.
			if prev, seen := latest[name][w.ID]; !seen || sent.After(prev.sent) {
				latest[name][w.ID] = sentWarning{w, sent}
			}
		}
	}
	out := make(map[string][]Warning, len(latest))
	for name, byID := range latest {
		list := make([]Warning, 0, len(byID))
		for _, sw := range byID {
			list = append(list, sw.warning)
		}
		slices.SortFunc(list, func(a, b Warning) int {
			return cmp.Or(a.Onset.Compare(b.Onset), cmp.Compare(levelRank(b.Level), levelRank(a.Level)), cmp.Compare(a.ID, b.ID))
		})
		out[name] = list
	}
	return out
}

type sentWarning struct {
	warning Warning
	sent    time.Time
}

// readAlert turns an alert into a warning. Its languages are infos that
// share the level and times; the first info that has them decides them.
func readAlert(a capAlert) (Warning, bool) {
	w := Warning{ID: stableID(a), Event: map[string]string{}, Headline: map[string]string{}}
	found := false
	for _, info := range a.Info {
		language, _, _ := strings.Cut(strings.ToLower(info.Language), "-")
		if language != "" {
			setText(w.Event, language, info.Event)
			setText(w.Headline, language, info.Headline)
		}
		if found {
			continue
		}
		level, kind, onset, expires, ok := readInfo(info)
		if ok {
			w.Level, w.Kind, w.Onset, w.Expires, found = level, kind, onset, expires, true
		}
	}
	return w, found && w.ID != ""
}

// maxTextRunes keeps one long headline from filling a screen.
const maxTextRunes = 160

func setText(texts map[string]string, language, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if runes := []rune(text); len(runes) > maxTextRunes {
		text = string(runes[:maxTextRunes-1]) + "…"
	}
	texts[language] = text
}

func readInfo(info capInfo) (level, kind string, onset, expires time.Time, ok bool) {
	for _, p := range info.Parameter {
		switch p.ValueName {
		case "awareness_level":
			level = awarenessLevel(p.Value)
		case "awareness_type":
			kind = awarenessType(p.Value)
		}
	}
	start := info.Onset
	if start == "" {
		start = info.Effective
	}
	onset, onsetErr := time.Parse(time.RFC3339, start)
	expires, expiresErr := time.Parse(time.RFC3339, info.Expires)
	ok = level != "" && onsetErr == nil && expiresErr == nil && expires.After(onset)
	return level, kind, onset, expires, ok
}

// awarenessLevel reads "3; orange; Severe". Green and anything unknown
// give "".
func awarenessLevel(value string) string {
	number, _, _ := strings.Cut(value, ";")
	switch strings.TrimSpace(number) {
	case "2":
		return LevelYellow
	case "3":
		return LevelOrange
	case "4":
		return LevelRed
	}
	return ""
}

// awarenessTypes are MeteoAlarm's awareness types by number; 11 is unused.
var awarenessTypes = map[int]string{
	1: "wind", 2: "snow-ice", 3: "thunderstorm", 4: "fog", 5: "high-temperature", 6: "low-temperature",
	7: "coastal-event", 8: "forest-fire", 9: "avalanches", 10: "rain", 12: "flooding", 13: "rain-flood",
}

// awarenessType reads "1; Wind" by its number, so a change of wording does
// not matter.
func awarenessType(value string) string {
	number, _, _ := strings.Cut(value, ";")
	n, err := strconv.Atoi(strings.TrimSpace(number))
	if err != nil {
		return ""
	}
	return awarenessTypes[n]
}

func levelRank(level string) int {
	return slices.Index([]string{LevelYellow, LevelOrange, LevelRed}, level)
}

// stableID is the identifier of the first alert in a chain of updates: an
// update names the alerts it replaces in references, as
// "sender,identifier,sent" separated by spaces. Without references the
// alert is the first itself.
func stableID(a capAlert) string {
	first, firstSent := a.Identifier, time.Time{}
	for _, ref := range strings.Fields(a.References) {
		parts := strings.Split(ref, ",")
		if len(parts) != 3 || parts[1] == "" {
			continue
		}
		sent, err := time.Parse(time.RFC3339, parts[2])
		if err != nil {
			continue
		}
		if firstSent.IsZero() || sent.Before(firstSent) {
			first, firstSent = parts[1], sent
		}
	}
	return first
}

// alertRegions are the regions of GDash that an alert's areas name.
func alertRegions(a capAlert) []string {
	var names []string
	for _, info := range a.Info {
		for _, area := range info.Area {
			names = append(names, regionsOf(area.AreaDesc, area.Geocode)...)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// regionsOf are the regions of GDash that an area names, by MeteoAlarm's
// EMMA_ID code or else by the area's name.
func regionsOf(areaDesc string, geocode []capValue) []string {
	var names []string
	for _, r := range regions {
		if r.name == areaDesc || hasEMMA(geocode, r.emma) {
			names = append(names, r.name)
		}
	}
	return names
}

func hasEMMA(codes []capValue, emma string) bool {
	return slices.Contains(codes, capValue{ValueName: "EMMA_ID", Value: emma})
}
