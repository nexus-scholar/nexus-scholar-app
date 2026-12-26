export async function screeningJourney(ui) {
    await ui.click('Open screening');
    await ui.click('Create screening batch');
    const title = () => document.querySelector('#screening-record-title')?.textContent.trim();
    const votes = [];
    for (const action of ['Include', 'Maybe', 'Include']) {
        const study = await ui.wait(
            () => title() && !votes.some((v) => v.study === title()) && title(),
            'next undecided study',
        );
        const control = await ui.wait(
            () =>
                [...document.querySelectorAll('[aria-label="Decision"] button')].find(
                    (b) => !b.disabled && b.innerText.startsWith(action),
                ),
            action,
        );
        control.click();
        votes.push({ study, outcome: action.toUpperCase() });
        await ui.wait(
            () => document.querySelector('[aria-label="' + votes.length + ' of 5 studies decided"]'),
            'record ' + action,
        );
    }
    const next = await ui.wait(() => title() && !votes.some((v) => v.study === title()) && title(), 'fourth study');
    const batchId = [...document.querySelectorAll('dt')].find((n) => n.textContent === 'Batch id')?.nextElementSibling
        .textContent;
    if (!batchId) throw Error('Missing batch ID');
    return { votes, batchId, next };
}

export async function resumeScreening(ui, evidence) {
    await ui.click('Create screening batch');
    await ui.wait(() => document.querySelector('[aria-label="3 of 5 studies decided"]'), 'restored decision count');
    const batchId = [...document.querySelectorAll('dt')].find((n) => n.textContent === 'Batch id')?.nextElementSibling
        .textContent;
    if (batchId !== evidence.batchId) throw Error('Screening reopened a different batch');
    // Navigation is available before the batch finishes loading. Wait for voting itself.
    await ui.wait(
        () =>
            [...document.querySelectorAll('[aria-label="Decision"] button:enabled')].some((b) =>
                b.innerText.startsWith('Include'),
            ),
        'screening actions ready',
    );
    const selected = await ui.wait(
        () => document.querySelector('#screening-record-title')?.textContent.trim(),
        'selected study after resume',
    );
    const queue = [...document.querySelectorAll('[aria-label="Screening queue"] ol button')];
    if (queue.length !== 2 || !queue[0].innerText.includes(evidence.next))
        throw Error('The pending queue changed after reload');
    await ui.click('Decided');
    for (const { study, outcome } of evidence.votes) {
        const item = await ui.wait(
            () =>
                [...document.querySelectorAll('[aria-label="Screening queue"] ol button')].find((b) =>
                    b.innerText.includes(study),
                ),
            study,
        );
        if (!item.textContent.includes(outcome)) throw Error('Wrong vote on ' + study);
    }
    return { selected, expected: evidence.next };
}
