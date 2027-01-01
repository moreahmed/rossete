package contentblocks

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"rossete/internal/features/accounts"
	"rossete/internal/features/documents"
)

const (
	ActionBlockCreated   = "document_content_block.created"
	ActionBlockUpdated   = "document_content_block.updated"
	ActionBlockReordered = "document_content_block.reordered"
	ActionBlockDeleted   = "document_content_block.deleted"
)

// DocumentAccess is the ROS-009 integration point that resolves canonical
// document ownership and effective read/write authorization.
type DocumentAccess interface {
	ResolveContentDocument(ctx context.Context, actor accounts.Principal, worldID, documentID string) (documents.ContentDocument, *documents.ServiceError)
}

// BlockResult is a single block together with the collection version used for
// its ETag.
type BlockResult struct {
	Block   Block
	Version int
}

// Service implements document content-block use cases and authorization.
type Service struct {
	repo            Repository
	documents       DocumentAccess
	providers       *Registry
	media           MediaAccess
	cards           CardAccess
	detectionCards  MentionCandidateAccess
	preferences     PreferenceAccess
	entityExtractor EntityExtractor
	now             func() time.Time
	newID           func() string
}

func NewService(repo Repository, documents DocumentAccess, providers *Registry) *Service {
	if providers == nil {
		providers = NewRegistry()
	}
	return &Service{
		repo:      repo,
		documents: documents,
		providers: providers,
		now:       time.Now,
		newID:     newID,
	}
}

func (s *Service) SetMediaAccess(media MediaAccess) {
	s.media = media
}

func (s *Service) SetCardAccess(cards CardAccess) {
	s.cards = cards
}

func (s *Service) SetClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

func (s *Service) SetIDGenerator(generator func() string) {
	if generator != nil {
		s.newID = generator
	}
}

func mapDocumentError(err *documents.ServiceError) *ServiceError {
	if err == nil {
		return unavailable(errors.New("document authorization returned no result"))
	}
	result := &ServiceError{
		Status:            err.Status,
		Code:              err.Code,
		Message:           err.Message,
		FieldErrors:       err.FieldErrors,
		RetryAfterSeconds: err.RetryAfterSeconds,
	}
	if result.Status == 0 {
		result.Status = http.StatusServiceUnavailable
		result.Code = "service_unavailable"
		result.Message = "The document service is temporarily unavailable. Try again shortly."
	}
	if result.Status >= 500 {
		result.cause = errors.New(err.Message)
	}
	return result
}

func (s *Service) resolveDocument(
	ctx context.Context,
	actor accounts.Principal,
	worldID, documentID string,
	write bool,
) (documents.ContentDocument, *ServiceError) {
	if s.documents == nil {
		return documents.ContentDocument{}, unavailable(errors.New("document authorization dependency is unavailable"))
	}
	doc, svcErr := s.documents.ResolveContentDocument(ctx, actor, worldID, documentID)
	if svcErr != nil {
		return documents.ContentDocument{}, mapDocumentError(svcErr)
	}
	if !doc.Read {
		return documents.ContentDocument{}, missingDocument()
	}
	if write {
		if !doc.Write {
			return documents.ContentDocument{}, forbidden()
		}
		if !doc.Active {
			return documents.ContentDocument{}, invalidDocumentState()
		}
	}
	return doc, nil
}

func (s *Service) List(ctx context.Context, actor accounts.Principal, worldID, documentID string) (Collection, *ServiceError) {
	doc, svcErr := s.resolveDocument(ctx, actor, worldID, documentID, false)
	if svcErr != nil {
		return Collection{}, svcErr
	}
	collection, err := s.repo.List(ctx, doc.WorldID, doc.ID)
	if err != nil {
		return Collection{}, unavailable(err)
	}
	collection.DocumentID = doc.ID
	if collection.Version < 1 {
		collection.Version = 1
	}
	if collection.Items == nil {
		collection.Items = make([]Block, 0)
	}
	return collection, nil
}

