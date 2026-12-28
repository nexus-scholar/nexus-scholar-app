import { readFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { once } from 'node:events';
import { expect } from 'playwright/test';
import { test } from './fixtures.mjs';
import { seedReview } from './review.mjs';

const intent = JSON.parse(readFileSync('internal/inception/testdata/native-unrestricted.intent.json', 'utf8'));
const button = (page, name) => page.getByRole('button', { name, exact: true });

test('saved draft survives workspace reload', async ({ app }) => {
    const name = 'Browser workspace';
    const title = 'Persistence check';
    await app.getByLabel('New workspace name').fill(name);
    await button(app, 'Create workspace').click();
    await expect(app.getByLabel('Select workspace').locator('option:checked')).toHaveText(name);
    await button(app, 'New Systematic draft').click();
    await app.locator('#draft-title').fill(title);
    await button(app, 'Save draft').click();
    const draft = app.getByRole('button', { name: /Persistence check/ });
    await expect(draft).toContainText('Revision 2');
    await app.reload();
    await expect(app.getByText('Select a saved workspace to reopen your research.')).toBeVisible();
    await expect(app.getByText('Create your first workspace')).toHaveCount(0);
    await app.getByLabel('Select workspace').selectOption({ label: name });
    await draft.click();
    await expect(app.locator('#draft-title')).toHaveValue(title);
});

test('NS-002 a catalog outage never looks like first use and retry restores saved workspaces', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.route(
        '**/api/v1/research/workspaces',
        (route) => route.fulfill({ status: 503, json: { detail: { message: 'Catalog offline' } } }),
        { times: 1 },
    );
    await app.reload();
    const retry = button(app, 'Retry loading workspaces');
    await expect(retry).toBeVisible();
    await expect(app.getByText('Create your first workspace')).toHaveCount(0);
    await retry.click();
    await expect(retry).toHaveCount(0);
    await app.getByLabel('Select workspace').selectOption(ids.workspaceId);
    await expect(app.getByRole('button').filter({ hasText: intent.title })).toBeVisible();
});

test('NS-001 a failed draft request can be retried without creating a draft', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    const create = button(app, 'New Systematic draft');
    const empty = app.getByText(/No drafts yet/);
    const gate = Promise.withResolvers();
    await app.route(
        '**/workspaces/' + ids.workspaceId + '/drafts',
        async (route) => {
            await gate.promise;
            await route.fulfill({ status: 503, json: { detail: { message: 'Temporary unavailability' } } });
        },
        { times: 1 },
    );
    await app.getByLabel('Select workspace').selectOption(ids.workspaceId);
    try {
        await expect(app.getByText(/Loading drafts/)).toBeVisible();
        await expect(empty).toHaveCount(0);
        await expect(create).toBeDisabled();
    } finally {
        gate.resolve();
    }
    const retry = button(app, 'Retry loading drafts');
    await expect(retry).toBeVisible();
    await expect(empty).toHaveCount(0);
    await expect(create).toBeDisabled();
    await retry.click();
    await expect(app.getByRole('button').filter({ hasText: intent.title })).toBeVisible();
    await expect(create).toBeEnabled();
    await expect(retry).toHaveCount(0);
});

test('NS-001 a late response cannot replace the selected workspace’s empty draft list', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await app.getByLabel('New workspace name').fill('Empty lab');
    await button(app, 'Create workspace').click();
    const selector = app.getByLabel('Select workspace');
    const empty = app.getByText(/No drafts yet/);
    await expect(empty).toBeVisible();
    const gate = Promise.withResolvers();
    const path = '**/workspaces/' + ids.workspaceId + '/drafts';
    await app.route(path, async (route) => {
        const response = await route.fetch();
        await gate.promise;
        await route.fulfill({ response });
    });
    await selector.selectOption(ids.workspaceId);
    let arrived;
    try {
        await expect(app.getByText(/Loading drafts/)).toBeVisible();
        await selector.selectOption({ label: 'Empty lab' });
        await expect(empty).toBeVisible();
        arrived = app.waitForResponse(path);
    } finally {
        gate.resolve();
    }
    await (await arrived).finished();
    await app.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))));
    await expect(selector.locator('option:checked')).toHaveText('Empty lab');
    await expect(empty).toBeVisible();
    await expect(app.getByRole('button').filter({ hasText: intent.title })).toHaveCount(0);
});

async function openAssistance(app) {
    await app.getByLabel('New workspace name').fill('AI disclosure lab');
    await button(app, 'Create workspace').click();
    await button(app, 'New Systematic draft').click();
    await button(app, 'AI').click();
    return app.getByRole('dialog', { name: 'AI assistance' });
}

test('NS-008 disconnected assistance keeps manual choices available', async ({ app }) => {
    const panel = await openAssistance(app);
    await expect(panel).toContainText('AI is not connected');
    await expect(panel).not.toContainText('A simulated (fake) provider');
    await expect(button(panel, 'Draft with AI')).toBeDisabled();
    await expect(button(panel, 'Copy prompt')).toBeEnabled();
});

