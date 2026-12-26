import { renderToStaticMarkup } from 'react-dom/server';
import { beforeEach, expect, test, vi } from 'vitest';

import Research from '@/pages/Research';
import AssistancePanel from '@/research/AssistancePanel';
import DiscoveryPanel from '@/research/DiscoveryPanel';
import ReconPanel from '@/research/ReconPanel';
import ScreeningPanel from '@/research/screening/ScreeningPanel';
import type { DiscoveryPlanView, Draft, Workspace } from '@/research/api';
import { batchCounts } from '@/research/screening/parts';

const state = vi.hoisted(() => ({
    workspaces: [] as Workspace[],
    selecting: '',
    plan: null as DiscoveryPlanView | null,
    request: vi.fn(),
}));

// Supply only the state that normally arrives over HTTP. Keep the actual
// session, selection handler, page and button components in the render.
vi.mock('@inertiajs/react', () => ({ Head: () => null }));
vi.mock('@/research/api', async (original) => ({
    ...(await original<typeof import('@/research/api')>()),
    request: state.request,
}));
vi.mock('@/research/useResearchSession', async (original) => {
    const actual = await original<typeof import('@/research/useResearchSession')>();
    return {
        useResearchSession() {
            const session = actual.useResearchSession();
            if (state.selecting && !session.workspace) session.selectWorkspace(state.selecting);
            return { ...session, workspaceStatus: 'loaded', workspaces: state.workspaces };
        },
    };
});
vi.mock('@/research/useDiscovery', async (original) => {
    const actual = await original<typeof import('@/research/useDiscovery')>();
    return {
        ...actual,
        useDiscovery(options: Parameters<typeof actual.useDiscovery>[0]) {
            const providers =
                state.plan?.plan.legs.map((leg) => ({
                    key: leg.provider,
                    label: leg.label,
                    version: '1',
                    available: !leg.skipped,
                    disabled_reason: leg.skip_reason,
                    purposes: ['harvest'],
                    credential: 'none',
                    capabilities: {
                        search: true,
                        boolean_operators: false,
                        fielded_search: false,
                        year_range: false,
                        language_filter: false,
                        open_access_filter: false,
                        cursor_paging: false,
                        resolve_by_doi: false,
                        resolve_by_id: false,
                        max_page_size: 10,
                        max_records: 10,
                    },
                })) ?? [];
            return {
                ...actual.useDiscovery(options),
                plan: state.plan,
                providers,
                live: providers.some((p) => p.available),
            };
        },
    };
});

vi.mock('@/research/useRecon', async (original) => {
    const actual = await original<typeof import('@/research/useRecon')>();
    return {
        ...actual,
        useRecon: (options: Parameters<typeof actual.useRecon>[0]) => ({
            ...actual.useRecon(options),
            runs: [],
        }),
    };
});

beforeEach(() => {
    state.workspaces = [];
    state.selecting = '';
    state.request.mockReset();
    state.plan = null;
});

function buttonEnabled(markup: string, label: string) {
    const button = [...markup.matchAll(/<button\b([^>]*)>([\s\S]*?)<\/button>/g)].find(
        ([, , content]) => content.replace(/<[^>]+>/g, '').trim() === label,
    );
    expect(button, 'Expected button ' + label).toBeDefined();
    return !/\s(?:disabled(?:=|\s|$)|aria-disabled="true")/.test(button![1]);
}

test('control: empty catalog offers first workspace creation', () => {
    const page = renderToStaticMarkup(<Research />);
    expect(page.includes('Create your first workspace')).toBe(true);
    expect(buttonEnabled(page, 'Create workspace')).toBe(false);
});

test('NS-002: a populated catalog without a selection is not first use', () => {
    state.workspaces = [{ id: 'w1', name: 'Saved review lab' }];
    const page = renderToStaticMarkup(<Research />);
    expect(page.includes('Saved review lab')).toBe(true);
    expect(page.includes('Select a saved workspace')).toBe(true);
    expect(page.includes('Create your first workspace')).toBe(false);
});

test('NS-001: selecting a workspace does not declare an empty list while drafts are pending', () => {
    state.workspaces = [{ id: 'w1', name: 'Existing lab' }];
    state.request.mockReturnValue(new Promise(() => {}));
    state.selecting = 'w1';
    const page = renderToStaticMarkup(<Research />);
    expect(state.request.mock.calls.some(([url]) => url.endsWith('/w1/drafts'))).toBe(true);
    expect({
        emptyMessage: page.includes('No drafts yet'),
        canCreate: buttonEnabled(page, 'New Systematic draft'),
    }).toEqual({ emptyMessage: false, canCreate: false });
});

