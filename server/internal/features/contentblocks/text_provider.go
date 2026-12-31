package contentblocks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxTextNodeDepth = 50
	maxTextNodes     = 20000
)

// TextProvider validates baseline text blocks whose content is a
// Tiptap/ProseMirror-compatible JSON document. Only the registered node and
// mark schema is accepted; arbitrary HTML, scripts, and unknown extensions are
// rejected rather than silently flattened.
type TextProvider struct{}

func NewTextProvider() *TextProvider { return &TextProvider{} }

func (p *TextProvider) Type() string { return BlockTypeText }

func (p *TextProvider) SupportsVersion(version int) bool { return version == SchemaVersionV1 }

func (p *TextProvider) Validate(vc ValidationContext, _ int, data json.RawMessage) *ServiceError {
	object, ok := decodeJSONObject(data)
	if !ok {
		return validationError("data", "Block data must be a JSON object.")
	}
	fields := make(map[string][]string)
	for key := range object {
		if key != "content" {
			fields["data."+key] = []string{"This field cannot be supplied."}
		}
	}
	rawContent, exists := object["content"]
	if !exists {
		fields["data.content"] = []string{"Text blocks require a content document."}
	} else {
		count := 0
		rootType, message := validatePMNode(rawContent, 0, &count, true)
		if message != "" {
			fields["data.content"] = []string{message}
		} else if rootType != "doc" {
			fields["data.content"] = []string{"Text content must be a ProseMirror document with type doc."}
		}
	}
	if len(fields) > 0 {
		return validationErrors(fields)
	}
	return validateCardMentions(vc, rawContent)
}

func decodeJSONObject(raw json.RawMessage) (map[string]any, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var value map[string]any
	if err := decoder.Decode(&value); err != nil || value == nil {
		return nil, false
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, false
	}
	return value, true
}

var proseMirrorNodeTypes = map[string]struct{}{
	"doc": {}, "paragraph": {}, "heading": {}, "blockquote": {},
	"bulletList": {}, "orderedList": {}, "listItem": {}, "codeBlock": {},
	"horizontalRule": {}, "hardBreak": {}, "text": {}, "cardMention": {},
}

var proseMirrorMarkTypes = map[string]struct{}{
	"bold": {}, "italic": {}, "strike": {}, "code": {}, "underline": {}, "link": {},
}

var blockChildTypes = map[string]struct{}{
	"paragraph": {}, "heading": {}, "blockquote": {}, "bulletList": {},
	"orderedList": {}, "codeBlock": {}, "horizontalRule": {},
}

