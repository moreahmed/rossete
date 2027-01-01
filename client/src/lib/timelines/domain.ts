import {
	TimelineApiError,
	type Calendar,
	type EraInput,
	type Timeline,
	type TimelineDate,
	type TimelineEntry
} from '#lib/api/timelines.ts';

export const earthCalendar = (): Calendar => ({
	kind: 'earth',
	name: 'Earth',
	hoursPerDay: 24,
	leapYearRule: 'gregorian',
	months: [
		'January',
		'February',
		'March',
		'April',
		'May',
		'June',
		'July',
		'August',
		'September',
		'October',
		'November',
		'December'
	].map((name, i) => ({ name, days: [31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31][i] }))
});
export const genericCalendar = (): Calendar => ({
	kind: 'generic',
	name: 'Generic 12 × 30',
	hoursPerDay: 24,
	months: Array.from({ length: 12 }, (_, i) => ({ name: `Month ${i + 1}`, days: 30 }))
});
export const isLeapYear = (year: number) =>
	year % 4 === 0 && (year % 100 !== 0 || year % 400 === 0);
export const daysInMonth = (calendar: Calendar, year: number, month: number) =>
	calendar.kind === 'earth' && month === 2 && isLeapYear(year)
		? 29
		: (calendar.months[month - 1]?.days ?? 0);
