import { execFileSync } from 'node:child_process';
import { cpSync, mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { join } from 'node:path';
import { tmpdir } from 'node:os';
import { once } from 'node:events';
import { start, chrome } from './chrome.mjs';
import { workspaceJourney, resumeWorkspace } from './workspace.mjs';

import { seedReview, openReview } from './review.mjs';
import { stage, acceptStale } from './corpus.mjs';
import { screeningJourney, resumeScreening } from './screening.mjs';
function browserUI(intent) {
    const wait = async (predicate, description) => {
        for (let i = 0; i < 100; i++) {
            const value = predicate();
            if (value) return value;
            await new Promise((resolve) => setTimeout(resolve, 80));
        }
        throw Error('Timed out: ' + description);
    };
    const button = (label) =>
        [...document.querySelectorAll('button')].find(
            (el) =>
                el.getClientRects().length &&
                (el.getAttribute('aria-label') === label ||
                    el.innerText.trim() === label ||
                    el.querySelector(':scope > span:first-child')?.textContent.trim() === label),
        );
    const click = async (label) => {
        const el = await wait(() => {
            const b = button(label);
            return b && !b.disabled && b;
        }, 'click ' + label);
        el.click();
    };
    const fill = async (el, value) => {
        if (!el) throw Error('Missing form field');
        Object.getOwnPropertyDescriptor(Object.getPrototypeOf(el), 'value').set.call(el, value);
        el.dispatchEvent(new Event(el.matches('select') ? 'change' : 'input', { bubbles: true }));
    };
    return { wait, button, click, fill, document, intent };
}

const root = mkdtempSync(join(tmpdir(), 'nexus-browser-'));
const children = [];
let browser, active;
const intent = JSON.parse(readFileSync('internal/inception/testdata/native-unrestricted.intent.json', 'utf8'));
async function run(tab, fn, ...args) {
    active = tab;
    return tab.evaluate(
        '(' +
            fn.toString() +
            ')((' +
            browserUI.toString() +
            ')(' +
            JSON.stringify(intent) +
            '),...' +
            JSON.stringify(args) +
            ')',
    );
}

try {
    const exe = join(root, 'nexus.exe');
    cpSync('resources/views', join(root, 'resources/views'), { recursive: true });
    execFileSync('go', ['build', '-mod=readonly', '-o', exe, '.'], { stdio: 'inherit', windowsHide: true });
    execFileSync(process.execPath, ['node_modules/vite-plus/bin/vp', 'build', '--outDir', join(root, 'public/build')], {
        stdio: ['ignore', 'ignore', 'inherit'],
        windowsHide: true,
    });
    const launch = await start(
        exe,
        ['research:serve'],
        {
            cwd: root,
            env: {
                ...process.env,
                NEXUS_DATA_ROOT: join(root, 'data'),
                NEXUS_DISCOVERY: 'offline',
                NEXUS_RESEARCH_PORT: '0',
            },
        },
        'stdout',
        /Nexus research UI: (http:\/\/127\.0\.0\.1:\d+\/research\/launch#\S+)/,
        children,
    );
    const url = new URL('/research', launch).href;
    browser = await chrome(root, children);
    const a = await browser.tab();
    await a.navigate(launch);
    const saved = await run(a, workspaceJourney);
    await a.navigate(url);
    await run(a, resumeWorkspace, saved);
    console.log('PASS workspace: saved title survived reopening');
    const ids = await run(a, seedReview);
    await a.navigate(url);
    await run(a, openReview, ids, 'corpus');
    await run(a, stage, 1, 4);
    const b = await browser.tab();
    await b.navigate(url);
    await run(b, openReview, ids, 'corpus');
    await run(b, stage, 5, 5);
    await run(a, acceptStale, ids);
    console.log('PASS corpus: stale acceptance refused, five studies frozen on new click');
    const votes = await run(a, screeningJourney);
    await a.navigate(url);
    await run(a, openReview, ids, 'screening');
    const { selected, expected } = await run(a, resumeScreening, votes);
    console.log('PASS screening: same batch, three original votes and two pending studies');
    if (!selected || !expected || selected !== expected)
        throw Error('NS-015: expected ' + expected + ' on resume, saw ' + selected);
} catch (e) {
    console.error(e.message);
    if (active && !e.message.startsWith('NS-015'))
        console.error(await active.evaluate('document.body.innerText.slice(0,1400)').catch(() => ''));
    process.exitCode = 1;
} finally {
    browser?.close();
    for (const child of children.reverse()) {
        if (child.pid && child.exitCode === null && child.signalCode === null) {
            const exited = once(child, 'exit');
            child.kill();
            await exited;
        }
    }
    rmSync(root, { recursive: true, force: true, maxRetries: 8, retryDelay: 150 });
}
