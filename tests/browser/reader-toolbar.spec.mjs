import { expect } from 'playwright/test';
import { test } from './fixtures.mjs';

test('reader presents contextual note actions and hides bars while scrolling down', async ({ app }) => {
    const png = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/aWQAAAAASUVORK5CYII=';
    await app.route('**/api/v1/research/reader/**', async (route) => {
        const action = new URL(route.request().url()).pathname.split('/').pop();
        if (action === 'library') return route.fulfill({ json: { items: [] } });
        if (action === 'open')
            return route.fulfill({
                json: {
                    session: 'synthetic',
                    name: 'synthetic.pdf',
                    pages: 1234,
                    page: 1232,
                    width: 900,
                    evidence: '',
                    note: '',
                },
            });
        if (action === 'render')
            return route.fulfill({
                json: { frame: 'frame', image: png, width: 900, height: 1500, min_width: 600, max_width: 1500 },
            });
        return route.fulfill({ json: {} });
    });
    await app.goto(new URL('/research/reader', app.url()).href);
    await app.getByLabel('Local PDF path').fill('C:\\synthetic.pdf');
    await app.getByRole('button', { name: 'Open PDF', exact: true }).click();
    const stage = app.getByLabel('PDF page canvas');
    const bars = app.getByLabel('Reader controls');
    const image = app.getByAltText('PDF page 1232');
    await expect(stage).toBeVisible();
    await image.evaluate((el) => {
        el.style.height = '1500px';
    });
    await app.getByRole('button', { name: 'Mark area' }).click();
    const box = await image.boundingBox();
    await app.mouse.move(box.x + 100, box.y + 100);
    await app.mouse.down();
    await app.mouse.move(box.x + 250, box.y + 170);
    await app.mouse.up();
    const actions = app.getByRole('toolbar', { name: 'Selection actions' });
    await expect(actions).toBeVisible();
    await actions.getByRole('button', { name: 'Note', exact: true }).click();
    await expect(app.getByRole('complementary', { name: 'Note editor' })).toBeVisible();
    await app.getByLabel('Private note').fill('draft attached to this area');
    app.once('dialog', (dialog) => dialog.dismiss());
    await app.getByRole('button', { name: 'My library' }).click();
    await expect(app.getByLabel('Private note')).toHaveValue('draft attached to this area');
    await stage.evaluate((el) => {
        el.scrollTop = 400;
        el.dispatchEvent(new Event('scroll'));
    });
    await expect(bars).toHaveAttribute('data-hidden', 'true');
    await stage.evaluate((el) => {
        el.scrollTop = 150;
        el.dispatchEvent(new Event('scroll'));
    });
    await expect(bars).toHaveAttribute('data-hidden', 'false');
    await expect(app.getByLabel('Private note')).toHaveValue('draft attached to this area');
    app.once('dialog', (dialog) => dialog.accept());
    await app.getByRole('button', { name: 'Next page' }).click();
    await app.getByAltText('PDF page 1233').evaluate((el) => {
        el.style.height = '1500px';
    });
    await stage.evaluate((el) => {
        el.scrollTop = 500;
        el.dispatchEvent(new Event('scroll'));
    });
    await expect(bars).toHaveAttribute('data-hidden', 'true');
    await expect
        .poll(async () => {
            const rect = await bars.boundingBox();
            return rect.y + rect.height;
        })
        .toBeLessThanOrEqual(1);
    await app.setViewportSize({ width: 900, height: 844 });
    await stage.evaluate((el) => {
        el.scrollTop = 0;
        el.dispatchEvent(new Event('scroll'));
    });
    const image2 = app.getByAltText('PDF page 1233');
    for (const side of ['left', 'right']) {
        await app.getByRole('button', { name: 'Mark area' }).click();
        const rect = await image2.boundingBox();
        const x1 = side === 'left' ? rect.x + 4 : rect.x + rect.width - 100;
        const x2 = side === 'left' ? rect.x + 100 : rect.x + rect.width - 4;
        await app.mouse.move(x1, rect.y + 80);
        await app.mouse.down();
        await app.mouse.move(x2, rect.y + 150);
        await app.mouse.up();
        const menu = await actions.boundingBox();
        expect(menu.x).toBeGreaterThanOrEqual(0);
        expect(menu.x + menu.width).toBeLessThanOrEqual(900);
        await app.getByRole('button', { name: 'Dismiss selection' }).click();
    }
    for (const width of [320, 375, 390, 501, 520, 600]) {
        await app.setViewportSize({ width, height: 844 });
        await stage.evaluate((el) => {
            el.scrollTop = 0;
            el.dispatchEvent(new Event('scroll'));
        });
        await expect(bars).toHaveAttribute('data-hidden', 'false');
        const nav = app.getByRole('navigation', { name: 'PDF controls' });
        expect(await nav.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);
        for (const button of await nav.getByRole('button').all()) {
            const box = await button.boundingBox();
            expect(box.x).toBeGreaterThanOrEqual(0);
            expect(box.x + box.width).toBeLessThanOrEqual(width);
        }
    }
    await app.getByRole('button', { name: 'Mark area' }).click();
    await app.getByRole('button', { name: 'Mark area' }).click();
    await expect(app.getByRole('button', { name: 'Mark area' })).toHaveAttribute('aria-pressed', 'false');
    await app.getByRole('button', { name: 'Mark area' }).click();
    await image2.focus();
    await image2.press('Enter');
    await image2.press('Shift+ArrowRight');
    await image2.press('Shift+ArrowDown');
    await image2.press('Enter');
    await expect(actions).toBeVisible();
});

