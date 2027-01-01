export interface CanvasSurfaceController {
	replaceScene(
		scene: import('#lib/api/canvases.ts').CanvasScene,
		cardNames?: Record<string, string>
	): void;
	addText(): void;
	addShape(): void;
	addEllipse(): void;
	addLine(): void;
	addFrame(): void;
	addCard(cardId: string, label: string): void;
	addImage(mediaId: string, altText: string): void;
	groupSelected(): void;
	ungroupSelected(): void;
	setReadOnly(value: boolean): void;
	activateDraw(): void;
	selectElement(elementId: string): void;
}
