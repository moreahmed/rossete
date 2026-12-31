package media

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"strings"

	"rossete/internal/features/accounts"
	"rossete/internal/platform/httpx"
)

type Handler struct {
	service *Service
	auth    accounts.Authenticator
	logger  *log.Logger
}

func NewHandler(service *Service, auth accounts.Authenticator, logger *log.Logger) *Handler {
	if logger == nil {
		logger = log.Default()
	}
	return &Handler{service: service, auth: auth, logger: logger}
}

// Register wires all media gallery endpoints onto mux.
func (h *Handler) Register(mux *http.ServeMux) {
	const base = "/api/v1/worlds/{worldId}/media"
	const item = base + "/{mediaId}"
	mux.HandleFunc("GET "+base, h.withAuthenticated(h.list))
	mux.HandleFunc("POST "+base, h.withAuthenticated(h.upload))
	mux.HandleFunc("GET /api/v1/worlds/{worldId}/media-tags", h.withAuthenticated(h.listTags))
	mux.HandleFunc("GET "+item, h.withAuthenticated(h.get))
	mux.HandleFunc("PATCH "+item, h.withAuthenticated(h.update))
	mux.HandleFunc("DELETE "+item, h.withAuthenticated(h.delete))
	mux.HandleFunc("POST "+item+"/restore", h.withAuthenticated(h.restore))
	mux.HandleFunc("GET "+item+"/content", h.withAuthenticated(h.content))
	mux.HandleFunc("GET "+item+"/usages", h.withAuthenticated(h.listUsages))
}

type actorHandler func(w http.ResponseWriter, r *http.Request, actor accounts.Principal)

func (h *Handler) authenticateRequest(w http.ResponseWriter, r *http.Request) (accounts.Principal, bool) {
	parts := strings.Fields(r.Header.Get("Authorization"))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeServiceError(w, r, h.logger, unauthorized("Authentication required."))
		return accounts.Principal{}, false
	}
	actor, err := h.auth.Authenticate(r.Context(), parts[1])
	if err != nil {
		if errors.Is(err, accounts.ErrUnauthenticated) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeServiceError(w, r, h.logger, unauthorized("Authentication required or account is inactive."))
			return accounts.Principal{}, false
		}
		writeServiceError(w, r, h.logger, unavailable("Authentication service is temporarily unavailable."))
		return accounts.Principal{}, false
	}
	if actor.AccountID == "" || (actor.Status != "" && actor.Status != accounts.StatusActive) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeServiceError(w, r, h.logger, unauthorized("Authentication required or account is inactive."))
		return accounts.Principal{}, false
	}
	return actor, true
}

func (h *Handler) withAuthenticated(next actorHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.authenticateRequest(w, r)
		if !ok {
			return
		}
		next(w, r, actor)
	}
}

func (h *Handler) setCapabilityHeader(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	capabilities, svcErr := h.service.Capabilities(r.Context(), actor, r.PathValue("worldId"))
	if svcErr != nil {
		return
	}
	w.Header().Set("X-Rossete-Can-Manage-Media", strconv.FormatBool(capabilities.CanManage))
}

func versionTag(version int) string {
	return `"` + strconv.Itoa(version) + `"`
}

func (h *Handler) writeAssetResult(w http.ResponseWriter, r *http.Request, actor accounts.Principal, status int, asset MediaAsset, svcErr *ServiceError) {
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeader(w, r, actor)
	w.Header().Set("ETag", versionTag(asset.Version))
	if status == http.StatusCreated {
		w.Header().Set("Location", "/api/v1/worlds/"+asset.WorldID+"/media/"+asset.ID)
	}
	httpx.WriteJSON(w, status, asset)
}