test('NS-008 unknown and changed connections require review before sending', async ({ app }) => {
    let status = null;
    const sent = [];
    await app.route('**/research/settings', async (route) => {
        const response = await route.fetch();
        const settings = await response.json();
        await route.fulfill({ response, json: { ...settings, ai: { ...settings.ai, ...status } } });
    });
    await app.route('**/assistance-runs', async (route) => {
        if (route.request().method() !== 'POST') return route.continue();
        sent.push(route.request().postDataJSON());
        await route.fulfill({
            status: 422,
            json: { detail: { code: 'TEST_STOP', message: 'Stopped at test boundary' } },
        });
    });
    status = { mode: 'unknown', available: true };
    const panel = await openAssistance(app);
    const submit = button(panel, 'Draft with AI');
    await expect(panel).toContainText('Could not verify');
    await expect(submit).toBeDisabled();
    status = { mode: 'simulated', available: false };
    await button(panel, 'Retry connection check').click();
    await expect(panel).toContainText('Simulation');
    await expect(submit).toBeEnabled();
    await panel.getByLabel('Research brief').fill('Synthetic review');
    status = { mode: 'configured', available: true, provider: 'Test gateway', model: 'Test model' };
    await submit.click();
    await expect(panel).toContainText('Test gateway');
    await expect(panel).toContainText('Test model');
    await expect(panel).toContainText('may leave this device');
    await expect(panel).toContainText('connection changed');
    expect(sent).toEqual([]);
    await submit.click();
    await expect(panel).toContainText('Stopped at test boundary');
    expect(sent).toEqual([{ brief: 'Synthetic review' }]);
});

test('NS-008 failed status and a changed brief cannot silently retry an old request', async ({ app }) => {
    let unavailable = false;
    const sent = [];
    await app.route('**/research/settings', (route) =>
        unavailable
            ? route.fulfill({ status: 503, json: {} })
            : route.fulfill({ json: { ai: { mode: 'simulated', available: false } } }),
    );
    await app.route('**/assistance-runs', (route) => {
        if (route.request().method() !== 'POST') return route.continue();
        sent.push(route.request().postDataJSON().brief);
        return route.abort();
    });
    const panel = await openAssistance(app);
    const submit = button(panel, 'Draft with AI');
    const brief = panel.getByLabel('Research brief');
    await expect(submit).toBeEnabled();
    await brief.fill('Earlier brief');
    unavailable = true;
    await submit.click();
    await expect(submit).toBeDisabled();
    await expect(button(panel, 'Copy prompt')).toBeEnabled();
    expect(sent).toEqual([]);
    unavailable = false;
    await button(panel, 'Retry connection check').click();
    await submit.click();
    await expect(panel).toContainText('retained for retry');
    await brief.fill('Revised brief');
    await submit.click();
    await expect(panel).toContainText('different brief');
    expect(sent).toEqual(['Earlier brief']);
    await button(panel, 'Discard earlier retry').click();
    await submit.click();
    await expect(panel).toContainText('retained for retry');
    expect(sent).toEqual(['Earlier brief', 'Revised brief']);
});

test('NS-008 a configured loopback model receives the brief only after submission', async ({ app }) => {
    const prompts = [];
    const server = createServer(async (req, res) => {
        let body = '';
        for await (const chunk of req) body += chunk;
        prompts.push(JSON.parse(body).messages[0].content);
        res.writeHead(200, { 'Content-Type': 'application/json' });
        const content = JSON.stringify({ contract_version: 1, proposals: [], clarifications: [], warnings: [] });
        res.end(JSON.stringify({ model: 'fixture-model', choices: [{ message: { content }, finish_reason: 'stop' }] }));
    });
    server.listen(0, '127.0.0.1');
    try {
        await once(server, 'listening');
        const saved = await app.evaluate(async (base_url) => {
            const token = document.cookie
                .split('; ')
                .find((item) => item.startsWith('XSRF-TOKEN='))
                .slice('XSRF-TOKEN='.length);
            const response = await fetch('/api/v1/research/settings/ai/connections', {
                method: 'PUT',
                headers: { 'Content-Type': 'application/json', 'X-XSRF-TOKEN': decodeURIComponent(token) },
                body: JSON.stringify({
                    name: 'Local fixture',
                    kind: 'openai_compatible',
                    base_url,
                    model: 'fixture-model',
                }),
            });
            return response.ok;
        }, `http://127.0.0.1:${server.address().port}/v1`);
        expect(saved).toBe(true);
        const panel = await openAssistance(app);
        await expect(panel).toContainText('Local fixture');
        await expect(panel).toContainText('fixture-model');
        await expect(panel).toContainText('may leave this device');
        await panel.getByLabel('Research brief').fill('Synthetic review on restoration');
        expect(prompts).toEqual([]);
        await button(panel, 'Draft with AI').click();
        await expect.poll(() => prompts.length).toBe(1);
        expect(prompts[0]).toContain('Synthetic review on restoration');
        expect(prompts[0]).toContain('Current saved draft (revision 1)');
    } finally {
        server.close();
        server.closeAllConnections();
    }
});

async function openReview(page, ids, view) {
    await page.getByLabel('Select workspace').selectOption(ids.workspaceId);
    await page.getByRole('button').filter({ hasText: intent.title }).click();
    await button(page, view).click();
    await expect(button(page, view)).toHaveAttribute('aria-current', 'page');
}

