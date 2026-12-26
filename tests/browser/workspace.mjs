export async function workspaceJourney(ui) {
    const workspaceName = `Browser workspace ${Date.now()}`;
    const savedValue = `Persistence check ${Date.now()}`;

    const name = await ui.wait(() => ui.document.querySelector('#new-workspace-name'), 'workspace form');
    await ui.fill(name, workspaceName);
    await ui.click('Create workspace');
    await ui.wait(() => {
        const select = ui.document.querySelector('select[aria-label="Select workspace"]');
        return select?.selectedOptions[0]?.textContent?.trim() === workspaceName;
    }, 'created workspace selected');

    const workspaceSelect = ui.document.querySelector('select[aria-label="Select workspace"]');
    const workspaceId = workspaceSelect.value;
    await ui.click('New Systematic draft');
    await ui.wait(() => ui.document.querySelector('#draft-title'), 'systematic draft editor opened');
    await ui.fill(ui.document.querySelector('#draft-title'), savedValue);
    await ui.click('Save draft');
    await ui.wait(() => {
        const active = ui.document.querySelector('li button[aria-current="page"]');
        return active?.textContent.includes(savedValue) && active.textContent.includes('Revision 2');
    }, 'draft save completed');
    return { workspaceName, workspaceId, savedValue };
}

export async function resumeWorkspace(ui, evidence) {
    const select = ui.document.querySelector('select[aria-label="Select workspace"]');
    await ui.wait(() => [...select.options].some((o) => o.value === evidence.workspaceId), 'workspace catalog');
    if (select.value !== evidence.workspaceId) {
        await ui.fill(select, evidence.workspaceId);
        await ui.wait(() => select.value === evidence.workspaceId, 'workspace selected after reload');
    }
    await ui.wait(
        () =>
            [...ui.document.querySelectorAll('button')].some((button) =>
                button.textContent?.includes(evidence.savedValue),
            ),
        'saved draft listed',
    );
    await ui.click(evidence.savedValue);
    await ui.wait(
        () => ui.document.querySelector('#draft-title')?.value === evidence.savedValue,
        'saved draft value restored',
    );
    return {
        workspaceName: select.selectedOptions[0]?.textContent?.trim(),
        value: ui.document.querySelector('#draft-title').value,
    };
}
