import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { ChevronDown, ChevronRight, FileText, Search } from 'lucide-react';

import { Alert, AlertDescription } from '@/components/ui/alert';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty';
import { Field, FieldLabel } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Skeleton } from '@/components/ui/skeleton';
import { Spinner } from '@/components/ui/spinner';
import { Table, TableBody, TableCaption, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';

import type {
    CorpusPreview,
    CorpusRecord,
    CorpusSnapshot,
    CorpusSource,
    CorpusStudy,
    DecisionResolutionPreview,
    DuplicateReviewPreview,
    Problem,
} from './api';
import { base, problem, request, xsrfToken } from './api';
import { BatchDuplicateReview } from './BatchDuplicateReview';
import type { BatchApplyInput, BatchPreview } from './BatchDuplicateReview';

type BatchSummary = {
    id: string;
    actor: string;
    decisions: { id: string; members: string[] }[];
    can_undo: boolean;
    undo_reason?: string;
};

type Props = {
    workspace: string;
    reviewId: string;
    title: string;
    disabled?: boolean;
    active?: boolean;
    snapshot: CorpusSnapshot | null;
    onSnapshot: (snapshot: CorpusSnapshot | null) => void;
    onOpenScreening?: () => void;
};

const PAGE_SIZE = 50;

const key = () => crypto.randomUUID();

function count(value: number): string {
    return value.toLocaleString();
}

function shortDigest(value?: string): string {
    if (!value) return '';
    return value.replace(/^sha256:/, '').slice(0, 12);
}

function formatDate(value: string): string {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return value;
    return date.toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' });
}

function formatBytes(bytes: number): string {
    if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
    const units = ['B', 'KB', 'MB', 'GB'];
    const exponent = Math.min(units.length - 1, Math.floor(Math.log(bytes) / Math.log(1024)));
    const value = bytes / 1024 ** exponent;
    return `${value.toFixed(exponent === 0 ? 0 : 1)} ${units[exponent]}`;
}

function representative(study: CorpusStudy): CorpusRecord | undefined {
    return study.records.find((record) => record.id === study.representative_record_id) ?? study.records[0];
}

function studyKey(study: CorpusStudy): string {
    return study.id ?? study.representative_record_id;
}

function studyTitle(study: CorpusStudy): string {
    return (study.resolved_fields ? study.resolved_fields.title : representative(study)?.title)?.trim() || '(no title)';
}

function studyYear(study: CorpusStudy): number | null {
    return (study.resolved_fields ? study.resolved_fields.year : representative(study)?.year) ?? null;
}

function studyDOI(study: CorpusStudy): string {
    return [
        ...new Set(study.records.map((record) => record.doi_normalized || record.doi_original).filter(Boolean)),
    ].join(' / ');
}

function authorLine(study: CorpusStudy): string {
    const record = representative(study);
    const authors = study.resolved_fields ? study.resolved_fields.authors : (record?.authors ?? []);
    if (authors.length === 0)
        return study.resolved_fields ? 'No authors' : (record?.first_author_surname ?? 'No authors');
    if (authors.length <= 3) return authors.join('; ');
    return `${authors.slice(0, 3).join('; ')} et al.`;
}

function searchText(record: CorpusRecord, source?: string): string {
    return [
        record.title ?? '',
        record.authors.join(' '),
        record.first_author_surname ?? '',
        record.year ? String(record.year) : '',
        record.doi_original ?? '',
        record.doi_normalized ?? '',
        record.pubmed_id ?? '',
        source ?? '',
    ]
        .join(' ')
        .toLowerCase();
}

function ruleLabel(rule: string): string {
    switch (rule) {
        case 'doi':
            return 'Merged by DOI';
        case 'fuzzy_title_author_year':
            return 'Merged by title, author and year';
        case 'singleton':
            return 'Single record';
        case 'researcher_decision':
            return 'Grouped by researcher';
        case 'researcher_keep_separate':
            return 'Kept separate by researcher';
        default:
            return rule || 'Merged';
    }
}

function recordsID(study: string, surface: 'table' | 'cards'): string {
    return `study-records-${surface}-${study}`;
}

type StageFormProps = {
    label: string;
    file: File | null;
    busy: boolean;
    disabled: boolean;
    onLabel: (value: string) => void;
    onFile: (file: File | null) => void;
    onStage: () => void;
};

export default function CorpusPanel({
    workspace,
    reviewId,
    title,
    disabled = false,
    active = true,
    snapshot,
    onSnapshot,
    onOpenScreening,
}: Props) {
    const [label, setLabel] = useState('');
    const [file, setFile] = useState<File | null>(null);
    const [sources, setSources] = useState<CorpusSource[]>([]);
    const [preview, setPreview] = useState<CorpusPreview | null>(null);
    const [busy, setBusy] = useState<'' | 'stage' | 'accept' | 'decision'>('');
    const [message, setMessage] = useState('');
    const [loading, setLoading] = useState(true);
    const [stageOpen, setStageOpen] = useState(false);
    const [decisionEditorEpoch, setDecisionEditorEpoch] = useState(0);
    const [batchPreview, setBatchPreview] = useState<BatchPreview | null>(null);
    const [batches, setBatches] = useState<BatchSummary[]>([]);
    const [batchEpoch, setBatchEpoch] = useState(0);
    const batchKey = useRef<{ body: string; value: string } | null>(null);
    const acceptKey = useRef<{ digest: string; value: string } | null>(null);
    const decisionKey = useRef<{ body: string; value: string } | null>(null);
    const hasLoaded = useRef(false);
    const reloadSequence = useRef(0);

    const corpusPath = `${base}/${encodeURIComponent(workspace)}/reviews/${encodeURIComponent(reviewId)}/corpus`;

    const reload = useCallback(async () => {
        const sequence = ++reloadSequence.current;
        try {
            // A source staged between reads must invalidate the preview, never be accepted unseen.
            const nextPreview = await request<CorpusPreview>(`${corpusPath}/preview`);
            const listed = await request<{ items: CorpusSource[] }>(`${corpusPath}/sources`);
            if (sequence !== reloadSequence.current) return;
            setSources(listed.items ?? []);
            setPreview(nextPreview);
        } catch (e) {
            try {
                const acceptedSnapshot = await request<CorpusSnapshot>(`${corpusPath}/snapshot`);
                if (sequence !== reloadSequence.current) return;
                setSources([]);
                setPreview(null);
                onSnapshot(acceptedSnapshot);
                void request<{ items: CorpusSource[] }>(`${corpusPath}/sources`)
                    .then((listed) => {
                        if (sequence === reloadSequence.current) setSources(listed.items ?? []);
                    })
                    .catch((sourceError: Error) => {
                        if (sequence === reloadSequence.current) setMessage(sourceError.message);
                    });
            } catch {
                if (sequence === reloadSequence.current) {
                    setSources([]);
                    setPreview(null);
                    onSnapshot(null);
                    setMessage((e as Error).message);
                }
            }
            return;
        } finally {
            if (sequence === reloadSequence.current) {
                hasLoaded.current = true;
                setLoading(false);
            }
        }
        try {
            const nextSnapshot = await request<CorpusSnapshot>(`${corpusPath}/snapshot`);
            if (sequence === reloadSequence.current) onSnapshot(nextSnapshot);
        } catch {
            if (sequence === reloadSequence.current) onSnapshot(null);
        }
    }, [corpusPath, onSnapshot]);

    useEffect(() => {
        // Load once on mount, then again whenever the view becomes visible so
        // handoffs and restores from other panels show up without a page reload.
        if (!active && hasLoaded.current) return;
        void reload();
    }, [active, reload]);

    useEffect(() => {
        let cancelled = false;
        setBatchPreview(null);
        setBatches([]);
        if (!preview?.preview_digest || snapshot) return;
        void Promise.all([
            request<BatchPreview>(`${corpusPath}/duplicate-batches/preview`),
            request<{ items: BatchSummary[] }>(`${corpusPath}/duplicate-batches`),
        ])
            .then(([next, history]) => {
                if (!cancelled && next.preview_digest === preview.preview_digest) {
                    setBatchPreview(next);
                    setBatches(history.items ?? []);
                }
            })
            .catch((e: Error) => {
                if (!cancelled) setMessage(e.message);
            });
        return () => {
            cancelled = true;
        };
    }, [corpusPath, preview?.preview_digest, snapshot, batchEpoch]);

    async function batchCommand(path: string, body: string) {
        const identity = path + body;
        if (batchKey.current?.body !== identity) batchKey.current = { body: identity, value: key() };
        setBusy('decision');
        setMessage('');
        try {
            await request(path, 'POST', body, batchKey.current.value);
            batchKey.current = null;
            await reload();
            setBatchEpoch((value) => value + 1);
        } catch (e) {
            setMessage((e as Error).message);
            if ((e as { detail?: Problem }).detail?.code === 'CORPUS_PREVIEW_STALE') {
                batchKey.current = null;
                await reload();
                setBatchEpoch((value) => value + 1);
            }
        } finally {
            setBusy('');
        }
    }

    async function stage() {
        if (!file || !label.trim()) return;
        setBusy('stage');
        setMessage('');
        try {
            const form = new FormData();
            form.append('file', file);
            form.append('label', label.trim());
            const response = await fetch(`${corpusPath}/sources`, {
                method: 'POST',
                credentials: 'same-origin',
                cache: 'no-store',
                headers: { Accept: 'application/json', 'X-XSRF-TOKEN': xsrfToken(), 'Idempotency-Key': key() },
                body: form,
            });
            if (!response.ok) throw await problem(response);
            setFile(null);
            setLabel('');
            setStageOpen(false);
            await reload();
        } catch (e) {
            setMessage((e as Error).message);
        } finally {
            setBusy('');
        }
    }

    async function accept() {
        if (!preview?.preview_digest) return;
        const digest = preview.preview_digest;
        if (acceptKey.current?.digest !== digest) acceptKey.current = { digest, value: key() };
        setBusy('accept');
        setMessage('');
        try {
            const result = await request<CorpusSnapshot>(
                `${corpusPath}/accept`,
                'POST',
                JSON.stringify({ preview_digest: digest }),
                acceptKey.current.value,
            );
            onSnapshot(result);
            await reload();
        } catch (e) {
            setMessage((e as Error).message);
            if ((e as { detail?: Problem }).detail?.code === 'CORPUS_PREVIEW_STALE') {
                setPreview(null);
                setLoading(true);
                await reload();
            }
        } finally {
            setBusy('');
        }
    }

    async function decide(
        observedDigest: string,
        input: {
            members: string[];
            action: string;
            representative?: string;
            field_sources?: Record<string, string>;
            supersedes_id?: string;
            rationale: string;
        },
    ) {
        if (!preview) return;
        const body = JSON.stringify({ ...input, preview_digest: observedDigest });
        if (decisionKey.current?.body !== body) decisionKey.current = { body, value: key() };
        setBusy('decision');
        setMessage('');
        try {
            await request(`${corpusPath}/duplicate-decisions`, 'POST', body, decisionKey.current.value);
            decisionKey.current = null;
            setDecisionEditorEpoch((value) => value + 1);
            await reload();
        } catch (e) {
            setMessage((e as Error).message);
            if ((e as { detail?: Problem }).detail?.code === 'CORPUS_PREVIEW_STALE') {
                decisionKey.current = null;
                setDecisionEditorEpoch((value) => value + 1);
                await reload();
            }
        } finally {
            setBusy('');
        }
    }

    const accepted = !!snapshot;
    const studies = snapshot?.studies?.length ? snapshot.studies : (preview?.studies ?? []);
    const recordCount = snapshot?.record_count ?? preview?.record_count ?? 0;
    const studyCount = snapshot?.study_count ?? preview?.study_count ?? 0;
    const duplicateCount = studies.reduce(
        (total, study) =>
            total + (study.records.length > 1 && study.rule !== 'researcher_decision' ? study.records.length : 0),
        0,
    );
    const matching = snapshot ?? preview;

    const sourceLabels = useMemo(() => new Map(sources.map((source) => [source.id, source.label])), [sources]);

    const stageForm: StageFormProps = {
        label,
        file,
        busy: busy === 'stage',
        disabled,
        onLabel: setLabel,
        onFile: setFile,
        onStage: () => void stage(),
    };

    return (
        <TooltipProvider delay={400}>
            <section className="flex min-w-0 flex-col gap-4" aria-label="Corpus" aria-busy={loading || busy !== ''}>
                <Card>
                    <CardHeader>
                        <div className="flex min-w-0 flex-wrap items-start justify-between gap-3">
                            <div className="flex min-w-0 flex-col gap-1">
                                <div className="flex flex-wrap items-center gap-2">
                                    <CardTitle
                                        id="corpus-view-title"
                                        role="heading"
                                        aria-level={2}
                                        className="font-serif text-4xl leading-none"
                                    >
                                        Corpus
                                    </CardTitle>
                                    <Badge
                                        variant={accepted ? 'default' : sources.length > 0 ? 'secondary' : 'outline'}
                                    >
                                        {accepted
                                            ? 'Accepted'
                                            : loading
                                              ? 'Loading'
                                              : sources.length > 0
                                                ? 'Staged'
                                                : 'No sources'}
                                    </Badge>
                                </div>
                                <CardDescription className="min-w-0 break-words">
                                    {title}
                                    <span>
                                        {' · '}
                                        {accepted && snapshot
                                            ? `protocol v${snapshot.protocol_version} · snapshot ${shortDigest(snapshot.fingerprint)}`
                                            : sources.length > 0
                                              ? 'provisional until the corpus is accepted'
                                              : 'stage RIS or NBIB exports to build this review’s corpus'}
                                    </span>
                                </CardDescription>
                            </div>
                            <div className="flex flex-wrap items-center gap-2">
                                {accepted && onOpenScreening && (
                                    <Button onClick={onOpenScreening}>Open screening</Button>
                                )}
                                {!accepted && preview && preview.record_count > 0 && (
                                    <Button
                                        disabled={
                                            busy !== '' ||
                                            disabled ||
                                            !preview.preview_digest ||
                                            (preview.decision_resolution?.conflicts.length ?? 0) > 0
                                        }
                                        onClick={() => void accept()}
                                    >
                                        {busy === 'accept' && <Spinner />}
                                        Accept corpus
                                    </Button>
                                )}
                            </div>
                        </div>
                    </CardHeader>
                </Card>

                {message && (
                    <Alert variant="destructive">
                        <AlertDescription className="min-w-0 break-words">{message}</AlertDescription>
                    </Alert>
                )}

                {loading ? (
                    <CorpusSkeleton />
                ) : (
                    <>
                        {accepted && snapshot && <SnapshotStrip snapshot={snapshot} />}

                        {(recordCount > 0 || sources.length > 0) && (
                            <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
                                <Counter label="Sources" value={sources.length} />
                                <Counter label="Records" value={recordCount} />
                                <Counter label="Studies" value={studyCount} />
                                <Counter label="Records grouped automatically" value={duplicateCount} />
                            </div>
                        )}

                        {sources.length > 0 && <SourcesCard sources={sources} accepted={accepted} />}

                        {matching && (
                            <CandidateReview
                                matching={matching}
                                studies={studies}
                                sourceLabels={sourceLabels}
                                accepted={accepted}
                            />
                        )}
                        {!accepted && preview?.duplicate_review && (
                            <DuplicateAssessment review={preview.duplicate_review} sourceLabels={sourceLabels} />
                        )}
                        {!accepted && preview?.duplicate_review && batchPreview && (
                            <BatchDuplicateReview
                                key={batchEpoch}
                                preview={batchPreview}
                                records={studies.flatMap((study) => study.records)}
                                evidence={
                                    new Map(
                                        preview.duplicate_review.occurrences.map((item) => [
                                            item.ref,
                                            item.available_fields ?? {},
                                        ]),
                                    )
                                }
                                sourceLabels={sourceLabels}
                                disabled={disabled || busy !== ''}
                                onApply={(input: BatchApplyInput) =>
                                    batchCommand(`${corpusPath}/duplicate-batches`, JSON.stringify(input))
                                }
                            />
                        )}
                        {!accepted && preview && batches.length > 0 && (
                            <BatchHistory
                                key={`${preview.preview_digest}/${batchEpoch}`}
                                batches={batches}
                                records={studies.flatMap((study) => study.records)}
                                sourceLabels={sourceLabels}
                                disabled={disabled || busy !== ''}
                                onUndo={(id, rationale) =>
                                    void batchCommand(
                                        `${corpusPath}/duplicate-batches/${encodeURIComponent(id)}/undo`,
                                        JSON.stringify({ preview_digest: preview.preview_digest, rationale }),
                                    )
                                }
                            />
                        )}
                        {!accepted && preview?.decision_resolution && preview.duplicate_review && (
                            <DecisionPreview
                                key={`${preview.preview_digest}/${decisionEditorEpoch}`}
                                resolution={preview.decision_resolution}
                                review={preview.duplicate_review}
                                studies={studies}
                                sourceLabels={sourceLabels}
                                disabled={disabled || busy !== ''}
                                onDecide={(input) => void decide(preview.preview_digest, input)}
                            />
                        )}
                        {studies.length > 0 ? (
                            <>
                                <StudiesSection
                                    key={accepted ? `snapshot/${snapshot?.id ?? ''}` : 'preview'}
                                    studies={studies}
                                    sources={sources}
                                    sourceLabels={sourceLabels}
                                />
                                {!accepted && (
                                    <Card>
                                        <CardHeader>
                                            <div className="flex min-w-0 flex-wrap items-start justify-between gap-3">
                                                <div className="min-w-0">
                                                    <CardTitle role="heading" aria-level={3}>
                                                        Stage a source
                                                    </CardTitle>
                                                    <CardDescription className="mt-1">
                                                        Add another RIS or NBIB export to this corpus.
                                                    </CardDescription>
                                                </div>
                                                <Button
                                                    variant="outline"
                                                    size="sm"
                                                    aria-expanded={stageOpen}
                                                    aria-controls="corpus-stage-form"
                                                    onClick={() => setStageOpen((open) => !open)}
                                                >
                                                    {stageOpen ? 'Hide' : 'Add source'}
                                                    {stageOpen ? (
                                                        <ChevronDown aria-hidden />
                                                    ) : (
                                                        <ChevronRight aria-hidden />
                                                    )}
                                                </Button>
                                            </div>
                                        </CardHeader>
                                        {stageOpen && (
                                            <CardContent id="corpus-stage-form">
                                                <StageSourceForm {...stageForm} />
                                            </CardContent>
                                        )}
                                    </Card>
                                )}
                            </>
                        ) : (
                            <Card>
                                <CardContent className="flex flex-col gap-4">
                                    <Empty className="border border-dashed">
                                        <EmptyHeader>
                                            <EmptyMedia variant="icon">
                                                <FileText aria-hidden />
                                            </EmptyMedia>
                                            <EmptyTitle>
                                                {sources.length === 0
                                                    ? 'No sources staged yet'
                                                    : 'No records staged yet'}
                                            </EmptyTitle>
                                            <EmptyDescription>
                                                Stage a RIS or NBIB export. Original files are kept unchanged, matching
                                                records may be grouped into studies, and nothing enters screening until
                                                you accept the corpus.
                                            </EmptyDescription>
                                        </EmptyHeader>
                                    </Empty>
                                    {!accepted && <StageSourceForm {...stageForm} />}
                                </CardContent>
                            </Card>
                        )}
                    </>
                )}
            </section>
        </TooltipProvider>
    );
}

function DecisionPreview({
    resolution,
    review,
    studies,
    sourceLabels,
    disabled,
    onDecide,
}: {
    resolution: DecisionResolutionPreview;
    review: DuplicateReviewPreview;
    studies: CorpusStudy[];
    sourceLabels: Map<string, string>;
    disabled: boolean;
    onDecide: (input: {
        members: string[];
        action: string;
        representative?: string;
        field_sources?: Record<string, string>;
        supersedes_id?: string;
        rationale: string;
    }) => void;
}) {
    const [page, setPage] = useState(0);
    const [choicePage, setChoicePage] = useState(0);
    const [selected, setSelected] = useState('');
    const [action, setAction] = useState('');
    const [representative, setRepresentative] = useState('');
    const [rationale, setRationale] = useState('');
    const [undoTarget, setUndoTarget] = useState('');
    const [undoRationale, setUndoRationale] = useState('');
    const [fieldSources, setFieldSources] = useState<Record<string, string>>({});
    const records = new Map(studies.flatMap((study) => study.records).map((record) => [record.occurrence_ref, record]));
    const evidence = new Map(review.occurrences.map((item) => [item.ref, item.available_fields ?? {}]));
    const choices = Array.from(
        new Map(
            [...review.groups, ...review.candidate_components]
                .filter((g) => g.members.length > 1)
                .map((g) => [JSON.stringify(g.members), g]),
        ).values(),
    );
    const group = choices.find((g) => JSON.stringify(g.members) === selected);
    const choicePages = Math.max(1, Math.ceil(choices.length / PAGE_SIZE));
    const currentChoicePage = Math.min(choicePage, choicePages - 1);
    if (choices.length === 0 && resolution.decisions.length === 0) return null;
    const changed = resolution.groups.filter((item) => item.decision_id);
    const pages = Math.max(1, Math.ceil(changed.length / PAGE_SIZE));
    const current = Math.min(page, pages - 1);
    function label(ref: string) {
        const record = records.get(ref);
        return record
            ? `${sourceLabels.get(record.source_id) ?? 'Source'} · record ${record.position} · ${record.title || '(no title)'} · source ${record.source_id}`
            : ref;
    }
    function head(members: string[]) {
        return resolution.heads.find((h) => JSON.stringify(h.members) === JSON.stringify(members))?.head_id;
    }
    return (
        <Card>
            <CardHeader>
                <CardTitle role="heading" aria-level={3}>
                    Duplicate decisions preview
                </CardTitle>
                <CardDescription>
                    Review the proposed groups and field sources. Acceptance freezes these choices; overlapping or
                    incomplete decisions must be resolved first.
                </CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col gap-3">
                {resolution.conflicts.map((conflict, index) => (
                    <Alert variant="destructive" key={index}>
                        <AlertDescription>
                            {conflict.reason}: {conflict.members.map(label).join('; ')}
                        </AlertDescription>
                    </Alert>
                ))}
                {resolution.decisions.map((decision) => (
                    <div key={decision.id} className="text-sm">
                        <strong>{decision.action === 'confirm' ? 'Confirm together' : 'Keep separate'}</strong> ·{' '}
                        {decision.actor} · {decision.rationale}
                        <div>{decision.members.map(label).join('; ')}</div>
                        {decision.representative && <div>Preferred record: {label(decision.representative)}</div>}
                        {Object.entries(decision.field_sources ?? {}).map(([field, ref]) => (
                            <div key={field}>
                                {field}: {label(ref)} — {evidence.get(ref)?.[field] ?? 'Unavailable'}
                            </div>
                        ))}
                        <Button
                            size="sm"
                            variant="outline"
                            disabled={disabled}
                            onClick={() => {
                                setUndoTarget(decision.id);
                                setUndoRationale('');
                            }}
                        >
                            Undo decision
                        </Button>
                        {undoTarget === decision.id && (
                            <div>
                                <FieldLabel htmlFor="undo-rationale">Reason for undo</FieldLabel>
                                <Input
                                    id="undo-rationale"
                                    value={undoRationale}
                                    onChange={(e) => setUndoRationale(e.target.value)}
                                    maxLength={1000}
                                />
                                <Button
                                    size="sm"
                                    disabled={disabled || !undoRationale.trim()}
                                    onClick={() =>
                                        onDecide({
                                            members: decision.members,
                                            action: 'undo',
                                            supersedes_id: decision.head_id,
                                            rationale: undoRationale,
                                        })
                                    }
                                >
                                    Confirm undo
                                </Button>
                            </div>
                        )}
                    </div>
                ))}
                {changed.slice(current * PAGE_SIZE, (current + 1) * PAGE_SIZE).map((item, index) => (
                    <div key={index} className="text-sm">
                        Proposed group: {item.members.map(label).join('; ')}
                        {item.representative && <div>Preferred record: {label(item.representative)}</div>}
                        {item.resolved &&
                            Object.entries(item.resolved.sources).map(([field, ref]) => {
                                const values = item.resolved as unknown as Record<
                                    string,
                                    string | number | string[] | null | undefined
                                >;
                                const value = values[field];
                                return (
                                    <div key={field}>
                                        {field}: {Array.isArray(value) ? value.join('; ') : (value ?? 'Not available')}{' '}
                                        — {label(ref)} (
                                        {item.resolved!.explicit_fields.includes(field)
                                            ? 'chosen'
                                            : 'preferred record fallback'}
                                        )
                                    </div>
                                );
                            })}
                    </div>
                ))}
                {pages > 1 && (
                    <div className="flex gap-2">
                        <Button
                            variant="outline"
                            size="sm"
                            disabled={current === 0}
                            onClick={() => setPage(current - 1)}
                        >
                            Previous
                        </Button>
                        <span>
                            Page {current + 1} of {pages}
                        </span>
                        <Button
                            variant="outline"
                            size="sm"
                            disabled={current + 1 === pages}
                            onClick={() => setPage(current + 1)}
                        >
                            Next
                        </Button>
                    </div>
                )}
                {choices.length > 0 && (
                    <>
                        <FieldLabel htmlFor="decision-group">Group to review</FieldLabel>
                        <select
                            id="decision-group"
                            value={selected}
                            onChange={(e) => {
                                setSelected(e.target.value);
                                setAction('');
                                setRationale('');
                                setUndoTarget('');
                                setUndoRationale('');
                                setRepresentative('');
                                setFieldSources({});
                            }}
                        >
                            <option value="">Choose a group</option>
                            {choices
                                .slice(currentChoicePage * PAGE_SIZE, (currentChoicePage + 1) * PAGE_SIZE)
                                .map((g) => (
                                    <option key={JSON.stringify(g.members)} value={JSON.stringify(g.members)}>
                                        {g.members.map(label).join('; ')}
                                    </option>
                                ))}
                        </select>
                        {choicePages > 1 && (
                            <div className="flex gap-2">
                                <Button
                                    variant="outline"
                                    size="sm"
                                    disabled={currentChoicePage === 0}
                                    onClick={() => {
                                        setChoicePage(currentChoicePage - 1);
                                        setSelected('');
                                        setRationale('');
                                        setAction('');
                                    }}
                                >
                                    Previous groups
                                </Button>
                                <span>
                                    Groups page {currentChoicePage + 1} of {choicePages}
                                </span>
                                <Button
                                    variant="outline"
                                    size="sm"
                                    disabled={currentChoicePage + 1 === choicePages}
                                    onClick={() => {
                                        setChoicePage(currentChoicePage + 1);
                                        setSelected('');
                                    }}
                                >
                                    Next groups
                                </Button>
                            </div>
                        )}
                        <FieldLabel htmlFor="decision-action">Decision</FieldLabel>
                        <select
                            id="decision-action"
                            value={action}
                            onChange={(e) => {
                                setAction(e.target.value);
                                setRationale('');
                                setRepresentative('');
                                setFieldSources({});
                            }}
                        >
                            <option value="">Choose a decision</option>
                            <option value="keep_separate">Keep separate</option>
                            <option value="confirm">Confirm together</option>
                        </select>
                        {group && action === 'confirm' && (
                            <>
                                <FieldLabel htmlFor="decision-representative">Preferred record</FieldLabel>
                                <select
                                    id="decision-representative"
                                    value={representative}
                                    onChange={(e) => setRepresentative(e.target.value)}
                                >
                                    <option value="">Choose a record</option>
                                    {group.members.map((ref) => (
                                        <option key={ref} value={ref}>
                                            {label(ref)}
                                        </option>
                                    ))}
                                </select>
                                {['title', 'authors', 'year', 'abstract', 'venue', 'publication_type'].map((field) => (
                                    <div key={field}>
                                        <FieldLabel htmlFor={`source-${field}`}>{field} source (optional)</FieldLabel>
                                        <select
                                            id={`source-${field}`}
                                            value={fieldSources[field] ?? ''}
                                            onChange={(e) =>
                                                setFieldSources((previous) => {
                                                    const next = { ...previous };
                                                    if (e.target.value) next[field] = e.target.value;
                                                    else delete next[field];
                                                    return next;
                                                })
                                            }
                                        >
                                            <option value="">No selection</option>
                                            {group.members
                                                .filter((ref) => evidence.get(ref)?.[field] !== undefined)
                                                .map((ref) => (
                                                    <option key={ref} value={ref}>
                                                        {label(ref)} — {evidence.get(ref)?.[field]}
                                                    </option>
                                                ))}
                                        </select>
                                    </div>
                                ))}
                            </>
                        )}
                    </>
                )}
                <FieldLabel htmlFor="decision-rationale">Reason for decision</FieldLabel>
                <Input
                    id="decision-rationale"
                    value={rationale}
                    onChange={(e) => setRationale(e.target.value)}
                    maxLength={1000}
                />
                {group && (
                    <Button
                        disabled={disabled || !action || !rationale.trim() || (action === 'confirm' && !representative)}
                        onClick={() =>
                            onDecide({
                                members: group.members,
                                action,
                                ...(action === 'confirm' ? { representative, field_sources: fieldSources } : {}),
                                ...(head(group.members) ? { supersedes_id: head(group.members) } : {}),
                                rationale,
                            })
                        }
                    >
                        Record decision
                    </Button>
                )}
            </CardContent>
        </Card>
    );
}

function CorpusSkeleton() {
    return (
        <div className="flex flex-col gap-4">
            <span className="sr-only" role="status">
                Loading corpus…
            </span>
            <div className="grid grid-cols-2 gap-3 lg:grid-cols-4" aria-hidden="true">
                {[0, 1, 2, 3].map((item) => (
                    <Skeleton key={item} className="h-20 rounded-xl" />
                ))}
            </div>
            <Skeleton className="h-24 rounded-xl" aria-hidden="true" />
            <Skeleton className="h-72 rounded-xl" aria-hidden="true" />
        </div>
    );
}

function SnapshotStrip({ snapshot }: { snapshot: CorpusSnapshot }) {
    return (
        <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1 rounded-xl border border-border bg-muted/30 px-4 py-2.5 text-xs text-muted-foreground">
            <span className="font-medium text-foreground">Accepted snapshot</span>
            <span className="font-mono">{snapshot.id}</span>
            <span className="min-w-0 font-mono break-all">{snapshot.fingerprint}</span>
            <span>
                protocol v{snapshot.protocol_version} · {shortDigest(snapshot.protocol_fingerprint)}
            </span>
            <span>{snapshot.dedup_algorithm_version}</span>
            <span>
                accepted {formatDate(snapshot.created_at)} by {snapshot.created_by}
            </span>
        </div>
    );
}

function Counter({ label, value }: { label: string; value: number }) {
    return (
        <div className="rounded-xl border border-border bg-card p-4">
            <p className="text-xs font-medium tracking-wide text-muted-foreground uppercase">{label}</p>
            <p className="mt-1 text-2xl font-semibold tabular-nums">{count(value)}</p>
        </div>
    );
}

function SourcesCard({ sources, accepted }: { sources: CorpusSource[]; accepted: boolean }) {
    return (
        <Card>
            <CardHeader>
                <CardTitle role="heading" aria-level={3} className="flex flex-wrap items-center gap-2">
                    Sources <Badge variant="outline">{sources.length}</Badge>
                </CardTitle>
                <CardDescription>
                    Original files are stored unchanged.
                    {accepted
                        ? ' The corpus is accepted; sources are frozen.'
                        : ' Records are grouped when supported by matching evidence.'}
                </CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col gap-2">
                {sources.map((source) => (
                    <SourceRow key={source.id} source={source} accepted={accepted} />
                ))}
            </CardContent>
        </Card>
    );
}

function SourceRow({ source, accepted }: { source: CorpusSource; accepted: boolean }) {
    return (
        <div className="flex min-w-0 flex-wrap items-start justify-between gap-3 rounded-xl border border-border p-3">
            <div className="flex min-w-0 items-start gap-3">
                <span
                    aria-hidden="true"
                    className="grid size-9 shrink-0 place-items-center rounded-lg bg-muted text-muted-foreground"
                >
                    <FileText className="size-4" />
                </span>
                <div className="min-w-0">
                    <p className="flex flex-wrap items-center gap-2 text-sm font-semibold">
                        <span className="break-words">{source.label}</span>
                        <Badge variant="outline">{source.format.toUpperCase()}</Badge>
                        <Badge variant={accepted ? 'default' : 'secondary'}>{accepted ? 'Accepted' : 'Staged'}</Badge>
                    </p>
                    <p className="mt-0.5 truncate font-mono text-xs text-muted-foreground" title={source.file_name}>
                        {source.file_name}
                    </p>
                    <p className="mt-0.5 text-xs text-muted-foreground">
                        Staged {formatDate(source.created_at)} · {formatBytes(source.byte_size)} · sha256{' '}
                        {shortDigest(source.sha256)}
                    </p>
                    {source.diagnostics.length > 0 && (
                        <details className="mt-1 text-xs text-amber-700">
                            <summary className="cursor-pointer">
                                {source.diagnostics.length} parser diagnostic
                                {source.diagnostics.length === 1 ? '' : 's'}
                            </summary>
                            <ul className="mt-1 flex flex-col gap-0.5">
                                {source.diagnostics.map((diagnostic, index) => (
                                    <li key={index} className="min-w-0 break-words">
                                        Line {diagnostic.line} · {diagnostic.code} · {diagnostic.message}
                                    </li>
                                ))}
                            </ul>
                        </details>
                    )}
                </div>
            </div>
            <div className="text-right">
                <p className="text-sm font-semibold tabular-nums">{count(source.record_count)} records</p>
                <p className="text-xs text-muted-foreground">source #{source.staging_seq}</p>
            </div>
        </div>
    );
}

function StageSourceForm({ label, file, busy, disabled, onLabel, onFile, onStage }: StageFormProps) {
    return (
        <div className="flex flex-col gap-3">
            <div className="grid min-w-0 gap-3 sm:grid-cols-2">
                <Field>
                    <FieldLabel htmlFor="corpus-source-label">Source label</FieldLabel>
                    <Input
                        id="corpus-source-label"
                        value={label}
                        disabled={disabled}
                        placeholder="e.g. Harvest"
                        onChange={(e) => onLabel(e.target.value)}
                    />
                </Field>
                <Field>
                    <FieldLabel htmlFor="corpus-source-file">RIS or NBIB file</FieldLabel>
                    <Input
                        id="corpus-source-file"
                        type="file"
                        accept=".ris,.nbib"
                        disabled={busy || disabled}
                        onChange={(e) => onFile(e.target.files?.[0] ?? null)}
                    />
                </Field>
            </div>
            <div className="flex flex-wrap items-center gap-2">
                <Button disabled={busy || disabled || !file || !label.trim()} onClick={onStage}>
                    {busy && <Spinner />}
                    Stage source
                </Button>
                {file && <span className="min-w-0 truncate text-xs text-muted-foreground">{file.name}</span>}
            </div>
        </div>
    );
}

function StudiesSection({
    studies,
    sources,
    sourceLabels,
}: {
    studies: CorpusStudy[];
    sources: CorpusSource[];
    sourceLabels: Map<string, string>;
}) {
    const [query, setQuery] = useState('');
    const [duplicatesOnly, setDuplicatesOnly] = useState(false);
    const [sourceFilter, setSourceFilter] = useState('all');
    const [page, setPage] = useState(0);
    const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set());

    const sourceItems = useMemo(() => {
        const items: Record<string, string> = { all: 'All sources' };
        for (const source of sources) items[source.id] = source.label;
        return items;
    }, [sources]);

    const mergedStudies = useMemo(() => studies.filter((study) => study.records.length > 1).length, [studies]);

    const filtered = useMemo(() => {
        const needle = query.trim().toLowerCase();
        return studies.filter((study) => {
            if (duplicatesOnly && study.records.length < 2) return false;
            if (sourceFilter !== 'all' && !study.records.some((record) => record.source_id === sourceFilter)) {
                return false;
            }
            if (!needle) return true;
            return study.records.some((record) =>
                searchText(record, sourceLabels.get(record.source_id)).includes(needle),
            );
        });
    }, [studies, query, duplicatesOnly, sourceFilter, sourceLabels]);

    const pageCount = Math.max(1, Math.ceil(filtered.length / PAGE_SIZE));
    const currentPage = Math.min(page, pageCount - 1);
    const start = currentPage * PAGE_SIZE;
    const paged = filtered.slice(start, start + PAGE_SIZE);

    function toggleStudy(id: string) {
        setExpanded((current) => {
            const next = new Set(current);
            if (next.has(id)) next.delete(id);
            else next.add(id);
            return next;
        });
    }

    function resetFilters() {
        setQuery('');
        setDuplicatesOnly(false);
        setSourceFilter('all');
        setPage(0);
    }

    return (
        <Card>
            <CardHeader>
                <CardTitle role="heading" aria-level={3} className="flex flex-wrap items-center gap-2">
                    Studies <Badge variant="outline">{count(studies.length)}</Badge>
                    {mergedStudies > 0 && <Badge variant="secondary">{count(mergedStudies)} merged</Badge>}
                </CardTitle>
                <CardDescription>
                    One row per study. Expand a merged row to see each underlying record and its identifiers.
                </CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col gap-3">
                <div className="flex min-w-0 flex-col gap-2 lg:flex-row lg:items-center">
                    <div className="relative min-w-0 flex-1">
                        <Search
                            aria-hidden="true"
                            className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground"
                        />
                        <Input
                            aria-label="Search studies"
                            className="pl-8"
                            placeholder="Search title, DOI or author…"
                            value={query}
                            onChange={(e) => {
                                setQuery(e.target.value);
                                setPage(0);
                            }}
                        />
                    </div>
                    <div className="flex flex-wrap items-center gap-1.5">
                        <FilterChip
                            active={!duplicatesOnly}
                            onClick={() => {
                                setDuplicatesOnly(false);
                                setPage(0);
                            }}
                        >
                            All
                        </FilterChip>
                        <FilterChip
                            active={duplicatesOnly}
                            onClick={() => {
                                setDuplicatesOnly((value) => !value);
                                setPage(0);
                            }}
                        >
                            Automatically grouped
                            <span className="tabular-nums opacity-70">{count(mergedStudies)}</span>
                        </FilterChip>
                        {sources.length > 1 && (
                            <Select
                                value={sourceFilter}
                                items={sourceItems}
                                onValueChange={(value) => {
                                    setSourceFilter(value ?? 'all');
                                    setPage(0);
                                }}
                            >
                                <SelectTrigger aria-label="Filter studies by source" className="h-8">
                                    <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                    <SelectGroup>
                                        {Object.entries(sourceItems).map(([value, text]) => (
                                            <SelectItem key={value} value={value}>
                                                {text}
                                            </SelectItem>
                                        ))}
                                    </SelectGroup>
                                </SelectContent>
                            </Select>
                        )}
                    </div>
                </div>

                {filtered.length === 0 ? (
                    <Empty className="border border-dashed">
                        <EmptyHeader>
                            <EmptyTitle>No studies match</EmptyTitle>
                            <EmptyDescription>Clear the search or filters to see the full corpus.</EmptyDescription>
                        </EmptyHeader>
                        <EmptyContent>
                            <Button variant="outline" size="sm" onClick={resetFilters}>
                                Clear filters
                            </Button>
                        </EmptyContent>
                    </Empty>
                ) : (
                    <>
                        <div className="hidden max-h-[68vh] min-w-0 overflow-auto rounded-xl border border-border [&_[data-slot=table-container]]:overflow-visible md:block">
                            <Table className="table-fixed">
                                <TableCaption className="sr-only">Studies in the corpus</TableCaption>
                                <TableHeader className="[&_th]:sticky [&_th]:top-0 [&_th]:z-10 [&_th]:bg-card [&_th]:shadow-[0_1px_0_0_var(--border)]">
                                    <TableRow className="hover:bg-transparent">
                                        <TableHead className="w-10">
                                            <span className="sr-only">Merge details</span>
                                        </TableHead>
                                        <TableHead>Study</TableHead>
                                        <TableHead className="w-44">DOI</TableHead>
                                        <TableHead className="w-24">Records</TableHead>
                                        <TableHead className="w-36">Source</TableHead>
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {paged.map((study) => {
                                        const id = studyKey(study);
                                        const open = expanded.has(id);
                                        const merged = study.records.length > 1;
                                        const expandable = merged || !!study.resolved_fields;
                                        return (
                                            <Fragment key={id}>
                                                <TableRow>
                                                    <TableCell className="align-top">
                                                        {expandable && (
                                                            <Button
                                                                variant="ghost"
                                                                size="icon-xs"
                                                                className="mt-0.5 -ml-1"
                                                                aria-expanded={open}
                                                                aria-controls={recordsID(id, 'table')}
                                                                aria-label={
                                                                    open
                                                                        ? merged
                                                                            ? 'Hide merged records'
                                                                            : 'Hide source details'
                                                                        : merged
                                                                          ? `Show ${study.records.length} merged records`
                                                                          : 'Show source details'
                                                                }
                                                                onClick={() => toggleStudy(id)}
                                                            >
                                                                {open ? (
                                                                    <ChevronDown aria-hidden="true" />
                                                                ) : (
                                                                    <ChevronRight aria-hidden="true" />
                                                                )}
                                                            </Button>
                                                        )}
                                                    </TableCell>
                                                    <TableCell className="min-w-0 align-top whitespace-normal">
                                                        <p className="line-clamp-2 text-sm leading-snug font-medium">
                                                            <Truncated text={studyTitle(study)} />
                                                            {studyYear(study) && (
                                                                <span className="text-muted-foreground">
                                                                    {' '}
                                                                    ({studyYear(study)})
                                                                </span>
                                                            )}
                                                        </p>
                                                        <p className="truncate text-xs text-muted-foreground">
                                                            {authorLine(study)}
                                                        </p>
                                                    </TableCell>
                                                    <TableCell className="align-top whitespace-normal">
                                                        <StudyDOI study={study} />
                                                    </TableCell>
                                                    <TableCell className="align-top">
                                                        <Badge
                                                            variant={merged ? 'secondary' : 'outline'}
                                                            title={`${study.records.length} record${study.records.length === 1 ? '' : 's'} merged into this study`}
                                                        >
                                                            {study.records.length}
                                                        </Badge>
                                                    </TableCell>
                                                    <TableCell className="align-top whitespace-normal">
                                                        <StudySources study={study} labels={sourceLabels} />
                                                    </TableCell>
                                                </TableRow>
                                                {open && (
                                                    <TableRow
                                                        id={recordsID(id, 'table')}
                                                        className="bg-muted/30 hover:bg-muted/30"
                                                    >
                                                        <TableCell colSpan={5} className="p-0 whitespace-normal">
                                                            <StudyRecords study={study} labels={sourceLabels} />
                                                        </TableCell>
                                                    </TableRow>
                                                )}
                                            </Fragment>
                                        );
                                    })}
                                </TableBody>
                            </Table>
                        </div>

                        <ul className="flex flex-col gap-2 md:hidden" aria-label="Studies">
                            {paged.map((study) => {
                                const id = studyKey(study);
                                const open = expanded.has(id);
                                const merged = study.records.length > 1;
                                const expandable = merged || !!study.resolved_fields;
                                const doi = studyDOI(study);
                                return (
                                    <li
                                        key={id}
                                        className="flex min-w-0 flex-col gap-2 rounded-xl border border-border bg-card p-3"
                                    >
                                        <div className="flex min-w-0 items-start justify-between gap-2">
                                            <div className="min-w-0">
                                                <p className="line-clamp-2 text-sm leading-snug font-medium">
                                                    {studyTitle(study)}
                                                    {studyYear(study) && (
                                                        <span className="text-muted-foreground">
                                                            {' '}
                                                            ({studyYear(study)})
                                                        </span>
                                                    )}
                                                </p>
                                                <p className="mt-0.5 truncate font-mono text-xs text-muted-foreground">
                                                    {doi || 'No DOI'}
                                                </p>
                                            </div>
                                            <Badge variant={merged ? 'secondary' : 'outline'} className="shrink-0">
                                                {study.records.length}
                                            </Badge>
                                        </div>
                                        <StudySources study={study} labels={sourceLabels} />
                                        {expandable && (
                                            <Button
                                                variant="ghost"
                                                size="sm"
                                                className="justify-self-start self-start"
                                                aria-expanded={open}
                                                aria-controls={recordsID(id, 'cards')}
                                                onClick={() => toggleStudy(id)}
                                            >
                                                {open ? (
                                                    <ChevronDown aria-hidden="true" />
                                                ) : (
                                                    <ChevronRight aria-hidden="true" />
                                                )}
                                                {open
                                                    ? 'Hide records'
                                                    : merged
                                                      ? `View ${study.records.length} records`
                                                      : 'View source details'}
                                            </Button>
                                        )}
                                        {open && (
                                            <div id={recordsID(id, 'cards')}>
                                                <StudyRecords study={study} labels={sourceLabels} className="pt-1" />
                                            </div>
                                        )}
                                    </li>
                                );
                            })}
                        </ul>

                        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border pt-3 text-sm text-muted-foreground">
                            <span className="tabular-nums">
                                {count(start + 1)}-{count(Math.min(start + PAGE_SIZE, filtered.length))} of{' '}
                                {count(filtered.length)} studies
                                {filtered.length !== studies.length && ` · filtered from ${count(studies.length)}`}
                            </span>
                            <div className="flex items-center gap-2">
                                <Button
                                    variant="outline"
                                    size="sm"
                                    disabled={currentPage === 0}
                                    onClick={() => setPage(currentPage - 1)}
                                >
                                    Previous
                                </Button>
                                <span className="text-xs tabular-nums">
                                    Page {currentPage + 1} of {pageCount}
                                </span>
                                <Button
                                    variant="outline"
                                    size="sm"
                                    disabled={currentPage + 1 >= pageCount}
                                    onClick={() => setPage(currentPage + 1)}
                                >
                                    Next
                                </Button>
                            </div>
                        </div>
                    </>
                )}
            </CardContent>
        </Card>
    );
}