test('NS-004 offline plans explain why search is blocked and leave history empty', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Find');
    const runs = `/api/v1/research/workspaces/${ids.workspaceId}/discovery/runs`;
    const submissions = [];
    app.on('request', (request) => {
        if (request.method() === 'POST' && new URL(request.url()).pathname === runs) submissions.push(request.url());
    });
    const preview = app.waitForRequest('**/discovery/plans');
    await button(app, 'Preview plan').click();
    await expect(app.getByText('skipped', { exact: true }).first()).toBeVisible();
    await expect(button(app, 'Run search')).toBeDisabled();
    await expect(app.getByText(/No provider can run this search/)).toBeVisible();
    expect(submissions).toEqual([]);
    // Submit the same plan directly to verify the server also rejects it.
    const request = await preview;
    const rejected = await app.request.post(new URL(runs, app.url()).href, {
        headers: {
            Origin: new URL(app.url()).origin,
            'X-XSRF-TOKEN': await request.headerValue('x-xsrf-token'),
            'Idempotency-Key': 'offline-run',
        },
        data: request.postDataJSON(),
    });
    expect(rejected.status()).toBe(422);
    expect((await rejected.json()).detail).toMatchObject({ code: 'INVALID_DISCOVERY', field: 'providers' });
    const history = await app.request.get(new URL(`${runs}?scope_id=${ids.reviewId}`, app.url()).href);
    expect(history.ok()).toBe(true);
    expect((await history.json()).items).toEqual([]);
});

test('NS-007 approved reviews explain why Find cannot supply Recon evidence', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Recon');
    await expect(app.getByText('No completed discovery run to freeze')).toBeVisible();
    await expect(app.getByText(/Run a search against this draft in Find/)).toHaveCount(0);
    await expect(app.getByText(/Find searches the approved review/)).toBeVisible();
});

test('NS-007 only a matching draft revision is offered from synthetic run history', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    const run = {
        id: 'matching',
        scope: { kind: 'draft', id: ids.draftId },
        scope_digest: ids.digest,
        status: 'succeeded',
        created_at: '2026-01-01T12:00:00Z',
        record_count: 3,
    };
    await app.route(`**/discovery/runs?scope_id=${ids.draftId}`, (route) =>
        route.fulfill({
            json: {
                items: [
                    run,
                    { ...run, id: 'old', scope_digest: 'earlier-revision' },
                    { ...run, id: 'harvest', scope: { kind: 'review', id: ids.reviewId } },
                ],
            },
        }),
    );
    await app.reload();
    await openReview(app, ids, 'Recon');
    await app.getByLabel('Completed discovery run').click();
    const choices = app.getByRole('listbox').getByRole('option');
    await expect(choices).toHaveCount(1);
    await choices.click();
    await expect(button(app, 'Freeze origin')).toBeEnabled();
});

async function stage(page, first, last) {
    if (first > 1) await button(page, 'Add source').click();
    let data = '';
    for (let i = first; i <= last; i++)
        data += `TY  - JOUR\nTI  - Synthetic study ${i}\nAU  - Example, R.\nPY  - 2024\nDO  - 10.1000/synthetic${i}\nER  -\n`;
    await page.getByLabel('Source label').fill('Import ' + first);
    await page
        .locator('#corpus-source-file')
        .setInputFiles({ name: 'synthetic-' + first + '.ris', mimeType: 'text/plain', buffer: Buffer.from(data) });
    await button(page, 'Stage source').click();
    await expect(page.getByText('Synthetic study ' + last, { exact: true }).first()).toBeVisible();
    await expect(button(page, 'Accept corpus')).toBeEnabled();
}

test('stale preview in another tab needs a new acceptance', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Corpus');
    await stage(app, 1, 4);
    const other = await app.context().newPage();
    await other.goto(app.url());
    await openReview(other, ids, 'Corpus');
    await stage(other, 5, 5);
    await expect(app.getByText('Synthetic study 5', { exact: true })).toHaveCount(0);
    await button(app, 'Accept corpus').click();
    await expect(app.getByText(/The corpus has changed/)).toBeVisible();
    await expect(app.getByText('Synthetic study 5', { exact: true }).first()).toBeVisible();
    const snapshot = new URL(
        `/api/v1/research/workspaces/${ids.workspaceId}/reviews/${ids.reviewId}/corpus/snapshot`,
        app.url(),
    ).href;
    const refused = await app.request.get(snapshot);
    expect(refused.status()).toBe(404);
    expect((await refused.json()).detail.code).toBe('CORPUS_NOT_ACCEPTED');
    await button(app, 'Accept corpus').click();
    await expect(button(app, 'Open screening')).toBeVisible();
    const saved = await app.request.get(snapshot);
    expect(await saved.json()).toMatchObject({ record_count: 5, study_count: 5 });
});

