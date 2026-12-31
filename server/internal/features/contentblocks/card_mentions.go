package contentblocks

import (
	"errors"
	"fmt"
	"net/http"

	"rossete/internal/features/cards"
)

type cardMention struct {
	id   string
	path string
}

// mentionsInContent only visits the structured content tree. Arbitrary attrs
// cannot grant historical-reference status to an ID.
func mentionsInContent(value any, path string, depth int) []cardMention {
	if depth > maxTextNodeDepth {
		return nil
	}
	node, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	var result []cardMention
	if node["type"] == "cardMention" {
		if attrs, ok := node["attrs"].(map[string]any); ok {
			if id, ok := attrs["cardId"].(string); ok && validUUID(id) {
				result = append(result, cardMention{normalizeID(id), path + ".attrs.cardId"})
			}
		}
	}
	children, _ := node["content"].([]any)
	for index, child := range children {
		result = append(result, mentionsInContent(child, fmt.Sprintf("%s.content[%d]", path, index), depth+1)...)
	}
	return result
}

func validateCardMentions(vc ValidationContext, content any) *ServiceError {
	mentions := mentionsInContent(content, "data.content", 0)
	if len(mentions) == 0 {
		return nil
	}
	previous := make(map[string]bool)
	if object, ok := decodeJSONObject(vc.PreviousData); ok {
		for _, mention := range mentionsInContent(object["content"], "data.content", 0) {
			previous[mention.id] = true
		}
	}
	resolved := make(map[string]bool)
	fields := make(map[string][]string)
	for _, mention := range mentions {
		// PreviousData is loaded from the persisted block while its collection
		// version is locked. An unchanged target survives deletion/access loss.
		if previous[mention.id] {
			continue
		}
		visible, checked := resolved[mention.id]
		if !checked {
			if vc.Cards == nil {
				return unavailable(errors.New("Card lookup dependency is unavailable"))
			}
			card, err := vc.Cards.GetCard(vc.Context, vc.Actor, vc.WorldID, mention.id)
			if err != nil && (err.Status >= http.StatusInternalServerError || err.Status == 0) {
				return unavailable(err)
			}
			visible = err == nil && normalizeID(card.ID) == mention.id &&
				normalizeID(card.WorldID) == normalizeID(vc.WorldID) && card.Status == cards.CardStatusActive
			resolved[mention.id] = visible
		}
		if !visible {
			fields[mention.path] = []string{"Choose an available Card in this World."}
		}
	}
	if len(fields) > 0 {
		return validationErrors(fields)
	}
	return nil
}
