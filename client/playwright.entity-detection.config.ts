import { defineConfig } from '@playwright/test';
import base from './playwright.sync-browser.config';

export default defineConfig({
	...base,
	testMatch: ['**/worlds/worlds.e2e.ts', '**/documents/entity-detection.e2e.ts'],
	grep: /ROS-014|ROS-013/
});
