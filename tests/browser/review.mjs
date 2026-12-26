export async function seedReview(ui) {
    const csrfCookie = document.cookie
        .split('; ')
        .find((part) => part.startsWith('XSRF-TOKEN='))
        ?.slice('XSRF-TOKEN='.length);
    if (!csrfCookie) throw new Error('XSRF-TOKEN cookie is missing');
    const csrf = decodeURIComponent(csrfCookie);
    const request = async (path, method, body, key) => {
        const response = await fetch(path, {
            method,
            credentials: 'same-origin',
            headers: {
                Accept: 'application/json',
                'Content-Type': 'application/json',
                'X-XSRF-TOKEN': csrf,
                ...(key ? { 'Idempotency-Key': key } : {}),
            },
            ...(body === undefined ? {} : { body: JSON.stringify(body) }),
        });
        const text = await response.text();
        let value;
        try {
            value = text ? JSON.parse(text) : {};
        } catch {
            value = text;
        }
        if (!response.ok) throw new Error(`${method} ${path}: ${response.status} ${text}`);
        return value;
    };

    const workspace = await request(
        '/api/v1/research/workspaces',
        'POST',
        { name: 'Corpus lab' },
        'browser-corpus-lab',
    );
    const intent = { ...ui.intent };
    delete intent.protocol_id;
    delete intent.genesis_timestamp;
    const draft = await request(
        `/api/v1/research/workspaces/${encodeURIComponent(workspace.id)}/drafts`,
        'POST',
        {
            template_id: 'PRISMA_SLR',
            template_version: '1',
            snapshot: { intent, field_origins: { language_scope: 'researcher' } },
        },
        'browser-corpus-lab-draft',
    );
    const draftPath = `/api/v1/research/workspaces/${encodeURIComponent(workspace.id)}/drafts/${encodeURIComponent(draft.id)}`;
    const preview = await request(
        `${draftPath}/previews`,
        'POST',
        { expected_revision: draft.revision },
        'browser-corpus-lab-preview',
    );
    const receipt = await request(
        `${draftPath}/confirmations`,
        'POST',
        {
            preview_id: preview.preview_id,
            fingerprint: preview.fingerprint,
            acknowledgments: preview.required_acknowledgments,
        },
        'browser-corpus-lab-confirm',
    );
    return { workspaceId: workspace.id, reviewId: receipt.review_id };
}

export async function openReview(ui, ids, view) {
    const workspaceSelect = ui.document.querySelector('select[aria-label="Select workspace"]');
    if (!workspaceSelect) throw new Error('Workspace selector is not available');
    await ui.wait(() => [...workspaceSelect.options].some((o) => o.value === ids.workspaceId), 'workspace catalog');
    await ui.fill(workspaceSelect, ids.workspaceId);
    await ui.wait(() => workspaceSelect.value === ids.workspaceId, 'Corpus lab workspace selected');

    await ui.click(ui.intent.title);
    const tab = view === 'corpus' ? 'Corpus' : view === 'screening' ? 'Screening' : undefined;
    if (!tab) throw new Error(`Unsupported review panel: ${view}`);
    await ui.click(tab);
    await ui.wait(
        () => ui.document.querySelector(`nav [aria-current="page"]`)?.textContent?.trim() === tab,
        `${tab} panel opened`,
    );
}
