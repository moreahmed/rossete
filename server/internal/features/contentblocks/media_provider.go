package contentblocks

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"rossete/internal/features/accounts"
)

const (
	maxMediaCaptionLength = 2000
	maxMediaAltTextLength = 1000
)

// MediaProvider validates baseline media blocks referencing ROS-025 assets.
type MediaProvider struct {
	media MediaAccess
}

func NewMediaProvider(media MediaAccess) *MediaProvider {
	return &MediaProvider{media: media}
}

func (p *MediaProvider) Type() string { return BlockTypeMedia }

func (p *MediaProvider) SupportsVersion(version int) bool { return version == SchemaVersionV1 }

func (p *MediaProvider) Validate(vc ValidationContext, _ int, data json.RawMessage) *ServiceError {
	object, ok := decodeJSONObject(data)
	if !ok {
		return validationError("data", "Block data must be a JSON object.")
	}
	fields := make(map[string][]string)
	for key := range object {
		if key != "mediaId" && key != "caption" && key != "altText" {
			fields["data."+key] = []string{"This field cannot be supplied."}
		}
	}
	rawMediaID, hasMediaID := object["mediaId"]
	mediaIDValue, isString := rawMediaID.(string)
	if !hasMediaID || !isString || strings.TrimSpace(mediaIDValue) == "" {
		fields["data.mediaId"] = []string{"Media ID must be a valid UUID."}
	}
	mediaID := normalizeID(mediaIDValue)
	if isString && !validUUID(mediaID) {
		fields["data.mediaId"] = []string{"Media ID must be a valid UUID."}
	}
	for _, optional := range []struct {
		key      string
		maxRunes int
	}{
		{"caption", maxMediaCaptionLength},
		{"altText", maxMediaAltTextLength},
	} {
		value, exists := object[optional.key]
		if !exists {
			continue
		}
		text, ok := value.(string)
		if !ok {
			fields["data."+optional.key] = []string{"This field must be a string."}
			continue
		}
		if utf8.RuneCountInString(text) > optional.maxRunes {
			fields["data."+optional.key] = []string{"This field is too long."}
		}
	}
	if len(fields) > 0 {
		return validationErrors(fields)
	}

	// An unchanged media reference remains saveable even after the asset was
	// removed; only newly introduced references are resolved against ROS-025.
	if previousID := previousMediaID(vc.PreviousData); previousID != "" && previousID == mediaID {
		return nil
	}
	resolver := p.media
	if resolver == nil {
		resolver = vc.Media
	}
	if resolver == nil {
		return unavailable(accounts.ErrUnauthenticated)
	}
	visible, err := resolver.ResolveContentMedia(vc.Context, vc.Actor, vc.WorldID, mediaID)
	if err != nil {
		return unavailable(err)
	}
	if !visible {
		return missingMedia()
	}
	return nil
}

func previousMediaID(data json.RawMessage) string {
	if len(data) == 0 {
		return ""
	}
	object, ok := decodeJSONObject(data)
	if !ok {
		return ""
	}
	value, ok := object["mediaId"].(string)
	if !ok {
		return ""
	}
	return normalizeID(value)
}