export function dateLabel(
	date: TimelineDate,
	timeline: Pick<Timeline, 'calendar' | 'eras'>
): string {
	const era = timeline.eras.find((entry) => entry.id === date.eraId);
	return [
		era?.name,
		`${date.year}${era?.suffix ? ` ${era.suffix}` : ''}`,
		date.precision !== 'year' ? (timeline.calendar.months[(date.month ?? 0) - 1]?.name ?? '?') : '',
		['day', 'hour'].includes(date.precision) ? `day ${date.day}` : '',
		date.precision === 'hour' ? `hour ${date.hour}` : '',
		`(${date.precision} precision)`
	]
		.filter(Boolean)
		.join(' · ');
}
export function validateDate(
	date: TimelineDate,
	calendar: Calendar,
	eras: EraInput[],
	mode: string
): string {
	if (!Number.isInteger(date.year) || Math.abs(date.year) > 999999)
		return 'Enter a whole year from -999999 to 999999.';
	if (!['year', 'month', 'day', 'hour'].includes(date.precision)) return 'Select a date precision.';
	if (mode === 'cyclical') {
		const era = eras.find((entry) => entry.id === date.eraId);
		if (!era || date.year < era.startYear || date.year > era.endYear)
			return 'Choose an Era and a year within its inclusive range.';
	} else if (date.eraId) return 'Linear dates cannot refer to an Era.';
	if (
		date.precision !== 'year' &&
		(!Number.isInteger(date.month) ||
			!date.month ||
			date.month < 1 ||
			date.month > calendar.months.length)
	)
		return 'Choose a month in this calendar.';
	if (
		['day', 'hour'].includes(date.precision) &&
		(!Number.isInteger(date.day) ||
			!date.day ||
			date.day < 1 ||
			date.day > daysInMonth(calendar, date.year, date.month ?? 0))
	)
		return 'Enter a valid day in the selected month.';
	if (
		date.precision === 'hour' &&
		(!Number.isInteger(date.hour) ||
			date.hour == null ||
			date.hour < 0 ||
			date.hour >= calendar.hoursPerDay)
	)
		return `Enter a whole hour from 0 to ${calendar.hoursPerDay - 1}.`;
	if (
		(date.precision === 'year' && date.month != null) ||
		(['year', 'month'].includes(date.precision) && date.day != null) ||
		(date.precision !== 'hour' && date.hour != null)
	)
		return 'Remove fields finer than the selected precision.';
	return '';
}
export function validateCalendar(calendar: Calendar): Record<string, string> {
	const errors: Record<string, string> = {};
	if (!calendar.name.trim()) errors['calendar.name'] = 'Name this calendar.';
	if (
		!Number.isInteger(calendar.hoursPerDay) ||
		calendar.hoursPerDay < 1 ||
		calendar.hoursPerDay > 1000
	)
		errors['calendar.hoursPerDay'] = 'Use 1–1000 hours per day.';
	if (calendar.months.length < 1 || calendar.months.length > 24)
		errors['calendar.months'] = 'Use 1–24 months.';
	const names = new Set<string>();
	calendar.months.forEach((month, i) => {
		const name = month.name.trim().normalize('NFKC').toLocaleLowerCase();
		if (!name || names.has(name)) errors[`calendar.months[${i}].name`] = 'Use a unique month name.';
		names.add(name);
		if (!Number.isInteger(month.days) || month.days < 1 || month.days > 999)
			errors[`calendar.months[${i}].days`] = 'Use 1–999 days.';
	});
	return errors;
}
function linearInstant(date: TimelineDate, calendar: Calendar, end: boolean): number {
	const yearDays = calendar.months.reduce((sum, month) => sum + month.days, 0);
	const leapDaysBefore = (year: number) =>
		Math.floor((year - 1) / 4) - Math.floor((year - 1) / 100) + Math.floor((year - 1) / 400);
	const start = (year: number) =>
		(year * yearDays + (calendar.kind === 'earth' ? leapDaysBefore(year) : 0)) *
		calendar.hoursPerDay;
	if (date.precision === 'year') return end ? start(date.year + 1) - 1 : start(date.year);
	let days = 0;
	for (let month = 1; month < (date.month ?? 1); month++)
		days += daysInMonth(calendar, date.year, month);
	const base = start(date.year) + days * calendar.hoursPerDay;
	if (date.precision === 'month')
		return (
			base +
			(end ? daysInMonth(calendar, date.year, date.month ?? 1) * calendar.hoursPerDay - 1 : 0)
		);
	const day = base + ((date.day ?? 1) - 1) * calendar.hoursPerDay;
	return day + (date.precision === 'hour' ? (date.hour ?? 0) : end ? calendar.hoursPerDay - 1 : 0);
}
export function instant(
	date: TimelineDate,
	timeline: Pick<Timeline, 'calendar' | 'eras' | 'timeMode'>,
	end = false
): number {
	const base = linearInstant(date, timeline.calendar, end);
	if (timeline.timeMode !== 'cyclical') return base;
	const eras = [...timeline.eras].sort(
		(a, b) => a.position - b.position || a.id.localeCompare(b.id)
	);
	let offset = 0;
	for (const era of eras) {
		const first = linearInstant(
			{ year: era.startYear, precision: 'year' },
			timeline.calendar,
			false
		);
		if (era.id === date.eraId) return offset + base - first;
		offset +=
			linearInstant({ year: era.endYear, precision: 'year' }, timeline.calendar, true) - first + 1;
	}
	return base;
}
export const entryStart = (entry: TimelineEntry) =>
	entry.kind === 'age' ? entry.startDate : entry.date;
export function chronological(entries: TimelineEntry[], timeline: Timeline): TimelineEntry[] {
	return [...entries].sort(
		(a, b) =>
			instant(entryStart(a), timeline) - instant(entryStart(b), timeline) ||
			a.displayOrder - b.displayOrder ||
			a.id.localeCompare(b.id)
	);
}
export function timelineError(error: unknown): {
	message: string;
	fields: Record<string, string>;
	stale: boolean;
} {
	if (!(error instanceof TimelineApiError))
		return {
			message: 'An unexpected error occurred. Your draft is kept. Try again.',
			fields: {},
			stale: false
		};
	const fields: Record<string, string> = {};
	for (const entry of error.fieldErrors)
		fields[entry.field] = [fields[entry.field], entry.message].filter(Boolean).join(' ');
	return {
		message:
			error.message +
			(error.retryAfterSeconds !== null ? ` Retry in ${error.retryAfterSeconds} seconds.` : ''),
		fields,
		stale: [412, 428].includes(error.status)
	};
}
export const TIMELINES_CHANGED = 'rossete:timelines-changed';
export function notifyTimelines(worldId: string, timelineId?: string) {
	window.dispatchEvent(new CustomEvent(TIMELINES_CHANGED, { detail: { worldId, timelineId } }));
}