test('keyboard region marking keeps the cursor and actions visible on a short canvas', async ({ app }) => {
    await app.setViewportSize({ width: 1250, height: 650 });
    const png = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/aWQAAAAASUVORK5CYII=';
    let savedCoordinates;
    await app.route('**/api/v1/research/reader/**', async (route) => {
        const action = new URL(route.request().url()).pathname.split('/').pop();
        if (action === 'library') return route.fulfill({ json: { items: [] } });
        if (action === 'open')
            return route.fulfill({
                json: {
                    session: 'synthetic',
                    name: 'synthetic.pdf',
                    pages: 2,
                    page: 1,
                    width: 900,
                    evidence: '',
                    note: '',
                },
            });
        if (action === 'save') {
            savedCoordinates = route.request().postDataJSON();
            return route.fulfill({ json: { id: 'saved' } });
        }
        if (action === 'render') {
            const width = route.request().postDataJSON().width;
            return route.fulfill({
                json: { frame: 'frame', image: png, width, height: width * 2, min_width: 600, max_width: 1500 },
            });
        }
        return route.fulfill({ json: {} });
    });
    await app.goto(new URL('/research/reader', app.url()).href);
    await app.getByLabel('Local PDF path').fill('C:\\synthetic.pdf');
    await app.getByRole('button', { name: 'Open PDF', exact: true }).click();
    await app.getByRole('button', { name: 'Next page' }).click();
    await app.getByRole('button', { name: 'Zoom in' }).click();
    await expect(app.getByText('117%', { exact: true })).toBeVisible();
    const image = app.getByAltText('PDF page 2');
    await image.evaluate((el) => {
        el.style.height = '1800px';
    });
    const stage = app.getByLabel('PDF page canvas');
    const controls = app.getByLabel('Reader controls');
    const cursor = app.locator('.reader-cursor');
    const assertCursorVisible = async () => {
        await expect
            .poll(async () => {
                const [point, canvas, chrome] = await Promise.all([
                    cursor.boundingBox(),
                    stage.boundingBox(),
                    controls.boundingBox(),
                ]);
                return (
                    point &&
                    point.y >= Math.max(canvas.y, chrome.y + chrome.height) &&
                    point.y + point.height <= canvas.y + canvas.height &&
                    point.x >= canvas.x &&
                    point.x + point.width <= canvas.x + canvas.width
                );
            })
            .toBe(true);
    };
    await app.getByRole('button', { name: 'Mark area' }).click();
    await image.focus();
    await assertCursorVisible();
    for (let n = 0; n < 35; n++) await image.press('Shift+ArrowDown');
    await assertCursorVisible();
    await image.press('Enter');
    await image.press('Shift+ArrowRight');
    await image.press('Shift+ArrowDown');
    await image.press('Enter');
    const actions = app.getByRole('toolbar', { name: 'Selection actions' });
    await expect(actions).toBeVisible();
    await app.keyboard.press('Tab');
    await expect(actions.getByRole('button', { name: 'Note', exact: true })).toBeFocused();
    await app.keyboard.press('Tab');
    await expect(actions.getByRole('button', { name: 'Save evidence', exact: true })).toBeFocused();
    await expect.poll(() => app.evaluate(() => window.scrollY)).toBe(0);
    await app.keyboard.press('Enter');
    await expect
        .poll(
            () =>
                savedCoordinates && [
                    savedCoordinates.x1,
                    savedCoordinates.y1,
                    savedCoordinates.x2,
                    savedCoordinates.y2,
                ],
        )
        .toEqual([525, 1400, 535, 1410]);
    await expect(app.getByText('Saved to your personal library.', { exact: true })).toBeVisible();
    await app.setViewportSize({ width: 390, height: 650 });
    for (const percent of ['133%', '150%', '167%']) {
        await app.getByRole('button', { name: 'Zoom in' }).click();
        await expect(app.getByText(percent, { exact: true })).toBeVisible();
    }
    await image.evaluate((el) => {
        el.style.height = el.getBoundingClientRect().width * 2 + 'px';
    });
    await app.getByRole('button', { name: 'Mark area' }).click();
    await image.focus();
    for (let n = 0; n < 60; n++) await image.press('Shift+ArrowRight');
    await expect.poll(() => stage.evaluate((el) => el.scrollLeft)).toBeGreaterThan(0);
    await assertCursorVisible();
    for (let n = 0; n < 35; n++) await image.press('Shift+ArrowUp');
    await assertCursorVisible();
    await stage.evaluate((el) => {
        el.scrollTop += 200;
        el.dispatchEvent(new Event('scroll'));
    });
    await expect(controls).toHaveAttribute('data-hidden', 'true');
    await stage.evaluate((el) => {
        el.scrollTop -= 100;
        el.dispatchEvent(new Event('scroll'));
    });
    await expect(controls).toHaveAttribute('data-hidden', 'false');
    await assertCursorVisible();
});

