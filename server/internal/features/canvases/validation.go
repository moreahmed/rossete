package canvases

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

func decodeObject(raw json.RawMessage, field string, required, allowed []string, nullable ...string) (map[string]json.RawMessage, *APIError) {
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) != nil || object == nil {
		return nil, invalid(field, "Provide an object.")
	}
	allowedFields := make(map[string]bool, len(allowed))
	for _, key := range allowed {
		allowedFields[key] = true
	}
	nullableFields := make(map[string]bool, len(nullable))
	for _, key := range nullable {
		nullableFields[key] = true
	}
	for key, value := range object {
		if !allowedFields[key] {
			return nil, invalid(field+"."+key, "Unknown field.")
		}
		if isNull(value) && !nullableFields[key] {
			return nil, invalid(field+"."+key, "This field cannot be null.")
		}
	}
	for _, key := range required {
		value, ok := object[key]
		if !ok || isNull(value) {
			return nil, invalid(field+"."+key, "This field is required.")
		}
	}
	return object, nil
}

func stringValue(object map[string]json.RawMessage, key, field string, min, max int, nullable bool) (string, bool, *APIError) {
	raw, ok := object[key]
	if !ok {
		return "", false, nil
	}
	if isNull(raw) && nullable {
		return "", true, nil
	}
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return "", true, invalid(field, "Provide a string.")
	}
	length := utf8.RuneCountInString(value)
	if length < min || length > max {
		return "", true, invalid(field, fmt.Sprintf("Must contain between %d and %d characters.", min, max))
	}
	return value, true, nil
}

func numberValue(object map[string]json.RawMessage, key, field string, min, max float64, exclusiveMin bool) *APIError {
	raw, ok := object[key]
	if !ok {
		return nil
	}
	var value float64
	if json.Unmarshal(raw, &value) != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return invalid(field, "Provide a finite number.")
	}
	if value < min || value > max || (exclusiveMin && value == min) {
		return invalid(field, "The number is outside the supported range.")
	}
	return nil
}

func boolValue(object map[string]json.RawMessage, key, field string) *APIError {
	raw, ok := object[key]
	if !ok {
		return nil
	}
	var value bool
	if json.Unmarshal(raw, &value) != nil {
		return invalid(field, "Provide a boolean.")
	}
	return nil
}

func validateCreate(request CreateRequest) *APIError {
	request.Name = strings.TrimSpace(request.Name)
	if request.Name == "" || utf8.RuneCountInString(request.Name) > 200 {
		return invalid("name", "Name must contain between 1 and 200 characters.")
	}
	if request.Description != nil && utf8.RuneCountInString(*request.Description) > 10000 {
		return invalid("description", "Description must be at most 10000 characters.")
	}
	return nil
}

func validatePatch(object map[string]json.RawMessage) (UpdateRequest, *APIError) {
	if len(object) == 0 {
		return UpdateRequest{}, invalid("body", "At least one mutable Canvas field is required.")
	}
	for key := range object {
		if key != "name" && key != "description" {
			return UpdateRequest{}, problem(400, "unknown_field", "Unknown or immutable field: "+key)
		}
	}
	var request UpdateRequest
	if raw, ok := object["name"]; ok {
		if isNull(raw) || json.Unmarshal(raw, &request.Name) != nil {
			return UpdateRequest{}, problem(400, "invalid_json", "Name must be a string.")
		}
		name := strings.TrimSpace(*request.Name)
		request.Name = &name
		if name == "" || utf8.RuneCountInString(name) > 200 {
			return UpdateRequest{}, invalid("name", "Name must contain between 1 and 200 characters.")
		}
	}
	if raw, ok := object["description"]; ok {
		request.DescriptionSet = true
		if !isNull(raw) {
			if json.Unmarshal(raw, &request.Description) != nil {
				return UpdateRequest{}, problem(400, "invalid_json", "Description must be a string or null.")
			}
			if request.Description == nil {
				return UpdateRequest{}, problem(400, "invalid_json", "Description must be a string or null.")
			}
			if utf8.RuneCountInString(*request.Description) > 10000 {
				return UpdateRequest{}, invalid("description", "Description must be at most 10000 characters.")
			}
		}
	}
	return request, nil
}

