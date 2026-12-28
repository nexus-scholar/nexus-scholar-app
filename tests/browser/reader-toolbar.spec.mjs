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
                    page: 1,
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
    const image = app.getByAltText('PDF page 1');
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
    await app.getByAltText('PDF page 2').evaluate((el) => {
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
    const image2 = app.getByAltText('PDF page 2');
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
    for (const width of [375, 390, 501, 520, 600]) {
        await app.setViewportSize({ width, height: 844 });
        await stage.evaluate((el) => {
            el.scrollTop = 0;
            el.dispatchEvent(new Event('scroll'));
        });
        await expect(bars).toHaveAttribute('data-hidden', 'false');
        const nav = app.getByRole('navigation', { name: 'PDF controls' });
        expect(await nav.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);
        for (const name of ['Mark area', 'Annotations', 'Close PDF']) {
            const box = await app.getByRole('button', { name, exact: true }).boundingBox();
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