function StudyDOI({ study }: { study: CorpusStudy }) {
    const doi = studyDOI(study);
    if (!doi) return <span className="text-xs text-muted-foreground">-</span>;
    return (
        <Truncated
            text={doi}
            className="block max-w-full truncate font-mono text-xs"
            tooltipClassName="max-w-sm whitespace-normal break-all"
        />
    );
}

function StudySources({ study, labels }: { study: CorpusStudy; labels: Map<string, string> }) {
    const unique = [...new Set(study.records.map((record) => labels.get(record.source_id) ?? 'Unknown source'))];
    if (unique.length === 0) return <span className="text-xs text-muted-foreground">-</span>;
    return (
        <div className="flex min-w-0 flex-wrap gap-1">
            {unique.slice(0, 2).map((source) => (
                <Badge key={source} variant="outline" className="max-w-full min-w-0 truncate">
                    {source}
                </Badge>
            ))}
            {unique.length > 2 && <Badge variant="ghost">+{unique.length - 2}</Badge>}
        </div>
    );
}

function StudyRecords({
    study,
    labels,
    className = 'px-4 py-3',
}: {
    study: CorpusStudy;
    labels: Map<string, string>;
    className?: string;
}) {
    return (
        <div className={`flex min-w-0 flex-col gap-2 ${className}`}>
            <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                <Badge variant="outline">{ruleLabel(study.rule)}</Badge>
                <span>
                    {study.records.length} {study.records.length === 1 ? 'record' : 'records'} for this study
                </span>
            </div>
            {study.display_abstract && (
                <p className="line-clamp-2 text-xs text-muted-foreground">{study.display_abstract}</p>
            )}
            {study.resolved_fields && (
                <details className="text-xs">
                    <summary>Resolved field sources</summary>
                    <ul>
                        {Object.entries(study.resolved_fields.sources).map(([field, ref]) => {
                            const record = study.records.find((item) => item.occurrence_ref === ref);
                            const values = study.resolved_fields as unknown as Record<
                                string,
                                string | number | string[] | null | undefined
                            >;
                            const value = values[field];
                            return (
                                <li key={field}>
                                    {field}: {Array.isArray(value) ? value.join('; ') : (value ?? 'Not available')} —{' '}
                                    {record
                                        ? `${labels.get(record.source_id) ?? 'Unknown source'} · record ${record.position} · source ${record.source_id}`
                                        : ref}{' '}
                                    (
                                    {study.resolved_fields!.explicit_fields.includes(field)
                                        ? 'chosen'
                                        : 'preferred record fallback'}
                                    )
                                </li>
                            );
                        })}
                    </ul>
                </details>
            )}
            <ul className="flex min-w-0 flex-col divide-y divide-border overflow-hidden rounded-lg border border-border bg-card">
                {study.records.map((record) => (
                    <li key={record.id} className="flex min-w-0 flex-col gap-1 p-3">
                        <p className="min-w-0 text-sm leading-snug font-medium break-words">
                            {record.title?.trim() || '(no title)'}
                        </p>
                        <p className="text-xs text-muted-foreground">
                            {record.authors.length > 0 ? record.authors.join('; ') : 'No authors'}
                            {record.year ? ` · ${record.year}` : ''}
                            {' · '}
                            {labels.get(record.source_id) ?? 'Unknown source'}
                        </p>
                        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
                            {record.doi_normalized && (
                                <span className="font-mono break-all">doi:{record.doi_normalized}</span>
                            )}
                            {record.doi_original && record.doi_original !== record.doi_normalized && (
                                <span className="font-mono break-all">as staged:{record.doi_original}</span>
                            )}
                            {record.pubmed_id && <span className="font-mono">PMID {record.pubmed_id}</span>}
                            <span>record #{record.position}</span>
                        </div>
                    </li>
                ))}
            </ul>
        </div>
    );
}

