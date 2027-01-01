import { defineConfig } from '@playwright/test';
import base from './playwright.sync-browser.config';

export default defineConfig({
	...base,
	testMatch: '**/worlds/worlds.e2e.ts',
	grep: /ROS-010|ROS-012|ROS-013|ROS-053 automatically saves block/
});
