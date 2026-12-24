package worlds

import (
	"context"
	"errors"
	"net/http"

	"rossete/internal/features/accounts"
	"rossete/internal/platform/httpx"
)

func (s *Service) preferencesWorld(ctx context.Context, actor accounts.Principal, id string) (World, *ServiceError) {
	if err := s.requireActor(actor); err != nil {
		return World{}, err
	}
	if !validateUUID(id) {
		return World{}, badRequest("invalid_world_id", "World ID must be a valid UUID.")
	}
	world, err := s.repo.Get(ctx, normalizeID(id))
	if err != nil {
		return World{}, mapRepoError(err)
	}
	if world.Status == StatusDeleted {
		return World{}, notFound("world_not_found", "World was not found.")
	}
	return world, nil
}

func (s *Service) authorizePreferencesRead(ctx context.Context, actor accounts.Principal, world World) (Membership, bool, *ServiceError) {
	membership, hasMembership, svcErr := s.lookupMembership(ctx, world.ID, actor.AccountID)
	if svcErr != nil {
		return Membership{}, false, svcErr
	}
	if actor.PlatformRole == accounts.RoleSuperAdmin {
		return membership, hasMembership, nil
	}
	if isOwner(world, actor.AccountID, membership, hasMembership) ||
		(hasMembership && isActiveMembership(membership)) {
		return membership, hasMembership, nil
	}
	return Membership{}, false, notFound("world_not_found", "World was not found.")
}

func (s *Service) authorizePreferencesMutation(ctx context.Context, actor accounts.Principal, world World) *ServiceError {
	membership, hasMembership, svcErr := s.lookupMembership(ctx, world.ID, actor.AccountID)
	if svcErr != nil {
		return svcErr
	}
	if actor.PlatformRole == accounts.RoleSuperAdmin {
		return nil
	}
	owner := isOwner(world, actor.AccountID, membership, hasMembership)
	if owner || (hasMembership && isActiveMembership(membership) && canUpdateRole(membership.RoleID)) {
		return nil
	}
	if hasMembership && isActiveMembership(membership) {
		return forbidden("You do not have permission to update this World's preferences.")
	}
	return notFound("world_not_found", "World was not found.")
}

// GetPreferences returns the effective preferences and appearance for an active
// World visible to the caller. The second result reports whether the caller may
// update or reset preferences so the UI can hide unauthorized mutation controls.
func (s *Service) GetPreferences(ctx context.Context, actor accounts.Principal, id string) (WorldPreferences, bool, *ServiceError) {
	world, svcErr := s.preferencesWorld(ctx, actor, id)
	if svcErr != nil {
		return WorldPreferences{}, false, svcErr
	}
	membership, hasMembership, svcErr := s.authorizePreferencesRead(ctx, actor, world)
	if svcErr != nil {
		return WorldPreferences{}, false, svcErr
	}
	canUpdate := actor.PlatformRole == accounts.RoleSuperAdmin ||
		isOwner(world, actor.AccountID, membership, hasMembership) ||
		(hasMembership && isActiveMembership(membership) && canUpdateRole(membership.RoleID))
	return preferencesResource(world), canUpdate, nil
}

