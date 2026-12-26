import { existsSync } from 'node:fs';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { join } from 'node:path';
import { createInterface } from 'node:readline';
import { setTimeout as delay } from 'node:timers/promises';

export function start(command, args, options, stream, pattern, children) {
    const child = spawn(command, args, { windowsHide: true, stdio: ['ignore', 'pipe', 'pipe'], ...options });
    children.push(child);
    return new Promise((resolve, reject) => {
        const timeout = setTimeout(() => reject(new Error('Startup timeout: ' + command)), 20000);
        child.on('error', (error) => {
            clearTimeout(timeout);
            reject(error);
        });
        child.on('exit', (code) => {
            clearTimeout(timeout);
            reject(new Error(command + ' exited during startup: ' + code));
        });
        for (const name of ['stdout', 'stderr']) {
            createInterface({ input: child[name] }).on('line', (line) => {
                const match = name === stream && pattern.exec(line);
                if (match) {
                    clearTimeout(timeout);
                    resolve(match[1]);
                } else if (name === 'stderr' && stream === 'stdout') console.error(line);
            });
        }
    });
}

export async function chrome(root, children) {
    const exe =
        process.env.CHROME_BIN ||
        [
            'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe',
            'C:/Program Files/Google/Chrome/Application/chrome.exe',
        ].find(existsSync);
    if (!exe) throw Error('Set CHROME_BIN to an installed Chromium browser executable.');
    console.log('Browser: ' + exe);
    const url = await start(
        exe,
        [
            '--headless=new',
            '--no-first-run',
            '--disable-background-networking',
            '--disable-sync',
            '--disable-default-apps',
            '--disable-background-timer-throttling',
            '--window-size=1600,1050',
            '--user-data-dir=' + join(root, 'chrome'),
            '--remote-debugging-port=0',
            'about:blank',
        ],
        {},
        'stderr',
        /DevTools listening on (ws:\/\/127\.0\.0\.1:\d+\/devtools\/browser\/\S+)/,
        children,
    );
    const socket = new WebSocket(url);
    await once(socket, 'open');
    let id = 0;
    const pending = new Map();
    socket.onmessage = ({ data }) => {
        const msg = JSON.parse(data);
        const handler = pending.get(msg.id);
        if (!handler) return;
        pending.delete(msg.id);
        handler(msg);
    };
    function send(method, params = {}, sessionId) {
        return new Promise((resolve, reject) => {
            const n = ++id;
            const timer = setTimeout(() => {
                pending.delete(n);
                reject(new Error(method + ' timeout'));
            }, 35000);
            pending.set(n, (msg) => {
                clearTimeout(timer);
                if (msg.error) reject(new Error(msg.error.message));
                else resolve(msg.result);
            });
            socket.send(JSON.stringify({ method, params, id: n, sessionId }));
        });
    }
    async function tab() {
        const { targetId } = await send('Target.createTarget', { url: 'about:blank' });
        const { sessionId } = await send('Target.attachToTarget', { targetId, flatten: true });
        async function evaluate(expression) {
            const r = await send(
                'Runtime.evaluate',
                { expression, awaitPromise: true, returnByValue: true, userGesture: true },
                sessionId,
            );
            if (r.exceptionDetails) throw Error(r.exceptionDetails.exception?.description || r.exceptionDetails.text);
            return r.result.value;
        }
        async function navigate(url) {
            await send('Page.navigate', { url }, sessionId);
            for (let i = 0; i < 160; i++) {
                try {
                    if (
                        await evaluate(
                            "location.pathname==='/research' && document.querySelector('[aria-label=\"Select workspace\"]')!==null",
                        )
                    )
                        return;
                } catch (e) {
                    if (!/context/i.test(e.message)) throw e;
                }
                await delay(100);
            }
            throw Error('Research failed to load: ' + (await evaluate('document.body.innerText.slice(0,450)')));
        }
        return { navigate, evaluate };
    }
    return { tab, close: () => socket.close() };
}