func (s *Service) Get(ctx context.Context, actor accounts.Principal, worldID, documentID, blockID string) (BlockResult, *ServiceError) {
	doc, svcErr := s.resolveDocument(ctx, actor, worldID, documentID, false)
	if svcErr != nil {
		return BlockResult{}, svcErr
	}
	blockID = normalizeID(blockID)
	if !validUUID(blockID) {
		return BlockResult{}, invalidBlockID()
	}
	block, version, err := s.repo.GetBlock(ctx, doc.WorldID, doc.ID, blockID)
	if err != nil {
		return BlockResult{}, mapRepositoryError(err)
	}
	if version < 1 {
		version = 1
	}
	return BlockResult{Block: block, Version: version}, nil
}

func (s *Service) Create(
	ctx context.Context,
	actor accounts.Principal,
	worldID, documentID, ifMatch, idempotencyKey string,
	req CreateRequest,
) (BlockResult, *ServiceError) {
	doc, svcErr := s.resolveDocument(ctx, actor, worldID, documentID, true)
	if svcErr != nil {
		return BlockResult{}, svcErr
	}
	expectedVersion, svcErr := matchVersion(ifMatch)
	if svcErr != nil {
		return BlockResult{}, svcErr
	}
	key := normalizeID(idempotencyKey)
	if key != "" && !validUUID(key) {
		return BlockResult{}, badRequest("invalid_idempotency_key", "Idempotency-Key must be a valid UUID.")
	}

	typeKey := trimTypeKey(req.Type)
	fieldErrors := make(map[string][]string)
	if typeKey == "" || utf8.RuneCountInString(typeKey) > MaxBlockTypeLength || strings.ContainsRune(typeKey, 0) {
		fieldErrors["type"] = []string{"Block type must contain between 1 and 160 characters."}
	}
	if req.SchemaVersion < 1 {
		fieldErrors["schemaVersion"] = []string{"Schema version must be a positive integer."}
	}
	if req.Position != nil && (*req.Position < 0 || *req.Position > maxPosition) {
		fieldErrors["position"] = []string{"Position must be a non-negative integer."}
	}
	if !isJSONObject(req.Data) {
		fieldErrors["data"] = []string{"Block data must be a JSON object."}
	}
	if len(fieldErrors) > 0 {
		return BlockResult{}, validationErrors(fieldErrors)
	}

	provider, ok := s.providers.Get(typeKey)
	if !ok {
		return BlockResult{}, validationError("type", "This block type is not supported.")
	}
	if !provider.SupportsVersion(req.SchemaVersion) {
		return BlockResult{}, validationError("schemaVersion", "This schema version is not supported for the block type.")
	}
	data, err := compactJSON(req.Data)
	if err != nil || !isJSONObject(data) {
		return BlockResult{}, validationError("data", "Block data must be a JSON object.")
	}
	vc := ValidationContext{
		Context: ctx,
		Actor:   actor,
		WorldID: doc.WorldID,
		Media:   s.media,
		Cards:   s.cards,
	}
	requestHash := creationRequestHash(doc.ID, typeKey, req.SchemaVersion, req.Position, data)
	actorID := normalizeID(actor.AccountID)
	now := s.now().UTC().Truncate(time.Microsecond)
	blockID := s.newID()
	var newPosition int
	var createdBlock Block
	mutationResult, repoErr := s.repo.Mutate(ctx, MutationRequest{
		WorldID: doc.WorldID, DocumentID: doc.ID, ActorID: actorID,
		IdempotencyKey: key, RequestHash: requestHash, CorrelationID: correlationID(ctx), Now: now,
	}, func(snapshot Snapshot) (Mutation, error) {
		if expectedVersion != snapshot.Version {
			return Mutation{}, preconditionFailed(snapshot.Version)
		}
		if svcErr := provider.Validate(vc, req.SchemaVersion, data); svcErr != nil {
			return Mutation{}, svcErr
		}
		if req.Position == nil || *req.Position > len(snapshot.Blocks) {
			newPosition = len(snapshot.Blocks)
		} else {
			newPosition = *req.Position
		}
		createdBlock = Block{
			ID: blockID, DocumentID: doc.ID, WorldID: doc.WorldID,
			Type: typeKey, SchemaVersion: req.SchemaVersion, Position: newPosition,
			Data:      append(json.RawMessage(nil), data...),
			CreatedBy: actorID, UpdatedBy: actorID, CreatedAt: now, UpdatedAt: now,
		}
		blocks := make([]Block, 0, len(snapshot.Blocks)+1)
		blocks = append(blocks, cloneBlocks(snapshot.Blocks[:newPosition])...)
		blocks = append(blocks, cloneBlock(createdBlock))
		blocks = append(blocks, cloneBlocks(snapshot.Blocks[newPosition:])...)
		normalizePositions(blocks)
		createdBlock = cloneBlock(blocks[newPosition])
		audit := AuditEntry{
			WorldID: doc.WorldID, DocumentID: doc.ID, ActorID: actorID, BlockID: blockID,
			Action: ActionBlockCreated, NewPosition: intPtr(newPosition),
			ChangedFields: []string{"type", "schemaVersion", "position", "data"},
			OccurredAt:    now, CorrelationID: correlationID(ctx),
		}
		var creation *CreationKey
		if key != "" {
			creation = &CreationKey{
				WorldID: doc.WorldID, ActorID: actorID, Key: key,
				DocumentID: doc.ID, BlockID: blockID, RequestHash: requestHash, CreatedAt: now,
			}
		}
		return Mutation{Blocks: blocks, Block: &createdBlock, Audit: audit, CreationKey: creation}, nil
	})
	if repoErr != nil {
		return BlockResult{}, mapRepositoryError(repoErr)
	}
	if mutationResult.Replayed && mutationResult.Block != nil {
		return BlockResult{Block: *mutationResult.Block, Version: mutationResult.Version}, nil
	}
	if mutationResult.Version < 1 {
		mutationResult.Version = 1
	}
	return BlockResult{Block: createdBlock, Version: mutationResult.Version}, nil
}