async function openPointerFixture(app) {
    const png = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/aWQAAAAASUVORK5CYII=';
    await app.route('**/api/v1/research/reader/**', async (route) => {
        const action = new URL(route.request().url()).pathname.split('/').pop();
        if (action === 'library') return route.fulfill({ json: { items: [] } });
        if (action === 'open')
            return route.fulfill({
                json: {
                    session: 'synthetic',
                    name: 'synthetic.pdf',
                    pages: 2,
                    page: 1,
                    width: 900,
                    evidence: '',
                    note: '',
                },
            });
        if (action === 'save') return route.fulfill({ json: { id: 'saved' } });
        if (action === 'render') {
            const width = route.request().postDataJSON().width;
            return route.fulfill({
                json: { frame: 'frame', image: png, width, height: width * 2, min_width: 600, max_width: 1500 },
            });
        }
        return route.fulfill({ json: {} });
    });
    await app.goto(new URL('/research/reader', app.url()).href);
    await app.getByLabel('Local PDF path').fill('C:\\synthetic.pdf');
    await app.getByRole('button', { name: 'Open PDF', exact: true }).click();
    await expect(app.getByAltText('PDF page 1')).toBeVisible();
}

test('opening a replacement PDF blocks keyboard marking on the old page', async ({ app }) => {
    await openPointerFixture(app);
    const pending = Promise.withResolvers();
    await app.route('**/api/v1/research/reader/open', async (route) => {
        await pending.promise;
        await route.fulfill({
            json: { session: 'next', name: 'second.pdf', pages: 2, page: 2, width: 900, evidence: '', note: '' },
        });
    });
    await app.getByRole('button', { name: 'Mark area' }).click();
    await app.getByRole('button', { name: 'Open file' }).click();
    await app.getByLabel('Local PDF path').fill('C:\\second.pdf');
    const open = app.getByRole('button', { name: 'Open PDF', exact: true });
    await open.click();
    try {
        await expect(open).toBeDisabled();
        const oldPage = app.getByAltText('PDF page 1');
        for (const key of ['Enter', 'Shift+ArrowRight', 'Shift+ArrowDown', 'Enter']) await oldPage.press(key);
        await expect(app.getByLabel('Selected area')).toHaveCount(0);
        await expect(app.getByRole('toolbar', { name: 'Selection actions' })).toHaveCount(0);
    } finally {
        pending.resolve();
    }
    await expect(app.getByAltText('PDF page 2')).toBeVisible();
    await expect(app.getByLabel('Selected area')).toHaveCount(0);
});