function FilterChip({ active, onClick, children }: { active: boolean; onClick: () => void; children: ReactNode }) {
    return (
        <button
            type="button"
            aria-pressed={active}
            onClick={onClick}
            className={`inline-flex h-8 items-center gap-1.5 rounded-full border px-3 text-xs font-medium transition-colors ${
                active
                    ? 'border-primary bg-primary text-primary-foreground'
                    : 'border-border bg-background text-muted-foreground hover:bg-muted hover:text-foreground'
            }`}
        >
            {children}
        </button>
    );
}

function Truncated({
    text,
    className,
    tooltipClassName,
}: {
    text: string;
    className?: string;
    tooltipClassName?: string;
}) {
    return (
        <Tooltip>
            <TooltipTrigger render={<span className={className} />}>{text}</TooltipTrigger>
            <TooltipContent className={tooltipClassName}>{text}</TooltipContent>
        </Tooltip>
    );
}

function CandidateReview({
    matching,
    studies,
    sourceLabels,
    accepted,
}: {
    matching: CorpusPreview | CorpusSnapshot;
    studies: CorpusStudy[];
    sourceLabels: Map<string, string>;
    accepted: boolean;
}) {
    const [page, setPage] = useState(0);
    const candidates = matching.candidates ?? [];
    const records = useMemo(
        () =>
            new Map(
                studies.flatMap((study) => study.records.map((record) => [record.occurrence_ref, record] as const)),
            ),
        [studies],
    );
    const groupByRef = new Map(
        studies.flatMap((study, index) => study.records.map((record) => [record.occurrence_ref, index] as const)),
    );
    const anyGrouped = candidates.some(
        (candidate) =>
            groupByRef.has(candidate.left) && groupByRef.get(candidate.left) === groupByRef.get(candidate.right),
    );
    const pages = Math.max(1, Math.ceil(candidates.length / 20));
    const current = Math.min(page, pages - 1);
    return (
        <Card>
            <CardHeader>
                <CardTitle>Possible duplicates ({candidates.length})</CardTitle>
                <CardDescription>
                    {anyGrouped
                        ? 'Some pairs have been grouped by a researcher decision. Check the Studies list for the resulting groups.'
                        : 'These records remain separate studies for screening.'}
                    {!accepted && ' Review the evidence before accepting.'}
                </CardDescription>
            </CardHeader>
            <CardContent>
                {matching.candidates_truncated && (
                    <p role="alert">
                        The candidate list is incomplete. The limit of {matching.max_candidates} suggestions was
                        reached.
                    </p>
                )}
                {candidates.length === 0 && (
                    <p>No possible duplicate pairs were reported in the available suggestions.</p>
                )}
                {candidates.slice(current * 20, current * 20 + 20).map((candidate, index) => (
                    <details key={candidate.left + '/' + candidate.right} className="my-2 rounded border p-3">
                        <summary className="cursor-pointer">Possible pair {current * 20 + index + 1}</summary>
                        <div className="grid gap-3 md:grid-cols-2">
                            {[candidate.left, candidate.right].map((ref) => {
                                const record = records.get(ref);
                                return (
                                    <div key={ref} className="min-w-0 break-words">
                                        <p className="font-semibold">{record?.title || 'Untitled record'}</p>
                                        <p>
                                            {record?.authors?.join(', ') || 'Authors unavailable'} ·{' '}
                                            {record?.year ?? 'Year unavailable'}
                                        </p>
                                        <p>DOI: {record?.doi_original || 'Unavailable'}</p>
                                        <p>{record?.abstract || 'Abstract unavailable'}</p>
                                        <p className="text-xs">
                                            {record
                                                ? (sourceLabels.get(record.source_id) ?? 'Unknown source') +
                                                  ' · record ' +
                                                  record.position
                                                : 'Source record unavailable'}
                                        </p>
                                    </div>
                                );
                            })}
                        </div>
                        <p>Match evidence</p>
                        <ul>
                            {candidate.evidence.map((e, i) => (
                                <li key={i}>
                                    {e.rule.replaceAll('_', ' ')} {e.identifier} {e.title} {e.first_author}
                                    {e.rule === 'title_first_author_year' && <> · year difference {e.year_delta}</>}
                                </li>
                            ))}
                        </ul>
                        {candidate.conflicts.length > 0 && (
                            <p>Conflicts: {candidate.conflicts.map((c) => c.replaceAll('_', ' ')).join(', ')}</p>
                        )}
                    </details>
                ))}
                {pages > 1 && (
                    <div className="flex gap-3">
                        <button type="button" disabled={current === 0} onClick={() => setPage(current - 1)}>
                            Previous pairs
                        </button>
                        <span>
                            Page {current + 1} of {pages}
                        </span>
                        <button type="button" disabled={current === pages - 1} onClick={() => setPage(current + 1)}>
                            Next pairs
                        </button>
                    </div>
                )}
            </CardContent>
        </Card>
    );
}

