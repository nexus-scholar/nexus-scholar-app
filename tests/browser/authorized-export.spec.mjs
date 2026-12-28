import { readFileSync } from 'node:fs';
import { expect } from 'playwright/test';
import { test } from './fixtures.mjs';
import { seedReview } from './review.mjs';

const intent = JSON.parse(readFileSync('internal/inception/testdata/native-unrestricted.intent.json', 'utf8'));
const source = process.env.NEXUS_AUTHORIZED_RIS;

test('authorized export can be staged and inspected in an isolated review', async ({ app }) => {
    test.setTimeout(240000);
    test.skip(!source, 'Set NEXUS_AUTHORIZED_RIS to a local authorized RIS export');
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await app.getByLabel('Select workspace').selectOption(ids.workspaceId);
    await app.getByRole('button').filter({ hasText: intent.title }).click();
    await app.getByRole('button', { name: 'Corpus', exact: true }).click();
    await app.getByLabel('Source label').fill('Authorized export');
    await app.locator('#corpus-source-file').setInputFiles({
        name: source.toLowerCase().endsWith('.nbib') ? 'export.nbib' : 'export.ris',
        mimeType: 'text/plain',
        buffer: readFileSync(source),
    });
    await app.getByRole('button', { name: 'Stage source', exact: true }).click();
    await expect(app.getByRole('region', { name: 'Corpus', exact: true })).toHaveAttribute('aria-busy', 'false');
    const additional = process.env.NEXUS_AUTHORIZED_FILES
        ? JSON.parse(process.env.NEXUS_AUTHORIZED_FILES)
        : process.env.NEXUS_AUTHORIZED_RIS_SECOND
          ? [process.env.NEXUS_AUTHORIZED_RIS_SECOND]
          : [];
    for (const [index, next] of additional.entries()) {
        await app.getByRole('button', { name: 'Add source', exact: true }).click();
        await app.getByLabel('Source label').fill(`Authorized export ${index + 2}`);
        await app.locator('#corpus-source-file').setInputFiles({
            name: next.toLowerCase().endsWith('.nbib') ? 'second.nbib' : 'second.ris',
            mimeType: 'text/plain',
            buffer: readFileSync(next),
        });
        await app.getByRole('button', { name: 'Stage source', exact: true }).click();
        await expect(app.getByRole('region', { name: 'Corpus', exact: true })).toHaveAttribute('aria-busy', 'false');
    }
    const data = await app.evaluate(async ({ workspaceId, reviewId }) => {
        const path = `/api/v1/research/workspaces/${encodeURIComponent(workspaceId)}/reviews/${encodeURIComponent(reviewId)}/corpus/preview`;
        const response = await fetch(path);
        if (!response.ok) throw new Error(`preview status ${response.status}`);
        const preview = await response.json();
        const sources = await (await fetch(path.replace(/\/preview$/, '/sources'))).json();
        const batch = await (await fetch(path.replace(/\/preview$/, '/duplicate-batches/preview'))).json();
        const groups = preview.studies.filter((study) => study.records.length > 1);
        const example = groups.find((study) =>
            study.records.every(
                (record) => sources.items.find((item) => item.id === record.source_id)?.format === 'ris',
            ),
        );
        return {
            records: preview.record_count,
            studies: preview.study_count,
            candidates: preview.candidates.length,
            incomplete: preview.candidates_truncated,
            groups: preview.duplicate_review.groups.length,
            advisories: preview.duplicate_review.groups.filter((group) => group.title_advisory).length,
            advisory_index: preview.duplicate_review.groups.findIndex((group) => group.title_advisory),
            conflicts: preview.decision_resolution.conflicts.length,
            batch_eligible: batch.eligible.length,
            example:
                example?.records.map((record) => ({
                    source: sources.items.findIndex((item) => item.id === record.source_id) + 1,
                    position: record.position,
                })) ?? [],
        };
    }, ids);
    expect(data.records).toBeGreaterThan(0);
    console.log('Authorized export aggregate:', JSON.stringify(data));
    if (process.env.NEXUS_INSPECT_ADVISORY === '1') {
        expect(data.advisory_index).toBeGreaterThanOrEqual(0);
        const assessment = app.getByText('Duplicate review assessment', { exact: true }).locator('..').locator('..');
        for (let i = 0; i < Math.floor(data.advisory_index / 20); i++) {
            await assessment.getByRole('button', { name: 'Next', exact: true }).click();
        }
        const group = assessment.locator('details').filter({ hasText: `Proposed group ${data.advisory_index + 1} ·` });
        await group.locator('summary').click();
        await expect(group.getByText(/Different titles share DOI/)).toBeVisible();
        await expect(group.getByText(/corpus-doi-title-advisory-v1/)).toBeVisible();
        await expect(group.getByText(/comparison:/).first()).toBeVisible();
    }
    if (process.env.NEXUS_EXERCISE_BATCH === '1') {
        expect(data.batch_eligible).toBeGreaterThan(0);
        const batchReview = app.getByRole('heading', { name: 'Batch duplicate review' }).locator('..').locator('..');
        await batchReview.getByRole('checkbox').first().check();
        await batchReview.getByLabel('Preferred record (required)').selectOption({ index: 1 });
        await batchReview.getByLabel('Rationale (required)').fill('Exercise batch on authorized sample');
        await app.getByRole('button', { name: 'Approve selected groups', exact: true }).click();
        await expect(app.getByRole('heading', { name: 'Batch decision history' })).toBeVisible();
        await app.getByLabel('Reason for undo', { exact: true }).fill('Exercise batch undo');
        await app.getByRole('button', { name: 'Undo batch', exact: true }).click();
        await expect(app.getByText('this batch was undone')).toBeVisible();
    }
    if (process.env.NEXUS_EXERCISE_DUPLICATES === '1') {
        expect(data.groups).toBeGreaterThan(0);
        await app.getByLabel('Group to review').selectOption({ index: 1 });
        await app.getByLabel('Decision', { exact: true }).selectOption('keep_separate');
        await app
            .getByLabel('Reason for decision', { exact: true })
            .fill('Exercise separate decision on authorized sample');
        await app.getByRole('button', { name: 'Record decision', exact: true }).click();
        await expect(app.getByRole('region', { name: 'Corpus', exact: true })).toHaveAttribute('aria-busy', 'false');
        await app.getByRole('button', { name: 'Undo decision', exact: true }).first().click();
        await app.getByLabel('Reason for undo', { exact: true }).fill('Exercise undo');
        await app.getByRole('button', { name: 'Confirm undo', exact: true }).click();
        await expect(app.getByRole('region', { name: 'Corpus', exact: true })).toHaveAttribute('aria-busy', 'false');
        await app.getByLabel('Group to review').selectOption({ index: 1 });
        await app.getByLabel('Decision', { exact: true }).selectOption('confirm');
        await app.getByLabel('Preferred record', { exact: true }).selectOption({ index: 1 });
        await app.getByLabel('title source (optional)').selectOption({ index: 2 });
        await app.getByLabel('Reason for decision', { exact: true }).fill('Exercise confirmation on authorized sample');
        await app.getByRole('button', { name: 'Record decision', exact: true }).click();
        await expect(app.getByRole('region', { name: 'Corpus', exact: true })).toHaveAttribute('aria-busy', 'false');
        await expect(app.getByText('Exercise confirmation on authorized sample')).toBeVisible();
        if (data.batch_eligible > 1) {
            const review = app.getByRole('heading', { name: 'Batch duplicate review' }).locator('..').locator('..');
            await review.getByRole('checkbox').first().check();
            await review.getByLabel('Preferred record (required)').selectOption({ index: 1 });
            await review.getByLabel('Rationale (required)').fill('Exercise batch decision');
            await app.getByRole('button', { name: 'Approve selected groups', exact: true }).click();
            await expect(app.getByRole('heading', { name: 'Batch decision history' })).toBeVisible();
            await app.getByLabel('Reason for undo', { exact: true }).fill('Exercise batch undo');
            await app.getByRole('button', { name: 'Undo batch', exact: true }).click();
            await expect(app.getByText('this batch was undone')).toBeVisible();
        }
    }
    const final = await app.evaluate(async ({ workspaceId, reviewId }) => {
        const path = `/api/v1/research/workspaces/${encodeURIComponent(workspaceId)}/reviews/${encodeURIComponent(reviewId)}/corpus/preview`;
        const response = await fetch(path);
        if (!response.ok) throw new Error(`preview status ${response.status}`);
        const preview = await response.json();
        return { conflicts: preview.decision_resolution.conflicts.length, studies: preview.study_count };
    }, ids);
    console.log('Final preview aggregate:', JSON.stringify(final));
    if (final.conflicts === 0) {
        await app.getByRole('button', { name: 'Accept corpus', exact: true }).click();
        await expect(app.getByRole('region', { name: 'Corpus', exact: true })).toHaveAttribute('aria-busy', 'false');
        await app.reload();
        await app.getByLabel('Select workspace').selectOption(ids.workspaceId);
        await app.getByRole('button').filter({ hasText: intent.title }).click();
        await app.getByRole('button', { name: 'Screening', exact: true }).click();
        await app.getByRole('button', { name: 'Open or resume screening', exact: true }).click();
        await expect(app.locator('#screening-record-title')).toBeVisible();
        await app
            .getByRole('group', { name: 'Decision', exact: true })
            .getByRole('button', { name: /^Include/ })
            .click();
        if (final.studies === 1) {
            await expect(app.getByText('No studies in this view need your decision.', { exact: false })).toBeVisible();
        } else {
            await expect(app.getByLabel(`1 of ${final.studies} studies decided`)).toBeVisible();
        }
        await app.reload();
        await app.getByLabel('Select workspace').selectOption(ids.workspaceId);
        await app.getByRole('button').filter({ hasText: intent.title }).click();
        await app.getByRole('button', { name: 'Screening', exact: true }).click();
        await app.getByRole('button', { name: 'Open or resume screening', exact: true }).click();
        await app
            .locator('[aria-label="Queue view"]')
            .getByRole('button', { name: /Decided/ })
            .click();
        await expect(
            app.locator('[aria-label="Screening queue"] ol button').filter({ hasText: 'INCLUDE' }),
        ).toHaveCount(1);
    }
});
