import { expect } from 'playwright/test';
import { test } from './fixtures.mjs';

// The reader is real UI; raster and API are synthetic so no research content is stored.
test('private draft never transfers to another area or evidence', async ({ app }) => {
    let savedNote;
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
                    width: 100,
                    evidence: '',
                    note: '',
                },
            });
        if (action === 'render')
            return route.fulfill({
                json: { frame: 'frame', image: png, width: 100, height: 100, min_width: 50, max_width: 150 },
            });
        if (action === 'save') {
            savedNote = route.request().postDataJSON().note;
            return route.fulfill({ json: { id: 'saved' } });
        }
        return route.fulfill({ json: {} });
    });
    await app.goto(new URL('/research/reader', app.url()).href);
    await app.getByLabel('Local PDF path').fill('C:\\synthetic.pdf');
    await app.getByRole('button', { name: 'Open PDF', exact: true }).click();
    const image = app.getByAltText('PDF page 1');
    await image.evaluate((el) => {
        el.style.width = '400px';
        el.style.height = '400px';
    });
    const draw = async (offset = 40) => {
        await app.getByRole('button', { name: 'Mark area' }).click();
        const b = await image.boundingBox();
        await app.mouse.move(b.x + offset, b.y + offset);
        await app.mouse.down();
        await app.mouse.move(b.x + offset + 80, b.y + offset + 80);
        await app.mouse.up();
    };
    await draw();
    await app.getByRole('button', { name: 'Add private note' }).click();
    await app.getByLabel('Private note').fill('passage A');
    app.once('dialog', (dialog) => dialog.dismiss());
    await app.getByRole('button', { name: 'Next page' }).click();
    await expect(app.getByLabel('Private note')).toHaveValue('passage A');
    app.once('dialog', (dialog) => dialog.dismiss());
    await app.getByRole('button', { name: 'Close note' }).click();
    await expect(app.getByLabel('Private note')).toHaveValue('passage A');
    app.once('dialog', (dialog) => dialog.accept());
    await app.getByRole('button', { name: 'Close note' }).click();
    app.once('dialog', (dialog) => dialog.accept());
    await draw(190);
    await app.getByRole('button', { name: 'Add private note' }).click();
    await expect(app.getByLabel('Private note')).toHaveValue('');
    await app.getByLabel('Private note').fill('passage B');
    app.once('dialog', (dialog) => dialog.accept());
    await app.getByRole('button', { name: 'Next page' }).click();
    await expect(app.getByText('Temporary: this PDF is not in your library.')).toBeVisible();
    await app.getByRole('button', { name: 'Previous page' }).click();
    await image.evaluate((el) => {
        el.style.width = '400px';
        el.style.height = '400px';
    });
    await draw();
    await app.getByRole('button', { name: 'Add private note' }).click();
    await expect(app.getByLabel('Private note')).toHaveValue('');
    await app.getByLabel('Private note').fill('unsaved passage C');
    app.once('dialog', (dialog) => dialog.accept());
    await app.getByRole('button', { name: 'Close note' }).click();
    await app.getByRole('button', { name: 'Save evidence', exact: true }).click();
    await expect.poll(() => savedNote).toBe('');
    await expect(app.getByText('Saved to your personal library.', { exact: true })).toBeVisible();
});

test('starting another area hides the saved note and canceled marks cannot be saved', async ({ app }) => {
    const png = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/aWQAAAAASUVORK5CYII=';
    await app.route('**/api/v1/research/reader/**', async (route) => {
        const action = new URL(route.request().url()).pathname.split('/').pop();
        if (action === 'library')
            return route.fulfill({
                json: { items: [{ id: 'a', name: 'synthetic.pdf', page: 1, note: 'saved note A' }] },
            });
        if (action === 'reopen')
            return route.fulfill({
                json: {
                    session: 'synthetic',
                    name: 'synthetic.pdf',
                    pages: 1,
                    page: 1,
                    width: 100,
                    evidence: 'a',
                    note: 'saved note A',
                },
            });
        if (action === 'render')
            return route.fulfill({
                json: {
                    frame: 'frame',
                    image: png,
                    width: 100,
                    height: 100,
                    min_width: 50,
                    max_width: 150,
                    selection: [10, 10, 40, 40],
                },
            });
        return route.fulfill({ json: {} });
    });
    await app.goto(new URL('/research/reader', app.url()).href);
    await app.getByText('Personal library (1)').click();
    const reopen = app.getByRole('button', { name: 'Reopen', exact: true });
    await reopen.click();
    await expect(app.getByText('Private note: saved note A')).toBeVisible();
    await expect(app.getByLabel('Selected area')).toBeVisible();
    const image = app.getByAltText('PDF page 1');
    await image.evaluate((el) => {
        el.style.width = '400px';
        el.style.height = '400px';
    });
    await app.getByRole('button', { name: 'Mark area' }).click();
    await expect(app.getByText('Private note: saved note A')).toHaveCount(0);
    await expect(app.getByLabel('Selected area')).toHaveCount(0);
    const bounds = await image.boundingBox();
    await app.mouse.move(bounds.x + 190, bounds.y + 190);
    await app.mouse.down();
    await image.dispatchEvent('pointercancel', { pointerId: 1, isPrimary: true });
    await app.mouse.up();
    await expect(app.getByRole('button', { name: 'Save evidence', exact: true })).toHaveCount(0);
    await expect(app.getByText('Unsaved selection.')).toHaveCount(0);
    await app.mouse.move(bounds.x + 190, bounds.y + 190);
    await app.mouse.down();
    await app.mouse.move(bounds.x + 270, bounds.y + 270);
    await app.mouse.up();
    await app.getByRole('button', { name: 'Add private note' }).click();
    await expect(app.getByLabel('Private note')).toHaveValue('');
    app.once('dialog', (dialog) => dialog.accept());
    await reopen.click();
    await expect(app.getByText('Private note: saved note A')).toBeVisible();
    await expect(app.getByLabel('Selected area')).toBeVisible();
});