test('NS-015 screening restores votes and opens the next pending study', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Corpus');
    await stage(app, 1, 5);
    await button(app, 'Accept corpus').click();
    await button(app, 'Open screening').click();
    await button(app, 'Open or resume screening').click();
    const batch = app
        .locator('dt')
        .filter({ hasText: /^Batch id$/ })
        .locator('+ dd');
    const title = app.locator('#screening-record-title');
    await expect(title).toBeVisible();
    const id = await batch.textContent();
    expect(id).toBeTruthy();
    const votes = ['Include', 'Maybe', 'Include'];
    const decision = app.getByRole('group', { name: 'Decision', exact: true });
    for (const [i, outcome] of votes.entries()) {
        await expect(title).toHaveText('Synthetic study ' + (i + 1));
        await decision.getByRole('button', { name: new RegExp('^' + outcome) }).click();
        await expect(app.getByLabel(i + 1 + ' of 5 studies decided')).toBeVisible();
    }
    await expect(title).toHaveText('Synthetic study 4');
    await app.reload();
    await openReview(app, ids, 'Screening');
    await button(app, 'Open or resume screening').click();
    await expect(app.getByLabel('3 of 5 studies decided')).toBeVisible();
    await expect(batch).toHaveText(id);
    await expect(decision.getByRole('button', { name: /^Include/ })).toBeEnabled();
    const queue = app.locator('[aria-label="Screening queue"] ol button');
    await expect(queue).toHaveCount(2);
    await expect(queue.first()).toContainText('Synthetic study 4');
    await expect.soft(title, 'NS-015 resumed selection').toHaveText('Synthetic study 4');
    if (test.info().errors.length) {
        await test.info().attach('resumed screening before changing views', {
            body: await app.screenshot(),
            contentType: 'image/png',
        });
    }
    await app
        .locator('[aria-label="Queue view"]')
        .getByRole('button', { name: /Decided/ })
        .click();
    await expect(queue).toHaveCount(3);
    for (const [i, outcome] of votes.entries()) {
        await expect(queue.filter({ hasText: 'Synthetic study ' + (i + 1) })).toContainText(outcome.toUpperCase());
    }
});

test('NS-009 adjudication resolves the disagreement and sealing ends pending work', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Corpus');
    await stage(app, 1, 2);
    await button(app, 'Accept corpus').click();
    await button(app, 'Open screening').click();
    await button(app, 'Open or resume screening').click();
    const title = app.locator('#screening-record-title');
    const decisions = app.getByRole('group', { name: 'Decision', exact: true });
    const include = decisions.getByRole('button', { name: /^Include/ });
    const rail = app.getByRole('navigation', { name: 'Screening queue' });
    const count = (name) => rail.locator('dt').filter({ hasText: name }).locator('+ dd');
    await expect(title).toHaveText('Synthetic study 1');
    await include.click();
    await expect(title).toHaveText('Synthetic study 2');

    // Two seat labels exercise the local workflow, not independent authentication.
    await app.locator('#screening-seat').fill('Researcher B');
    await expect(title).toHaveText('Synthetic study 1');
    await decisions.getByRole('button', { name: /^Maybe/ }).click();
    await expect(title).toHaveText('Synthetic study 2');
    await include.click();
    await expect(count(/^Decided$/)).toHaveText('2');
    await app.getByText('Adjudicator view', { exact: true }).click();
    await expect(app.getByRole('checkbox', { name: 'Adjudicator view' })).toBeChecked();
    await expect(count(/^Disagreements$/)).toHaveText('1');
    await expect(title).toHaveText('Synthetic study 1');
    await include.click();
    await button(app, 'Adjudicate as INCLUDE').click();
    await expect(count(/^Disagreements$/)).toHaveText('0');
    await expect(count(/^Adjudicated disagreements$/)).toHaveText('1');
    await expect(title).toHaveCount(0);
    await rail.getByRole('button', { name: /^Disagreements/ }).click();
    await expect(app.getByRole('heading', { name: 'No pending disagreements' })).toBeVisible();
    await expect(rail.locator('ol button')).toHaveCount(0);
    await button(app, 'Collect screening').click();
    await button(app, 'Seal screening').click();
    await expect(app.getByRole('heading', { name: 'Screening collected' })).toBeVisible();

    await app.reload();
    await openReview(app, ids, 'Screening');
    await button(app, 'Open or resume screening').click();
    await expect(app.getByRole('heading', { name: 'Screening collected' })).toBeVisible();
    await expect(rail.getByText(/Sealed batch/)).toBeVisible();
    await expect(rail.locator('ol button')).toHaveCount(2);
    await expect(rail.getByText('Undecided', { exact: true })).toHaveCount(0);
    await expect(rail.getByText('Need you', { exact: true })).toHaveCount(0);
    await expect(decisions.locator('button:enabled').filter({ hasText: /Include|Maybe|Exclude/ })).toHaveCount(0);
    await expect(button(app, 'Collect screening')).toHaveCount(0);
});
test('possible duplicates stay separate before acceptance', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Corpus');
    const data =
        'TY  - JOUR\nTI  - Candidate study\nAU  - Example, R.\nPY  - 2024\nER  -\n'.repeat(2) +
        'TY  - JOUR\nTI  - Separate study\nAU  - Example, R.\nPY  - 2024\nER  -\n';
    await app.getByLabel('Source label').fill('Candidates');
    await app
        .locator('#corpus-source-file')
        .setInputFiles({ name: 'candidates.ris', mimeType: 'text/plain', buffer: Buffer.from(data) });
    await button(app, 'Stage source').click();
    await expect(app.getByText('Possible duplicates (1)')).toBeVisible();
    await expect(app.getByText('Duplicate review assessment')).toBeVisible();
    await expect(app.getByText(/Connected possible duplicates 1 · individual review/)).toBeVisible();
    await app.getByText(/Connected possible duplicates 1 · individual review/).click();
    await expect(
        app.getByText('missing or conflicting title, year, venue or publication type', { exact: true }),
    ).toBeVisible();
    await app.getByText('Possible pair 1').click();
    await expect(app.getByText('Match evidence')).toBeVisible();
    await expect(app.getByText('Candidates · record 1').first()).toBeVisible();
    await expect(app.getByText('Candidates · record 2').first()).toBeVisible();
    await expect(app.getByText(/year difference 0/)).toBeVisible();
    await expect(
        app.getByText('These records remain separate studies for screening. Review the evidence before accepting.'),
    ).toBeVisible();
    await button(app, 'Accept corpus').click();
    await expect(app.getByText('These records remain separate studies for screening.', { exact: true })).toBeVisible();
    await expect(app.getByText(/Review the evidence before accepting/)).toHaveCount(0);
});
test('candidate conflicts and truncation are disclosed', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Corpus');
    await app.route('**/corpus/preview', async (route) => {
        const response = await route.fetch();
        if (!response.ok()) return route.fulfill({ response });
        const preview = await response.json();
        if (preview.candidates.length) {
            preview.candidates[0].conflicts = ['conflicting_doi'];
            preview.candidates[0].evidence = [{ rule: 'pmid', identifier: '123', year_delta: 0 }];
            preview.candidates_truncated = true;
            preview.max_candidates = 1;
        }
        await route.fulfill({ response, json: preview });
    });
    const data = 'TY  - JOUR\nTI  - Candidate study\nAU  - Example, R.\nPY  - 2024\nER  -\n'.repeat(2);
    await app.getByLabel('Source label').fill('Candidates');
    await app
        .locator('#corpus-source-file')
        .setInputFiles({ name: 'candidates.ris', mimeType: 'text/plain', buffer: Buffer.from(data) });
    await button(app, 'Stage source').click();
    await expect(app.getByRole('alert').filter({ hasText: 'candidate list is incomplete' })).toBeVisible();
    await app.getByText('Possible pair 1').click();
    await expect(app.getByText('Conflicts: conflicting doi')).toBeVisible();
    await expect(app.getByText('pmid 123', { exact: false })).toBeVisible();
    await expect(app.getByText(/year difference/)).toHaveCount(0);
});
test('automatic DOI grouping is distinct from an empty candidate list', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Corpus');
    const data = 'TY  - JOUR\nTI  - Grouped study\nAU  - Example, R.\nPY  - 2024\nDO  - 10.1000/shared\nER  -\n'.repeat(
        2,
    );
    await app.getByLabel('Source label').fill('DOI group');
    await app
        .locator('#corpus-source-file')
        .setInputFiles({ name: 'group.ris', mimeType: 'text/plain', buffer: Buffer.from(data) });
    await button(app, 'Stage source').click();
    await expect(app.getByText('Possible duplicates (0)')).toBeVisible();
    await expect(
        app.getByText('No possible duplicate pairs were reported in the available suggestions.'),
    ).toBeVisible();
    await expect(app.getByText('Records grouped automatically').locator('..')).toContainText('2');
    await app.getByText('Automatically grouped', { exact: false }).click();
    await expect(app.getByText('Grouped study', { exact: true }).first()).toBeVisible();
});