func validatePMNode(value any, depth int, count *int, allowDoc bool) (string, string) {
	if depth > maxTextNodeDepth {
		return "", "Text content is nested too deeply."
	}
	node, ok := value.(map[string]any)
	if !ok || node == nil {
		return "", "Text content nodes must be JSON objects."
	}
	*count++
	if *count > maxTextNodes {
		return "", "Text content contains too many nodes."
	}
	for key := range node {
		switch key {
		case "type", "attrs", "content", "marks", "text":
		default:
			return "", fmt.Sprintf("Unsupported text node property %q.", key)
		}
	}
	nodeType, ok := node["type"].(string)
	if !ok || nodeType == "" {
		return "", "Every text node requires a string type."
	}
	if nodeType == "doc" && !allowDoc {
		return "", "A nested doc node is not allowed."
	}
	if _, allowed := proseMirrorNodeTypes[nodeType]; !allowed {
		return "", fmt.Sprintf("Unsupported text node type %q.", nodeType)
	}
	if rawAttrs, exists := node["attrs"]; exists {
		attrs, ok := rawAttrs.(map[string]any)
		if !ok || attrs == nil {
			return "", "Text node attrs must be a JSON object."
		}
		if message := validateNodeAttrs(nodeType, attrs); message != "" {
			return "", message
		}
	} else if nodeType == "heading" {
		return "", "Heading nodes require a level attribute."
	} else if nodeType == "cardMention" {
		return "", "Card mentions require cardId and label attributes."
	}
	if nodeType == "text" {
		if _, exists := node["text"]; !exists {
			return "", "Text nodes require a text value."
		}
		if _, ok := node["text"].(string); !ok {
			return "", "Text node content must be a string."
		}
	} else if _, exists := node["text"]; exists {
		return "", fmt.Sprintf("%s nodes cannot contain a text property.", nodeType)
	}
	if rawMarks, exists := node["marks"]; exists {
		if nodeType != "text" && nodeType != "hardBreak" {
			return "", fmt.Sprintf("%s nodes cannot contain marks.", nodeType)
		}
		if message := validateMarks(rawMarks); message != "" {
			return "", message
		}
	}
	rawContent, hasContent := node["content"]
	switch nodeType {
	case "doc", "paragraph", "heading", "blockquote", "bulletList", "orderedList", "listItem", "codeBlock":
		if !hasContent {
			return nodeType, ""
		}
		children, ok := rawContent.([]any)
		if !ok {
			return "", fmt.Sprintf("%s content must be an array of nodes.", nodeType)
		}
		for _, child := range children {
			childType, message := validatePMNode(child, depth+1, count, false)
			if message != "" {
				return "", message
			}
			if !allowedChild(nodeType, childType) {
				return "", fmt.Sprintf("%s nodes cannot contain %s blocks.", nodeType, childType)
			}
		}
	default:
		if _, exists := node["content"]; exists {
			return "", fmt.Sprintf("%s nodes cannot contain child content.", nodeType)
		}
	}
	return nodeType, ""
}

func allowedChild(parent, child string) bool {
	switch parent {
	case "doc", "blockquote", "listItem":
		_, ok := blockChildTypes[child]
		return ok
	case "paragraph", "heading":
		return child == "text" || child == "hardBreak" || child == "cardMention"
	case "bulletList", "orderedList":
		return child == "listItem"
	case "codeBlock":
		return child == "text"
	default:
		return false
	}
}

func validateNodeAttrs(nodeType string, attrs map[string]any) string {
	switch nodeType {
	case "cardMention":
		for key := range attrs {
			if key != "cardId" && key != "label" {
				return fmt.Sprintf("Unsupported Card mention attribute %q.", key)
			}
		}
		cardID, ok := attrs["cardId"].(string)
		if !ok || !validUUID(cardID) {
			return "Card mentions require a valid cardId UUID."
		}
		label, ok := attrs["label"].(string)
		if !ok || label != strings.TrimSpace(label) || utf8.RuneCountInString(label) < 1 || utf8.RuneCountInString(label) > 200 {
			return "Card mention labels must be trimmed strings of 1 to 200 characters."
		}
		return ""
	case "paragraph":
		return validateTextAlignOnly(attrs)
	case "heading":
		levelValue, exists := attrs["level"]
		if !exists {
			return "Heading nodes require a level attribute."
		}
		level, ok := integerValue(levelValue)
		if !ok || level < 1 || level > 6 {
			return "Heading level must be an integer from 1 to 6."
		}
		for key := range attrs {
			if key != "level" && key != "textAlign" {
				return fmt.Sprintf("Unsupported heading attribute %q.", key)
			}
		}
		if align, exists := attrs["textAlign"]; exists && !validTextAlign(align) {
			return "Text alignment must be left, center, right, or justify."
		}
		return ""
	case "orderedList":
		for key, value := range attrs {
			switch key {
			case "start":
				start, ok := integerValue(value)
				if !ok || start < 1 {
					return "Ordered list start must be a positive integer."
				}
			case "type":
				style, ok := value.(string)
				if !ok || !containsString([]string{"1", "a", "A", "i", "I"}, style) {
					return "Ordered list type is invalid."
				}
			default:
				return fmt.Sprintf("Unsupported ordered list attribute %q.", key)
			}
		}
		return ""
	case "codeBlock":
		for key, value := range attrs {
			if key != "language" {
				return fmt.Sprintf("Unsupported code block attribute %q.", key)
			}
			language, ok := value.(string)
			if !ok || len(language) > 100 {
				return "Code block language must be a string of at most 100 characters."
			}
		}
		return ""
	default:
		for key := range attrs {
			return fmt.Sprintf("Unsupported %s attribute %q.", nodeType, key)
		}
		return ""
	}
}