test('NS-003: before lookup, screening should not assume the batch is new', () => {
    const page = renderToStaticMarkup(<ScreeningPanel workspace="w1" reviewId="r1" title="Weeds" />);
    expect(page.includes('Set up blind screening')).toBe(true);
    expect(buttonEnabled(page, 'Open or resume screening')).toBe(true);
    expect({ newBatch: page.includes('New batch'), createOnly: page.includes('Create screening batch') }).toEqual({
        newBatch: false,
        createOnly: false,
    });
});

test.each([false, true])('NS-004: Run search eligibility with a runnable provider = %s', (runnable) => {
    const legs = ['openalex', 'crossref'].map((provider, i) => {
        const skipped = !runnable || i === 0;
        return {
            provider,
            label: provider,
            skipped,
            skip_reason: skipped ? 'Unavailable' : '',
            cap: skipped ? 0 : 10,
            cap_source: 'request',
            page_size: skipped ? 0 : 10,
            translated: { provider, query: 'weeds', params: [], applied: [] },
        };
    });
    state.plan = {
        scope: { kind: 'review', id: 'r1' },
        scope_digest: 'scope',
        purpose: 'harvest',
        derived: true,
        warnings: [],
        plan: {
            purpose: 'harvest',
            query: { concepts: [{ terms: ['weeds'] }] },
            query_text: 'weeds',
            schema_version: 1,
            total_limit: 0,
            legs,
            warnings: [],
            digest: 'plan',
        },
    };
    const page = renderToStaticMarkup(
        <DiscoveryPanel
            workspace="w1"
            reviewId="r1"
            title="Weeds"
            view="discovery"
            disabled={false}
            onView={vi.fn()}
        />,
    );
    expect(page.includes('Plan preview')).toBe(true);
    expect(buttonEnabled(page, 'Run search')).toBe(runnable);
    expect(page.includes('No provider can run this search')).toBe(!runnable);
});

test('NS-007: Recon should not direct a confirmed draft to a draft-only search', () => {
    const draft: Draft = {
        id: 'd1',
        revision: 5,
        state: 'confirmed',
        review_id: 'r1',
        template_id: 'PRISMA_SLR',
        template_version: '1',
        snapshot: { intent: {}, field_origins: {} },
    };
    const page = renderToStaticMarkup(<ReconPanel workspace="w1" draft={draft} view="recon" disabled={false} />);
    expect(page.includes('No completed discovery run to freeze')).toBe(true);
    expect(page.includes('Run a search against this draft in Find')).toBe(false);
    expect(page).toContain('Find searches the approved review');
    const editable = renderToStaticMarkup(
        <ReconPanel
            workspace="w1"
            draft={{ ...draft, state: 'draft', review_id: undefined }}
            view="recon"
            disabled={false}
        />,
    );
    expect(editable).toContain('Draft searches are unavailable in Find');
});

test('NS-008: assistance must not promise that the gateway uses a fake provider', () => {
    const draft: Draft = {
        id: 'd1',
        revision: 1,
        state: 'draft',
        template_id: 'PRISMA_SLR',
        template_version: '1',
        snapshot: { intent: {}, field_origins: {} },
    };
    const page = renderToStaticMarkup(
        <AssistancePanel
            workspace="w1"
            draft={draft}
            brief=""
            onBrief={vi.fn()}
            dirty={false}
            disabled={false}
            onFreshDraft={vi.fn()}
        />,
    );
    expect(buttonEnabled(page, 'Draft with AI')).toBe(false);
    expect(buttonEnabled(page, 'Copy prompt')).toBe(true);
    expect(page).toContain('Checking AI connection');
    expect(page.includes('A simulated (fake) provider')).toBe(false);
});

test('NS-009: an adjudicated disagreement is no longer pending adjudication', () => {
    const decision = {
        id: 'decision',
        batch_id: 'batch',
        study_id: 'study',
        seat: 'B',
        actor: 'local',
        kind: 'adjudication',
        outcome: 'INCLUDE',
        decided_at: '',
        created_at: '',
    };
    const counts = batchCounts([{ id: 'study', authors: [], adjudication: decision, disagreement: true }], true);
    expect(counts.adjudicated).toBe(1);
    expect(counts.need).toBe(0);
    expect(counts.disagreements).toBe(0);
    expect(counts.historicalDisagreements).toBe(1);
    const pending = batchCounts([{ id: 'study', authors: [], disagreement: true }], true);
    expect(pending.disagreements).toBe(1);
    expect(pending.historicalDisagreements).toBe(0);
    expect(pending.need).toBe(1);
});
