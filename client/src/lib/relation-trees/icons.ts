const glyphs: Record<string, string> = {
	star: '★',
	heart: '♥',
	crown: '♛',
	person: '♙',
	group: '♟',
	home: '⌂',
	place: '⌖',
	link: '↔',
	arrow: '➜',
	shield: '◆',
	book: '▣',
	circle: '●',
	diamond: '◇'
};

export function iconLabel(key: string | null | undefined): string {
	if (!key) return '';
	return glyphs[key.toLowerCase()] ?? `◇ ${key}`;
}
