import { Head } from '@inertiajs/react';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import {
    ArrowLeft,
    Library,
    FolderOpen,
    ChevronLeft,
    ChevronRight,
    Minus,
    Plus,
    Scan,
    NotebookPen,
    StickyNote,
    Bookmark,
    X,
    LogOut,
} from 'lucide-react';
import '../research/reader.css';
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
type MarkStart =
    | { kind: 'pointer'; pointerId: number; point: [number, number] }
    | { kind: 'keyboard'; point: [number, number] };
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
    const [keyboardCursor, setKeyboardCursor] = useState<[number, number] | null>(null);
    const [note, setNote] = useState('');
    const [panel, setPanel] = useState<'file' | 'library' | 'note' | 'annotations' | null>('file');
    const [barsHidden, setBarsHidden] = useState(false);
    const [stageWidth, setStageWidth] = useState(900);
    const [baseWidth, setBaseWidth] = useState(900);
    const [contextPosition, setContextPosition] = useState({ left: 0, top: 0, visible: false });
    const [marking, setMarking] = useState(false);
    const [showSaved, setShowSaved] = useState(false);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const [status, setStatus] = useState('Temporary: opening a PDF does not save it.');
    const img = useRef<HTMLImageElement>(null);
    const stage = useRef<HTMLDivElement>(null);
    const controls = useRef<HTMLDivElement>(null);
    const lastScroll = useRef(0);
    const scrollDistance = useRef(0);
    const markStart = useRef<MarkStart | null>(null);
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
        markStart.current = null;
        setKeyboardCursor(null);
        setSelection(null);
        setPreview(null);
        setNote('');
        setPanel((current) => (current === 'note' ? null : current));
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
            setBaseWidth(d.width);
            setPanel(d.note ? 'annotations' : null);
            setShowSaved(Boolean(d.evidence));
            setStatus(id ? 'Saved personal evidence.' : 'Temporary: this PDF is not in your library.');
            await render(d, d.page, d.width);
            if (relocation) await loadLibrary();
        });
    }
    async function navigate(p: number, w = width) {
        if (!doc || !discard()) return;
        clear();
        if (panel === 'note') setPanel(null);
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
        setPanel('file');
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
        if (!marking || busy || !e.isPrimary || markStart.current) return;
        if (!discard()) return;
        clear();
        setMarking(true);
        const p = point(e);
        if (p) {
            markStart.current = { kind: 'pointer', pointerId: e.pointerId, point: p };
            e.currentTarget.setPointerCapture(e.pointerId);
        }
    }
    function move(e: React.PointerEvent<HTMLImageElement>) {
        const owner = markStart.current;
        if (busy || owner?.kind !== 'pointer' || owner.pointerId !== e.pointerId) return;
        const b = point(e);
        if (!b) return;
        const a = owner.point;
        setPreview([
            Math.floor(Math.min(a[0], b[0])),
            Math.floor(Math.min(a[1], b[1])),
            Math.ceil(Math.max(a[0], b[0])),
            Math.ceil(Math.max(a[1], b[1])),
        ]);
    }
    function finishPointer(e: React.PointerEvent<HTMLImageElement>) {
        const owner = markStart.current;
        if (owner?.kind !== 'pointer' || owner.pointerId !== e.pointerId) return;
        markStart.current = null;
        setPreview(null);
        return owner.point;
    }
    function end(e: React.PointerEvent<HTMLImageElement>) {
        const a = finishPointer(e);
        if (!a || busy) return;
        const b = point(e);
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
    function markWithKeyboard(e: React.KeyboardEvent<HTMLImageElement>) {
        if (!marking || !frame || busy) return;
        const arrows: Record<string, [number, number]> = {
            ArrowLeft: [-1, 0],
            ArrowRight: [1, 0],
            ArrowUp: [0, -1],
            ArrowDown: [0, 1],
        };
        const current = keyboardCursor ?? [Math.floor(frame.width / 2), Math.floor(frame.height / 2)];
        if (e.key === 'Escape') {
            e.preventDefault();
            clear();
            setStatus(doc?.evidence ? 'Saved personal evidence.' : 'Temporary: this PDF is not in your library.');
            return;
        }
        const owner = markStart.current;
        if (owner?.kind === 'pointer') {
            if (e.key === 'Enter' || arrows[e.key]) e.preventDefault();
            return;
        }
        if (e.key === 'Enter') {
            e.preventDefault();
            if (!owner) {
                markStart.current = { kind: 'keyboard', point: current };
                setKeyboardCursor(current);
                return;
            }
            const start = owner.point;
            const r: Rect = [
                Math.min(start[0], current[0]),
                Math.min(start[1], current[1]),
                Math.max(start[0], current[0]),
                Math.max(start[1], current[1]),
            ];
            if (r[2] - r[0] >= 3 && r[3] - r[1] >= 3) {
                markStart.current = null;
                setKeyboardCursor(null);
                setPreview(null);
                setSelection(r);
                setMarking(false);
                setStatus('Unsaved selection.');
            }
            return;
        }
        const step = arrows[e.key];
        if (!step) return;
        e.preventDefault();
        const scale = e.shiftKey ? 10 : 1;
        const next: [number, number] = [
            Math.max(0, Math.min(frame.width, current[0] + step[0] * scale)),
            Math.max(0, Math.min(frame.height, current[1] + step[1] * scale)),
        ];
        setKeyboardCursor(next);
        const start = owner?.point;
        if (start)
            setPreview([
                Math.min(start[0], next[0]),
                Math.min(start[1], next[1]),
                Math.max(start[0], next[0]),
                Math.max(start[1], next[1]),
            ]);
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
            setPanel(note ? 'annotations' : null);
            setShowSaved(true);
            clear();
            setStatus(note ? 'Saved to your personal library with a private note.' : 'Saved to your personal library.');
            await loadLibrary();
            await render(updated, page, width);
        });
    }
    const visible =
        preview || selection || (showSaved && !marking ? (frame?.selection as Rect | undefined) : undefined);
    const displayWidth = frame ? (Math.min(760, baseWidth, Math.max(180, stageWidth - 48)) * width) / baseWidth : 0;
    useLayoutEffect(() => {
        const el = stage.current;
        if (!el) return;
        const observer = new ResizeObserver(() => setStageWidth(el.clientWidth));
        observer.observe(el);
        setStageWidth(el.clientWidth);
        return () => observer.disconnect();
    }, []);
    useLayoutEffect(() => {
        const image = img.current;
        const container = stage.current;
        if (!image || !container || !frame || !marking || !keyboardCursor || markStart.current?.kind === 'pointer')
            return;
        const bounds = image.getBoundingClientRect();
        const viewport = container.getBoundingClientRect();
        const chromeHeight = barsHidden ? 0 : (controls.current?.offsetHeight ?? 0);
        const pointX = bounds.left + (keyboardCursor[0] / frame.width) * bounds.width;
        const pointY = bounds.top + (keyboardCursor[1] / frame.height) * bounds.height;
        const left = viewport.left + container.clientLeft + 16;
        const right = viewport.left + container.clientLeft + container.clientWidth - 16;
        const top = viewport.top + chromeHeight + 16;
        const bottom = viewport.top + container.clientTop + container.clientHeight - 16;
        const dx = pointX < left ? pointX - left : pointX > right ? pointX - right : 0;
        const dy = pointY < top ? pointY - top : pointY > bottom ? pointY - bottom : 0;
        if (dx || dy) {
            container.scrollBy({ left: dx, top: dy, behavior: 'instant' });
            lastScroll.current = container.scrollTop;
            scrollDistance.current = 0;
        }
    }, [keyboardCursor, marking, frame, displayWidth, stageWidth, panel, barsHidden]);
    const positionActions = () => {
        const image = img.current;
        const container = stage.current;
        if (!image || !container || !selection || !frame) return;
        const bounds = image.getBoundingClientRect(),
            viewport = container.getBoundingClientRect();
        const center = bounds.left + ((selection[0] + selection[2]) / 2 / frame.width) * bounds.width;
        const top = bounds.top + (selection[1] / frame.height) * bounds.height;
        const bottom = bounds.top + (selection[3] / frame.height) * bounds.height;
        const left = bounds.left + (selection[0] / frame.width) * bounds.width;
        const right = bounds.left + (selection[2] / frame.width) * bounds.width;
        const safeTop = viewport.top + (barsHidden ? 6 : 102);
        const isVisible = bottom > safeTop && top < viewport.bottom && right > viewport.left && left < viewport.right;
        const centerX =
            viewport.width < 264
                ? (viewport.left + viewport.right) / 2
                : Math.max(viewport.left + 132, Math.min(viewport.right - 132, center));
        setContextPosition({
            left: centerX,
            top: Math.max(safeTop, Math.min(viewport.bottom - 48, top - safeTop > 55 ? top - 48 : bottom + 8)),
            visible: isVisible,
        });
    };
    useLayoutEffect(() => {
        positionActions();
    }, [selection, frame, stageWidth, displayWidth, panel, barsHidden]);
    const onStageScroll = () => {
        const y = stage.current?.scrollTop ?? 0;
        const delta = y - lastScroll.current;
        if (delta * scrollDistance.current < 0) scrollDistance.current = 0;
        scrollDistance.current += delta;
        if (y < 12 || scrollDistance.current <= -6) {
            setBarsHidden(false);
            scrollDistance.current = 0;
        } else if (y > 85 && scrollDistance.current >= 6) {
            setBarsHidden(true);
            scrollDistance.current = 0;
        }
        lastScroll.current = y;
        positionActions();
    };
    const changePanel = (next: typeof panel) => {
        if (panel === 'note' && next !== 'note') {
            if (note && !window.confirm('Discard this private note?')) return;
            setNote('');
        }
        setPanel(next);
    };
    const closePanel = () => {
        if (panel === 'note' && note && !window.confirm('Discard this private note?')) return;
        if (panel === 'note') {
            setNote('');
        }
        setPanel(null);
    };
    return (
        <main className="reader-app">
            <Head title="PDF reader · Nexus Scholar" />
            <div
                className="reader-controls"
                ref={controls}
                aria-label="Reader controls"
                data-hidden={barsHidden}
                onFocusCapture={() => setBarsHidden(false)}
                onKeyDownCapture={() => setBarsHidden(false)}
            >
                <header className="reader-brandbar">
                    <span className="reader-logo">N</span>
                    <span className="reader-brand">Nexus Scholar</span>
                    <button type="button" onClick={() => changePanel(panel === 'library' ? null : 'library')}>
                        <Library /> My library
                    </button>
                    <span className="reader-filename" title={doc?.name}>
                        {doc?.name ?? 'PDF reader'}
                    </span>
                    <span className="reader-badge">{doc?.evidence ? 'Saved' : 'Temporary'}</span>
                    <a href="/research">
                        <ArrowLeft /> Research
                    </a>
                </header>
                <nav className="reader-toolbar" aria-label="PDF controls">
                    <button
                        type="button"
                        aria-label="Open file"
                        title="Open file"
                        onClick={() => changePanel(panel === 'file' ? null : 'file')}
                    >
                        <FolderOpen />
                    </button>
                    <span className="reader-group">
                        <button
                            type="button"
                            aria-label="Previous page"
                            title="Previous page"
                            disabled={!doc || busy || page <= 1}
                            onClick={() => void navigate(page - 1)}
                        >
                            <ChevronLeft />
                        </button>
                        <span className="reader-page-count">
                            {doc ? page : '–'} / {doc?.pages ?? '–'}
                        </span>
                        <button
                            type="button"
                            aria-label="Next page"
                            title="Next page"
                            disabled={!doc || busy || page >= doc.pages}
                            onClick={() => void navigate(page + 1)}
                        >
                            <ChevronRight />
                        </button>
                    </span>
                    <span className="reader-group">
                        <button
                            type="button"
                            aria-label="Zoom out"
                            title="Zoom out"
                            disabled={busy || !frame || width <= frame.min_width}
                            onClick={() => void navigate(page, Math.max(frame?.min_width ?? 600, width - 150))}
                        >
                            <Minus />
                        </button>
                        <span>{Math.round((width / baseWidth) * 100)}%</span>
                        <button
                            type="button"
                            aria-label="Zoom in"
                            title="Zoom in"
                            disabled={busy || !frame || width >= frame.max_width}
                            onClick={() => void navigate(page, Math.min(frame?.max_width ?? 1500, width + 150))}
                        >
                            <Plus />
                        </button>
                    </span>
                    <button
                        type="button"
                        aria-label="Mark area"
                        title="Mark area"
                        aria-pressed={marking}
                        disabled={busy || !frame}
                        onClick={() => {
                            if (marking) {
                                clear();
                                setStatus(
                                    doc?.evidence
                                        ? 'Saved personal evidence.'
                                        : 'Temporary: this PDF is not in your library.',
                                );
                                return;
                            }
                            if (discard()) {
                                clear();
                                setPanel(null);
                                setShowSaved(false);
                                setStatus(
                                    doc?.evidence
                                        ? 'Saved personal evidence.'
                                        : 'Temporary: this PDF is not in your library.',
                                );
                                setMarking(true);
                            }
                        }}
                    >
                        <Scan />
                        <span className="reader-action-label">Mark area</span>
                    </button>
                    <button
                        type="button"
                        className="reader-annotations"
                        aria-label="Annotations"
                        title="Annotations"
                        aria-pressed={panel === 'annotations'}
                        onClick={() => changePanel(panel === 'annotations' ? null : 'annotations')}
                    >
                        <NotebookPen />
                        <span className="reader-action-label">Annotations</span>
                    </button>
                    <button
                        type="button"
                        aria-label="Close PDF"
                        title="Close PDF"
                        disabled={busy || !doc}
                        onClick={() => void close()}
                    >
                        <LogOut />
                        <span className="reader-action-label">Close PDF</span>
                    </button>
                </nav>
            </div>
            <div className="reader-body">
                <div
                    className="reader-stage"
                    ref={stage}
                    aria-label="PDF page canvas"
                    tabIndex={0}
                    onScroll={onStageScroll}
                >
                    {error && (
                        <p role="alert" className="reader-error">
                            {error}
                        </p>
                    )}
                    {!doc && (
                        <div className="reader-empty">
                            <h1>Read a PDF</h1>
                            <p>
                                Open a local PDF to read and mark it. Saving evidence adds it to your personal library.
                            </p>
                        </div>
                    )}
                    {frame && (
                        <div className="reader-sheet" style={{ width: displayWidth }}>
                            <img
                                ref={img}
                                src={`data:image/png;base64,${frame.image}`}
                                alt={`PDF page ${page}`}
                                draggable={false}
                                tabIndex={marking ? 0 : -1}
                                onFocus={() => {
                                    if (marking && !busy && frame && !keyboardCursor && !markStart.current)
                                        setKeyboardCursor([Math.floor(frame.width / 2), Math.floor(frame.height / 2)]);
                                }}
                                onKeyDown={markWithKeyboard}
                                onPointerDown={start}
                                onPointerMove={move}
                                onPointerUp={end}
                                onLostPointerCapture={finishPointer}
                                onPointerCancel={finishPointer}
                                className={marking ? 'reader-marking' : ''}
                            />
                            {marking && keyboardCursor && (
                                <span
                                    aria-hidden="true"
                                    className="reader-cursor"
                                    style={{
                                        left: `${(keyboardCursor[0] / frame.width) * 100}%`,
                                        top: `${(keyboardCursor[1] / frame.height) * 100}%`,
                                    }}
                                />
                            )}
                            {visible && (
                                <div
                                    aria-label="Selected area"
                                    className="reader-selection"
                                    style={{
                                        left: `${(visible[0] / frame.width) * 100}%`,
                                        top: `${(visible[1] / frame.height) * 100}%`,
                                        width: `${((visible[2] - visible[0]) / frame.width) * 100}%`,
                                        height: `${((visible[3] - visible[1]) / frame.height) * 100}%`,
                                    }}
                                />
                            )}
                        </div>
                    )}
                    {selection && panel !== 'note' && contextPosition.visible && (
                        <div
                            className="reader-context"
                            role="toolbar"
                            aria-label="Selection actions"
                            style={{ left: contextPosition.left, top: contextPosition.top }}
                        >
                            <button
                                type="button"
                                onClick={() => {
                                    setPanel('note');
                                }}
                            >
                                <StickyNote /> Note
                            </button>
                            <button type="button" disabled={busy} onClick={() => void save()}>
                                <Bookmark /> Save evidence
                            </button>
                            <button
                                type="button"
                                aria-label="Dismiss selection"
                                title="Dismiss selection"
                                onClick={() => {
                                    if (discard()) {
                                        clear();
                                        setStatus(
                                            doc?.evidence
                                                ? 'Saved personal evidence.'
                                                : 'Temporary: this PDF is not in your library.',
                                        );
                                    }
                                }}
                            >
                                <X />
                            </button>
                        </div>
                    )}
                </div>
                {panel && (
                    <aside
                        className="reader-panel"
                        aria-label={
                            panel === 'note'
                                ? 'Note editor'
                                : panel === 'library'
                                  ? 'My library'
                                  : panel === 'file'
                                    ? 'Open a local PDF'
                                    : 'Annotations'
                        }
                    >
                        <div className="reader-panel-heading">
                            <h2>
                                {panel === 'note'
                                    ? 'Private note'
                                    : panel === 'library'
                                      ? 'My library'
                                      : panel === 'file'
                                        ? 'Open a local PDF'
                                        : 'Annotations'}
                            </h2>
                            <button
                                type="button"
                                aria-label={panel === 'note' ? 'Close note' : 'Close panel'}
                                title="Close panel"
                                onClick={closePanel}
                            >
                                <X />
                            </button>
                        </div>
                        {panel === 'file' && (
                            <>
                                <p>Paste the path to a local PDF. Opening it is temporary.</p>
                                <label>
                                    Local PDF path
                                    <input
                                        aria-label="Local PDF path"
                                        value={path}
                                        onChange={(e) => setPath(e.target.value)}
                                        placeholder="Paste an absolute path"
                                    />
                                </label>
                                <button className="reader-primary" disabled={busy} onClick={() => void open()}>
                                    Open PDF
                                </button>
                            </>
                        )}
                        {panel === 'library' && (
                            <>
                                <p>Saved regions stay here if their source moves.</p>
                                {items.length === 0 && <p>Nothing saved yet.</p>}
                                {items.map((item) => (
                                    <div className="reader-library-item" key={item.id}>
                                        <strong>
                                            {item.name} · page {item.page}
                                        </strong>
                                        {item.note && <p>{item.note}</p>}
                                        <button disabled={busy} onClick={() => void open(item.id)}>
                                            Reopen
                                        </button>
                                        <button
                                            disabled={busy}
                                            onClick={() => {
                                                const replacement = window.prompt(
                                                    'Paste the path to the identical original PDF',
                                                );
                                                if (replacement) void open(item.id, replacement);
                                            }}
                                        >
                                            Locate original
                                        </button>
                                    </div>
                                ))}
                            </>
                        )}
                        {panel === 'note' && selection && (
                            <>
                                <p>Selected area · page {page}</p>
                                <label>
                                    <span className="sr-only">Private note</span>
                                    <textarea
                                        aria-label="Private note"
                                        autoFocus
                                        disabled={busy}
                                        value={note}
                                        onChange={(e) => setNote(e.target.value)}
                                        placeholder="Add a private note"
                                    />
                                </label>
                                <button className="reader-primary" disabled={busy} onClick={() => void save()}>
                                    {note ? 'Save evidence and private note' : 'Save evidence'}
                                </button>
                            </>
                        )}
                        {panel === 'annotations' && (
                            <>
                                {showSaved && !marking && doc?.evidence && doc.note && page === doc.page ? (
                                    <div className="reader-library-item">
                                        <strong>Private note · page {doc.page}</strong>
                                        <p>{doc.note}</p>
                                    </div>
                                ) : (
                                    <p>No saved note on this page.</p>
                                )}
                            </>
                        )}
                    </aside>
                )}
            </div>
            <footer className="reader-footer">
                <span>Personal reader · {doc ? `Page ${page} of ${doc.pages}` : 'No PDF open'}</span>
                <span role="status">
                    {marking ? 'Drag to mark an area, or focus the page and use arrows and Enter.' : status}
                </span>
            </footer>
        </main>
    );
}
