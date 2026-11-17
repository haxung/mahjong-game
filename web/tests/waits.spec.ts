import { expect, test } from '@playwright/test';
import type { RiichiWireView } from '../src/observation';
import { lepingRoom } from './leping.fixture';
import actualPrivate from './riichi-waits.fixture.json' with { type: 'json' };

test('提牌显示待牌与未见张数，切牌更新且不改变布局', async ({ page }, testInfo) => {
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  const room = lepingRoom();
  room.binding = { descriptor: { engine_id: 'riichi' }, rules: { normalized_config: {} } };
  const view: RiichiWireView = {
    session_id: room.session_id!,
    status: 'running',
    timers: [],
    observation: {
      version: 'riichi/v1.0.0',
      private: actualPrivate,
      actions: [108, 115].map((tile) => ({
        action_id: `discard-${tile}`,
        action_type: 'riichi.discard',
        parameters: { tiles: [tile] },
      })),
      public: {
        hand_id: 'wait-case',
        decision_id: 'wait-window',
        hand_number: 0,
        honba: 0,
        riichi_sticks: 0,
        dealer: '0',
        turn: '0',
        phase: 'turn',
        remaining: 12,
        indicators: [120],
        indicator_positions: [0],
        players: room.members.map((member) => ({
          seat: member.seat,
          points: 25000,
          hand_count: member.seat === '0' ? 2 : 13,
          melds: [],
          discards: [],
          riichi: false,
          double_riichi: false,
        })),
      },
    },
  };
  const table = view.observation.public!;
  table.players[0].discards = [{ Tile: 109, Called: true, Declaration: false }];
  table.players[1].discards = [{ Tile: 116, Called: false, Declaration: false }];
  table.players[2].melds = [{ Meld: { Kind: 'pon', Tiles: [109, 110, 111] }, From: 0, Discard: 0 }];
  const snapshot = { rooms: [room], views: [view] };
  let sequence = 0;
  let push!: () => void;
  await page.routeWebSocket('**/v1/ws', (socket) => {
    push = () =>
      socket.send(JSON.stringify({ type: 'snapshot', sequence: ++sequence, data: snapshot }));
    socket.onMessage(push);
  });
  await page.route('**/v1/dev/login', (route) =>
    route.fulfill({ json: { token: 'fixture', user: 'you', expires_at: '2099-01-01T00:00:00Z' } }),
  );
  const commands: { action_id: string }[] = [];
  await page.route('**/v1/commands', async (route) => {
    commands.push(route.request().postDataJSON());
    await route.fulfill({ json: { code: 'OK' } });
  });
  await page.goto('/');
  await page.getByLabel('你的昵称').fill('you');
  await page.getByRole('button', { name: '进入大厅' }).click();
  await expect(
    page.getByRole('button', { name: '打出东', exact: true }).locator('img'),
  ).toHaveClass(/dora-tile/);
  await expect(page.locator('.dora-tray .indicator-front img')).not.toHaveClass(/dora-tile/);
  const boardBeforeSelection = await page.getByLabel('四人麻将牌桌').boundingBox();
  const handBeforeSelection = await page.locator('.hand-panel').boundingBox();
  await page.getByRole('button', { name: '打出东', exact: true }).click();
  const selected = page.getByRole('button', { name: '打出东', exact: true });
  await expect(selected).toHaveCSS('box-shadow', 'none');
  await expect(selected.locator('img')).toHaveCSS('outline-style', 'none');
  await expect(selected.locator('img')).toHaveCSS('background-color', 'rgb(243, 190, 130)');
  await expect(selected.locator('.tile-face')).toHaveCount(0);
  expect(await selected.evaluate((el) => getComputedStyle(el, '::after').backgroundColor)).toBe(
    'rgb(114, 227, 226)',
  );

  await expect
    .poll(() => page.getByLabel('四人麻将牌桌').boundingBox())
    .toEqual(boardBeforeSelection);
  await expect.poll(() => page.locator('.hand-panel').boundingBox()).toEqual(handBeforeSelection);
  const preview = page.getByLabel('提牌听牌提示');
  await expect(preview).toBeVisible();
  await expect(preview.getByLabel('南，未见3张')).toBeVisible();
  const initialViewport = page.viewportSize()!;
  for (const viewport of [
    { width: 844, height: 390 },
    { width: 390, height: 844 },
  ]) {
    await page.setViewportSize(viewport);
    await expect
      .poll(() =>
        preview.evaluate((el) => {
          const bounds = el.getBoundingClientRect();
          const panel = el.closest('.hand-panel')!.getBoundingClientRect();
          return (
            bounds.x >= 0 &&
            bounds.right <= innerWidth &&
            bounds.bottom <= Math.min(panel.y, innerHeight)
          );
        }),
      )
      .toBe(true);
    const hints = (await preview.boundingBox())!;
    const handPanel = (await page.locator('.hand-panel').boundingBox())!;
    expect(hints.x).toBeGreaterThanOrEqual(0);
    expect(hints.x + hints.width).toBeLessThanOrEqual(viewport.width);
    expect(hints.y + hints.height).toBeLessThanOrEqual(handPanel.y);
    await page.screenshot({
      path: testInfo.outputPath(`waits-${viewport.width}x${viewport.height}.png`),
    });
  }
  await page.setViewportSize(initialViewport);
  await expect
    .poll(() => page.getByLabel('四人麻将牌桌').boundingBox())
    .toEqual(boardBeforeSelection);

  await expect(page.locator('.river-tile.selected-match')).toHaveCount(1);
  await expect(page.getByLabel('同牌弃牌记录')).toHaveCount(0);
  table.indicators = [120, 112];
  table.indicator_positions = [0, 1];
  push();
  await expect(page.locator('.river img[alt="西"]')).toHaveClass(/dora-tile/);
  await expect(preview.getByLabel('南，未见2张')).toBeVisible();

  await page.getByRole('button', { name: '打出南', exact: true }).click();
  await expect(preview.getByLabel('东，未见0张')).toBeVisible();
  await expect(preview.locator('.exhausted')).toHaveCount(1);
  await expect(page.locator('.river-tile.selected-match')).toHaveCount(0);
  await expect(page.getByLabel('同牌弃牌记录')).toHaveCount(0);
  expect(commands).toHaveLength(0);
  await page.screenshot({ path: testInfo.outputPath('actual-waits.png'), fullPage: true });
  await page.getByRole('button', { name: '打出南', exact: true }).click();
  await expect.poll(() => commands.length).toBe(1);
  expect(commands[0].action_id).toBe('discard-115');
  await expect(preview).toHaveCount(0);
  await expect
    .poll(() => page.getByLabel('四人麻将牌桌').boundingBox())
    .toEqual(boardBeforeSelection);
  await page.reload();
  await page.getByRole('button', { name: '打出东', exact: true }).click();
  await expect(page.getByLabel('四人麻将牌桌')).toBeVisible();
  await expect(preview.getByLabel('南，未见2张')).toBeVisible();
  expect(errors).toEqual([]);
});