func (s *Service) Update(
	ctx context.Context,
	actor accounts.Principal,
	worldID, documentID, blockID, ifMatch string,
	req UpdateRequest,
) (BlockResult, *ServiceError) {
	doc, svcErr := s.resolveDocument(ctx, actor, worldID, documentID, true)
	if svcErr != nil {
		return BlockResult{}, svcErr
	}
	expectedVersion, svcErr := matchVersion(ifMatch)
	if svcErr != nil {
		return BlockResult{}, svcErr
	}
	blockID = normalizeID(blockID)
	if !validUUID(blockID) {
		return BlockResult{}, invalidBlockID()
	}
	if !isJSONObject(req.Data) {
		return BlockResult{}, validationError("data", "Block data must be a JSON object.")
	}
	data, err := compactJSON(req.Data)
	if err != nil {
		return BlockResult{}, validationError("data", "Block data must be a valid JSON object.")
	}
	actorID := normalizeID(actor.AccountID)
	now := s.now().UTC().Truncate(time.Microsecond)
	var updatedBlock Block
	result, repoErr := s.repo.Mutate(ctx, MutationRequest{
		WorldID: doc.WorldID, DocumentID: doc.ID, ActorID: actorID,
		CorrelationID: correlationID(ctx), Now: now,
	}, func(snapshot Snapshot) (Mutation, error) {
		if expectedVersion != snapshot.Version {
			return Mutation{}, preconditionFailed(snapshot.Version)
		}
		index := slices.IndexFunc(snapshot.Blocks, func(block Block) bool {
			return normalizeID(block.ID) == blockID
		})
		if index < 0 {
			return Mutation{}, missingBlock()
		}
		current := snapshot.Blocks[index]
		provider, ok := s.providers.Get(current.Type)
		if !ok || !provider.SupportsVersion(current.SchemaVersion) {
			return Mutation{}, providerUnavailable()
		}
		vc := ValidationContext{
			Context:      ctx,
			Actor:        actor,
			WorldID:      doc.WorldID,
			PreviousData: current.Data,
			Media:        s.media,
			Cards:        s.cards,
		}
		if svcErr := provider.Validate(vc, current.SchemaVersion, data); svcErr != nil {
			return Mutation{}, svcErr
		}
		blocks := cloneBlocks(snapshot.Blocks)
		updatedBlock = blocks[index]
		updatedBlock.Data = append(json.RawMessage(nil), data...)
		updatedBlock.UpdatedBy = actorID
		updatedBlock.UpdatedAt = now
		blocks[index] = updatedBlock
		audit := AuditEntry{
			WorldID: doc.WorldID, DocumentID: doc.ID, ActorID: actorID, BlockID: blockID,
			Action:      ActionBlockUpdated,
			OldPosition: intPtr(updatedBlock.Position), NewPosition: intPtr(updatedBlock.Position),
			ChangedFields: []string{"data"}, OccurredAt: now, CorrelationID: correlationID(ctx),
		}
		return Mutation{Blocks: blocks, Block: &updatedBlock, Audit: audit}, nil
	})
	if repoErr != nil {
		return BlockResult{}, mapRepositoryError(repoErr)
	}
	return BlockResult{Block: updatedBlock, Version: result.Version}, nil
}

