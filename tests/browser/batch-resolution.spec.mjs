import { readFileSync } from 'node:fs';
import { expect } from 'playwright/test';
import { test } from './fixtures.mjs';
import { seedReview } from './review.mjs';

const intent = JSON.parse(readFileSync('internal/inception/testdata/native-unrestricted.intent.json', 'utf8'));
const button = (page, name) => page.getByRole('button', { name, exact: true });

test('researcher reviews, approves, and reverses a batch before acceptance', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await app.getByLabel('Select workspace').selectOption(ids.workspaceId);
    await app.getByRole('button').filter({ hasText: intent.title }).click();
    await button(app, 'Corpus').click();
    const record = (title, doi) =>
        `TY  - JOUR\nTI  - ${title}\nAU  - Lee\nPY  - 2024\nJO  - Journal\nDO  - ${doi}\nER  -\n`;
    const records =
        record('First', '10.1000/a') +
        record('First', '10.1000/a') +
        record('Second', '10.1000/b') +
        record('Second', '10.1000/b');
    await app.getByLabel('Source label').fill('Synthetic');
    await app
        .locator('#corpus-source-file')
        .setInputFiles({ name: 'groups.ris', mimeType: 'text/plain', buffer: Buffer.from(records) });
    await button(app, 'Stage source').click();
    const review = app.getByRole('heading', { name: 'Batch duplicate review' }).locator('..').locator('..');
    await expect(review.getByText('Eligible groups (2)')).toBeVisible();
    await review.getByRole('checkbox').nth(0).check();
    await review.getByRole('checkbox').nth(1).check();
    const preferred = review.getByLabel('Preferred record (required)');
    await preferred.nth(0).selectOption({ index: 1 });
    await preferred.nth(1).selectOption({ index: 1 });
    await review.getByLabel('Rationale (required)').fill('Reviewed both groups');
    await button(app, 'Approve selected groups').click();
    await expect(app.getByRole('heading', { name: 'Batch decision history' })).toBeVisible();
    await app.getByLabel('Reason for undo').fill('Reconsider the batch');
    await button(app, 'Undo batch').click();
    await expect(app.getByText('one or more decisions have changed; undo them individually')).toBeVisible();
    await expect(button(app, 'Undo batch')).toHaveCount(0);
});
