package timelines

import (
	"bytes"
	"encoding/json"
	"fmt"
)

func objectShape(raw json.RawMessage, field string, required, allowed []string) *APIError {
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) != nil || object == nil {
		return invalid(field, "Provide an object.")
	}
	keys := map[string]bool{}
	for _, k := range allowed {
		keys[k] = true
	}
	for k := range object {
		if !keys[k] {
			return invalid(field+"."+k, "Unknown field.")
		}
	}
	for _, k := range required {
		v, ok := object[k]
		if !ok || bytes.Equal(v, []byte("null")) {
			return invalid(field+"."+k, "This field is required.")
		}
	}
	return nil
}
func validateInput(object map[string]json.RawMessage, resource, method string) *APIError {
	required := []string{}
	if method == "POST" {
		switch resource {
		case "timeline":
			required = []string{"name", "timeMode", "calendar"}
		case "entry":
			required = []string{"kind", "name"}
		case "preset":
			required = []string{"name", "calendar"}
		}
	}
	if method == "PUT" {
		required = []string{"eras"}
	}
	for _, k := range required {
		if raw, ok := object[k]; !ok || bytes.Equal(raw, []byte("null")) {
			return invalid(k, "This field is required.")
		}
	}
	if raw, ok := object["calendar"]; ok {
		if e := objectShape(raw, "calendar", []string{"kind", "name", "months", "hoursPerDay"}, []string{"kind", "presetId", "name", "months", "hoursPerDay", "leapYearRule"}); e != nil {
			return e
		}
		var c map[string]json.RawMessage
		json.Unmarshal(raw, &c)
		var months []json.RawMessage
		if json.Unmarshal(c["months"], &months) != nil {
			return invalid("calendar.months", "Provide ordered month definitions.")
		}
		for i, m := range months {
			if e := objectShape(m, fmt.Sprintf("calendar.months.%d", i), []string{"name", "days"}, []string{"name", "days"}); e != nil {
				return e
			}
		}
	}
	if raw, ok := object["eras"]; ok {
		var eras []json.RawMessage
		if bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, &eras) != nil {
			return invalid("eras", "Provide an array of Eras.")
		}
		for i, e := range eras {
			if err := objectShape(e, fmt.Sprintf("eras.%d", i), []string{"name", "startYear", "endYear", "position"}, []string{"id", "name", "startYear", "endYear", "suffix", "position"}); err != nil {
				return err
			}
		}
	}
	for _, k := range []string{"date", "startDate", "endDate"} {
		if raw, ok := object[k]; ok {
			var d Date
			if err := json.Unmarshal(raw, &d); err != nil {
				return invalid(k, "Provide a structured date with year and precision.")
			}
		}
	}
	return nil
}

// Year zero is valid, so presence must be checked independently of its value.
func (d *Date) UnmarshalJSON(raw []byte) error {
	if e := objectShape(raw, "date", []string{"year", "precision"}, []string{"eraId", "year", "month", "day", "hour", "precision"}); e != nil {
		return e
	}
	type plain Date
	var v plain
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return err
	}
	*d = Date(v)
	return nil
}