func validateScene(scene *Scene) *APIError {
	if scene.SchemaVersion != 1 {
		return invalid("schemaVersion", "Only Canvas scene schema version 1 is supported.")
	}
	if scene.SceneVersion < 1 {
		return invalid("sceneVersion", "Scene version must be positive.")
	}
	if scene.Elements == nil || scene.Groups == nil {
		return invalid("scene", "Elements and groups must be arrays.")
	}
	if len(scene.Elements) > maxSceneElements {
		return invalid("elements", "A Canvas supports at most 2000 elements.")
	}
	if len(scene.Groups) > maxSceneGroups {
		return invalid("groups", "A Canvas supports at most 500 groups.")
	}
	if len(scene.Viewport) == 0 || isNull(scene.Viewport) {
		return invalid("viewport", "Provide a viewport object.")
	}
	if _, api := validateViewport(scene.Viewport); api != nil {
		return api
	}

	ids := make(map[string]string, len(scene.Elements)+len(scene.Groups))
	references := make([]sceneReference, 0)
	for i, raw := range scene.Elements {
		field := fmt.Sprintf("elements.%d", i)
		object, api := decodeObject(raw, field, []string{"type", "x", "y"}, []string{"id", "type", "x", "y", "width", "height", "rotation", "locked", "card", "image", "text", "shape", "frame", "draw"})
		if api != nil {
			return api
		}
		id := ""
		if idRaw, ok := object["id"]; ok {
			if json.Unmarshal(idRaw, &id) != nil || !validUUID(id) {
				return invalid(field+".id", "Element ID must be a UUID.")
			}
		} else {
			id = newUUID()
			object["id"], _ = json.Marshal(id)
		}
		id = normalizeID(id)
		if _, duplicate := ids[id]; duplicate {
			return invalid(field+".id", "Element and group IDs must be unique in this scene.")
		}
		ids[id] = "element"
		normalized, _ := json.Marshal(object)
		scene.Elements[i] = normalized
		if api := validateElement(object, field, &references); api != nil {
			return api
		}
	}

	groups := make(map[string]map[string]json.RawMessage, len(scene.Groups))
	for i, raw := range scene.Groups {
		field := fmt.Sprintf("groups.%d", i)
		object, api := decodeObject(raw, field, []string{"id", "name", "childIds"}, []string{"id", "name", "childIds", "x", "y", "width", "height"})
		if api != nil {
			return api
		}
		var id string
		if json.Unmarshal(object["id"], &id) != nil || !validUUID(id) {
			return invalid(field+".id", "Group ID must be a UUID.")
		}
		id = normalizeID(id)
		if _, duplicate := ids[id]; duplicate {
			return invalid(field+".id", "Element and group IDs must be unique in this scene.")
		}
		ids[id] = "group"
		name, _, api := stringValue(object, "name", field+".name", 0, 200, false)
		if api != nil {
			return api
		}
		_ = name
		childrenRaw := object["childIds"]
		var children []string
		if json.Unmarshal(childrenRaw, &children) != nil || len(children) < 1 || len(children) > maxSceneElements {
			return invalid(field+".childIds", "Provide between 1 and 2000 child IDs.")
		}
		seenChildren := make(map[string]bool, len(children))
		for _, child := range children {
			if !validUUID(child) || seenChildren[normalizeID(child)] {
				return invalid(field+".childIds", "Child IDs must be unique UUIDs.")
			}
			seenChildren[normalizeID(child)] = true
		}
		for _, key := range []string{"x", "y"} {
			if api := numberValue(object, key, field+"."+key, -1000000, 1000000, false); api != nil {
				return api
			}
		}
		for _, key := range []string{"width", "height"} {
			if api := numberValue(object, key, field+"."+key, 0, 20000, true); api != nil {
				return api
			}
		}
		groups[id] = object
	}

	parent := make(map[string]string)
	for id, object := range groups {
		var children []string
		_ = json.Unmarshal(object["childIds"], &children)
		normalized := make([]string, len(children))
		for i, child := range children {
			normalized[i] = normalizeID(child)
			if _, exists := ids[normalized[i]]; !exists {
				return invalid("groups.childIds", "Groups may reference only elements and groups in this Canvas.")
			}
			if prior, exists := parent[normalized[i]]; exists && prior != id {
				return invalid("groups.childIds", "A scene item cannot belong to more than one group.")
			}
			parent[normalized[i]] = id
		}
		object["childIds"], _ = json.Marshal(normalized)
		for i, raw := range scene.Groups {
			var groupID string
			var group map[string]json.RawMessage
			if json.Unmarshal(raw, &group) == nil && json.Unmarshal(group["id"], &groupID) == nil && normalizeID(groupID) == id {
				scene.Groups[i], _ = json.Marshal(object)
				break
			}
		}
	}

	state := make(map[string]uint8, len(groups))
	var visit func(string, int) *APIError
	visit = func(id string, depth int) *APIError {
		if depth > 8 {
			return invalid("groups", "Group nesting cannot exceed 8 levels.")
		}
		if state[id] == 1 {
			return invalid("groups", "Group references cannot contain cycles.")
		}
		if state[id] == 2 {
			return nil
		}
		state[id] = 1
		var children []string
		_ = json.Unmarshal(groups[id]["childIds"], &children)
		for _, child := range children {
			child = normalizeID(child)
			if ids[child] == "group" {
				if api := visit(child, depth+1); api != nil {
					return api
				}
			}
		}
		state[id] = 2
		return nil
	}
	for id := range groups {
		if api := visit(id, 1); api != nil {
			return api
		}
	}
	scene.CanvasID = normalizeID(scene.CanvasID)
	if sceneBytes, err := json.Marshal(scene); err != nil || len(sceneBytes) > maxSceneBytes {
		return invalid("scene", "The serialized scene must not exceed 10 MiB.")
	}
	scene.references = references
	return nil
}

