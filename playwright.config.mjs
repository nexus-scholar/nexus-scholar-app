import { existsSync, readdirSync } from 'node:fs';
import { homedir } from 'node:os';
import { dirname, join } from 'node:path';
import { chromium, defineConfig } from 'playwright/test';

// A managed Windows session can redirect LOCALAPPDATA away from the user's browser cache.
// Prefer the managed revision. Never substitute an older build in CI.
function executablePath() {
    if (process.env.CHROME_BIN) return process.env.CHROME_BIN;
    if (process.platform !== 'win32' || process.env.CI || process.env.PLAYWRIGHT_BROWSERS_PATH) return;
    const chromeDir = dirname(dirname(chromium.executablePath()));
    const shell = (folder) => join(folder, 'chrome-headless-shell-win64', 'chrome-headless-shell.exe');
    if (existsSync(shell(chromeDir.replace(/chromium-(\d+)$/, 'chromium_headless_shell-$1')))) return;
    const cache = join(homedir(), 'AppData', 'Local', 'ms-playwright');
    if (!existsSync(cache)) return;
    const builds = readdirSync(cache)
        .filter((name) => /^chromium_headless_shell-\d+$/.test(name))
        .sort((a, b) => b.localeCompare(a, 'en', { numeric: true }));
    const found = builds.find((name) => existsSync(shell(join(cache, name))));
    if (!found) return;
    if (!process.env.TEST_WORKER_INDEX) console.log('Using Windows browser cache fallback: ' + found);
    return shell(join(cache, found));
}

export default defineConfig({
    testDir: './tests/browser',
    testMatch: '**/*.spec.mjs',
    workers: 1,
    timeout: 60000,
    expect: { timeout: 8000 },
    outputDir: '.test-runs/playwright',
    reporter: 'list',
    use: {
        launchOptions: { executablePath: executablePath() },
        viewport: { width: 1600, height: 1050 },
        screenshot: 'only-on-failure',
    },
});