test('a conflicting DOI group shows an advisory review reason', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Corpus');
    const record = (year) =>
        'TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - ' + year + '\nJO  - Journal\nDO  - 10.1000/a\nER  -\n';
    await app.getByLabel('Source label').fill('Synthetic');
    await app.locator('#corpus-source-file').setInputFiles({
        name: 'conflict.ris',
        mimeType: 'text/plain',
        buffer: Buffer.from(record(2024) + record(2025)),
    });
    await button(app, 'Stage source').click();
    await expect(app.getByText(/Proposed group 1 · individual review/)).toBeVisible();
    await app.getByText(/Proposed group 1 · individual review/).click();
    await expect(app.getByText('publication years differ across records', { exact: true })).toBeVisible();
    await expect(app.getByText('Synthetic · record 1', { exact: true })).toBeVisible();
    await expect(app.getByText(/Advisory only/)).toBeVisible();
});

test('source diagnostics remain visible in duplicate assessment', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Corpus');
    const record = 'TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nJO  - Journal\nDO  - 10.1000/a\nER  -\n';
    await app.getByLabel('Source label').fill('Warnings');
    await app.locator('#corpus-source-file').setInputFiles({
        name: 'warnings.ris',
        mimeType: 'text/plain',
        buffer: Buffer.from('ER  -\n' + record + record),
    });
    await button(app, 'Stage source').click();
    await expect(app.getByText('Warnings has 1 source-level diagnostic. See Sources for details.')).toBeVisible();
    await app.getByText(/Proposed group 1 · individual review/).click();
    await expect(
        app.getByText('source diagnostic IMPORT_UNEXPECTED_END requires individual review', { exact: true }),
    ).toBeVisible();
});
test('advisory review retains source warnings and identifier conflicts together', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Corpus');
    const record = (doi) => 'TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nJO  - Journal\nDO  - ' + doi + '\nER  -\n';
    await app.getByLabel('Source label').fill('Synthetic');
    await app.locator('#corpus-source-file').setInputFiles({
        name: 'conflicts.ris',
        mimeType: 'text/plain',
        buffer: Buffer.from('ER  -\n' + record('10.1000/a') + record('10.1000/b')),
    });
    await button(app, 'Stage source').click();
    await app.getByText(/Connected possible duplicates 1 · individual review/).click();
    await expect(app.getByText('source diagnostic IMPORT_UNEXPECTED_END requires individual review')).toBeVisible();
    await expect(app.getByText('conflicting doi identifiers', { exact: true })).toBeVisible();
    await expect(app.getByText('Synthetic · record 1: 10.1000/a')).toBeVisible();
    await expect(app.getByText('Synthetic · record 2: 10.1000/b')).toBeVisible();
});
test('connected conflict replaces eligibility and links to its provenance', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Corpus');
    const record = (doi) =>
        'TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nJO  - Journal\n' +
        (doi ? 'DO  - ' + doi + '\n' : '') +
        'ER  -\n';
    await app.getByLabel('Source label').fill('Bridge');
    await app.locator('#corpus-source-file').setInputFiles({
        name: 'bridge.ris',
        mimeType: 'text/plain',
        buffer: Buffer.from(record('10.1000/a') + record('10.1000/a') + record('') + record('10.1000/b')),
    });
    await button(app, 'Stage source').click();
    const group = app.locator('details').filter({ hasText: 'Proposed group 1 · individual review' });
    await group.locator('summary').click();
    await expect(group.locator('li').first()).toContainText('connected candidate set requires individual review');
    await expect(group).not.toContainText('identical validated DOI');
    await group.getByRole('button', { name: 'View connected possible duplicates 1' }).click();
    const component = app.locator('#duplicate-component-0');
    await expect(component).toHaveAttribute('open', '');
    await expect(component).toContainText('candidate identifier conflicts require individual review');
    await expect(component).not.toContainText('require researcher approval');
    await expect(component).toContainText('Bridge · record 1: 10.1000/a');
    await expect(component).toContainText('Bridge · record 4: 10.1000/b');
});
test('connected assessment shows all constituent DOI title advisories', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Corpus');
    const record = (title, doi) =>
        `TY  - JOUR\nTI  - ${title}\nAU  - Lee\nPY  - 2024\nJO  - Journal\n${doi ? `DO  - ${doi}\n` : ''}ER  -\n`;
    const records =
        record('Shared title', '10.1000/a') +
        record('Alternate title A', '10.1000/a') +
        record('Shared title', '') +
        record('Shared title', '10.1000/b') +
        record('Alternate title B', '10.1000/b');
    await app.getByLabel('Source label').fill('Synthetic bridge');
    await app
        .locator('#corpus-source-file')
        .setInputFiles({ name: 'bridge.ris', mimeType: 'text/plain', buffer: Buffer.from(records) });
    await button(app, 'Stage source').click();
    const component = app.locator('#duplicate-component-0');
    await component.locator('summary').click();
    await expect(component.getByText(/Different titles share DOI 10.1000\/a/)).toBeVisible();
    await expect(component.getByText(/Different titles share DOI 10.1000\/b/)).toBeVisible();
    await expect(component.getByText(/Synthetic bridge · record 2/).first()).toBeVisible();
    await expect(component.getByText(/Synthetic bridge · record 5/).first()).toBeVisible();
});
test('connected evidence opens on another assessment page', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Corpus');
    await app.route('**/corpus/preview', async (route) => {
        const response = await route.fetch();
        if (!response.ok()) return route.fulfill({ response });
        const preview = await response.json();
        if (preview.duplicate_review?.groups.length) {
            const template = preview.duplicate_review.groups[0];
            for (let i = 0; i < 20; i++) {
                preview.duplicate_review.groups.push({ ...template, members: ['synthetic-page-' + i] });
            }
        }
        await route.fulfill({ response, json: preview });
    });
    const record = (doi) =>
        'TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nJO  - Journal\n' +
        (doi ? 'DO  - ' + doi + '\n' : '') +
        'ER  -\n';
    await app.getByLabel('Source label').fill('Bridge');
    await app.locator('#corpus-source-file').setInputFiles({
        name: 'bridge.ris',
        mimeType: 'text/plain',
        buffer: Buffer.from(record('10.1000/a') + record('10.1000/a') + record('') + record('10.1000/b')),
    });
    await button(app, 'Stage source').click();
    const group = app.locator('details').filter({ hasText: 'Proposed group 1 · individual review' });
    await group.locator('summary').click();
    await group.getByRole('button', { name: 'View connected possible duplicates 1' }).click();
    const component = app.locator('#duplicate-component-0');
    await expect(component).toHaveAttribute('open', '');
    await expect(component).toContainText('Bridge · record 4: 10.1000/b');
});
test('conflicting expanded names are shown with source positions', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Corpus');
    const record = (name) =>
        'PMID- 123\nTI  - Study\nFAU - Lee, ' +
        name +
        '\nAU  - Lee J\nDP  - 2024\nJT  - Journal\nPT  - Journal Article\nAID - 10.1000/a [doi]\n\n';
    await app.getByLabel('Source label').fill('Names');
    await app.locator('#corpus-source-file').setInputFiles({
        name: 'authors.nbib',
        mimeType: 'text/plain',
        buffer: Buffer.from(record('Jane') + record('John')),
    });
    await button(app, 'Stage source').click();
    const group = app.locator('details').filter({ hasText: 'Proposed group 1 · individual review' });
    await group.locator('summary').click();
    await expect(group).toContainText('different author lists');
    await expect(group).toContainText('Names · record 1: Lee, Jane');
    await expect(group).toContainText('Names · record 2: Lee, John');
    await expect(group).not.toContainText('compatible initials; identity remains ambiguous');
});