func validateTextAlignOnly(attrs map[string]any) string {
	for key, value := range attrs {
		if key != "textAlign" {
			return fmt.Sprintf("Unsupported attribute %q.", key)
		}
		if !validTextAlign(value) {
			return "Text alignment must be left, center, right, or justify."
		}
	}
	return ""
}

func validTextAlign(value any) bool {
	text, ok := value.(string)
	return ok && containsString([]string{"left", "center", "right", "justify"}, text)
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func validateMarks(value any) string {
	marks, ok := value.([]any)
	if !ok {
		return "Text marks must be an array."
	}
	if len(marks) > 20 {
		return "Text nodes contain too many marks."
	}
	for _, rawMark := range marks {
		mark, ok := rawMark.(map[string]any)
		if !ok || mark == nil {
			return "Text marks must be JSON objects."
		}
		for key := range mark {
			if key != "type" && key != "attrs" {
				return fmt.Sprintf("Unsupported mark property %q.", key)
			}
		}
		markType, ok := mark["type"].(string)
		if !ok {
			return "Every text mark requires a string type."
		}
		if _, allowed := proseMirrorMarkTypes[markType]; !allowed {
			return fmt.Sprintf("Unsupported text mark type %q.", markType)
		}
		rawAttrs, hasAttrs := mark["attrs"]
		if markType == "link" {
			if !hasAttrs {
				return "Link marks require an href attribute."
			}
			attrs, ok := rawAttrs.(map[string]any)
			if !ok || attrs == nil {
				return "Link attrs must be a JSON object."
			}
			if message := validateLinkAttrs(attrs); message != "" {
				return message
			}
		} else if hasAttrs {
			attrs, ok := rawAttrs.(map[string]any)
			if !ok || len(attrs) != 0 {
				return fmt.Sprintf("%s marks do not accept attributes.", markType)
			}
		}
	}
	return ""
}

func validateLinkAttrs(attrs map[string]any) string {
	rawHref, exists := attrs["href"]
	if !exists {
		return "Link marks require an href attribute."
	}
	href, ok := rawHref.(string)
	if !ok || !validLinkHref(href) {
		return "Link href is not an allowed URL."
	}
	for key, value := range attrs {
		switch key {
		case "href":
		case "target":
			target, ok := value.(string)
			if !ok || !containsString([]string{"", "_blank", "_self", "_parent", "_top"}, target) {
				return "Link target is invalid."
			}
		case "rel", "class":
			text, ok := value.(string)
			if !ok || len(text) > 200 || strings.ContainsAny(text, "\x00\r\n") {
				return fmt.Sprintf("Link %s is invalid.", key)
			}
		default:
			return fmt.Sprintf("Unsupported link attribute %q.", key)
		}
	}
	return ""
}

func validLinkHref(href string) bool {
	trimmed := strings.TrimSpace(href)
	if trimmed == "" || strings.ContainsAny(trimmed, "\x00\r\n") {
		return false
	}
	if index := strings.Index(trimmed, ":"); index >= 0 && !strings.ContainsAny(trimmed[:index], "/?#") {
		scheme := strings.ToLower(trimmed[:index])
		switch scheme {
		case "http", "https", "mailto":
		default:
			return false
		}
	}
	return true
}

func integerValue(value any) (int, bool) {
	switch typed := value.(type) {
	case json.Number:
		parsed, err := strconv.Atoi(typed.String())
		return parsed, err == nil
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) || typed != math.Trunc(typed) ||
			typed < math.MinInt32 || typed > math.MaxInt32 {
			return 0, false
		}
		return int(typed), true
	case int:
		return typed, true
	default:
		return 0, false
	}
}
