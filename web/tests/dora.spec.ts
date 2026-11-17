import type { RiichiWireView } from '../src/observation';
import { expect, test } from '@playwright/test';
import { lepingRoom } from './leping.fixture';

test('日麻五墩指示牌原位翻开、结算翻里宝牌及减少动态效果', async ({ page }, testInfo) => {
  const room = lepingRoom();
  room.binding = { descriptor: { engine_id: 'riichi' }, rules: { normalized_config: {} } };
  const view: RiichiWireView = {
    session_id: room.session_id!,
    status: 'running',
    timers: [],
    observation: {
      version: 'riichi/v1.0.0',
      actions: [],
      public: {
        hand_id: 'dora-hand',
        hand_number: 0,
        honba: 0,
        riichi_sticks: 0,
        dealer: '0',
        turn: '1',
        phase: 'turn',
        remaining: 60,
        indicators: [124],
        indicator_positions: [0],
        players: room.members.map((member) => ({
          seat: member.seat,
          points: 25000,
          hand_count: 13,
          melds: [],
          discards: [],
          riichi: false,
          double_riichi: false,
        })),
      },
      private: {
        hand: [0, 4, 8, 48, 53, 56, 96, 100, 104, 108, 109, 128, 54],
        drawn: -1,
        tenpai: false,
        waits: null,
        furiten: { discard: false, temporary: false, riichi: false, tiles: null },
      },
    },
  };
  const snapshot = { rooms: [room], views: [view] };
  let push!: () => void,
    sequence = 0;
  await page.routeWebSocket('**/v1/ws', (socket) => {
    push = () =>
      socket.send(JSON.stringify({ type: 'snapshot', sequence: ++sequence, data: snapshot }));
    socket.onMessage(push);
  });
  await page.route('**/v1/dev/login', (route) =>
    route.fulfill({ json: { token: 'fixture', user: 'you', expires_at: '2099-01-01T00:00:00Z' } }),
  );
  await page.goto('/');
  await page.getByLabel('你的昵称').fill('you');
  await page.getByRole('button', { name: '进入大厅' }).click();
  const dora = page.locator('.own-hand .dora-tile');
  await expect(dora).toHaveAttribute('title', '发 · 表宝牌（含杠宝）');
  await expect(dora).toHaveCSS('outline-style', 'none');
  await expect(dora).toHaveCSS('background-color', 'rgb(243, 190, 130)');
  await expect(dora).toHaveCSS('background-blend-mode', 'multiply');
  await expect(dora).toHaveCSS('filter', 'contrast(1.12) saturate(1.08)');
  await expect(page.locator('.tile-face')).toHaveCount(0);
  const wall = page.locator('.dora-tray .dora-wall');
  await expect(wall.locator('.indicator-slot')).toHaveCount(10);
  await expect(wall.locator('.ura-row .indicator-front img')).toHaveCount(0);
  await expect(wall).toHaveClass(/stacked/);
  const slots = wall.getByLabel('宝牌指示牌', { exact: true }).locator('.indicator-slot');
  const positions = await slots.evaluateAll((nodes) =>
    nodes.map((node) => node.getBoundingClientRect().toJSON()),
  );
  const under = wall.locator('.ura-row .indicator-slot');
  for (let i = 0; i < 5; i++) {
    const upper = await slots.nth(i).boundingBox();
    const lower = await under.nth(i).boundingBox();
    expect(lower!.x).toBeCloseTo(upper!.x, 4);
    expect(lower!.y).toBeCloseTo(upper!.y, 4);
    await expect(slots.nth(i)).not.toHaveCSS('box-shadow', 'none');
  }
  const players = view.observation.public!.players;
  const rivers = await page
    .locator('.river')
    .evaluateAll((nodes) => nodes.map((node) => node.getBoundingClientRect().toJSON()));
  players.forEach((player) => (player.riichi = true));
  push();
  await expect(page.locator('.riichi-stick')).toHaveCount(4);
  await expect(page.locator('.player-heading .riichi-stick')).toHaveCount(0);
  for (const position of ['bottom', 'right', 'top', 'left']) {
    const player = page.locator(`.player-${position}`);
    const stick = await player.locator('.riichi-stick').boundingBox();
    const river = await player.locator('.river').boundingBox();
    const horizontal = position === 'bottom' || position === 'top';
    expect(horizontal ? stick!.width > stick!.height : stick!.height > stick!.width).toBe(true);
    expect(horizontal ? stick!.x + stick!.width / 2 : stick!.y + stick!.height / 2).toBeCloseTo(
      horizontal ? river!.x + river!.width / 2 : river!.y + river!.height / 2,
      4,
    );
    const score = await page.locator(`.central-seat-${position} .seat-status`).boundingBox();
    expect(
      stick!.x < score!.x + score!.width &&
        stick!.x + stick!.width > score!.x &&
        stick!.y < score!.y + score!.height &&
        stick!.y + stick!.height > score!.y,
    ).toBe(false);

    expect(
      stick!.x < river!.x + river!.width &&
        stick!.x + stick!.width > river!.x &&
        stick!.y < river!.y + river!.height &&
        stick!.y + stick!.height > river!.y,
    ).toBe(false);
  }
  expect(
    await page
      .locator('.river')
      .evaluateAll((nodes) => nodes.map((node) => node.getBoundingClientRect().toJSON())),
  ).toEqual(rivers);
  await page.screenshot({
    path: testInfo.outputPath('table-orientation-sticks.png'),
    fullPage: true,
  });
  players.forEach((player) => (player.riichi = false));
  push();
  await expect(page.locator('.riichi-stick')).toHaveCount(0);
  const original = await slots.first().elementHandle();
  const table = view.observation.public!;
  table.indicators = [124, 116];
  table.indicator_positions = [0, 2];
  push();
  await expect(slots.nth(1).locator('.indicator-front img')).toHaveCount(0);
  await expect(slots.nth(2).locator('.indicator-front img')).toHaveAttribute('alt', '西');
  const retained = await slots.nth(2).locator('.indicator-front img').elementHandle();
  table.indicators = [124, 112, 116];
  table.indicator_positions = [0, 1, 2];
  push();
  await expect(slots.nth(1).locator('.indicator-front img')).toHaveAttribute('alt', '南');
  expect(await retained!.evaluate((node) => node.isConnected)).toBe(true);
  for (let count = 4; count <= 5; count++) {
    table.indicators = [124, 112, 116, 120, 128].slice(0, count);
    table.indicator_positions = [0, 1, 2, 3, 4].slice(0, count);
    push();
    await expect(slots.filter({ has: page.locator('.indicator-front img') })).toHaveCount(count);
    await expect
      .poll(() =>
        slots
          .nth(count - 1)
          .locator('.indicator-card')
          .evaluate((node) => new DOMMatrix(getComputedStyle(node).transform).m11),
      )
      .toBeCloseTo(-1, 5);
    const current = await slots.evaluateAll((nodes) =>
      nodes.map((node) => node.getBoundingClientRect().toJSON()),
    );
    expect(current).toEqual(positions);
  }
  expect(await original!.evaluate((node) => node.isConnected)).toBe(true);
  await page.screenshot({ path: testInfo.outputPath('five-dora.png'), fullPage: true });
  table.phase = 'settlement';
  table.result = { hand_id: table.hand_id, reason: 'ron', winners: ['0'], scores: [] };
  push();
  const dialog = page.getByRole('dialog', { name: '本局结算' });
  await expect(dialog).toBeVisible();
  await expect(dialog.locator('.ura-row .indicator-front img')).toHaveCount(0);
  table.players[0].riichi = true;
  table.ura_indicators = [0, 4, 8, 12, 16];
  push();
  await expect(dialog.getByLabel('翻里宝牌', { exact: true })).toBeVisible();
  await expect(dialog.getByLabel('结算', { exact: true })).toHaveCount(0);
  const cards = dialog.locator('.ura-row .flipped .indicator-card');
  await expect(cards).toHaveCount(5);
  await expect(cards.first()).toHaveCSS('animation-name', 'ura-turn');
  await expect(cards.last()).toHaveCSS('animation-delay', '0.36s');
  const started = await cards.first().evaluate(async (node) => {
    const animation = node
      .getAnimations()
      .find((entry) => entry instanceof CSSAnimation && entry.animationName === 'ura-turn');
    await animation?.ready;
    return animation?.startTime;
  });
  expect(started).toBeGreaterThan(0);
  table.hand_id = 'next-hand-preparing';
  table.phase = 'entropy';
  push();
  await expect(cards.first()).toHaveCSS('animation-name', 'ura-turn');
  expect(
    await cards
      .first()
      .evaluate(
        (node) =>
          node
            .getAnimations()
            .find(
              (animation) =>
                animation instanceof CSSAnimation && animation.animationName === 'ura-turn',
            )?.startTime,
      ),
  ).toBe(started);
  await page.waitForTimeout(900);
  await page.screenshot({ path: testInfo.outputPath('ura-revealed.png'), fullPage: true });
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await expect(cards.first()).toHaveCSS('animation-name', 'none');
  await expect(cards.first()).toHaveCSS('transition-duration', '0s');
  await dialog.getByRole('button', { name: '查看牌型与点数' }).click();
  await expect(dialog.getByLabel('翻里宝牌', { exact: true })).toHaveCount(0);
  await expect(dialog.getByLabel('结算', { exact: true })).toBeVisible();
  push();
  await expect(dialog.getByLabel('翻里宝牌', { exact: true })).toHaveCount(0);
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  table.result!.hand_id = 'next-result';
  table.phase = 'settlement';
  push();
  await expect(dialog.getByLabel('翻里宝牌', { exact: true })).toBeVisible();
  await expect(dialog.getByLabel('结算', { exact: true })).toBeVisible({ timeout: 4000 });
  await page.emulateMedia({ reducedMotion: 'reduce' });
  table.result!.hand_id = 'reduced-result';
  push();
  await expect(dialog.getByLabel('结算', { exact: true })).toBeVisible();
  await expect(dialog.getByLabel('翻里宝牌', { exact: true })).toHaveCount(0);
});