func (s *Service) Move(
	ctx context.Context,
	actor accounts.Principal,
	worldID, documentID, blockID, ifMatch string,
	req MoveRequest,
) (Collection, *ServiceError) {
	doc, svcErr := s.resolveDocument(ctx, actor, worldID, documentID, true)
	if svcErr != nil {
		return Collection{}, svcErr
	}
	expectedVersion, svcErr := matchVersion(ifMatch)
	if svcErr != nil {
		return Collection{}, svcErr
	}
	blockID = normalizeID(blockID)
	if !validUUID(blockID) {
		return Collection{}, invalidBlockID()
	}
	if req.Position < 0 || req.Position > maxPosition {
		return Collection{}, validationError("position", "Position must be a non-negative integer.")
	}
	actorID := normalizeID(actor.AccountID)
	now := s.now().UTC().Truncate(time.Microsecond)
	var result Collection
	_, repoErr := s.repo.Mutate(ctx, MutationRequest{
		WorldID: doc.WorldID, DocumentID: doc.ID, ActorID: actorID,
		CorrelationID: correlationID(ctx), Now: now,
	}, func(snapshot Snapshot) (Mutation, error) {
		if expectedVersion != snapshot.Version {
			return Mutation{}, preconditionFailed(snapshot.Version)
		}
		index := slices.IndexFunc(snapshot.Blocks, func(block Block) bool {
			return normalizeID(block.ID) == blockID
		})
		if index < 0 {
			return Mutation{}, missingBlock()
		}
		blocks := cloneBlocks(snapshot.Blocks)
		moved := blocks[index]
		oldPosition := moved.Position
		blocks = slices.Delete(blocks, index, index+1)
		target := req.Position
		if target > len(blocks) {
			target = len(blocks)
		}
		moved.Position = target
		moved.UpdatedBy = actorID
		moved.UpdatedAt = now
		blocks = slices.Insert(blocks, target, cloneBlock(moved))
		normalizePositions(blocks)
		moved = cloneBlock(blocks[target])
		result = Collection{DocumentID: doc.ID, Version: snapshot.Version + 1, Items: cloneBlocks(blocks)}
		audit := AuditEntry{
			WorldID: doc.WorldID, DocumentID: doc.ID, ActorID: actorID, BlockID: blockID,
			Action: ActionBlockReordered, OldPosition: intPtr(oldPosition), NewPosition: intPtr(target),
			ChangedFields: []string{"position"}, OccurredAt: now, CorrelationID: correlationID(ctx),
		}
		return Mutation{Blocks: blocks, Block: &moved, Audit: audit}, nil
	})
	if repoErr != nil {
		return Collection{}, mapRepositoryError(repoErr)
	}
	return result, nil
}

