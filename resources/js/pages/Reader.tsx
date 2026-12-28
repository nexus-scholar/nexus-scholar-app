import { Head } from '@inertiajs/react';
import { useEffect, useRef, useState } from 'react';
import { request, xsrfToken } from '../research/api';

type Item = { id: string; name: string; page: number; note: string };
type Open = {
    session: string;
    name: string;
    pages: number;
    page: number;
    width: number;
    evidence: string;
    note: string;
};
type Frame = {
    frame: string;
    image: string;
    width: number;
    height: number;
    min_width: number;
    max_width: number;
    selection?: number[];
};
type Rect = [number, number, number, number];
const root = '/api/v1/research/reader';
const post = <T,>(action: string, body: object) => request<T>(`${root}/${action}`, 'POST', JSON.stringify(body));

export default function Reader() {
    const [path, setPath] = useState('');
    const [items, setItems] = useState<Item[]>([]);
    const [doc, setDoc] = useState<Open | null>(null);
    const [frame, setFrame] = useState<Frame | null>(null);
    const [page, setPage] = useState(1);
    const [width, setWidth] = useState(900);
    const [selection, setSelection] = useState<Rect | null>(null);
    const [preview, setPreview] = useState<Rect | null>(null);
    const [note, setNote] = useState('');
    const [showNote, setShowNote] = useState(false);
    const [marking, setMarking] = useState(false);
    const [showSaved, setShowSaved] = useState(false);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const [status, setStatus] = useState('Temporary: opening a PDF does not save it.');
    const img = useRef<HTMLImageElement>(null);
    const drag = useRef<[number, number] | null>(null);
    const sequence = useRef(0);
    const activeSession = useRef<string | null>(null);
    const mounted = useRef(true);
    const exited = useRef(false);
    const restoring = useRef(false);
    const release = (session: string) => {
        try {
            void fetch(`${root}/close`, {
                method: 'POST',
                credentials: 'same-origin',
                keepalive: true,
                headers: { 'Content-Type': 'application/json', 'X-XSRF-TOKEN': xsrfToken() },
                body: JSON.stringify({ session }),
            }).catch(() => {});
        } catch {
            // The idle timeout also releases a session if the browser cannot send cleanup.
        }
    };
    const releaseActive = () => {
        const session = activeSession.current;
        activeSession.current = null;
        if (session) release(session);
    };
    useEffect(() => {
        mounted.current = true;
        const onPageHide = () => {
            exited.current = true;
            releaseActive();
        };
        const onPageShow = (event: PageTransitionEvent) => {
            if (event.persisted) {
                restoring.current = true;
                window.location.reload();
            }
        };
        window.addEventListener('pagehide', onPageHide);
        window.addEventListener('pageshow', onPageShow);
        return () => {
            mounted.current = false;
            window.removeEventListener('pagehide', onPageHide);
            window.removeEventListener('pageshow', onPageShow);
            releaseActive();
        };
    }, []);
    const dirty = selection !== null || note.length > 0;
    const loadLibrary = async () => {
        const x = await request<{ items: Item[] }>(`${root}/library`);
        setItems(x.items);
    };
    useEffect(() => {
        void loadLibrary().catch(() => setError('Could not load your personal library.'));
    }, []);
    useEffect(() => {
        const onLeave = (e: BeforeUnloadEvent) => {
            if (dirty && !restoring.current) {
                e.preventDefault();
                e.returnValue = '';
            }
        };
        window.addEventListener('beforeunload', onLeave);
        return () => window.removeEventListener('beforeunload', onLeave);
    }, [dirty]);
    const discard = () => !dirty || window.confirm('Discard the unsaved selection and private note?');
    const clear = () => {
        drag.current = null;
        setSelection(null);
        setPreview(null);
        setNote('');
        setShowNote(false);
        setMarking(false);
    };
    async function run(fn: () => Promise<void>) {
        setBusy(true);
        setError('');
        try {
            await fn();
        } catch (e) {
            setError(e instanceof Error ? e.message : 'Reader operation failed.');
        } finally {
            setBusy(false);
        }
    }
    async function render(d: Open, p: number, w: number) {
        const current = ++sequence.current;
        setFrame(null);
        const f = await post<Frame>('render', {
            session: d.session,
            page: p,
            width: w,
            id: d.evidence,
        });
        if (current === sequence.current) {
            setFrame(f);
            setPage(p);
            setWidth(f.width);
        }
    }
    async function open(id = '', relocation = '') {
        if (!discard()) return;
        await run(async () => {
            const previous = doc;
            const d = await post<Open>(id ? 'reopen' : 'open', id ? { id, path: relocation } : { path });
            if (!mounted.current || exited.current) {
                release(d.session);
                return;
            }
            activeSession.current = d.session;
            if (previous) await post('close', { session: previous.session }).catch(() => {});
            if (!mounted.current || exited.current) {
                releaseActive();
                return;
            }
            clear();
            setPath('');
            setDoc(d);
            setShowSaved(Boolean(d.evidence));
            setStatus(id ? 'Saved personal evidence.' : 'Temporary: this PDF is not in your library.');
            await render(d, d.page, d.width);
            if (relocation) await loadLibrary();
        });
    }
    async function navigate(p: number, w = width) {
        if (!doc || !discard()) return;
        clear();
        setStatus(doc.evidence ? 'Saved personal evidence.' : 'Temporary: this PDF is not in your library.');
        setWidth(w);
        await run(() => render(doc, p, w));
    }
    async function close() {
        if (!doc || !discard()) return;
        const d = doc;
        activeSession.current = null;
        ++sequence.current;
        clear();
        setDoc(null);
        setFrame(null);
        setStatus('Temporary reader closed.');
        await run(async () => {
            await post('close', { session: d.session });
        });
    }
    function point(e: React.PointerEvent<HTMLImageElement>): [number, number] | null {
        if (!frame || !img.current) return null;
        const b = img.current.getBoundingClientRect();
        const x = ((e.clientX - b.left) * frame.width) / b.width,
            y = ((e.clientY - b.top) * frame.height) / b.height;
        if (!Number.isFinite(x) || !Number.isFinite(y) || x < 0 || y < 0 || x > frame.width || y > frame.height)
            return null;
        return [x, y];
    }
    function start(e: React.PointerEvent<HTMLImageElement>) {
        if (!marking || busy || !e.isPrimary || drag.current) return;
        if (!discard()) return;
        clear();
        setMarking(true);
        const p = point(e);
        if (p) {
            drag.current = p;
            e.currentTarget.setPointerCapture(e.pointerId);
        }
    }
    function move(e: React.PointerEvent<HTMLImageElement>) {
        if (!drag.current) return;
        const b = point(e);
        if (!b) return;
        const a = drag.current;
        setPreview([
            Math.floor(Math.min(a[0], b[0])),
            Math.floor(Math.min(a[1], b[1])),
            Math.ceil(Math.max(a[0], b[0])),
            Math.ceil(Math.max(a[1], b[1])),
        ]);
    }
    function end(e: React.PointerEvent<HTMLImageElement>) {
        if (!drag.current) return;
        const a = drag.current,
            b = point(e);
        drag.current = null;
        setPreview(null);
        if (!b) return;
        const r: Rect = [
            Math.floor(Math.min(a[0], b[0])),
            Math.floor(Math.min(a[1], b[1])),
            Math.ceil(Math.max(a[0], b[0])),
            Math.ceil(Math.max(a[1], b[1])),
        ];
        if (r[2] - r[0] >= 3 && r[3] - r[1] >= 3) {
            setSelection(r);
            setMarking(false);
            setStatus('Unsaved selection.');
        }
    }
    async function save() {
        if (!doc || !frame || !selection) return;
        await run(async () => {
            const saved = await post<{ id: string }>('save', {
                session: doc.session,
                frame: frame.frame,
                x1: selection[0],
                y1: selection[1],
                x2: selection[2],
                y2: selection[3],
                note,
            });
            const updated = { ...doc, evidence: saved.id, page, note };
            setDoc(updated);
            setShowSaved(true);
            clear();
            setStatus(note ? 'Saved to your personal library with a private note.' : 'Saved to your personal library.');
            await loadLibrary();
            await render(updated, page, width);
        });
    }
    const visible =
        preview || selection || (showSaved && !marking ? (frame?.selection as Rect | undefined) : undefined);
    return (
        <main className="mx-auto max-w-6xl space-y-5 p-5 text-slate-900">
            <Head title="PDF reader · Nexus Scholar" />
            <header className="flex flex-wrap items-center justify-between gap-3">
                <div>
                    <span className="mr-4 font-serif text-lg font-semibold text-sky-900">Nexus Scholar</span>
                    <a href="/research" className="text-sm underline">
                        ← Research
                    </a>
                    <h1 className="text-2xl font-semibold">PDF reader</h1>
                </div>
                <span role="status" className="text-sm">
                    {status}
                </span>
            </header>
            <p>Open a local PDF to read and mark it. Saving evidence adds it to your personal library.</p>
            <details open={!doc}>
                <summary className="cursor-pointer font-medium">Open a local PDF</summary>
                <div className="flex flex-wrap items-end gap-2">
                    <label className="grow text-sm">
                        Local PDF path
                        <input
                            aria-label="Local PDF path"
                            className="mt-1 block w-full rounded border p-2"
                            value={path}
                            onChange={(e) => setPath(e.target.value)}
                            placeholder="Paste an absolute path"
                        />
                    </label>
                    <button
                        className="rounded bg-slate-900 px-4 py-2 text-white"
                        disabled={busy}
                        onClick={() => void open()}
                    >
                        Open PDF
                    </button>
                </div>
            </details>
            {error && (
                <p role="alert" className="rounded bg-red-50 p-3 text-red-900">
                    {error}
                </p>
            )}
            <details>
                <summary className="cursor-pointer font-medium">Personal library ({items.length})</summary>
                <p className="text-sm">Saved regions stay here if their source moves.</p>
                <ul>
                    {items.map((item) => (
                        <li key={item.id} className="my-2 flex items-center gap-3">
                            <span className="text-sm">
                                {item.name} · page {item.page} {item.note && '· ' + item.note}
                            </span>
                            <button className="underline" disabled={busy} onClick={() => void open(item.id)}>
                                Reopen
                            </button>
                            <button
                                className="underline"
                                disabled={busy}
                                onClick={() => {
                                    const replacement = window.prompt('Paste the path to the identical original PDF');
                                    if (replacement) void open(item.id, replacement);
                                }}
                            >
                                Locate original
                            </button>
                        </li>
                    ))}
                </ul>
            </details>
            {doc && (
                <section className="space-y-3">
                    <div className="sticky top-0 z-10 flex flex-wrap items-center gap-3 border-b border-sky-200 bg-sky-50 py-3">
                        <strong className="max-w-60 truncate" title={doc.name}>
                            {doc.name}
                        </strong>
                        <button disabled={busy || page <= 1} onClick={() => void navigate(page - 1)}>
                            Previous page
                        </button>
                        <span>
                            Page {page} of {doc.pages}
                        </span>
                        <button disabled={busy || page >= doc.pages} onClick={() => void navigate(page + 1)}>
                            Next page
                        </button>
                        <button
                            disabled={busy || !frame || width <= frame.min_width}
                            onClick={() => void navigate(page, Math.max(frame?.min_width ?? 600, width - 150))}
                        >
                            Zoom out
                        </button>
                        <button
                            disabled={busy || !frame || width >= frame.max_width}
                            onClick={() => void navigate(page, Math.min(frame?.max_width ?? 1500, width + 150))}
                        >
                            Zoom in
                        </button>
                        <button
                            disabled={busy || !frame}
                            onClick={() => {
                                if (discard()) {
                                    clear();
                                    setShowSaved(false);
                                    setStatus(
                                        doc.evidence
                                            ? 'Saved personal evidence.'
                                            : 'Temporary: this PDF is not in your library.',
                                    );
                                    setMarking(true);
                                }
                            }}
                        >
                            Mark area
                        </button>
                        <button disabled={busy} onClick={() => void close()}>
                            Close PDF
                        </button>
                    </div>
                    {showSaved && !marking && doc.evidence && doc.note && page === doc.page && (
                        <p className="rounded bg-slate-100 p-3">Private note: {doc.note}</p>
                    )}
                    <p className="h-6 text-sm" aria-live="polite">
                        {marking ? 'Drag across a table, figure, or other area on the page.' : '\u00a0'}
                    </p>
                    {frame && (
                        <div className="overflow-x-auto">
                            <div className="mx-auto w-max">
                                <div className="relative select-none" style={{ width: frame.width }}>
                                    <img
                                        ref={img}
                                        src={`data:image/png;base64,${frame.image}`}
                                        alt={`PDF page ${page}`}
                                        draggable={false}
                                        onPointerDown={start}
                                        onPointerMove={move}
                                        onPointerUp={end}
                                        onLostPointerCapture={() => {
                                            drag.current = null;
                                            setPreview(null);
                                        }}
                                        onPointerCancel={() => {
                                            drag.current = null;
                                            setPreview(null);
                                        }}
                                        className={`block w-full max-w-none ${marking ? 'touch-none cursor-crosshair' : ''}`}
                                    />
                                    {visible && (
                                        <div
                                            aria-label="Selected area"
                                            className="pointer-events-none absolute border-2 border-amber-600 bg-amber-300/25"
                                            style={{
                                                left: `${(visible[0] / frame.width) * 100}%`,
                                                top: `${(visible[1] / frame.height) * 100}%`,
                                                width: `${((visible[2] - visible[0]) / frame.width) * 100}%`,
                                                height: `${((visible[3] - visible[1]) / frame.height) * 100}%`,
                                            }}
                                        />
                                    )}
                                </div>
                            </div>
                        </div>
                    )}
                    {selection && (
                        <div className="space-y-2 rounded border p-3">
                            <p>Preview: selected area on page {page}. This is not saved yet.</p>
                            <button
                                disabled={busy}
                                onClick={() => {
                                    if (showNote && note && !window.confirm('Discard this private note?')) return;
                                    if (showNote) setNote('');
                                    setShowNote(!showNote);
                                }}
                            >
                                {showNote ? 'Close note' : 'Add private note'}
                            </button>
                            {showNote && (
                                <label className="block">
                                    Private note
                                    <textarea
                                        className="block w-full rounded border p-2"
                                        disabled={busy}
                                        value={note}
                                        onChange={(e) => setNote(e.target.value)}
                                    />
                                </label>
                            )}
                            <button
                                className="block rounded bg-slate-900 px-4 py-2 text-white"
                                disabled={busy}
                                onClick={() => void save()}
                            >
                                {note ? 'Save evidence and private note' : 'Save evidence'}
                            </button>
                        </div>
                    )}
                </section>
            )}
        </main>
    );
}
