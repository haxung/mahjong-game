import { expect, test, type Page } from '@playwright/test';
import type { RiichiWireView } from '../src/observation';
import { lepingRoom, lepingView } from './leping.fixture';

declare global {
  interface Window {
    audioPlays: string[];
    audioNodes: HTMLMediaElement[];
  }
}
async function captureAudio(page: Page) {
  await page.addInitScript(() => {
    window.audioPlays = [];
    window.audioNodes = [];
    const play = HTMLMediaElement.prototype.play;
    HTMLMediaElement.prototype.play = function () {
      const result = play.call(this);
      if (!window.audioNodes.includes(this)) window.audioNodes.push(this);
      const path = new URL(this.src).pathname;
      void result.then(
        () => window.audioPlays.push(path),
        () => {},
      );
      return result;
    };
  });
}

for (const engine of ['riichi', 'leping'] as const) {
  test(`${engine} 实战快照音效、音量、静音与重新同步`, async ({ page }) => {
    await captureAudio(page);
    const room = lepingRoom();
    let view: ReturnType<typeof lepingView> | RiichiWireView = lepingView();
    if (engine === 'riichi') {
      room.binding = { descriptor: { engine_id: 'riichi' }, rules: { normalized_config: {} } };
      view = {
        session_id: room.session_id!,
        status: 'running',
        timers: [],
        observation: {
          version: 'riichi/v1.0.0',
          public: {
            hand_id: 'audio-hand',
            hand_number: 0,
            phase: 'turn',
            turn: '0',
            dealer: '0',
            remaining: 60,
            honba: 0,
            riichi_sticks: 0,
            indicators: [],
            decision_id: 'a',
            players: room.members.map((m) => ({
              seat: m.seat,
              points: 25000,
              hand_count: 14,
              riichi: false,
              double_riichi: false,
              melds: [],
              discards: [],
            })),
          },
          private: { hand: [0, 4, 8], drawn: 8 },
          actions: [
            { action_id: 'discard8', action_type: 'riichi.discard', parameters: { tiles: [8] } },
          ],
        },
      };
    }
    const snapshot = { rooms: [room], views: [view] };
    let push!: () => void;
    let sequence = 0;
    await page.routeWebSocket('**/v1/ws', (socket) => {
      push = () =>
        socket.send(JSON.stringify({ type: 'snapshot', sequence: ++sequence, data: snapshot }));
      socket.onMessage(push);
    });
    await page.route('**/v1/dev/login', (route) =>
      route.fulfill({
        json: { token: 'audio-test', user: 'you', expires_at: '2099-01-01T00:00:00Z' },
      }),
    );
    await page.route('**/v1/commands', (route) => route.fulfill({ json: { code: 'OK' } }));
    await page.route('**/v1/snapshot', (route) => route.fulfill({ json: snapshot }));
    await page.goto('/');
    await page.getByLabel('你的昵称').fill('you');
    await page.getByRole('button', { name: '进入大厅' }).click();
    await expect(page.getByLabel('四人麻将牌桌')).toBeVisible();
    await expect
      .poll(() => page.evaluate(() => window.audioPlays.includes('/audio/bgm/bgm-shop-theme.mp3')))
      .toBe(true);
    const tile = page.locator('.hand-tile:enabled').first();
    await tile.click();
    await expect
      .poll(() => page.evaluate(() => window.audioPlays.includes('/audio/sfx/ui-select.mp3')))
      .toBe(true);
    await tile.click();
    const discardPath = '/audio/sfx/tile-discard-3.mp3';
    expect(
      await page.evaluate(
        (path) => window.audioPlays.filter((x) => x === path).length,
        discardPath,
      ),
    ).toBe(0);
    view.observation.public!.players[0].discards!.push({
      Tile: 8,
      Called: false,
      Declaration: false,
    });
    push();
    await expect
      .poll(() =>
        page.evaluate((path) => window.audioPlays.filter((x) => x === path).length, discardPath),
      )
      .toBe(1);
    push();
    push();
    for (const [kind, sound] of [
      ['chi', 'call-chi'],
      ['pon', 'call-pon'],
      ['minkan', 'call-kan'],
    ]) {
      const tiles = kind === 'minkan' ? [32, 33, 34, 35] : [32, 33, 34];
      if (view.observation.version === 'riichi/v1.0.0')
        view.observation.public!.players[2].melds!.push({
          Meld: {
            Kind: (
              { chi: 'sequence', pon: 'triplet', minkan: 'open_kan' } as Record<string, string>
            )[kind],
            Tiles: tiles,
          },
          From: 1,
          Discard: 0,
        });
      else view.observation.public!.players[2].melds!.push({ kind, tiles, from: 1, discard: 0 });
      push();
      const path = `/audio/sfx/${sound}.mp3`;
      await expect
        .poll(() =>
          page.evaluate((path) => window.audioPlays.filter((x) => x === path).length, path),
        )
        .toBe(1);
      push();
      await page.waitForTimeout(200);
      expect(
        await page.evaluate((path) => window.audioPlays.filter((x) => x === path).length, path),
      ).toBe(1);
    }
    await page.locator('.audio-controls summary').click();
    await page.getByLabel('背景音乐音量').fill('12');
    await expect
      .poll(() =>
        page.evaluate(
          () => window.audioNodes.find((a) => a.src.endsWith('bgm-shop-theme.mp3'))?.volume,
        ),
      )
      .toBe(0.12);
    await page.getByLabel('全部静音').check();
    await expect
      .poll(() => page.evaluate(() => window.audioNodes.every((a) => a.paused)))
      .toBe(true);
    view.observation.public!.players[0].discards!.push({
      Tile: 12,
      Called: false,
      Declaration: false,
    });
    push();
    await expect.poll(() => page.locator('.river-tile').count()).toBe(2);
    expect(
      await page.evaluate(
        (path) => window.audioPlays.filter((x) => x === path).length,
        discardPath,
      ),
    ).toBe(1);
    await page.reload();
    await expect(page.getByLabel('四人麻将牌桌')).toBeVisible();
    await page.locator('.audio-controls summary').click();
    await expect(page.getByLabel('全部静音')).toBeChecked();
    await expect(page.getByLabel('背景音乐音量')).toHaveValue('12');
    await page.getByLabel('全部静音').uncheck();
    await expect
      .poll(() => page.evaluate(() => window.audioPlays.includes('/audio/bgm/bgm-shop-theme.mp3')))
      .toBe(true);
    expect(
      await page.evaluate(() => window.audioPlays.some((x) => x.includes('tile-discard'))),
    ).toBe(false);
    view.observation.public!.phase = 'settlement';
    if (view.observation.version === 'riichi/v1.0.0')
      view.observation.public!.result = {
        hand_id: 'audio-hand',
        reason: 'ron',
        winners: ['0'],
        scores: [],
      };
    else
      view.observation.public!.result = {
        hand_id: 'leping-hand1',
        reason: 'ron',
        winners: ['0'],
        ledger_batches: [],
        transfers: [],
        tile: 8,
      };
    push();
    await expect
      .poll(() =>
        page.evaluate(() => window.audioPlays.filter((x) => x === '/audio/sfx/win.mp3').length),
      )
      .toBe(1);
    push();
    await expect(page.getByRole('dialog', { name: '本局结算' })).toBeVisible();
    expect(
      await page.evaluate(() => window.audioPlays.filter((x) => x === '/audio/sfx/win.mp3').length),
    ).toBe(1);
    await expect(page.getByText(/声音暂不可用|音效加载失败|背景音乐加载失败/)).toHaveCount(0);
  });
}

