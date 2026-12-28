import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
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
    await app.getByRole('button', { name: 'Note' }).click();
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
    await app.getByRole('button', { name: 'Note' }).click();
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
    await app.getByRole('button', { name: 'Note' }).click();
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
    await app.getByRole('button', { name: 'My library' }).click();
    const reopen = app.getByRole('button', { name: 'Reopen', exact: true });
    await reopen.click();
    await expect(
        app.getByRole('complementary', { name: 'Annotations' }).getByText('saved note A', { exact: true }),
    ).toBeVisible();
    await expect(app.getByLabel('Selected area')).toBeVisible();
    const image = app.getByAltText('PDF page 1');
    await image.evaluate((el) => {
        el.style.width = '400px';
        el.style.height = '400px';
    });
    await app.getByRole('button', { name: 'Mark area' }).click();
    await expect(
        app.getByRole('complementary', { name: 'Annotations' }).getByText('saved note A', { exact: true }),
    ).toHaveCount(0);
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
    await app.getByRole('button', { name: 'Note' }).click();
    await expect(app.getByLabel('Private note')).toHaveValue('');
    await app.getByRole('button', { name: 'My library' }).click();
    app.once('dialog', (dialog) => dialog.accept());
    await reopen.click();
    await expect(
        app.getByRole('complementary', { name: 'Annotations' }).getByText('saved note A', { exact: true }),
    ).toBeVisible();
    await expect(app.getByLabel('Selected area')).toBeVisible();
});

test('pagehide releases only its own reader session', async ({ app }) => {
    const context = app.context();
    const live = new Set();
    let next = 0;
    const png = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/aWQAAAAASUVORK5CYII=';
    await context.route('**/api/v1/research/reader/**', async (route) => {
        const action = new URL(route.request().url()).pathname.split('/').pop();
        if (action === 'library') return route.fulfill({ json: { items: [] } });
        const input = route.request().postDataJSON();
        if (action === 'open') {
            if (live.size >= 8)
                return route.fulfill({ status: 429, json: { detail: { message: 'Too many readers' } } });
            const session = `session-${++next}`;
            live.add(session);
            return route.fulfill({
                json: { session, name: 'synthetic.pdf', pages: 1, page: 1, width: 100, evidence: '', note: '' },
            });
        }
        if (action === 'close') {
            live.delete(input.session);
            return route.fulfill({ json: { closed: true } });
        }
        if (action === 'render')
            return route.fulfill({
                json: { frame: 'frame', image: png, width: 100, height: 100, min_width: 50, max_width: 150 },
            });
        return route.fulfill({ json: {} });
    });
    const url = new URL('/research/reader', app.url()).href;
    async function openReader() {
        const page = await context.newPage();
        await page.goto(url);
        await page.getByLabel('Local PDF path').fill('C:\\synthetic.pdf');
        await page.getByRole('button', { name: 'Open PDF', exact: true }).click();
        await expect(page.getByAltText('PDF page 1')).toBeVisible();
        return page;
    }
    const active = await openReader();
    const activeId = [...live][0];
    for (let n = 0; n < 10; n++) {
        const page = await openReader();
        await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent('pagehide', { persisted: true })));
        await expect.poll(() => live.size).toBe(1);
        if (n === 0) {
            await Promise.all([
                page.waitForEvent('load'),
                page.evaluate(() => window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true }))),
            ]);
            await expect(page.getByAltText('PDF page 1')).toHaveCount(0);
            await expect(page.getByRole('button', { name: 'Open PDF', exact: true })).toBeVisible();
            expect(live.has(activeId)).toBe(true);
        }
        await page.close();
        expect(live.has(activeId)).toBe(true);
    }
    await expect(active.getByAltText('PDF page 1')).toBeVisible();
    await active.evaluate(() => window.dispatchEvent(new PageTransitionEvent('pagehide', { persisted: false })));
    await expect.poll(() => live.size).toBe(0);
    await active.close();
});

test('real reader tabs release sessions when closed', async ({ app }) => {
    test.skip(process.platform !== 'win32' || !process.env.SCHOLAR_PDFIUM_DLL, 'Windows PDFium required');
    const root = mkdtempSync(join(tmpdir(), 'nexus-reader-fixture-'));
    const path = join(root, 'synthetic.pdf');
    const objects = [
        '<< /Type /Catalog /Pages 2 0 R >>',
        '<< /Type /Pages /Kids [3 0 R] /Count 1 >>',
        '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 300] /Contents 4 0 R >>',
        '<< /Length 0 >>\nstream\n\nendstream',
    ];
    let pdf = '%PDF-1.4\n';
    const offsets = [0];
    for (const [i, object] of objects.entries()) {
        offsets.push(Buffer.byteLength(pdf));
        pdf += `${i + 1} 0 obj\n${object}\nendobj\n`;
    }
    const xref = Buffer.byteLength(pdf);
    pdf += `xref\n0 ${offsets.length}\n0000000000 65535 f \n`;
    for (const offset of offsets.slice(1)) pdf += `${String(offset).padStart(10, '0')} 00000 n \n`;
    pdf += `trailer\n<< /Size ${offsets.length} /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`;
    writeFileSync(path, pdf);
    const context = app.context();
    const url = new URL('/research/reader', app.url()).href;
    async function openReader() {
        const page = await context.newPage();
        await page.goto(url);
        await page.getByLabel('Local PDF path').fill(path);
        await page.getByRole('button', { name: 'Open PDF', exact: true }).click();
        await expect(page.getByAltText('PDF page 1')).toBeVisible();
        return page;
    }
    try {
        const active = await openReader();
        for (let n = 0; n < 10; n++) {
            const page = await openReader();
            await page.close();
        }
        await expect(active.getByAltText('PDF page 1')).toBeVisible();
        await active.getByRole('button', { name: 'Close PDF' }).click();
        await active.close();
    } finally {
        rmSync(root, { recursive: true, force: true });
    }
});
