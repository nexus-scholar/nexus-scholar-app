import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';

import type { CorpusRecord } from './api';

export type BatchPreview = {
    preview_digest: string;
    eligible: { members: string[]; reason: string }[];
    excluded: { members: string[]; reason: string }[];
};

export type BatchApplyInput = {
    preview_digest: string;
    decisions: {
        members: string[];
        representative: string;
        field_sources?: Record<string, string>;
    }[];
    rationale: string;
};

type Props = {
    preview: BatchPreview;
    records: CorpusRecord[];
    sourceLabels: Map<string, string>;
    evidence: Map<string, Record<string, string>>;
    disabled: boolean;
    onApply: (input: BatchApplyInput) => Promise<void>;
};

const PAGE_SIZE = 50;

export function BatchDuplicateReview(props: Props) {
    return <BatchReview key={props.preview.preview_digest} {...props} />;
}

function BatchReview({ preview, records, sourceLabels, evidence, disabled, onApply }: Props) {
    const [page, setPage] = useState(0);
    const [excludedPage, setExcludedPage] = useState(0);
    const [selected, setSelected] = useState<Record<string, string>>({});
    const [rationale, setRationale] = useState('');
    const [submitted, setSubmitted] = useState(false);
    const byRef = new Map(records.map((record) => [record.occurrence_ref, record]));
    const pages = Math.max(1, Math.ceil(preview.eligible.length / PAGE_SIZE));
    const currentPage = Math.min(page, pages - 1);
    const excludedPages = Math.max(1, Math.ceil(preview.excluded.length / PAGE_SIZE));
    const currentExcludedPage = Math.min(excludedPage, excludedPages - 1);
    const selectedGroups = preview.eligible.filter((group) => Object.hasOwn(selected, JSON.stringify(group.members)));
    const ready =
        selectedGroups.length > 0 &&
        selectedGroups.every((group) => group.members.includes(selected[JSON.stringify(group.members)])) &&
        rationale.trim().length > 0 &&
        Array.from(rationale.trim()).length <= 1000;

    function label(ref: string) {
        const record = byRef.get(ref);
        return record
            ? `${sourceLabels.get(record.source_id) ?? 'Source'} · record ${record.position} · ${record.title || '(no title)'} · source ${record.source_id}`
            : `Unavailable record · ${ref}`;
    }

    function toggle(members: string[], checked: boolean) {
        const key = JSON.stringify(members);
        setSelected((previous) => {
            const next = { ...previous };
            if (checked && Object.keys(next).length < PAGE_SIZE) next[key] = '';
            else delete next[key];
            return next;
        });
        setRationale('');
    }

    return (
        <Card>
            <CardHeader>
                <CardTitle role="heading" aria-level={3}>
                    Batch duplicate review
                </CardTitle>
                <CardDescription>
                    Select groups to review and choose a preferred record for each. Approval records decisions for only
                    the selected groups. Undo restores the underlying matching proposals, which can include existing
                    groups.
                </CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col gap-4">
                <div>
                    <h4 className="font-medium">Excluded groups ({preview.excluded.length})</h4>
                    {preview.excluded.length === 0 ? (
                        <p>No groups excluded.</p>
                    ) : (
                        <ul className="list-disc pl-5">
                            {preview.excluded
                                .slice(currentExcludedPage * PAGE_SIZE, (currentExcludedPage + 1) * PAGE_SIZE)
                                .map((group, index) => (
                                    <li key={index}>
                                        {group.reason}: {group.members.map(label).join('; ')}
                                    </li>
                                ))}
                        </ul>
                    )}
                    {excludedPages > 1 && (
                        <div className="mt-3 flex items-center gap-2">
                            <Button
                                type="button"
                                variant="outline"
                                disabled={currentExcludedPage === 0}
                                onClick={() => setExcludedPage(currentExcludedPage - 1)}
                            >
                                Previous excluded
                            </Button>
                            <span>
                                Page {currentExcludedPage + 1} of {excludedPages}
                            </span>
                            <Button
                                type="button"
                                variant="outline"
                                disabled={currentExcludedPage === excludedPages - 1}
                                onClick={() => setExcludedPage(currentExcludedPage + 1)}
                            >
                                Next excluded
                            </Button>
                        </div>
                    )}
                </div>
                <div>
                    <h4 className="font-medium">Eligible groups ({preview.eligible.length})</h4>
                    <p>Select up to 50 groups per batch.</p>
                    {preview.eligible.length === 0 && <p>No groups are eligible for batch review.</p>}
                    {preview.eligible.slice(currentPage * PAGE_SIZE, (currentPage + 1) * PAGE_SIZE).map((group) => {
                        const key = JSON.stringify(group.members);
                        const checked = Object.hasOwn(selected, key);
                        return (
                            <div key={key} className="mt-3 rounded border p-3">
                                <label className="flex items-start gap-2">
                                    <input
                                        type="checkbox"
                                        checked={checked}
                                        disabled={
                                            disabled || submitted || (!checked && selectedGroups.length >= PAGE_SIZE)
                                        }
                                        onChange={(event) => toggle(group.members, event.target.checked)}
                                    />
                                    <span>{group.reason}</span>
                                </label>
                                <ul className="list-disc pl-6">
                                    {group.members.map((ref) => {
                                        const record = byRef.get(ref);
                                        return (
                                            <li key={ref}>
                                                {label(ref)}
                                                <dl className="pl-3">
                                                    <div>
                                                        <dt className="inline font-medium">DOI: </dt>
                                                        <dd className="inline">
                                                            {record?.doi_original ||
                                                                record?.doi_normalized ||
                                                                'Unavailable'}
                                                        </dd>
                                                    </div>
                                                    <div>
                                                        <dt className="inline font-medium">PMID: </dt>
                                                        <dd className="inline">{record?.pubmed_id || 'Unavailable'}</dd>
                                                    </div>
                                                    {Object.entries(evidence.get(ref) ?? {}).map(([field, value]) => (
                                                        <div key={field}>
                                                            <dt className="inline font-medium">{field}: </dt>
                                                            <dd className="inline">{value}</dd>
                                                        </div>
                                                    ))}
                                                </dl>
                                            </li>
                                        );
                                    })}
                                </ul>
                                {checked && (
                                    <label className="mt-2 block">
                                        Preferred record (required)
                                        <span className="block text-sm">
                                            Fields use the preferred record. If a field is unavailable there, it remains
                                            empty even when another record has a value.
                                        </span>
                                        <select
                                            className="block w-full rounded border p-2"
                                            value={selected[key]}
                                            disabled={disabled || submitted}
                                            onChange={(event) => {
                                                setSelected((previous) => ({
                                                    ...previous,
                                                    [key]: event.target.value,
                                                }));
                                                setRationale('');
                                            }}
                                        >
                                            <option value="">Choose a record</option>
                                            {group.members
                                                .filter((ref) => byRef.has(ref))
                                                .map((ref) => (
                                                    <option key={ref} value={ref}>
                                                        {label(ref)}
                                                    </option>
                                                ))}
                                        </select>
                                    </label>
                                )}
                            </div>
                        );
                    })}
                    {pages > 1 && (
                        <div className="mt-3 flex items-center gap-2">
                            <Button
                                type="button"
                                variant="outline"
                                disabled={currentPage === 0}
                                onClick={() => setPage(currentPage - 1)}
                            >
                                Previous
                            </Button>
                            <span>
                                Page {currentPage + 1} of {pages}
                            </span>
                            <Button
                                type="button"
                                variant="outline"
                                disabled={currentPage === pages - 1}
                                onClick={() => setPage(currentPage + 1)}
                            >
                                Next
                            </Button>
                        </div>
                    )}
                </div>
                <div>
                    <h4 className="font-medium">Selection preview ({selectedGroups.length})</h4>
                    {selectedGroups.length === 0 ? (
                        <p>No groups selected.</p>
                    ) : (
                        <ul className="list-disc pl-5">
                            {selectedGroups.map((group) => {
                                const key = JSON.stringify(group.members);
                                return (
                                    <li key={key}>
                                        {group.members.map(label).join('; ')} — preferred:{' '}
                                        {selected[key] ? label(selected[key]) : 'not chosen'}
                                    </li>
                                );
                            })}
                        </ul>
                    )}
                </div>
                <label>
                    Rationale (required)
                    <Input
                        value={rationale}
                        disabled={disabled || submitted}
                        onChange={(event) => setRationale(event.target.value)}
                    />
                </label>
                {Array.from(rationale.trim()).length > 1000 && <p>Rationale must be at most 1,000 characters.</p>}
                <Button
                    type="button"
                    disabled={disabled || submitted || !ready}
                    onClick={() => {
                        setSubmitted(true);
                        void onApply({
                            preview_digest: preview.preview_digest,
                            decisions: selectedGroups.map((group) => ({
                                members: group.members,
                                representative: selected[JSON.stringify(group.members)],
                            })),
                            rationale: rationale.trim(),
                        }).finally(() => setSubmitted(false));
                    }}
                >
                    Approve selected groups
                </Button>
            </CardContent>
        </Card>
    );
}