test('individual decisions preview and undo without changing screening groups', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Corpus');
    const data =
        'TY  - JOUR\nTI  - Synthetic decision\nAU  - Example, R.\nPY  - 2024\nDO  - 10.1000/shared\nER  -\n'.repeat(2);
    await app.getByLabel('Source label').fill('Synthetic');
    await app
        .locator('#corpus-source-file')
        .setInputFiles({ name: 'group.ris', mimeType: 'text/plain', buffer: Buffer.from(data) });
    await button(app, 'Stage source').click();
    await expect(app.getByLabel('Group to review').locator('option')).toHaveCount(2);
    await app.getByLabel('Group to review').selectOption({ index: 1 });
    await app.getByLabel('Decision', { exact: true }).selectOption('keep_separate');
    await app.getByLabel('Reason for decision', { exact: true }).fill('Different versions');
    await button(app, 'Record decision').click();
    await expect(app.getByText('Keep separate', { exact: false }).first()).toBeVisible();
    await expect(button(app, 'Accept corpus')).toBeEnabled();
    await expect(app.getByText(/Proposed group: Synthetic/)).toHaveCount(2);
    await expect(app.getByLabel('Group to review')).toHaveValue('');
    await expect(app.getByLabel('Reason for decision', { exact: true })).toHaveValue('');
    await expect(button(app, 'Record decision')).toHaveCount(0);
    await button(app, 'Undo decision').click();
    await app.getByLabel('Reason for undo').fill('Reconsidered version evidence');
    await button(app, 'Confirm undo').click();
    await expect(button(app, 'Undo decision')).toHaveCount(0);
    await expect(button(app, 'Accept corpus')).toBeDisabled();
    await app.getByLabel('Group to review').selectOption({ index: 1 });
    await app.getByLabel('Decision', { exact: true }).selectOption('confirm');
    await app.getByLabel('Preferred record').selectOption({ index: 1 });
    await app.getByLabel('title source (optional)').selectOption({ index: 2 });
    await app.getByLabel('Reason for decision', { exact: true }).fill('Same publication after review');
    await button(app, 'Record decision').click();
    await expect(app.getByText(/Preferred record: Synthetic/).first()).toBeVisible();
    await expect(app.getByText(/title: Synthetic · record 2/).first()).toBeVisible();
    await expect(button(app, 'Accept corpus')).toBeEnabled();
    await button(app, 'Accept corpus').click();
    await expect(app.getByText('Accepted', { exact: true }).first()).toBeVisible();
});

