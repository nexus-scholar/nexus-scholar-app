import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { cpSync, mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createInterface } from 'node:readline';
import { test as base } from 'playwright/test';

function launchURL(server) {
    return new Promise((resolve, reject) => {
        const timer = setTimeout(() => reject(Error('Local server startup timed out')), 20000);
        server.once('error', fail);
        server.once('exit', (code) => fail(Error('Local server exited with code ' + code)));
        function fail(error) {
            clearTimeout(timer);
            reject(error);
        }
        // The one-time launch URL stays in memory and must never appear in test logs.
        createInterface({ input: server.stdout }).on('line', (line) => {
            const match = /^Nexus research UI: (http:\/\/127\.0\.0\.1:\d+\/research\/launch#\S+)$/.exec(line);
            if (match) {
                clearTimeout(timer);
                resolve(match[1]);
            }
        });
    });
}

export const test = base.extend({
    build: [
        async ({ browser }, use) => {
            console.log('Testing with ' + browser.browserType().name() + ' ' + browser.version());
            const root = mkdtempSync(join(tmpdir(), 'nexus-build-'));
            try {
                const exe = join(root, process.platform === 'win32' ? 'nexus.exe' : 'nexus');
                cpSync('resources/views', join(root, 'resources/views'), { recursive: true });
                execFileSync('go', ['build', '-mod=readonly', '-o', exe, '.'], { stdio: 'inherit', windowsHide: true });
                execFileSync(
                    process.execPath,
                    ['node_modules/vite-plus/bin/vp', 'build', '--outDir', join(root, 'public/build'), '--emptyOutDir'],
                    { stdio: ['ignore', 'ignore', 'inherit'], windowsHide: true },
                );
                await use({ root, exe });
            } finally {
                rmSync(root, { recursive: true, force: true, maxRetries: 5 });
            }
        },
        { scope: 'worker', timeout: 120000 },
    ],
    app: async ({ build, page }, use) => {
        const data = mkdtempSync(join(tmpdir(), 'nexus-data-'));
        const server = spawn(build.exe, ['research:serve'], {
            cwd: build.root,
            windowsHide: true,
            stdio: ['ignore', 'pipe', 'inherit'],
            env: { ...process.env, NEXUS_DATA_ROOT: data, NEXUS_DISCOVERY: 'offline', NEXUS_RESEARCH_PORT: '0' },
        });
        try {
            const launch = await launchURL(server);
            await page.goto(launch);
            await page.waitForURL(new URL('/research', launch).href);
            await page.getByLabel('Select workspace').waitFor();
            await use(page);
        } finally {
            if (server.pid && server.exitCode === null && server.signalCode === null) {
                const exit = once(server, 'exit');
                server.kill();
                await exit;
            }
            rmSync(data, { recursive: true, force: true, maxRetries: 5 });
        }
    },
});
