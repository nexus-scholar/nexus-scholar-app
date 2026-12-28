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
    const aliasStatus = await app.evaluate(async ({ workspaceId, reviewId }) => {
        const path = `/api/v1/research/workspaces/${encodeURIComponent(workspaceId)}/reviews/${encodeURIComponent(reviewId)}/corpus/duplicate-batches`;
        const preview = await (await fetch(`${path}/preview`)).json();
        const group = preview.eligible[0];
        const csrf = decodeURIComponent(
            document.cookie
                .split('; ')
                .find((part) => part.startsWith('XSRF-TOKEN='))
                .slice('XSRF-TOKEN='.length),
        );
        const body = JSON.stringify({
            preview_digest: preview.preview_digest,
            decisions: [{ members: group.members, representative: group.members[0], Representative: group.members[1] }],
            rationale: 'Ambiguous request',
        });
        const response = await fetch(path, {
            method: 'POST',
            credentials: 'same-origin',
            headers: { 'Content-Type': 'application/json', 'X-XSRF-TOKEN': csrf, 'Idempotency-Key': 'case-alias-test' },
            body,
        });
        return response.status;
    }, ids);
    expect(aliasStatus).toBe(400);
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
    await expect(app.getByText('this batch was undone')).toBeVisible();
    await expect(button(app, 'Undo batch')).toHaveCount(0);
});

test('batch drafts survive retryable errors and identify each batch before undo', async ({ app }) => {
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
    let attempts = 0;
    let staleNext = false;
    const keys = [];
    await app.route('**/corpus/duplicate-batches', async (route) => {
        if (route.request().method() !== 'POST') return route.continue();
        keys.push(route.request().headers()['idempotency-key']);
        if (staleNext) {
            staleNext = false;
            return route.fulfill({
                status: 409,
                json: { detail: { code: 'CORPUS_PREVIEW_STALE', message: 'Preview changed' } },
            });
        }
        if (attempts++ === 0) return route.fulfill({ status: 503, json: { detail: { message: 'Retry this batch' } } });
        return route.continue();
    });
    let review = app.getByRole('heading', { name: 'Batch duplicate review' }).locator('..').locator('..');
    await expect(review.getByText('Eligible groups (2)')).toBeVisible();
    await review.getByRole('checkbox').first().check();
    await review.getByLabel('Preferred record (required)').selectOption({ index: 1 });
    const rationale = review.getByLabel('Rationale (required)');
    await rationale.fill('😀'.repeat(1001));
    await expect(button(app, 'Approve selected groups')).toBeDisabled();
    await rationale.fill('Reviewed first group');
    await button(app, 'Approve selected groups').click();
    await expect(app.getByText('Retry this batch')).toBeVisible();
    await expect(rationale).toHaveValue('Reviewed first group');
    await expect(review.getByRole('checkbox').first()).toBeChecked();
    await button(app, 'Approve selected groups').click();
    await expect(app.getByRole('heading', { name: 'Batch decision history' })).toBeVisible();
    expect(keys[0]).toBeTruthy();
    expect(keys[1]).toBe(keys[0]);
    review = app.getByRole('heading', { name: 'Batch duplicate review' }).locator('..').locator('..');
    await expect(review.getByText('Eligible groups (1)')).toBeVisible();
    await review.getByRole('checkbox').first().check();
    await review.getByLabel('Preferred record (required)').selectOption({ index: 1 });
    await review.getByLabel('Rationale (required)').fill('Reviewed second group');
    staleNext = true;
    await button(app, 'Approve selected groups').click();
    await expect(app.getByText('Preview changed')).toBeVisible();
    await expect(review.getByLabel('Rationale (required)')).toHaveValue('');
    await expect(review.getByRole('checkbox').first()).not.toBeChecked();
    await review.getByRole('checkbox').first().check();
    await review.getByLabel('Preferred record (required)').selectOption({ index: 1 });
    await review.getByLabel('Rationale (required)').fill('Reviewed second group again');
    await button(app, 'Approve selected groups').click();
    const history = app.getByRole('heading', { name: 'Batch decision history' }).locator('..').locator('..');
    await expect(history.getByRole('button', { name: 'Undo batch' })).toHaveCount(2);
    await expect(history.getByText(/Synthetic · record .* · First · source/).first()).toBeVisible();
    await expect(history.getByText(/Synthetic · record .* · Second · source/).first()).toBeVisible();
    const firstReason = history.getByLabel('Reason for undo').first();
    await firstReason.fill('😀'.repeat(1001));
    await expect(history.getByRole('button', { name: 'Undo batch' }).first()).toBeDisabled();
    await firstReason.fill('Reconsider first batch');
    const undoKeys = [];
    await app.route('**/corpus/duplicate-batches/*/undo', async (route) => {
        undoKeys.push(route.request().headers()['idempotency-key']);
        if (undoKeys.length === 1)
            return route.fulfill({ status: 503, json: { detail: { message: 'Retry this undo' } } });
        return route.continue();
    });
    await history.getByRole('button', { name: 'Undo batch' }).first().click();
    await expect(app.getByText('Retry this undo')).toBeVisible();
    await expect(firstReason).toHaveValue('Reconsider first batch');
    await history.getByRole('button', { name: 'Undo batch' }).first().click();
    await expect(history.getByText('this batch was undone')).toBeVisible();
    expect(undoKeys[1]).toBe(undoKeys[0]);
});