type sceneReference struct {
	Kind string
	ID   string
}

func validateElement(object map[string]json.RawMessage, field string, refs *[]sceneReference) *APIError {
	typRaw := object["type"]
	var typ string
	if json.Unmarshal(typRaw, &typ) != nil {
		return invalid(field+".type", "Choose a supported element type.")
	}
	for _, key := range []string{"x", "y"} {
		if api := numberValue(object, key, field+"."+key, -1000000, 1000000, false); api != nil {
			return api
		}
	}
	for _, key := range []string{"width", "height"} {
		if api := numberValue(object, key, field+"."+key, 0, 20000, true); api != nil {
			return api
		}
	}
	if api := numberValue(object, "rotation", field+".rotation", -360, 360, false); api != nil {
		return api
	}
	if api := boolValue(object, "locked", field+".locked"); api != nil {
		return api
	}
	var payloadName string
	var required, allowed []string
	switch typ {
	case "card":
		payloadName = "card"
		required, allowed = []string{"cardId"}, []string{"cardId", "displayMode", "labelOverride"}
	case "image":
		payloadName = "image"
		required, allowed = []string{"mediaId"}, []string{"mediaId", "altText", "crop"}
	case "text":
		payloadName = "text"
		required, allowed = []string{"text"}, []string{"text", "fontSize", "align", "color"}
	case "shape":
		payloadName = "shape"
		required, allowed = []string{"shapeKind"}, []string{"shapeKind", "fill", "stroke", "strokeWidth"}
	case "frame":
		payloadName = "frame"
		required, allowed = []string{"title"}, []string{"title", "background", "border"}
	case "draw":
		payloadName = "draw"
		required, allowed = []string{"points", "color", "width", "opacity"}, []string{"points", "color", "width", "opacity"}
	default:
		return invalid(field+".type", "Choose a supported element type.")
	}
	for _, key := range []string{"card", "image", "text", "shape", "frame", "draw"} {
		if key == payloadName {
			continue
		}
		if _, exists := object[key]; exists {
			return invalid(field+"."+key, "Payload must match the element type.")
		}
	}
	payloadRaw, ok := object[payloadName]
	if !ok {
		return invalid(field+"."+payloadName, "The matching element payload is required.")
	}
	payload, api := decodeObject(payloadRaw, field+"."+payloadName, required, allowed, "labelOverride")
	if api != nil {
		return api
	}
	switch typ {
	case "card":
		if api := uuidValue(payload, "cardId", field+".card.cardId", refs, "card"); api != nil {
			return api
		}
		if raw, ok := payload["displayMode"]; ok {
			var value string
			if json.Unmarshal(raw, &value) != nil || (value != "compact" && value != "card") {
				return invalid(field+".card.displayMode", "Display mode must be compact or card.")
			}
		}
		if _, _, api := stringValue(payload, "labelOverride", field+".card.labelOverride", 0, 200, true); api != nil {
			return api
		}
	case "image":
		if api := uuidValue(payload, "mediaId", field+".image.mediaId", refs, "media"); api != nil {
			return api
		}
		if _, _, api := stringValue(payload, "altText", field+".image.altText", 0, 1000, false); api != nil {
			return api
		}
		if crop, ok := payload["crop"]; ok {
			cropObject, api := decodeObject(crop, field+".image.crop", nil, []string{"x", "y", "width", "height"})
			if api != nil {
				return api
			}
			for _, key := range []string{"x", "y"} {
				if api := numberValue(cropObject, key, field+".image.crop."+key, 0, 1, false); api != nil {
					return api
				}
			}
			for _, key := range []string{"width", "height"} {
				if api := numberValue(cropObject, key, field+".image.crop."+key, 0, 1, true); api != nil {
					return api
				}
			}
		}
	case "text":
		if _, _, api := stringValue(payload, "text", field+".text.text", 1, 20000, false); api != nil {
			return api
		}
		if api := numberValue(payload, "fontSize", field+".text.fontSize", 8, 144, false); api != nil {
			return api
		}
		if raw, ok := payload["align"]; ok {
			var value string
			if json.Unmarshal(raw, &value) != nil || (value != "left" && value != "center" && value != "right") {
				return invalid(field+".text.align", "Alignment must be left, center, or right.")
			}
		}
		if api := colorValue(payload, "color", field+".text.color"); api != nil {
			return api
		}
	case "shape":
		var value string
		if json.Unmarshal(payload["shapeKind"], &value) != nil || (value != "rectangle" && value != "ellipse" && value != "line") {
			return invalid(field+".shape.shapeKind", "Choose rectangle, ellipse, or line.")
		}
		for _, key := range []string{"fill", "stroke"} {
			if api := colorValue(payload, key, field+".shape."+key); api != nil {
				return api
			}
		}
		if api := numberValue(payload, "strokeWidth", field+".shape.strokeWidth", 0, 64, false); api != nil {
			return api
		}
	case "frame":
		if _, _, api := stringValue(payload, "title", field+".frame.title", 1, 200, false); api != nil {
			return api
		}
		for _, key := range []string{"background", "border"} {
			if api := colorValue(payload, key, field+".frame."+key); api != nil {
				return api
			}
		}
	case "draw":
		if api := colorValue(payload, "color", field+".draw.color"); api != nil {
			return api
		}
		if api := numberValue(payload, "width", field+".draw.width", 0.5, 64, false); api != nil {
			return api
		}
		if api := numberValue(payload, "opacity", field+".draw.opacity", 0, 1, false); api != nil {
			return api
		}
		var points []json.RawMessage
		if json.Unmarshal(payload["points"], &points) != nil || len(points) < 2 || len(points) > maxScenePoints {
			return invalid(field+".draw.points", "A stroke must contain between 2 and 20000 points.")
		}
		for i, point := range points {
			pointField := fmt.Sprintf("%s.draw.points.%d", field, i)
			pointObject, api := decodeObject(point, pointField, []string{"x", "y"}, []string{"x", "y"})
			if api != nil {
				return api
			}
			for _, key := range []string{"x", "y"} {
				if api := numberValue(pointObject, key, pointField+"."+key, -1000000, 1000000, false); api != nil {
					return api
				}
			}
		}
	}
	return nil
}

