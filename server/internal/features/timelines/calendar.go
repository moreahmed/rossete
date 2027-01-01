package timelines

import (
	"fmt"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

var idPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
var iconPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,99}$`)

func validID(s string) bool      { return idPattern.MatchString(s) }
func normalized(s string) string { return cases.Fold().String(norm.NFKC.String(strings.TrimSpace(s))) }
func textValid(s string, max int) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= max
}
func builtins() []Preset {
	names := []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
	days := []int{31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}
	earth := Calendar{Kind: "earth", Name: "Earth", HoursPerDay: 24}
	generic := Calendar{Kind: "generic", Name: "Generic 12 x 30", HoursPerDay: 24}
	rule := "gregorian"
	earth.LeapYearRule = &rule
	for i, n := range names {
		earth.Months = append(earth.Months, Month{n, days[i]})
		generic.Months = append(generic.Months, Month{fmt.Sprintf("Month %d", i+1), 30})
	}
	return []Preset{{ID: "00000000-0000-4000-8000-000000000001", Name: earth.Name, Calendar: earth, BuiltIn: true, Version: 1}, {ID: "00000000-0000-4000-8000-000000000002", Name: generic.Name, Calendar: generic, BuiltIn: true, Version: 1}}
}
func validateCalendar(c Calendar) *APIError {
	if !textValid(c.Name, 100) {
		return invalid("calendar.name", "Enter a calendar name of at most 100 characters.")
	}
	if c.Kind != "earth" && c.Kind != "generic" && c.Kind != "custom" {
		return invalid("calendar.kind", "Choose a supported calendar kind.")
	}
	if c.PresetID != nil && !validID(*c.PresetID) {
		return invalid("calendar.presetId", "Enter a valid preset ID.")
	}
	if len(c.Months) < 1 || len(c.Months) > 24 || c.HoursPerDay < 1 || c.HoursPerDay > 1000 {
		return invalid("calendar", "Use 1-24 months and 1-1000 hours per day.")
	}
	seen := map[string]bool{}
	for i, m := range c.Months {
		key := normalized(m.Name)
		if !textValid(m.Name, 50) || seen[key] || m.Days < 1 || m.Days > 999 {
			return invalid(fmt.Sprintf("calendar.months.%d", i), "Use a unique month name and 1-999 days.")
		}
		seen[key] = true
	}
	if c.Kind != "earth" && c.LeapYearRule != nil {
		return invalid("calendar.leapYearRule", "Only Earth calendars support Gregorian leap years.")
	}
	if c.Kind == "earth" || c.Kind == "generic" {
		base := builtins()[0].Calendar
		if c.Kind == "generic" {
			base = builtins()[1].Calendar
		}
		if len(c.Months) != 12 || c.HoursPerDay != 24 {
			return invalid("calendar", "Built-in calendar rules cannot be changed; select custom instead.")
		}
		for i, m := range c.Months {
			if m.Days != base.Months[i].Days {
				return invalid("calendar.months", "Built-in month lengths cannot be changed.")
			}
		}
		if c.Kind == "earth" && (c.LeapYearRule == nil || *c.LeapYearRule != "gregorian") {
			return invalid("calendar.leapYearRule", "Earth calendars require Gregorian leap years.")
		}
	}
	return nil
}
func validateTimeline(t *Timeline) *APIError {
	t.Name = strings.TrimSpace(t.Name)
	if !textValid(t.Name, 200) {
		return invalid("name", "Enter a name of 1-200 characters.")
	}
	if t.Description != nil && utf8.RuneCountInString(*t.Description) > 10000 {
		return invalid("description", "Use at most 10000 characters.")
	}
	if e := validateCalendar(t.Calendar); e != nil {
		return e
	}
	if t.TimeMode != "linear" && t.TimeMode != "cyclical" {
		return invalid("timeMode", "Choose linear or cyclical time.")
	}
	if len(t.Eras) > 100 || (t.TimeMode == "linear" && len(t.Eras) != 0) || (t.TimeMode == "cyclical" && len(t.Eras) == 0) {
		return invalid("eras", "Linear timelines have no Eras; cyclical timelines require 1-100 Eras.")
	}
	names := map[string]bool{}
	ids := map[string]bool{}
	positions := map[int]bool{}
	for i := range t.Eras {
		e := &t.Eras[i]
		e.Name = strings.TrimSpace(e.Name)
		key := normalized(e.Name)
		if !textValid(e.Name, 100) || names[key] || e.StartYear < -999999 || e.EndYear > 999999 || e.EndYear < e.StartYear || e.Position < 0 || positions[e.Position] || (e.Suffix != nil && utf8.RuneCountInString(*e.Suffix) > 32) {
			return invalid(fmt.Sprintf("eras.%d", i), "Use a unique name, position, and valid inclusive year range.")
		}
		if e.ID == "" {
			e.ID = uuid()
		}
		if !validID(e.ID) || ids[e.ID] {
			return invalid("eras", "Era IDs must be valid and unique.")
		}
		e.TimelineID = t.ID
		names[key] = true
		positions[e.Position] = true
		ids[e.ID] = true
	}
	sort.Slice(t.Eras, func(i, j int) bool { return t.Eras[i].Position < t.Eras[j].Position })
	if t.Eras == nil {
		t.Eras = []Era{}
	}
	return nil
}
func leap(year int) bool { return year%4 == 0 && (year%100 != 0 || year%400 == 0) }
func monthDays(c Calendar, y, m int) int {
	n := c.Months[m-1].Days
	if c.Kind == "earth" && m == 2 && leap(y) {
		n++
	}
	return n
}

// Bounded lexicographic tuples preserve exact chronology and partial precision.
type instant [5]int

func less(a, b instant) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}
func bounds(t Timeline, d *Date, field string) (instant, instant, *APIError) {
	var low, high instant
	bad := func(msg string) (instant, instant, *APIError) { return low, high, invalid(field, msg) }
	if d == nil || d.Year < -999999 || d.Year > 999999 {
		return bad("Enter a date with a year between -999999 and 999999.")
	}
	rank := map[string]int{"year": 0, "month": 1, "day": 2, "hour": 3}
	r, ok := rank[d.Precision]
	if !ok {
		return bad("Select a date precision.")
	}
	if (r >= 1) != (d.Month != nil) || (r >= 2) != (d.Day != nil) || (r >= 3) != (d.Hour != nil) {
		return bad("Date fields must exactly match the selected precision.")
	}
	era := 0
	if t.TimeMode == "linear" {
		if d.EraID != nil {
			return bad("Linear dates cannot have an Era.")
		}
	} else {
		found := false
		for _, e := range t.Eras {
			if d.EraID != nil && e.ID == *d.EraID {
				if d.Year < e.StartYear || d.Year > e.EndYear {
					return bad("Year is outside the selected Era.")
				}
				era = e.Position
				found = true
			}
		}
		if !found {
			return bad("Select an Era from this timeline.")
		}
	}
	low = instant{era, d.Year, 1, 1, 0}
	high = instant{era, d.Year, len(t.Calendar.Months), monthDays(t.Calendar, d.Year, len(t.Calendar.Months)), t.Calendar.HoursPerDay - 1}
	if r >= 1 {
		m := *d.Month
		if m < 1 || m > len(t.Calendar.Months) {
			return bad("Month is outside this calendar.")
		}
		low[2] = m
		high[2] = m
		high[3] = monthDays(t.Calendar, d.Year, m)
	}
	if r >= 2 {
		day := *d.Day
		if day < 1 || day > monthDays(t.Calendar, d.Year, *d.Month) {
			return bad("Day is outside this calendar month.")
		}
		low[3] = day
		high[3] = day
	}
	if r >= 3 {
		h := *d.Hour
		if h < 0 || h >= t.Calendar.HoursPerDay {
			return bad("Hour is outside this calendar day.")
		}
		low[4] = h
		high[4] = h
	}
	return low, high, nil
}
func entryBounds(t Timeline, e Entry) (instant, instant, *APIError) {
	if e.Kind == "event" {
		if e.StartDate != nil || e.EndDate != nil {
			return instant{}, instant{}, invalid("date", "Events have one date.")
		}
		return bounds(t, e.Date, "date")
	}
	if e.Kind != "age" || e.Date != nil {
		return instant{}, instant{}, invalid("kind", "Choose an Age or Event with matching dates.")
	}
	lo, _, err := bounds(t, e.StartDate, "startDate")
	if err != nil {
		return lo, lo, err
	}
	_, hi, err := bounds(t, e.EndDate, "endDate")
	if err == nil && less(hi, lo) {
		err = invalid("endDate", "The end cannot precede the start.")
	}
	return lo, hi, err
}
func validateEntry(t Timeline, e *Entry) *APIError {
	e.Name = strings.TrimSpace(e.Name)
	if !textValid(e.Name, 200) {
		return invalid("name", "Enter a name of 1-200 characters.")
	}
	if e.Description != nil && utf8.RuneCountInString(*e.Description) > 10000 {
		return invalid("description", "Use at most 10000 characters.")
	}
	if e.Color != nil && !colorPattern.MatchString(*e.Color) {
		return invalid("color", "Use a six-digit hex color.")
	}
	if e.Icon != nil && !iconPattern.MatchString(*e.Icon) {
		return invalid("icon", "Use an icon registry key.")
	}
	if e.DisplayOrder < 0 || len(e.CardIDs) > 100 {
		return invalid("cardIds", "Use at most 100 distinct Card references and a nonnegative display order.")
	}
	seen := map[string]bool{}
	for i, id := range e.CardIDs {
		id = strings.ToLower(id)
		if !validID(id) || seen[id] {
			return invalid("cardIds", "Card IDs must be valid and unique.")
		}
		e.CardIDs[i] = id
		seen[id] = true
	}
	if e.CardIDs == nil {
		e.CardIDs = []string{}
	}
	if e.ImageMediaID != nil && !validID(*e.ImageMediaID) {
		return invalid("imageMediaId", "Use a valid media ID.")
	}
	_, _, err := entryBounds(t, *e)
	return err
}
