import { readFileSync } from 'node:fs';
import { expect } from 'playwright/test';
import { test } from './fixtures.mjs';
import { seedReview } from './review.mjs';

const intent = JSON.parse(readFileSync('internal/inception/testdata/native-unrestricted.intent.json', 'utf8'));
const button = (page, name) => page.getByRole('button', { name, exact: true });

async function openReview(page, ids, view) {
    await page.getByLabel('Select workspace').selectOption(ids.workspaceId);
    await page.getByRole('button').filter({ hasText: intent.title }).click();
    await button(page, view).click();
    await expect(button(page, view)).toHaveAttribute('aria-current', 'page');
}

test('reviewed sources survive acceptance and a screening vote survives reopening', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Corpus');
    const records =
        'TY  - JOUR\nTI  - Preferred title\nAU  - Lee\nPY  - 2024\nAB  - First abstract\nDO  - 10.1000/a\nER  -\n' +
        'TY  - JOUR\nTI  - Chosen title\nAU  - Chen\nPY  - 2023\nAB  - Chosen abstract\nDO  - 10.1000/a\nER  -\n' +
        'TY  - JOUR\nTI  - Separate study\nAU  - Patel\nPY  - 2022\nDO  - 10.1000/b\nER  -\n';
    await app.getByLabel('Source label').fill('Synthetic');
    await app.locator('#corpus-source-file').setInputFiles({
        name: 'records.ris',
        mimeType: 'text/plain',
        buffer: Buffer.from(records),
    });
    await button(app, 'Stage source').click();
    await app.getByText(/Proposed group 1 · individual review/).click();
    await expect(app.getByText(/Different titles share DOI 10.1000\/a/)).toBeVisible();
    await expect(app.getByText(/corpus-doi-title-advisory-v1/)).toBeVisible();
    await app.getByLabel('Group to review').selectOption({ index: 1 });
    await app.getByLabel('Decision', { exact: true }).selectOption('confirm');
    await app.getByLabel('Preferred record').selectOption({ index: 1 });
    await app.getByLabel('title source (optional)').selectOption({ index: 2 });
    await app.getByLabel('abstract source (optional)').selectOption({ index: 2 });
    await app.getByLabel('Reason for decision', { exact: true }).fill('Reviewed both source records');
    await button(app, 'Record decision').click();
    await expect(app.getByText(/title: Chosen title/)).toBeVisible();
    await expect(app.getByText(/year: 2024/)).toBeVisible();
    await expect(app.getByText(/preferred record fallback/).first()).toBeVisible();
    await button(app, 'Accept corpus').click();
    await expect(app.getByRole('region', { name: 'Corpus', exact: true })).toHaveAttribute('aria-busy', 'false');
    await button(app, 'Show 2 merged records').click();
    await app.getByText('Resolved field sources', { exact: true }).filter({ visible: true }).click();
    await expect(app.getByText(/year: 2024.*preferred record fallback/).filter({ visible: true })).toBeVisible();
    await expect(app.getByText(/title: Chosen title.*chosen/).filter({ visible: true })).toBeVisible();
    await app.route('**/corpus/preview', (route) =>
        route.fulfill({ status: 409, json: { detail: { message: 'Older parser' } } }),
    );
    await app.reload();
    await openReview(app, ids, 'Corpus');
    await expect(button(app, 'Open screening')).toBeVisible();
    await app.unroute('**/corpus/preview');
    await button(app, 'Open screening').click();
    await button(app, 'Open or resume screening').click();
    await app.getByText('Record details and event history').click();
    await expect(app.getByText(/title: Synthetic · record 2.*chosen/)).toBeVisible();
    await expect(app.getByText(/year: Synthetic · record 1.*preferred record fallback/)).toBeVisible();
    const title = app.locator('#screening-record-title');
    await expect(title).toBeVisible();
    const votedTitle = await title.textContent();
    const batch = app
        .locator('dt')
        .filter({ hasText: /^Batch id$/ })
        .locator('+ dd');
    const batchId = await batch.textContent();
    expect(batchId).toBeTruthy();
    await app
        .getByRole('group', { name: 'Decision', exact: true })
        .getByRole('button', { name: /^Include/ })
        .click();
    await expect(app.getByLabel('1 of 2 studies decided')).toBeVisible();
    await app.route('**/corpus/preview', (route) =>
        route.fulfill({ status: 409, json: { detail: { message: 'Older parser' } } }),
    );
    await app.route('**/corpus/sources', (route) =>
        route.fulfill({ status: 503, json: { detail: { message: 'Source list unavailable' } } }),
    );
    await app.reload();
    await openReview(app, ids, 'Corpus');
    await expect(app.getByText('Source list unavailable')).toBeVisible();
    await expect(button(app, 'Open screening')).toBeVisible();
    await button(app, 'Open screening').click();
    await button(app, 'Open or resume screening').click();
    await expect(app.getByLabel('1 of 2 studies decided')).toBeVisible();
    await expect(batch).toHaveText(batchId);
    await app
        .locator('[aria-label="Queue view"]')
        .getByRole('button', { name: /Decided/ })
        .click();
    const queue = app.locator('[aria-label="Screening queue"] ol button');
    await expect(queue.filter({ hasText: votedTitle })).toContainText('INCLUDE');
    await app.unroute('**/corpus/sources');
    let releaseSource;
    const sourceGate = new Promise((resolve) => {
        releaseSource = resolve;
    });
    await app.route('**/corpus/sources', async (route) => {
        await sourceGate;
        await route.abort();
    });
    await app.reload();
    await openReview(app, ids, 'Corpus');
    await expect(button(app, 'Open screening')).toBeVisible();
    await button(app, 'Open screening').click();
    await button(app, 'Open or resume screening').click();
    await app
        .locator('[aria-label="Queue view"]')
        .getByRole('button', { name: /Decided/ })
        .click();
    await expect(app.locator('[aria-label="Screening queue"] ol button').filter({ hasText: votedTitle })).toContainText(
        'INCLUDE',
    );
    releaseSource();
});