func uuidValue(object map[string]json.RawMessage, key, field string, refs *[]sceneReference, kind string) *APIError {
	var value string
	if json.Unmarshal(object[key], &value) != nil || !validUUID(value) {
		return invalid(field, "Reference ID must be a UUID.")
	}
	*refs = append(*refs, sceneReference{Kind: kind, ID: normalizeID(value)})
	object[key], _ = json.Marshal(normalizeID(value))
	return nil
}

func colorValue(object map[string]json.RawMessage, key, field string) *APIError {
	raw, ok := object[key]
	if !ok {
		return nil
	}
	var value string
	if json.Unmarshal(raw, &value) != nil || len(value) != 7 || value[0] != '#' {
		return invalid(field, "Color must be a six-digit hexadecimal value.")
	}
	for _, char := range value[1:] {
		if !(char >= '0' && char <= '9' || char >= 'a' && char <= 'f' || char >= 'A' && char <= 'F') {
			return invalid(field, "Color must be a six-digit hexadecimal value.")
		}
	}
	return nil
}

func validateViewport(raw json.RawMessage) (map[string]json.RawMessage, *APIError) {
	object, api := decodeObject(raw, "viewport", []string{"x", "y", "zoom"}, []string{"x", "y", "zoom"})
	if api != nil {
		return nil, api
	}
	for _, key := range []string{"x", "y"} {
		if api := numberValue(object, key, "viewport."+key, -1000000, 1000000, false); api != nil {
			return nil, api
		}
	}
	if api := numberValue(object, "zoom", "viewport.zoom", 0.05, 8, false); api != nil {
		return nil, api
	}
	return object, nil
}
