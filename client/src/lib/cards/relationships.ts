import { CardApiError } from '#lib/api/cards.ts';
import { cardErrorText } from '#lib/cards/errors.ts';
import type { RelationshipInput } from '#lib/api/relationships.ts';

export function validateRelationship(
	input: RelationshipInput,
	sourceCardId: string
): Record<string, string> {
	const errors: Record<string, string> = {};
	if (!input.targetCardId) errors.targetCardId = 'Choose a Card.';
	else if (input.targetCardId === sourceCardId)
		errors.targetCardId = 'Choose a different Card. Self-links are not allowed.';
	if (!input.type.trim() || Array.from(input.type.trim()).length > 100)
		errors.type = 'Enter a relationship label of 1–100 characters.';
	if (!['directed', 'undirected'].includes(input.direction))
		errors.direction = 'Choose a direction.';
	if (Array.from(input.description ?? '').length > 2000)
		errors.description = 'Use no more than 2,000 characters.';
	return errors;
}

export function relationshipError(error: unknown) {
	const fields: Record<string, string> = {};
	const messages = [cardErrorText(error)];
	if (error instanceof CardApiError) {
		for (const field of error.fieldErrors) {
			if (['targetCardId', 'type', 'direction', 'description'].includes(field.field))
				fields[field.field] = [fields[field.field], field.message].filter(Boolean).join(' ');
			else messages.push(field.message);
		}
	}
	return { fields, message: [...new Set(messages)].join(' ') };
}
