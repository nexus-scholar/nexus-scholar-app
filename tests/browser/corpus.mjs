export async function stage(ui, first, last) {
    const label = 'Import ' + first;
    if (first > 1) await ui.click('Add source');
    const input = await ui.wait(() => document.querySelector('#corpus-source-file'), 'file input');
    await ui.fill(document.querySelector('#corpus-source-label'), label);
    let ris = '';
    for (let n = first; n <= last; n++)
        ris +=
            'TY  - JOUR\nTI  - Synthetic study ' +
            n +
            '\nAU  - Example, R.\nPY  - 2024\nDO  - 10.1000/synthetic' +
            n +
            '\nER  -\n';
    const transfer = new DataTransfer();
    transfer.items.add(new File([ris], label + '.ris', { type: 'text/plain' }));
    input.files = transfer.files;
    input.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.click('Stage source');
    await ui.wait(
        () =>
            document.body.innerText.includes(label) &&
            ui.button('Accept corpus') &&
            !ui.button('Accept corpus').disabled,
        'staged ' + label,
    );
}

export async function acceptStale(ui, ids) {
    const text = () => document.body.innerText;
    if (text().includes('Synthetic study 5') || !text().includes('Synthetic study 4'))
        throw Error('Expected the original four-study preview');
    await ui.click('Accept corpus');
    await ui.wait(
        () => text().includes('The corpus has changed') && text().includes('Synthetic study 5'),
        'warning and refreshed preview',
    );
    const response = await fetch(
        '/api/v1/research/workspaces/' + ids.workspaceId + '/reviews/' + ids.reviewId + '/corpus/snapshot',
        { cache: 'no-store' },
    );
    if (response.status !== 404 || (await response.json()).detail?.code !== 'CORPUS_NOT_ACCEPTED')
        throw Error('Stale click created a snapshot');
    await ui.click('Accept corpus');
    await ui.wait(() => text().includes('Accepted snapshot') && ui.button('Open screening'), 'explicit acceptance');
    const accepted = await fetch(response.url, { cache: 'no-store' }).then((r) => r.json());
    if (accepted.record_count !== 5 || accepted.studies?.length !== 5) throw Error('Expected five frozen studies');
}
