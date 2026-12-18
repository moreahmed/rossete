-- Add account activation as a valid audit event without rewriting prior migrations.

ALTER TABLE audit_events DROP CONSTRAINT IF EXISTS audit_events_action_check;
ALTER TABLE audit_events ADD CONSTRAINT audit_events_action_check CHECK (action IN (
    'account.created',
    'account.updated',
    'account.activated',
    'account.deactivated',
    'account.reactivated'
));