// UpdatePreferences merge-patches supported World preference values with the
// shared World version for optimistic concurrency. The World update and audit
// record commit atomically.
func (s *Service) UpdatePreferences(ctx context.Context, actor accounts.Principal, id string, req UpdatePreferencesRequest, ifMatch string) (WorldPreferences, *ServiceError) {
	if err := s.requireActor(actor); err != nil {
		return WorldPreferences{}, err
	}
	if !validateUUID(id) {
		return WorldPreferences{}, badRequest("invalid_world_id", "World ID must be a valid UUID.")
	}
	expected, svcErr := parseRequiredIfMatch(ifMatch)
	if svcErr != nil {
		return WorldPreferences{}, svcErr
	}
	if req.empty() {
		return WorldPreferences{}, validationError(http.StatusUnprocessableEntity, []FieldError{{
			Field:   "preferences",
			Message: "At least one preference setting must be provided.",
		}})
	}

	world, svcErr := s.preferencesWorld(ctx, actor, id)
	if svcErr != nil {
		return WorldPreferences{}, svcErr
	}
	if svcErr := s.authorizePreferencesMutation(ctx, actor, world); svcErr != nil {
		return WorldPreferences{}, svcErr
	}
	if !expected.matches(world.Version) {
		return WorldPreferences{}, preconditionFailed(world.Version)
	}

	current := effectivePreferences(world.Preferences)
	next := clonePreferences(current)
	if req.AI != nil {
		if req.AI.AssistantEnabled != nil {
			next.AI.AssistantEnabled = *req.AI.AssistantEnabled
		}
		if req.AI.EntityDetectionEnabled != nil {
			next.AI.EntityDetectionEnabled = *req.AI.EntityDetectionEnabled
		}
		if req.AI.AutoLinkingEnabled != nil {
			next.AI.AutoLinkingEnabled = *req.AI.AutoLinkingEnabled
		}
	}
	if req.Appearance != nil {
		if req.Appearance.ColorMode != nil {
			next.Appearance.ColorMode = *req.Appearance.ColorMode
		}
		if req.Appearance.AccentColorSet {
			if req.Appearance.AccentColor == nil {
				next.Appearance.AccentColor = nil
			} else {
				value := *req.Appearance.AccentColor
				next.Appearance.AccentColor = &value
			}
		}
	}
	if fields := validatePreferences(next); len(fields) > 0 {
		return WorldPreferences{}, validationError(http.StatusUnprocessableEntity, fields)
	}

	changed := changedPreferencePaths(current, next)
	if len(changed) == 0 {
		fields := unchangedPreferenceFieldErrors(req, current)
		if len(fields) == 0 {
			fields = []FieldError{{
				Field:   "preferences",
				Message: "At least one preference value must change.",
			}}
		}
		return WorldPreferences{}, validationError(http.StatusUnprocessableEntity, fields)
	}

	now := s.now().UTC()
	updated := cloneWorld(world)
	updated.Preferences = next
	updated.PreferencesUpdatedAt = now
	updated.UpdatedAt = now
	updated.Version = world.Version + 1
	audit := AuditEntry{
		ID:            s.newID(),
		ActorID:       normalizeID(actor.AccountID),
		WorldID:       updated.ID,
		Action:        EventWorldPreferencesUpdated,
		ChangedFields: changed,
		CorrelationID: httpx.CorrelationID(ctx),
		OccurredAt:    now,
	}
	if err := s.repo.Update(ctx, updated, world.Version, audit); err != nil {
		if errors.Is(err, ErrVersionConflict) {
			if latest, getErr := s.repo.Get(ctx, updated.ID); getErr == nil {
				return WorldPreferences{}, preconditionFailed(latest.Version)
			}
		}
		return WorldPreferences{}, mapRepoError(err)
	}
	s.publish(ctx, EventWorldPreferencesUpdated, updated, actor.AccountID, changed, now)
	return preferencesResource(updated), nil
}

// ResetPreferences restores documented server defaults. Resetting an already
// default configuration is idempotent and does not increment the version or
// write a second audit entry.
func (s *Service) ResetPreferences(ctx context.Context, actor accounts.Principal, id, ifMatch string) (WorldPreferences, *ServiceError) {
	if err := s.requireActor(actor); err != nil {
		return WorldPreferences{}, err
	}
	if !validateUUID(id) {
		return WorldPreferences{}, badRequest("invalid_world_id", "World ID must be a valid UUID.")
	}
	expected, svcErr := parseRequiredIfMatch(ifMatch)
	if svcErr != nil {
		return WorldPreferences{}, svcErr
	}

	world, svcErr := s.preferencesWorld(ctx, actor, id)
	if svcErr != nil {
		return WorldPreferences{}, svcErr
	}
	if svcErr := s.authorizePreferencesMutation(ctx, actor, world); svcErr != nil {
		return WorldPreferences{}, svcErr
	}

	current := effectivePreferences(world.Preferences)
	defaults := DefaultPreferences()
	changed := changedPreferencePaths(current, defaults)
	if len(changed) == 0 {
		// Resetting an already-default configuration is idempotent and returns
		// the canonical current representation, even if the caller's ETag is
		// stale. If-Match is still required to reach this mutation endpoint.
		return preferencesResource(world), nil
	}
	if !expected.matches(world.Version) {
		return WorldPreferences{}, preconditionFailed(world.Version)
	}

	now := s.now().UTC()
	updated := cloneWorld(world)
	updated.Preferences = defaults
	updated.PreferencesUpdatedAt = now
	updated.UpdatedAt = now
	updated.Version = world.Version + 1
	audit := AuditEntry{
		ID:            s.newID(),
		ActorID:       normalizeID(actor.AccountID),
		WorldID:       updated.ID,
		Action:        EventWorldPreferencesReset,
		ChangedFields: changed,
		CorrelationID: httpx.CorrelationID(ctx),
		OccurredAt:    now,
	}
	if err := s.repo.Update(ctx, updated, world.Version, audit); err != nil {
		if errors.Is(err, ErrVersionConflict) {
			if latest, getErr := s.repo.Get(ctx, updated.ID); getErr == nil {
				return WorldPreferences{}, preconditionFailed(latest.Version)
			}
		}
		return WorldPreferences{}, mapRepoError(err)
	}
	s.publish(ctx, EventWorldPreferencesReset, updated, actor.AccountID, changed, now)
	return preferencesResource(updated), nil
}