test('a concurrent duplicate decision discards stale editor intent', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Corpus');
    const data =
        'TY  - JOUR\nTI  - Concurrent study\nAU  - Example, R.\nPY  - 2024\nDO  - 10.1000/shared\nER  -\n'.repeat(2);
    await app.getByLabel('Source label').fill('Synthetic');
    await app
        .locator('#corpus-source-file')
        .setInputFiles({ name: 'group.ris', mimeType: 'text/plain', buffer: Buffer.from(data) });
    await button(app, 'Stage source').click();
    const other = await app.context().newPage();
    await other.goto(app.url());
    await openReview(other, ids, 'Corpus');
    for (const page of [app, other]) {
        await page.getByLabel('Group to review').selectOption({ index: 1 });
        await page.getByLabel('Decision', { exact: true }).selectOption('keep_separate');
        await page.getByLabel('Reason for decision', { exact: true }).fill('Original intent');
    }
    await button(other, 'Record decision').click();
    await expect(button(other, 'Accept corpus')).toBeEnabled();
    await button(app, 'Record decision').click();
    await expect(app.getByText(/The corpus has changed/)).toBeVisible();
    await expect(app.getByLabel('Group to review')).toHaveValue('');
    await expect(app.getByLabel('Reason for decision', { exact: true })).toHaveValue('');
    await expect(button(app, 'Record decision')).toHaveCount(0);
    const history = await app.request.get(
        new URL(
            `/api/v1/research/workspaces/${ids.workspaceId}/reviews/${ids.reviewId}/corpus/duplicate-decisions`,
            app.url(),
        ).href,
    );
    expect((await history.json()).items).toHaveLength(1);
});