func parseLimitQuery(r *http.Request) (int, *ServiceError) {
	values := r.URL.Query()
	if !values.Has("limit") || values.Get("limit") == "" {
		return 0, nil
	}
	limit, err := strconv.Atoi(values.Get("limit"))
	if err != nil || limit < 1 || limit > pageMaximumLimit {
		return 0, validationError(http.StatusBadRequest, []FieldError{{
			Field:   "limit",
			Message: "Limit must be an integer between 1 and 100.",
		}})
	}
	return limit, nil
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	limit, svcErr := parseLimitQuery(r)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	query := r.URL.Query()
	req := ListRequest{
		Query:  query.Get("query"),
		Tags:   query["tag"],
		Usage:  query.Get("usage"),
		Status: query.Get("status"),
		Cursor: query.Get("cursor"),
		Limit:  limit,
	}
	page, svcErr := h.service.List(r.Context(), actor, r.PathValue("worldId"), req)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeader(w, r, actor)
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) listTags(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	result, svcErr := h.service.ListTags(r.Context(), actor, r.PathValue("worldId"))
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeader(w, r, actor)
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	asset, svcErr := h.service.Get(r.Context(), actor, r.PathValue("worldId"), r.PathValue("mediaId"))
	h.writeAssetResult(w, r, actor, http.StatusOK, asset, svcErr)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	if svcErr := h.service.AuthorizeManage(r.Context(), actor, r.PathValue("worldId")); svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	var object map[string]json.RawMessage
	if err := httpx.DecodeJSONStrict(w, r, &object); err != nil || object == nil {
		writeServiceError(w, r, h.logger, badRequest("invalid_request", "Request body must be a valid JSON object with no unknown fields."))
		return
	}
	allowed := map[string]bool{"name": true, "tags": true}
	unknown := make([]string, 0)
	for key := range object {
		if !allowed[key] {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		writeServiceError(w, r, h.logger, badRequest("invalid_request", "Request body contains an unknown field: "+unknown[0]+"."))
		return
	}
	req := UpdateRequest{}
	fieldErrors := make([]FieldError, 0)
	if raw, exists := object["name"]; exists {
		var name string
		if err := json.Unmarshal(raw, &name); err != nil || string(raw) == "null" {
			fieldErrors = append(fieldErrors, FieldError{Field: "name", Message: "Name must be a string."})
		} else {
			req.Name = &name
		}
	}
	if raw, exists := object["tags"]; exists {
		var tags []string
		if err := json.Unmarshal(raw, &tags); err != nil || string(raw) == "null" || tags == nil {
			fieldErrors = append(fieldErrors, FieldError{Field: "tags", Message: "Tags must be an array of strings."})
		} else {
			req.Tags = tags
			req.TagsSet = true
		}
	}
	if len(fieldErrors) > 0 {
		writeServiceError(w, r, h.logger, validationError(http.StatusUnprocessableEntity, fieldErrors))
		return
	}
	asset, svcErr := h.service.Update(r.Context(), actor, r.PathValue("worldId"), r.PathValue("mediaId"), req, r.Header.Get("If-Match"))
	h.writeAssetResult(w, r, actor, http.StatusOK, asset, svcErr)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	if svcErr := h.service.AuthorizeManage(r.Context(), actor, r.PathValue("worldId")); svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	confirmInUse := false
	values := r.URL.Query()
	if rawValues, exists := values["confirmInUse"]; exists {
		if len(rawValues) != 1 || (rawValues[0] != "true" && rawValues[0] != "false") {
			writeServiceError(w, r, h.logger, validationError(http.StatusBadRequest, []FieldError{{
				Field:   "confirmInUse",
				Message: "Confirm in use must be true or false.",
			}}))
			return
		}
		confirmInUse = rawValues[0] == "true"
	}
	svcErr := h.service.Delete(r.Context(), actor, r.PathValue("worldId"), r.PathValue("mediaId"), r.Header.Get("If-Match"), confirmInUse)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeader(w, r, actor)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) restore(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	asset, svcErr := h.service.Restore(r.Context(), actor, r.PathValue("worldId"), r.PathValue("mediaId"), r.Header.Get("If-Match"))
	h.writeAssetResult(w, r, actor, http.StatusOK, asset, svcErr)
}

func (h *Handler) content(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	result, svcErr := h.service.Content(
		r.Context(), actor, r.PathValue("worldId"), r.PathValue("mediaId"),
		r.URL.Query().Get("variant"), r.Header.Get("If-None-Match"),
	)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeader(w, r, actor)
	w.Header().Set("ETag", result.ETag)
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if result.NotModified {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	defer result.Body.Close()
	w.Header().Set("Content-Type", result.ContentType)
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, result.Body); err != nil && h.logger != nil {
		h.logger.Printf("media content stream failed method=%s path=%s request_id=%s: %v",
			r.Method, r.URL.Path, httpx.CorrelationID(r.Context()), err)
	}
}

func (h *Handler) listUsages(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	limit, svcErr := parseLimitQuery(r)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	page, svcErr := h.service.ListUsages(
		r.Context(), actor, r.PathValue("worldId"), r.PathValue("mediaId"),
		r.URL.Query().Get("cursor"), limit,
	)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeader(w, r, actor)
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) upload(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	worldID := r.PathValue("worldId")
	// Authorize before consuming any request body bytes.
	if svcErr := h.service.AuthorizeUpload(r.Context(), actor, worldID); svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || strings.TrimSpace(keys[0]) == "" || !validateUUID(strings.TrimSpace(keys[0])) {
		writeServiceError(w, r, h.logger, badRequest("invalid_idempotency_key", "Idempotency-Key must be a valid UUID."))
		return
	}
	idempotencyKey := strings.TrimSpace(keys[0])

	contentType := r.Header.Get("Content-Type")
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil || !strings.EqualFold(mediaType, "multipart/form-data") || strings.TrimSpace(params["boundary"]) == "" {
		writeServiceError(w, r, h.logger, unsupportedMediaType("Uploads must use multipart/form-data."))
		return
	}
	maxUpload := h.service.MaxUploadBytes()
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+maxUploadFormOverhead)
	reader := multipart.NewReader(r.Body, params["boundary"])

	input := UploadInput{IdempotencyKey: idempotencyKey}
	var tempFile *os.File
	tempPath := ""
	defer func() {
		if tempFile != nil {
			_ = tempFile.Close()
		}
		if tempPath != "" {
			_ = os.Remove(tempPath)
		}
	}()
	cleanupTemp := func() {
		if tempFile != nil {
			_ = tempFile.Close()
			tempFile = nil
		}
		if tempPath != "" {
			_ = os.Remove(tempPath)
			tempPath = ""
		}
	}

	seenFile := false
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			cleanupTemp()
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeServiceError(w, r, h.logger, payloadTooLarge("Uploaded file exceeds the maximum allowed size."))
			} else {
				writeServiceError(w, r, h.logger, badRequest("invalid_request", "Multipart form body is malformed."))
			}
			return
		}
		field := part.FormName()
		switch field {
		case "file":
			if seenFile {
				_ = part.Close()
				cleanupTemp()
				writeServiceError(w, r, h.logger, validationError(http.StatusUnprocessableEntity, []FieldError{{
					Field:   "file",
					Message: "Only one file may be uploaded per request.",
				}}))
				return
			}
			seenFile = true
			input.Filename = part.FileName()
			file, err := os.CreateTemp("", "rossete-media-upload-*")
			if err != nil {
				_ = part.Close()
				cleanupTemp()
				writeServiceError(w, r, h.logger, unavailable("Media upload is temporarily unavailable. Try again shortly."))
				return
			}
			tempFile = file
			tempPath = file.Name()
			written, copyErr := io.Copy(tempFile, io.LimitReader(part, maxUpload+1))
			_ = part.Close()
			if copyErr != nil {
				cleanupTemp()
				var maxErr *http.MaxBytesError
				if errors.As(copyErr, &maxErr) {
					writeServiceError(w, r, h.logger, payloadTooLarge("Uploaded file exceeds the maximum allowed size."))
				} else {
					writeServiceError(w, r, h.logger, badRequest("invalid_request", "Upload stream could not be read."))
				}
				return
			}
			if written > maxUpload {
				cleanupTemp()
				writeServiceError(w, r, h.logger, payloadTooLarge("Uploaded file exceeds the maximum allowed size."))
				return
			}
			if err := tempFile.Close(); err != nil {
				cleanupTemp()
				writeServiceError(w, r, h.logger, unavailable("Media upload is temporarily unavailable. Try again shortly."))
				return
			}
			tempFile = nil
			input.FilePath = tempPath
		case "name":
			raw, err := io.ReadAll(io.LimitReader(part, 4096))
			_ = part.Close()
			if err != nil || len(raw) >= 4096 {
				cleanupTemp()
				writeServiceError(w, r, h.logger, validationError(http.StatusUnprocessableEntity, []FieldError{{
					Field:   "name",
					Message: "Name must be at most 200 characters.",
				}}))
				return
			}
			input.Name = string(raw)
			input.NameSet = true
		case "tags":
			raw, err := io.ReadAll(io.LimitReader(part, 4096))
			_ = part.Close()
			if err != nil || len(raw) >= 4096 {
				cleanupTemp()
				writeServiceError(w, r, h.logger, validationError(http.StatusUnprocessableEntity, []FieldError{{
					Field:   "tags",
					Message: "Tag must be at most 50 characters.",
				}}))
				return
			}
			input.Tags = append(input.Tags, string(raw))
		default:
			_ = part.Close()
			cleanupTemp()
			writeServiceError(w, r, h.logger, badRequest("invalid_request", "Unexpected multipart field: "+field+"."))
			return
		}
	}
	if !seenFile || input.FilePath == "" {
		cleanupTemp()
		writeServiceError(w, r, h.logger, validationError(http.StatusUnprocessableEntity, []FieldError{{
			Field:   "file",
			Message: "An image file is required.",
		}}))
		return
	}
	asset, svcErr := h.service.Upload(r.Context(), actor, worldID, input)
	h.writeAssetResult(w, r, actor, http.StatusCreated, asset, svcErr)
}

func writeServiceError(w http.ResponseWriter, r *http.Request, logger *log.Logger, svcErr *ServiceError) {
	if svcErr == nil {
		return
	}
	if svcErr.Status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	if svcErr.CurrentVersion != nil {
		w.Header().Set("ETag", versionTag(*svcErr.CurrentVersion))
	}
	if svcErr.RetryAfterSeconds != nil {
		w.Header().Set("Retry-After", strconv.Itoa(*svcErr.RetryAfterSeconds))
	}
	if svcErr.Status >= 500 {
		if logger == nil {
			logger = log.Default()
		}
		logger.Printf("media request failed method=%s path=%s code=%s request_id=%s",
			r.Method, r.URL.Path, svcErr.Code, httpx.CorrelationID(r.Context()))
	}
	httpx.WriteJSON(w, svcErr.Status, ErrorResponse{
		Code:              svcErr.Code,
		Message:           svcErr.Message,
		FieldErrors:       svcErr.FieldErrors,
		RetryAfterSeconds: svcErr.RetryAfterSeconds,
	})
}