for (const owner of ['pointer', 'keyboard']) {
    test(`only the ${owner} that started the mark can finish it`, async ({ app }) => {
        await openPointerFixture(app);
        const image = app.getByAltText('PDF page 1');
        await image.evaluate((el) => {
            el.style.width = '760px';
            el.style.height = '600px';
        });
        const actions = app.getByRole('toolbar', { name: 'Selection actions' });
        await app.getByRole('button', { name: 'Mark area' }).click();
        const box = await image.boundingBox();
        if (owner === 'keyboard') await image.press('Enter');
        await app.mouse.move(box.x + 100, box.y + 100);
        await app.mouse.down();
        await app.mouse.move(box.x + 220, box.y + 220);
        await expect(image).toBeFocused();
        if (owner === 'pointer') await app.keyboard.press('Enter');
        await app.keyboard.press('Shift+ArrowRight');
        await app.keyboard.press('Shift+ArrowDown');
        await app.keyboard.press('Enter');
        if (owner === 'pointer') await expect(actions).toHaveCount(0);
        else await expect(actions).toBeVisible();

        const preview = app.getByLabel('Selected area');
        const original = await preview.boundingBox();
        for (const event of ['pointerdown', 'pointermove', 'pointerup', 'pointercancel', 'lostpointercapture']) {
            await image.dispatchEvent(event, {
                pointerId: 97,
                pointerType: 'touch',
                isPrimary: false,
                clientX: box.x + 330,
                clientY: box.y + 330,
            });
            await expect(preview).toBeVisible();
            expect(await preview.boundingBox()).toEqual(original);
        }
        await app.mouse.up();
        const saved = app.waitForRequest('**/api/v1/research/reader/save');
        await actions.getByRole('button', { name: 'Save evidence' }).click();
        expect((await saved).postDataJSON()).toMatchObject(
            owner === 'pointer' ? { x1: 118, y1: 300, x2: 261, y2: 660 } : { x1: 450, y1: 900, x2: 460, y2: 910 },
        );
    });
}

test('pointer marking does not scroll when the image receives focus', async ({ app }) => {
    await app.setViewportSize({ width: 840, height: 505 });
    await openPointerFixture(app);
    await app.getByRole('button', { name: 'Next page' }).click();
    for (const percent of ['117%', '133%', '150%', '167%']) {
        await app.getByRole('button', { name: 'Zoom in' }).click();
        await expect(app.getByText(percent, { exact: true })).toBeVisible();
    }
    const image = app.getByAltText('PDF page 2');
    await image.evaluate((el) => {
        el.style.height = el.getBoundingClientRect().width * 2 + 'px';
    });
    const stage = app.getByLabel('PDF page canvas');
    await stage.evaluate((el) => {
        el.scrollTop = 0;
        el.scrollLeft = 0;
    });
    await app.getByRole('button', { name: 'Mark area' }).click();
    const bounds = await image.boundingBox();
    await app.mouse.move(Math.max(bounds.x + 50, 100), bounds.y + 80);
    await app.mouse.down();
    await app.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))));
    expect(await stage.evaluate((el) => el.scrollTop)).toBe(0);
    await expect(app.locator('.reader-cursor')).toHaveCount(0);
    await app.mouse.move(Math.max(bounds.x + 100, 150), bounds.y + 130);
    await app.mouse.up();
    await expect(app.getByRole('toolbar', { name: 'Selection actions' })).toBeVisible();
});