test('真实练习房开局、机器人摸打、手动出牌、后台静音与回放', async ({ page }) => {
  await captureAudio(page);
  await page.goto('/');
  await page.getByLabel('你的昵称').fill(`audio-live-${Date.now()}`);
  await page.getByRole('button', { name: '进入大厅' }).click();
  await page.getByRole('button', { name: '创建练习房', exact: true }).click();
  await page.getByRole('button', { name: '准备', exact: true }).click();
  await page.getByRole('button', { name: '开始半庄', exact: true }).click();
  await expect(page.getByLabel('四人麻将牌桌')).toBeVisible();
  await expect
    .poll(() => page.evaluate(() => window.audioPlays.includes('/audio/sfx/dice-roll.mp3')))
    .toBe(true);
  const tile = page.locator('.hand-tile:enabled').first();
  await tile.waitFor({ timeout: 20000 });
  await tile.click();
  await tile.click();
  await expect
    .poll(() => page.evaluate(() => window.audioPlays.some((p) => p.includes('tile-discard'))))
    .toBe(true);
  await expect
    .poll(() => page.evaluate(() => window.audioPlays.some((p) => p.includes('tile-draw'))))
    .toBe(true);
  await page.evaluate(() => {
    Object.defineProperty(document, 'hidden', { configurable: true, get: () => true });
    document.dispatchEvent(new Event('visibilitychange'));
  });
  await expect.poll(() => page.evaluate(() => window.audioNodes.every((a) => a.paused))).toBe(true);
  await page.evaluate(() => {
    Object.defineProperty(document, 'hidden', { configurable: true, get: () => false });
    document.dispatchEvent(new Event('visibilitychange'));
  });
  await expect
    .poll(() =>
      page.evaluate(() =>
        window.audioNodes.some((a) => a.src.endsWith('bgm-shop-theme.mp3') && !a.paused),
      ),
    )
    .toBe(true);
  await page.getByRole('button', { name: '投票解散', exact: true }).click();
  await page.getByRole('button', { name: '确认投同意票', exact: true }).click();
  await expect(page.getByRole('heading', { name: '今天，和谁同桌？' })).toBeVisible();
  await page.getByRole('button', { name: '对局记录', exact: true }).click();
  await expect(page.getByRole('dialog', { name: '对局记录与回放' })).toBeVisible();
  await expect.poll(() => page.evaluate(() => window.audioNodes.every((a) => a.paused))).toBe(true);
  await page.getByRole('button', { name: '关闭回放' }).click();
  await expect
    .poll(() =>
      page.evaluate(() =>
        window.audioNodes.some((a) => a.src.endsWith('bgm-shop-theme.mp3') && !a.paused),
      ),
    )
    .toBe(true);
  await page.getByRole('button', { name: '退出登录' }).click();
  await expect.poll(() => page.evaluate(() => window.audioNodes.every((a) => a.paused))).toBe(true);
});