func (s *Service) Delete(
	ctx context.Context,
	actor accounts.Principal,
	worldID, documentID, blockID, ifMatch string,
) (int, *ServiceError) {
	doc, svcErr := s.resolveDocument(ctx, actor, worldID, documentID, true)
	if svcErr != nil {
		return 0, svcErr
	}
	expectedVersion, svcErr := matchVersion(ifMatch)
	if svcErr != nil {
		return 0, svcErr
	}
	blockID = normalizeID(blockID)
	if !validUUID(blockID) {
		return 0, invalidBlockID()
	}
	actorID := normalizeID(actor.AccountID)
	now := s.now().UTC().Truncate(time.Microsecond)
	result, repoErr := s.repo.Mutate(ctx, MutationRequest{
		WorldID: doc.WorldID, DocumentID: doc.ID, ActorID: actorID,
		CorrelationID: correlationID(ctx), Now: now,
	}, func(snapshot Snapshot) (Mutation, error) {
		if expectedVersion != snapshot.Version {
			return Mutation{}, preconditionFailed(snapshot.Version)
		}
		index := slices.IndexFunc(snapshot.Blocks, func(block Block) bool {
			return normalizeID(block.ID) == blockID
		})
		if index < 0 {
			return Mutation{}, missingBlock()
		}
		blocks := cloneBlocks(snapshot.Blocks)
		deleted := blocks[index]
		blocks = slices.Delete(blocks, index, index+1)
		normalizePositions(blocks)
		audit := AuditEntry{
			WorldID: doc.WorldID, DocumentID: doc.ID, ActorID: actorID, BlockID: blockID,
			Action: ActionBlockDeleted, OldPosition: intPtr(deleted.Position),
			ChangedFields: []string{"deleted"}, OccurredAt: now, CorrelationID: correlationID(ctx),
		}
		return Mutation{Blocks: blocks, Audit: audit}, nil
	})
	if repoErr != nil {
		return 0, mapRepositoryError(repoErr)
	}
	return result.Version, nil
}

func normalizePositions(blocks []Block) {
	for index := range blocks {
		if blocks[index].Position != index {
			blocks[index].Position = index
		}
	}
}

func mapRepositoryError(err error) *ServiceError {
	if err == nil {
		return nil
	}
	var svcErr *ServiceError
	if errors.As(err, &svcErr) {
		return svcErr
	}
	switch {
	case errors.Is(err, ErrIdempotencyReused):
		return idempotencyReused()
	case errors.Is(err, ErrBlockNotFound):
		return missingBlock()
	case errors.Is(err, documents.ErrActiveDocumentUnavailable):
		return invalidDocumentState()
	default:
		return unavailable(err)
	}
}

func intPtr(value int) *int {
	result := value
	return &result
}

func isJSONObject(raw json.RawMessage) bool {
	_, ok := decodeJSONObject(raw)
	return ok
}

func compactJSON(raw json.RawMessage) (json.RawMessage, error) {
	var buffer bytes.Buffer
	if err := json.Compact(&buffer, bytes.TrimSpace(raw)); err != nil {
		return nil, err
	}
	return json.RawMessage(buffer.Bytes()), nil
}

func creationRequestHash(documentID, blockType string, schemaVersion int, position *int, data json.RawMessage) string {
	payload := struct {
		DocumentID    string          `json:"documentId"`
		Type          string          `json:"type"`
		SchemaVersion int             `json:"schemaVersion"`
		Position      *int            `json:"position"`
		Data          json.RawMessage `json:"data"`
	}{
		DocumentID: documentID, Type: blockType, SchemaVersion: schemaVersion,
		Position: position, Data: data,
	}
	encoded, _ := json.Marshal(payload)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func matchVersion(header string) (int, *ServiceError) {
	header = strings.TrimSpace(header)
	if header == "" {
		return 0, preconditionRequired()
	}
	if len(header) >= 3 && header[0] == '"' && header[len(header)-1] == '"' {
		version, err := strconv.Atoi(header[1 : len(header)-1])
		if err == nil && version > 0 && versionTag(version) == header {
			return version, nil
		}
	}
	return 0, badRequest("invalid_if_match", "If-Match must contain the strong ETag from the latest document content-blocks collection.")
}

func versionTag(version int) string { return strconv.Quote(strconv.Itoa(version)) }