test('field choices show valid values, unique source references, and conflicted decisions', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Corpus');
    const record = (doi, venue) => `TY  - JOUR\nTI  - Same study\nAU  - Lee\nPY  - 2024\n${venue}${doi}ER  -\n`;
    const inputs = [
        record('DO  - 10.1000/a\n', 'JO  - Journal A\n'),
        record('DO  - 10.1000/a\n', ''),
        record('', 'JO  - Journal A\nJO  - Journal B\n'),
        record('DO  - 10.1000/b\n', 'JO  - Journal B\n'),
    ];
    for (const [index, data] of inputs.entries()) {
        if (index > 0) await button(app, 'Add source').click();
        await app.getByLabel('Source label').fill('Same label');
        await app
            .locator('#corpus-source-file')
            .setInputFiles({ name: `source${index}.ris`, mimeType: 'text/plain', buffer: Buffer.from(data) });
        await button(app, 'Stage source').click();
        await expect(button(app, 'Add source')).toBeVisible();
    }
    const selector = app.getByLabel('Group to review');
    await selector.selectOption({ index: 1 });
    await app.getByLabel('Decision', { exact: true }).selectOption('keep_separate');
    await app.getByLabel('Reason for decision', { exact: true }).fill('A previous group reason');
    await selector.selectOption({ index: 2 });
    await expect(app.getByLabel('Reason for decision', { exact: true })).toHaveValue('');
    await expect(app.getByLabel('Decision', { exact: true })).toHaveValue('');
    await selector.selectOption({ index: 1 });
    await app.getByLabel('Decision', { exact: true }).selectOption('confirm');
    await app.getByLabel('Preferred record').selectOption({ index: 1 });
    const titles = await app.getByLabel('title source (optional)').locator('option').allTextContents();
    expect(titles).toHaveLength(3);
    expect(titles[1]).not.toBe(titles[2]);
    expect(titles[1]).toContain('source SRC-');
    expect(titles[1]).toContain('Same study');
    const venues = await app.getByLabel('venue source (optional)').locator('option').allTextContents();
    expect(venues).toHaveLength(2);
    expect(venues[1]).toContain('Journal A');
    await app.getByLabel('venue source (optional)').selectOption({ index: 1 });
    await app.getByLabel('Reason for decision', { exact: true }).fill('First group reviewed');
    await button(app, 'Record decision').click();
    await expect(app.getByText(/First group reviewed/)).toBeVisible();
    await expect(selector).toHaveValue('');
    await selector.selectOption({ index: 2 });
    await app.getByLabel('Decision', { exact: true }).selectOption('confirm');
    const allVenues = await app.getByLabel('venue source (optional)').locator('option').allTextContents();
    expect(allVenues).toHaveLength(3);
    expect(allVenues.join(' ')).toContain('Journal A');
    expect(allVenues.join(' ')).toContain('Journal B');
    await app.getByLabel('Preferred record').selectOption({ index: 1 });
    await app.getByLabel('Reason for decision', { exact: true }).fill('Connected group reviewed');
    await button(app, 'Record decision').click();
    await expect(app.getByText(/overlapping decisions require individual review/).first()).toBeVisible();
    await expect(button(app, 'Accept corpus')).toBeDisabled();
    const first = app.locator('div.text-sm').filter({ hasText: 'First group reviewed' }).last();
    await expect(first).toContainText('Preferred record: Same label');
    await expect(first).toContainText('venue: Same label');
    await expect(first).toContainText('Journal A');
    await first.getByRole('button', { name: 'Undo decision', exact: true }).click();
    await first.getByLabel('Reason for undo').fill('Resolve the overlap');
    await first.getByRole('button', { name: 'Confirm undo', exact: true }).click();
    await expect(button(app, 'Accept corpus')).toBeEnabled();
    await button(app, 'Accept corpus').click();
    await expect(
        app.getByText('10.1000/a / 10.1000/b', { exact: true }).filter({ visible: true }).first(),
    ).toBeVisible();
});

test('reviewed field sources carry through acceptance and screening', async ({ app }) => {
    const ids = await app.evaluate(seedReview, { intent });
    await app.reload();
    await openReview(app, ids, 'Corpus');
    const data =
        'TY  - JOUR\nTI  - Preferred title\nAU  - Lee\nPY  - 2024\nAB  - First abstract\nDO  - 10.1000/a\nER  -\n' +
        'TY  - JOUR\nTI  - Chosen title\nAU  - Chen\nPY  - 2023\nAB  - Chosen abstract\nDO  - 10.1000/a\nER  -\n';
    await app.getByLabel('Source label').fill('Synthetic');
    await app
        .locator('#corpus-source-file')
        .setInputFiles({ name: 'records.ris', mimeType: 'text/plain', buffer: Buffer.from(data) });
    await button(app, 'Stage source').click();
    await app.getByLabel('Group to review').selectOption({ index: 1 });
    await app.getByLabel('Decision', { exact: true }).selectOption('confirm');
    await app.getByLabel('Preferred record').selectOption({ index: 1 });
    await app.getByLabel('title source (optional)').selectOption({ index: 2 });
    await app.getByLabel('abstract source (optional)').selectOption({ index: 2 });
    await app.getByLabel('Reason for decision', { exact: true }).fill('Reviewed the differences');
    await button(app, 'Record decision').click();
    await expect(app.getByText(/title: Chosen title/)).toBeVisible();
    await expect(app.getByText(/year: 2024/)).toBeVisible();
    await expect(app.getByText(/preferred record fallback/).first()).toBeVisible();
    await button(app, 'Accept corpus').click();
    await expect(button(app, 'Open screening')).toBeVisible();
    await button(app, 'Open screening').click();
    await button(app, 'Open or resume screening').click();
    await expect(app.getByText('Chosen title', { exact: true }).filter({ visible: true }).first()).toBeVisible();
    await expect(app.getByText('Chosen abstract', { exact: true }).filter({ visible: true }).first()).toBeVisible();
});