test('音材加载失败可重试且不阻塞命令，手机声音面板可操作', async ({ page }) => {
  await captureAudio(page);
  await page.route('**/audio/bgm/*.mp3', (route) => route.abort());
  await page.route('**/v1/dev/login', (route) =>
    route.fulfill({
      json: { token: 'audio-failure', user: 'you', expires_at: '2099-01-01T00:00:00Z' },
    }),
  );
  await page.routeWebSocket('**/v1/ws', (socket) =>
    socket.onMessage(() =>
      socket.send(
        JSON.stringify({ type: 'snapshot', sequence: 1, data: { rooms: [], views: [] } }),
      ),
    ),
  );
  let commands = 0;
  await page.route('**/v1/commands', (route) => {
    commands++;
    return route.fulfill({ json: { code: 'OK' } });
  });
  await page.goto('/');
  await page.getByLabel('你的昵称').fill('you');
  await page.getByRole('button', { name: '进入大厅' }).click();
  await expect(page.locator('.audio-controls summary')).toContainText('待重试');
  await page.getByRole('button', { name: '创建房间', exact: true }).click();
  await expect.poll(() => commands).toBe(1);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.locator('.audio-controls summary').click();
  const panel = await page.locator('.audio-panel').boundingBox();
  expect(panel!.x).toBeGreaterThanOrEqual(0);
  expect(panel!.x + panel!.width).toBeLessThanOrEqual(390);
  await page.unroute('**/audio/bgm/*.mp3');
  await page.getByRole('button', { name: '重试声音' }).click();
  await expect
    .poll(() => page.evaluate(() => window.audioPlays.includes('/audio/bgm/bgm-shop-theme.mp3')))
    .toBe(true);
  await expect(page.locator('.audio-controls summary')).not.toContainText('待重试');
});