function BatchHistory({
    batches,
    records,
    sourceLabels,
    disabled,
    onUndo,
}: {
    batches: BatchSummary[];
    records: CorpusRecord[];
    sourceLabels: Map<string, string>;
    disabled: boolean;
    onUndo: (id: string, rationale: string) => void;
}) {
    const [rationale, setRationale] = useState<Record<string, string>>({});
    const byRef = new Map(records.map((record) => [record.occurrence_ref, record]));
    const label = (ref: string) => {
        const record = byRef.get(ref);
        return record
            ? `${sourceLabels.get(record.source_id) ?? 'Source'} · record ${record.position} · ${record.title || '(no title)'} · source ${record.source_id}`
            : `Unavailable record · ${ref}`;
    };
    return (
        <Card>
            <CardHeader>
                <CardTitle role="heading" aria-level={3}>
                    Batch decision history
                </CardTitle>
                <CardDescription>
                    Undo a whole batch before acceptance. If a decision was changed separately, review and undo those
                    decisions individually.
                </CardDescription>
            </CardHeader>
            <CardContent className="space-y-3">
                {batches.map((batch) => (
                    <div key={batch.id} className="rounded border p-3">
                        <p>
                            Batch {batch.id} · {batch.decisions.length} groups · {batch.actor}
                        </p>
                        <ul className="list-disc pl-5">
                            {batch.decisions.map((decision) => (
                                <li key={decision.id}>{decision.members.map(label).join('; ')}</li>
                            ))}
                        </ul>
                        {batch.can_undo ? (
                            <>
                                <label>
                                    Reason for undo
                                    <Input
                                        value={rationale[batch.id] ?? ''}
                                        disabled={disabled}
                                        onChange={(event) =>
                                            setRationale((previous) => ({
                                                ...previous,
                                                [batch.id]: event.target.value,
                                            }))
                                        }
                                    />
                                </label>
                                {Array.from((rationale[batch.id] ?? '').trim()).length > 1000 && (
                                    <p>Reason must be at most 1,000 characters.</p>
                                )}
                                <Button
                                    type="button"
                                    variant="outline"
                                    disabled={
                                        disabled ||
                                        !(rationale[batch.id] ?? '').trim() ||
                                        Array.from((rationale[batch.id] ?? '').trim()).length > 1000
                                    }
                                    onClick={() => onUndo(batch.id, rationale[batch.id].trim())}
                                >
                                    Undo batch
                                </Button>
                            </>
                        ) : (
                            <p>{batch.undo_reason}</p>
                        )}
                    </div>
                ))}
            </CardContent>
        </Card>
    );
}

