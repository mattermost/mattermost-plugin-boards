import { execFileSync } from 'child_process';

import { test, expect } from '@playwright/test';

import RunContainer from 'helpers/plugincontainer';
import MattermostContainer from 'helpers/mmcontainer';
import { Users } from 'helpers/users';
import { createCardViaApi, openBoard, seedBoard } from 'helpers/boards';

let mattermost: MattermostContainer;

test.beforeAll(async () => {
    test.setTimeout(300000);
    mattermost = await RunContainer();
});

test.afterAll(async () => {
    await mattermost?.stop();
});

// The Mattermost image has no shell, so kill the plugin from a container sharing its PID namespace.
function crashPlugin() {
    execFileSync('docker', [
        'run', '--rm', `--pid=container:${mattermost.container.getId()}`,
        'alpine:3', 'pkill', '-9', '-f', 'plugins/focalboard/server/dist/plugin-',
    ]);
}

test('an open board recovers after the plugin crashes', async ({ page }) => {
    test.setTimeout(300000);

    const board = await seedBoard(mattermost, Users.admin.username, Users.admin.password, 'Crash Board');
    const headers = {
        Authorization: `Bearer ${board.token}`,
        'Content-Type': 'application/json',
        'X-Requested-With': 'XMLHttpRequest',
    };
    const blocksUrl = `${mattermost.url()}/plugins/focalboard/api/v2/boards/${board.boardId}/blocks`;
    const renameCard = (id: string, title: string) =>
        fetch(`${blocksUrl}/${id}`, { method: 'PATCH', headers, body: JSON.stringify({ title }) });
    const card = (title: string) => page.locator('.KanbanCard').filter({ hasText: title });

    const missedId = await createCardViaApi(mattermost, board.boardId, 'Missed before', board.token);
    const liveId = await createCardViaApi(mattermost, board.boardId, 'Live before', board.token);

    let pageLoads = 0;
    let resubscribes = 0;
    page.on('load', () => pageLoads++);
    page.on('websocket', (ws) => ws.on('framesent', ({ payload }) => {
        if (String(payload).includes('custom_focalboard_SUBSCRIBE_TEAM')) resubscribes++;
    }));
    await openBoard(page, mattermost, Users.admin.username, Users.admin.password, board);
    await expect(card('Missed before')).toBeVisible({ timeout: 15000 });
    await expect(card('Live before')).toBeVisible({ timeout: 15000 });
    pageLoads = 0;
    resubscribes = 0;

    crashPlugin();

    // Core's health check runs every 30s. The first edit to succeed lands before the client resubscribes.
    await expect.poll(async () => (await renameCard(missedId, 'Missed after')).status, {
        timeout: 90000,
        intervals: [100],
    }).toBe(200);
    await expect(card('Missed after')).toBeVisible({ timeout: 20000 });
    expect(resubscribes).toBeGreaterThan(0);

    // Edits and deletes made after recovery arrive through the websocket.
    expect((await renameCard(liveId, 'Live after')).status).toBe(200);
    await expect(card('Live after')).toBeVisible({ timeout: 10000 });
    expect((await fetch(`${blocksUrl}/${liveId}`, { method: 'DELETE', headers })).status).toBe(200);
    await expect(card('Live after')).toHaveCount(0, { timeout: 10000 });

    expect(pageLoads).toBe(0);
});