function DuplicateAssessment({
    review,
    sourceLabels,
}: {
    review: NonNullable<CorpusPreview['duplicate_review']>;
    sourceLabels: Map<string, string>;
}) {
    const [page, setPage] = useState(0);
    const [targetComponent, setTargetComponent] = useState<number | null>(null);
    const entries = [
        ...review.groups.map((group, ordinal) => ({ kind: 'Proposed group', group, ordinal })),
        ...review.candidate_components.map((group, ordinal) => ({
            kind: 'Connected possible duplicates',
            group,
            ordinal,
        })),
    ];
    const evidence = new Map(review.occurrences.map((item) => [item.ref, item]));
    const pages = Math.max(1, Math.ceil(entries.length / 20));
    const current = Math.min(page, pages - 1);
    useEffect(() => {
        if (targetComponent === null) return;
        const detail = document.getElementById('duplicate-component-' + targetComponent) as HTMLDetailsElement | null;
        if (detail) {
            detail.open = true;
            detail.scrollIntoView({ block: 'nearest' });
            setTargetComponent(null);
        }
    }, [current, targetComponent]);
    return (
        <Card>
            <CardHeader>
                <CardTitle>Duplicate review assessment</CardTitle>
                <p className="text-xs text-muted-foreground">Advisory rule {review.rule_version}</p>
                <CardDescription>
                    Advisory only. Accepting the corpus still uses the groups in the Studies list. These assessments do
                    not change membership or resolve possible duplicates.
                </CardDescription>
            </CardHeader>
            <CardContent>
                {review.source_diagnostics.map((source) => (
                    <p key={source.source_id}>
                        {sourceLabels.get(source.source_id) ?? 'Unknown source'} has {source.diagnostics.length}{' '}
                        source-level diagnostic{source.diagnostics.length === 1 ? '' : 's'}. See Sources for details.
                    </p>
                ))}
                {review.candidate_list_incomplete && (
                    <p role="alert">The candidate list is incomplete; assessments require individual review.</p>
                )}
                {entries.length === 0 && <p>No proposed groups or connected candidate sets to assess.</p>}
                {entries.slice(current * 20, current * 20 + 20).map(({ kind, group, ordinal }) => (
                    <details
                        id={kind === 'Connected possible duplicates' ? 'duplicate-component-' + ordinal : undefined}
                        key={kind + group.members.join('/')}
                        className="my-2 rounded border p-3"
                    >
                        <summary>
                            {kind} {ordinal + 1} · {group.disposition.replaceAll('_', ' ')}
                        </summary>
                        <ul>
                            {group.reasons.map((reason, i) => (
                                <li key={i}>{reason}</li>
                            ))}
                        </ul>
                        {group.connected_component !== undefined && (
                            <Button
                                variant="outline"
                                onClick={() => {
                                    const index = group.connected_component!;
                                    setPage(Math.floor((review.groups.length + index) / 20));
                                    setTargetComponent(index);
                                }}
                            >
                                View connected possible duplicates {group.connected_component + 1}
                            </Button>
                        )}
                        {group.notes.map((note, i) => (
                            <p key={i}>{note}</p>
                        ))}
                        {[
                            ...(group.title_advisory ? [group.title_advisory] : []),
                            ...(group.title_advisories ?? []),
                        ].map((advisory) => (
                            <div key={advisory.doi}>
                                <p>
                                    Different titles share DOI {advisory.doi}. Review the sources; this is advisory, not
                                    a decision.
                                </p>
                                <p>
                                    {advisory.corpus_version} · {advisory.version}
                                </p>
                                <ul>
                                    {advisory.titles.map((title) => {
                                        const source = evidence.get(title.ref);
                                        return (
                                            <li key={title.ref}>
                                                {source
                                                    ? `${sourceLabels.get(source.source_id) ?? source.source_name} · record ${source.position} · source ${source.source_id}`
                                                    : title.ref}
                                                : {title.title} (comparison: {title.comparison_title})
                                            </li>
                                        );
                                    })}
                                </ul>
                            </div>
                        ))}
                        {(group.author_conflicts?.length ?? 0) > 0 && (
                            <div>
                                <p>Different author lists across records</p>
                                <ul>
                                    {group.author_conflicts!.map((value) => {
                                        const source = evidence.get(value.ref);
                                        const label = source
                                            ? (sourceLabels.get(source.source_id) ?? source.source_name) +
                                              ' · record ' +
                                              source.position
                                            : 'Source record unavailable';
                                        return (
                                            <li key={value.ref}>
                                                {label}: {value.authors.join(', ')}
                                            </li>
                                        );
                                    })}
                                </ul>
                            </div>
                        )}
                        {group.identifier_conflicts.map((conflict) => (
                            <div key={conflict.kind}>
                                <p>Conflicting {conflict.kind.toUpperCase()}</p>
                                <ul>
                                    {conflict.values.map((value, index) => {
                                        const source = evidence.get(value.ref);
                                        const label = source
                                            ? (sourceLabels.get(source.source_id) ?? source.source_name) +
                                              ' · record ' +
                                              source.position
                                            : 'Source record unavailable';
                                        return (
                                            <li key={value.ref + index}>
                                                {label}: {value.value}
                                            </li>
                                        );
                                    })}
                                </ul>
                            </div>
                        ))}
                        <ul>
                            {group.members.map((ref) => {
                                const item = evidence.get(ref);
                                return (
                                    <li key={ref}>
                                        {item
                                            ? (sourceLabels.get(item.source_id) ?? item.source_name) +
                                              ' · record ' +
                                              item.position
                                            : 'Source record unavailable'}
                                    </li>
                                );
                            })}
                        </ul>
                    </details>
                ))}
                {pages > 1 && (
                    <div className="flex gap-3">
                        <button type="button" disabled={current === 0} onClick={() => setPage(current - 1)}>
                            Previous assessments
                        </button>
                        <span>
                            Page {current + 1} of {pages}
                        </span>
                        <button type="button" disabled={current === pages - 1} onClick={() => setPage(current + 1)}>
                            Next assessments
                        </button>
                    </div>
                )}
            </CardContent>
        </Card>
    );
}
