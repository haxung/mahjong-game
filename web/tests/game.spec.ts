import { chooseOption } from './select.helper';
import type { RiichiWireView } from '../src/observation';
import { expect, test, type Page } from '@playwright/test';
import type { Player, View } from '../src/types';

async function login(page: Page, user: string) {
  await page.goto('/');
  await page.getByLabel('你的昵称').fill(user);
  await page.getByRole('button', { name: '进入大厅' }).click();
  await expect(page.getByText('已同步', { exact: true })).toBeVisible();
}

async function expectPlayFits(page: Page) {
  for (const selector of ['.mahjong-table', '.hand-panel', '.action-bar']) {
    await expect
      .poll(() =>
        page.locator(selector).evaluate((element) => {
          const rect = element.getBoundingClientRect();
          return (
            rect.width > 0 &&
            rect.height > 0 &&
            rect.left >= -1 &&
            rect.top >= -1 &&
            rect.right <= innerWidth + 1 &&
            rect.bottom <= innerHeight + 1
          );
        }),
      )
      .toBe(true);
  }
  expect(await page.evaluate(() => document.documentElement.scrollHeight <= innerHeight + 1)).toBe(
    true,
  );
}

test('四个浏览器好友房、真实动作、重新加载恢复与多数解散', async ({ browser }, testInfo) => {
  const contexts = await Promise.all(Array.from({ length: 4 }, () => browser.newContext()));
  const pages = await Promise.all(contexts.map((context) => context.newPage()));
  const errors: string[] = [];
  pages.forEach((page) => page.on('pageerror', (error) => errors.push(error.message)));
  try {
    const suffix = Date.now().toString(36);
    await Promise.all(pages.map((page, i) => login(page, `h5-${suffix}-${i}`)));
    const host = pages[0];
    await host.getByRole('button', { name: '创建房间', exact: true }).click();
    const room = await host.getByTestId('room-code').innerText();
    await Promise.all(
      pages.slice(1).map(async (page) => {
        await page.getByLabel('房间号', { exact: true }).fill(room);
        await page.getByRole('button', { name: '查找房间', exact: true }).click();
        await page.getByRole('button', { name: '确认加入', exact: true }).click();
        await expect(page.getByTestId('room-code')).toHaveText(room);
      }),
    );
    await Promise.all(
      pages.map((page) => page.getByRole('button', { name: '准备', exact: true }).click()),
    );
    await expect(host.getByRole('button', { name: '开始半庄', exact: true })).toBeEnabled();
    await host.getByRole('button', { name: '开始半庄', exact: true }).click();
    await Promise.all(pages.map((page) => expect(page.getByLabel('四人麻将牌桌')).toBeVisible()));
    const actor = await Promise.any(
      pages.map(async (page) => {
        await page.locator('.hand-tile:enabled').first().waitFor({ timeout: 15000 });
        return page;
      }),
    );
    const before = await actor.locator('.river-tile').count();
    await actor.locator('.hand-tile:enabled').first().dblclick();
    await expect.poll(() => actor.locator('.river-tile').count()).toBeGreaterThan(before);
    await host.setViewportSize({ width: 1366, height: 768 });
    await expectPlayFits(host);
    await host.screenshot({ path: testInfo.outputPath('table-desktop.png'), fullPage: true });
    await pages[1].reload();
    await expect(pages[1].getByText('已同步', { exact: true })).toBeVisible();
    await expect(pages[1].getByTestId('room-code')).toHaveText(room);
    await expect(pages[1].getByLabel('四人麻将牌桌')).toBeVisible();
    expect(await host.locator('.opponent-hand img[alt="牌背"]').count()).toBeGreaterThan(20);
    const brokenImages = await host
      .locator('img')
      .evaluateAll(
        (images) =>
          (images as HTMLImageElement[]).filter((img) => !img.complete || img.naturalWidth === 0)
            .length,
      );
    expect(brokenImages).toBe(0);
    await expect(host.locator('.own-hand .tile').first()).toHaveCSS(
      'background-image',
      /Front.svg/,
    );
    for (const viewport of [
      { width: 1280, height: 720 },
      { width: 1024, height: 600 },
      { width: 390, height: 844 },
      { width: 844, height: 390 },
    ]) {
      await host.setViewportSize(viewport);
      await expectPlayFits(host);
    }
    await host.screenshot({
      path: testInfo.outputPath('table-mobile-landscape.png'),
      fullPage: true,
    });
    for (const [index, page] of pages.slice(0, 3).entries()) {
      if (index === 0) {
        await page.getByRole('button', { name: '投票解散', exact: true }).click();
      } else {
        await expect(page.getByRole('dialog', { name: '有人发起解散投票' })).toBeVisible();
      }
      await page.getByRole('button', { name: '确认投同意票', exact: true }).click();
    }
    await Promise.all(
      pages.map((page) =>
        expect(page.getByRole('heading', { name: '今天，和谁同桌？' })).toBeVisible(),
      ),
    );
    expect(errors).toEqual([]);
  } finally {
    await Promise.all(contexts.map((context) => context.close()));
  }
});

test('手机登录与大厅不产生横向页面溢出', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await login(page, `mobile-${Date.now().toString(36)}`);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});

test('牌型按钮、右侧过牌、稳定河牌与完整结算继续', async ({ page }, testInfo) => {
  await page.addInitScript(() =>
    Object.defineProperty(crypto, 'randomUUID', { value: undefined, configurable: true }),
  );
  const commands: Record<string, unknown>[] = [];
  const snapshot = {
    rooms: [
      {
        id: 'fixture-room',
        host: 'you',
        status: 'running',
        session_id: 'fixture-session',
        kind: 'friend',
        join_code: '028461',
        members: ['you', 'right', 'opposite', 'left'].map((user, index) => ({
          user,
          seat: String(index),
          ready: true,
        })),
      },
    ],
    views: [
      {
        session_id: 'fixture-session',
        status: 'running',
        timers: [],
        observation: {
          version: 'riichi/v1.0.0',
          public: {
            hand_id: 'hand1',
            hand_number: 0,
            dealer: '0',
            turn: '0',
            phase: 'turn',
            decision_id: 'decision1',
            honba: 0,
            riichi_sticks: 0,
            remaining: 60,
            indicators: [0],
            indicator_positions: [0],
            players: ['0', '1', '2', '3'].map((seat) => ({
              seat,
              points: 25000,
              hand_count: 13,
              melds: null,
              discards: null,
              riichi: false,
              double_riichi: false,
            })) as Player[],
          },
          private: {
            hand: [16, 17, 20, 24],
            drawn: 24,
            tenpai: false,
            waits: null,
            discard_waits: { 17: 'AAM=' },
            furiten: { discard: false, temporary: false, riichi: false, tiles: null },
          } as NonNullable<RiichiWireView['observation']['private']>,
          actions: [
            { action_id: 'discard17', action_type: 'riichi.discard', parameters: { tiles: [17] } },
            {
              action_id: 'riichi16',
              action_type: 'riichi.riichi_discard',
              parameters: { tiles: [16] },
            },
          ],
        },
      },
    ],
  };
  let push: () => void;
  let sequence = 0;
  await page.routeWebSocket('**/v1/ws', (socket) => {
    push = () =>
      socket.send(JSON.stringify({ type: 'snapshot', sequence: ++sequence, data: snapshot }));
    socket.onMessage(() => push());
  });
  await page.route('**/v1/dev/login', (route) =>
    route.fulfill({ json: { token: 'fixture', user: 'you', expires_at: '2099-01-01T00:00:00Z' } }),
  );
  await page.route('**/v1/commands', async (route) => {
    commands.push(route.request().postDataJSON());
    await route.fulfill({ json: { code: 'OK' } });
  });
  await login(page, 'you');
  const board = await page.locator('.mahjong-table').elementHandle();
  const indicator = await page.locator('.indicators img').first().elementHandle();
  await board!.evaluate((element) => {
    let frames = 0;
    let blankFrames = 0;
    let frame = 0;
    const sample = () => {
      frames++;
      const rect = element.getBoundingClientRect();
      if (!element.isConnected || rect.width < 1 || rect.height < 1) blankFrames++;
      element.setAttribute('data-sampled-frames', String(frames));
      element.setAttribute('data-blank-frames', String(blankFrames));
      frame = requestAnimationFrame(sample);
    };
    sample();
    element.addEventListener('stop-frame-check', () => cancelAnimationFrame(frame), { once: true });
  });
  const observation = snapshot.views[0].observation;
  const setTimer = () =>
    Object.assign(snapshot.views[0], {
      timers: [
        {
          id: observation.public.decision_id,
          kind: 'decision',
          deadline: new Date(Date.now() + 8000).toISOString(),
        },
      ],
    });
  for (const [position, wind] of Object.entries({
    bottom: '东',
    right: '南',
    top: '西',
    left: '北',
  })) {
    await expect(page.locator(`.central-seat-${position} .wind`)).toHaveText(wind);
    const direction = await page
      .locator(`.central-seat-${position} .seat-status`)
      .evaluate((node) => {
        const value = getComputedStyle(node).transform;
        const matrix = new DOMMatrix(value === 'none' ? undefined : value);
        return [Math.round(matrix.a), Math.round(matrix.b)];
      });
    expect(direction).toEqual(
      ({ bottom: [1, 0], right: [0, -1], top: [-1, 0], left: [0, 1] } as Record<string, number[]>)[
        position
      ],
    );
  }
  await expect(page.locator('.player-heading .wind')).toHaveCount(0);
  await expect(page.locator('.mahjong-table [role="timer"]')).toHaveCount(0);
  await expect(page.getByRole('button', { name: '打出赤5万', exact: true })).toBeEnabled();
  observation.actions.push({
    action_id: 'discard20',
    action_type: 'riichi.discard',
    parameters: { tiles: [20] },
  });
  push!();
  await expect(page.locator('.player-left .player-heading')).toHaveCSS('transform', 'none');
  await expect(page.locator('.player-right .player-heading')).toHaveCSS('transform', 'none');
  const five = page.getByRole('button', { name: '打出5万', exact: true });
  const six = page.getByRole('button', { name: '打出6万', exact: true });
  const handHeight = await page
    .locator('.hand-row')
    .evaluate((element) => element.getBoundingClientRect().height);
  await five.click();
  await expect(five).toHaveAttribute('aria-pressed', 'true');
  await expect(five).toHaveCSS('transform', 'matrix(1, 0, 0, 1, 0, -12)');
  await expect(page.getByLabel('提牌听牌提示')).toBeVisible();
  await expect(page.getByLabel('提牌听牌提示').locator('img')).toHaveCount(2);
  expect(commands).toHaveLength(0);
  push!();
  await expect(five).toHaveAttribute('aria-pressed', 'true');
  await six.click();
  await expect(five).toHaveAttribute('aria-pressed', 'false');
  await expect(six).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByLabel('提牌听牌提示')).toHaveCount(0);
  expect(commands).toHaveLength(0);
  await page.screenshot({ path: testInfo.outputPath('raised-tile.png'), fullPage: true });
  await five.click();
  expect(commands).toHaveLength(0);
  expect(
    await page.locator('.hand-row').evaluate((element) => element.getBoundingClientRect().height),
  ).toBe(handHeight);
  await five.click();
  await expect.poll(() => commands.length).toBe(1);
  expect(commands[0]).toMatchObject({
    decision_id: 'decision1',
    action_id: 'discard17',
    parameters: { tiles: [17] },
  });
  await expect(page.getByRole('button', { name: /^打出 / })).toHaveCount(0);
  observation.public.decision_id = 'riichi-prep';
  observation.public.remaining = 59;
  setTimer();
  push!();
  await expect(page.locator('.wall-remaining b')).toHaveText('59');
  await page.getByRole('button', { name: '立直', exact: true }).click();
  observation.public.remaining = 58;
  push!();
  await expect(page.locator('.wall-remaining b')).toHaveText('58');
  await expect(page.getByRole('button', { name: '取消立直', exact: true })).toHaveAttribute(
    'aria-pressed',
    'true',
  );
  await page.getByRole('button', { name: '立直打出赤5万', exact: true }).click();
  await expect(page.locator('.hand-tile.selected')).toHaveCount(1);
  observation.public.decision_id = 'decision1-next';
  setTimer();
  push!();
  await expect(page.getByRole('button', { name: '立直', exact: true })).toHaveAttribute(
    'aria-pressed',
    'false',
  );
  await expect(page.locator('.hand-tile.selected')).toHaveCount(0);
  await expect(page.getByLabel('提牌听牌提示')).toHaveCount(0);
  expect(await board!.evaluate((element) => element.isConnected)).toBe(true);
  await expect(page.getByRole('button', { name: '打出赤5万', exact: true })).toBeEnabled();
  await page.getByRole('button', { name: '立直', exact: true }).click();
  await expect(page.getByRole('button', { name: '立直打出5万', exact: true })).toBeDisabled();
  await page.getByRole('button', { name: '立直打出赤5万', exact: true }).dblclick();
  await expect.poll(() => commands.length).toBe(2);
  expect(commands[1]).toMatchObject({
    decision_id: 'decision1-next',
    action_id: 'riichi16',
    parameters: { tiles: [16] },
  });
  observation.public.phase = 'response';
  observation.public.decision_id = 'decision2';
  observation.actions = [
    { action_id: 'forced-pass', action_type: 'riichi.pass', parameters: { tiles: [] } },
  ];
  setTimer();
  push!();
  await expect.poll(() => commands.length).toBe(3);
  expect(commands[2]).toMatchObject({ decision_id: 'decision2', action_id: 'forced-pass' });
  await expect(page.getByRole('button', { name: '过', exact: true })).toHaveCount(0);
  await expect(page.getByRole('timer')).toHaveCount(0);
  observation.public.remaining = 57;
  push!();
  await expect(page.locator('.wall-remaining b')).toHaveText('57');
  expect(commands).toHaveLength(3);
  observation.public.decision_id = 'decision3';
  observation.public.turn = '3';
  Object.assign(observation.public.players[3], {
    discards: [{ Tile: 24, Called: false, Declaration: false }],
  });
  Object.assign(observation.public, { kan_proposal: { Seat: '1', Kind: 'kakan', Tile: 4 } });
  observation.actions = [
    { action_id: 'manual-pass', action_type: 'riichi.pass', parameters: { tiles: [] } },
    { action_id: 'chi-a', action_type: 'riichi.chi', parameters: { tiles: [16, 20] } },
    { action_id: 'chi-b', action_type: 'riichi.chi', parameters: { tiles: [20, 28] } },
  ];
  setTimer();
  push!();
  await expect(page.getByRole('region', { name: '吃碰杠浮牌提醒' })).toBeVisible();
  await expect(page.getByRole('button', { name: '过', exact: true })).toBeEnabled();
  await expect(page.locator('.action-bar [role="timer"]')).toBeVisible();
  await expect(page.locator('.mahjong-table [role="timer"]')).toHaveCount(0);
  await expect(page.getByText('等待鸣牌响应', { exact: true })).toHaveCount(0);
  await expect(page.getByText('抢杠响应', { exact: true })).toHaveCount(0);
  await expect(page.locator('.player-right .kan-announcement')).toHaveText('加杠 · 5万');
  const bar = await page.locator('.action-bar').boundingBox();
  const hand = await page.locator('.own-hand').boundingBox();
  expect(bar!.x).toBeGreaterThanOrEqual(hand!.x + hand!.width - 1);
  expect(commands).toHaveLength(3);
  await expect(
    page.getByRole('region', { name: '吃碰杠浮牌提醒' }).locator('.option-tiles img'),
  ).toHaveCount(6);
  await page.getByRole('button', { name: '选择吃牌2', exact: true }).click();
  await expect.poll(() => commands.length).toBe(4);
  expect(commands[3]).toMatchObject({
    decision_id: 'decision3',
    action_id: 'chi-b',
    parameters: { tiles: [20, 28] },
  });
  await expect(page.getByRole('button', { name: '选择吃牌2', exact: true })).toBeEnabled();
  observation.public.decision_id = 'decision4';
  Object.assign(observation.public.players[3], {
    discards: [{ Tile: 19, Called: false, Declaration: false }],
  });
  observation.actions = [
    { action_id: 'pass4', action_type: 'riichi.pass', parameters: { tiles: [] } },
    { action_id: 'pon4', action_type: 'riichi.pon', parameters: { tiles: [16, 17] } },
    { action_id: 'kan4', action_type: 'riichi.minkan', parameters: { tiles: [16, 17, 18] } },
    { action_id: 'ron4', action_type: 'riichi.ron', parameters: { tiles: [] } },
  ];
  setTimer();
  push!();
  for (const name of ['过', '选择碰牌1', '选择杠牌1', '荣和']) {
    const button = page.getByRole('button', { name, exact: true });
    await expect(button).toBeEnabled();
    expect((await button.boundingBox())!.height).toBeGreaterThanOrEqual(22);
  }
  await expectPlayFits(page);
  await expect(
    page.getByRole('button', { name: '选择杠牌1', exact: true }).locator('img'),
  ).toHaveCount(4);
  await expect(
    page.getByRole('button', { name: '选择碰牌1', exact: true }).locator('img'),
  ).toHaveCount(3);
  await expect(page.getByLabel('和牌提示')).toHaveText('可和牌');
  const passPosition = await page.getByRole('button', { name: '过', exact: true }).boundingBox();
  const tilesPosition = await page.locator('.own-hand').boundingBox();
  expect(passPosition!.x).toBeGreaterThanOrEqual(tilesPosition!.x + tilesPosition!.width);
  await page.screenshot({ path: testInfo.outputPath('action-layout.png'), fullPage: true });
  await page.getByRole('button', { name: '过', exact: true }).click();
  await expect.poll(() => commands.length).toBe(5);
  expect(commands[4]).toMatchObject({ decision_id: 'decision4', action_id: 'pass4' });
  observation.actions = [];
  const origin = await page.locator('.player-top .river').boundingBox();
  for (const count of [0, 6, 7, 12, 13, 18, 24, 25, 30]) {
    Object.assign(observation.public.players[2], {
      hand_count: count % 2 === 0 ? 14 : 13,
      discards: Array.from({ length: count }, (_, i) => ({
        Tile: i,
        Called: false,
        Declaration: false,
      })),
    });
    push!();
    await expect(page.locator('.player-top .river-tile')).toHaveCount(count);
    await expect(page.locator('.player-top .opponent-hand .concealed-slot')).toHaveCount(14);
    const current = await page.locator('.player-top .river').boundingBox();
    expect(current!.x).toBeCloseTo(origin!.x, 3);
    expect(current!.y).toBeCloseTo(origin!.y, 3);
    expect(current!.height).toBeCloseTo(origin!.height, 3);
  }
  const opponentSlots = page.locator('.player-top .opponent-hand .concealed-slot');
  for (const standing of [13, 10, 7, 4, 1]) {
    observation.public.players[2].hand_count = standing;
    push!();
    await expect(opponentSlots.locator('img')).toHaveCount(standing);
    const positions = await opponentSlots.evaluateAll((slots) =>
      slots.map((slot) => slot.getBoundingClientRect().toJSON()),
    );
    for (const count of [standing + 1, standing]) {
      observation.public.players[2].hand_count = count;
      push!();
      await expect(opponentSlots.locator('img')).toHaveCount(count);
      await expect(opponentSlots.nth(13).locator('img')).toHaveCount(count - standing);
      for (let i = 0; i < standing; i++) {
        await expect(opponentSlots.nth(i).locator('img')).toHaveCount(1);
        const box = await opponentSlots.nth(i).boundingBox();
        expect(box!.x).toBeCloseTo(positions[i].x, 3);
        expect(box!.y).toBeCloseTo(positions[i].y, 3);
      }
      for (let i = standing; i < 13; i++) {
        await expect(opponentSlots.nth(i).locator('img')).toHaveCount(0);
      }
    }
  }
  observation.public.players.forEach((player, index) =>
    Object.assign(player, {
      discards: Array.from({ length: index === 2 ? 24 : 15 }, (_, tile) => ({
        Tile: (index * 24 + tile) % 136,
        Called: false,
        Declaration: false,
      })),
    }),
  );
  push!();
  await expect(page.locator('.river-tile')).toHaveCount(69);
  await expect(page.getByRole('timer')).toHaveCount(0);
  await expectPlayFits(page);
  expect(
    await page.locator('.table-center').evaluate((center) => {
      const a = center.getBoundingClientRect();
      return [...document.querySelectorAll('.river-tile')].every((tile) => {
        const b = tile.getBoundingClientRect();
        return b.right <= a.left || b.left >= a.right || b.bottom <= a.top || b.top >= a.bottom;
      });
    }),
  ).toBe(true);
  const autoWin = page.locator('.auto-win-toggle');
  await expect(autoWin).toHaveAttribute('aria-pressed', 'false');
  await expect(autoWin).toBeDisabled();
  observation.private.tenpai = true;
  observation.private.waits = 'AA==';
  observation.private.furiten = { discard: true, temporary: true, riichi: false, tiles: 'AA==' };
  observation.public.players[0].discards![0].Called = true;
  observation.public.phase = 'turn';
  observation.public.decision_id = 'auto-discard';
  observation.actions = [
    { action_id: 'auto24', action_type: 'riichi.discard', parameters: { tiles: [24] } },
  ];
  push!();
  await expect(page.getByText('弃牌振听／同巡振听 · 可自摸', { exact: true })).toHaveCount(0);
  await expect(page.locator('.player-bottom .furiten-tile')).toHaveCount(4);
  await expect(page.locator('.player-top .furiten-tile')).toHaveCount(0);
  await expect(autoWin).toBeEnabled();
  await autoWin.click();
  await page.getByLabel('自动和牌', { exact: true }).check();
  await page.getByLabel('自动和牌', { exact: true }).uncheck();
  await page.waitForTimeout(500);
  expect(commands).toHaveLength(5);
  await page.getByLabel('自动和牌', { exact: true }).check();
  await expect.poll(() => commands.length).toBe(6);
  expect(commands[5]).toMatchObject({ decision_id: 'auto-discard', action_id: 'auto24' });
  observation.public.phase = 'response';
  observation.public.decision_id = 'auto-ron';
  observation.private.furiten = { discard: false, temporary: false, riichi: false, tiles: '' };
  observation.actions = [
    { action_id: 'auto-ron', action_type: 'riichi.ron', parameters: { tiles: [] } },
    { action_id: 'auto-pass', action_type: 'riichi.pass', parameters: { tiles: [] } },
  ];
  push!();
  await expect.poll(() => commands.length).toBe(7);
  expect(commands[6]).toMatchObject({ decision_id: 'auto-ron', action_id: 'auto-ron' });
  observation.public.hand_id = 'next-auto-hand';
  observation.actions = [];
  push!();
  await expect(autoWin).toHaveAttribute('aria-pressed', 'false');
  observation.private.tenpai = false;
  observation.public.hand_id = 'hand1';
  observation.public.phase = 'settlement';
  Object.assign(observation.public, { ura_indicators: [108] });
  observation.public.dealer = '1';
  Object.assign(observation.public.players[0], {
    points: 26000,
    hand: [0, 4, 8, 48, 53, 56, 96, 100, 104, 54, 55],
    melds: [{ Meld: { Kind: 'pon', Tiles: [124, 125, 126] }, From: 1, Discard: 0 }],
  });
  const continuation = {
    id: 'continue-hand1',
    deadline: new Date(Date.now() + 30000).toISOString(),
    confirmed: {} as Record<string, boolean>,
  };
  Object.assign(snapshot.rooms[0], { continuation });
  Object.assign(observation.public, {
    result: {
      hand_id: 'hand1',
      reason: 'ron',
      winning_tile: 55,
      winners: ['0'],
      scores: [
        {
          Han: 1,
          Fu: 30,
          Yakuman: 0,
          Dora: 0,
          Yaku: [{ Name: 'yakuhai_dragon', Han: 1, Yakuman: 0 }],
          breakdown: {
            version: 'riichi/score-breakdown/v1.0.0',
            shape: { groups: [{ kind: 'triplet', tile: 31, open: true }] },
            bonus: { dora: 0, kan_dora: 0, ura: 0, kan_ura: 0, aka: 0, total: 0 },
            fu: {
              raw: 26,
              rounding: 4,
              total: 30,
              items: [
                { kind: 'base', fu: 20 },
                { kind: 'triplet', fu: 4 },
                { kind: 'tanki', fu: 2 },
              ],
            },
            points: { base: 240, limit: 'none' },
          },
        },
      ],
      settlement: {
        version: 'riichi/settlement-breakdown/v1.0.0',
        lines: [],
        balances: [
          { account: '0', before: 25000, change: 1000, after: 26000 },
          { account: '1', before: 25000, change: -1000, after: 24000 },
        ],
      },
    },
  });
  push!();
  const moment = page.getByRole('region', { name: '荣和展示' });
  await expect(moment).toBeVisible();
  await expect(moment.locator('.own-hand [data-winning-seat="0"] img')).toHaveAttribute(
    'alt',
    '5筒',
  );
  await expect(moment.locator('.central-seat.ron-winner')).toHaveCount(1);
  await expect(page.getByRole('dialog', { name: '本局结算' })).toHaveCount(0);
  await expect(page.getByLabel('结算', { exact: true })).toHaveCount(0);
  const beforeMomentSkip = commands.length;
  await moment.getByRole('button', { name: '查看结算' }).click({ timeout: 1200 });
  expect(commands.length).toBe(beforeMomentSkip);
  await expect(page.getByLabel('翻里宝牌', { exact: true })).toBeVisible();
  await expect(page.getByLabel('结算', { exact: true })).toBeVisible();
  await expect(page.getByText('1番 30符', { exact: true })).toBeVisible();
  await expect(page.getByText('役牌·白 1番', { exact: true })).toBeVisible();
  await expect(page.getByRole('dialog', { name: '本局结算' })).toBeVisible();
  await expect(page.locator('.result-meld img')).toHaveCount(3);
  await expect(page.locator('.winning-tile img')).toHaveAttribute('alt', '5筒');
  await expect(page.getByText(/底符 20.*刻子 4.*单骑听 2/)).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath('settlement.png'), fullPage: true });
  await expect(page.getByText('25000 → 26000', { exact: true })).toBeVisible();
  await expect(page.locator('.hand-tile:enabled')).toHaveCount(0);
  const continueIndex = commands.length;
  await page.getByRole('button', { name: '继续', exact: true }).click();
  await expect.poll(() => commands.length).toBe(continueIndex + 1);
  expect(commands[continueIndex]).toMatchObject({
    type: 'game.continue',
    room_id: 'fixture-room',
    session_id: 'fixture-session',
    continuation_id: 'continue-hand1',
  });
  continuation.confirmed.you = true;
  push!();
  await expect(page.getByRole('button', { name: '等待其他玩家', exact: true })).toBeDisabled();
  await expect(page.getByText(/1 \/ 4 人已继续/)).toBeVisible();
  Object.assign(snapshot.rooms[0], { continuation: undefined });
  Object.assign(observation.public, {
    result: undefined,
    hand_id: 'hand2',
    decision_id: 'next-hand',
    phase: 'turn',
  });
  observation.public.players.forEach((player) => Object.assign(player, { discards: null }));
  push!();
  await expect(page.getByRole('dialog', { name: '本局结算' })).toHaveCount(0);
  expect(await board!.evaluate((element) => element.isConnected)).toBe(true);
  expect(await indicator!.evaluate((element) => element.isConnected)).toBe(true);
  expect(await board!.getAttribute('data-blank-frames')).toBe('0');
  expect(Number(await board!.getAttribute('data-sampled-frames'))).toBeGreaterThan(5);
  await board!.evaluate((element) => element.dispatchEvent(new Event('stop-frame-check')));
});

test('练习房调整一至三名机器人、自动行动、重连与单人结束', async ({ page }) => {
  await login(page, `training-${Date.now().toString(36)}`);
  await chooseOption(page.getByLabel('机器人数量', { exact: true }), '1');
  await page.getByRole('button', { name: '创建练习房', exact: true }).click();
  await expect(page.locator('.seat-card.occupied')).toHaveCount(2);
  await chooseOption(page.getByLabel('房间机器人数量', { exact: true }), '3');
  await expect(page.locator('.seat-card.occupied')).toHaveCount(4);
  const names = await page.locator('.seat-card.occupied').allTextContents();
  expect(
    names.filter((name) =>
      /阿尔法|贝塔|伽马|德尔塔|艾普西龙|泽塔|伊塔|西塔|约塔|卡帕|拉姆达|缪|纽|克西|奥密克戎|派|柔|西格玛|陶|宇普西龙|斐|卡伊|普西|欧米伽/.test(
        name,
      ),
    ),
  ).toHaveLength(3);
  await page.getByRole('button', { name: '准备', exact: true }).click();
  await page.getByRole('button', { name: '开始半庄', exact: true }).click();
  await expect(page.getByLabel('四人麻将牌桌')).toBeVisible();
  await Promise.any([
    page.locator('.hand-tile:enabled').first().waitFor({ timeout: 15000 }),
    expect.poll(() => page.locator('.river-tile').count()).toBeGreaterThan(1),
  ]);
  if ((await page.locator('.hand-tile:enabled').count()) > 0) {
    await page.locator('.hand-tile:enabled').first().dblclick();
  }
  await expect.poll(() => page.locator('.river-tile').count()).toBeGreaterThan(1);
  const room = await page.getByTestId('room-code').innerText();
  await page.reload();
  await expect(page.getByText('已同步', { exact: true })).toBeVisible();
  await expect(page.getByTestId('room-code')).toHaveText(room);
  await page.getByRole('button', { name: '投票解散', exact: true }).click();
  await page.getByRole('button', { name: '确认投同意票', exact: true }).click();
  await expect(page.getByRole('heading', { name: '今天，和谁同桌？' })).toBeVisible();
});

test('真实机器人单局结算展示并点击继续', async ({ page }, testInfo) => {
  test.setTimeout(180000);
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  await login(page, `settlement-${Date.now().toString(36)}`);
  await chooseOption(page.getByLabel('机器人数量', { exact: true }), '3');
  await page.getByRole('button', { name: '创建练习房', exact: true }).click();
  await page.getByRole('button', { name: '准备', exact: true }).click();
  await page.getByRole('button', { name: '开始半庄', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: '本局结算' });
  await expect
    .poll(
      async () => {
        if (await dialog.isVisible()) return true;
        const win = page.getByRole('button', { name: /^(荣和|自摸)$/ }).first();
        const pass = page.getByRole('button', { name: '过', exact: true });
        const tile = page.locator('.hand-tile:enabled').first();
        for (const choice of [win, pass, tile]) {
          if ((await choice.count()) && (await choice.isEnabled())) {
            try {
              if (choice === tile) await choice.dblclick({ timeout: 1000 });
              else await choice.click({ timeout: 1000 });
            } catch (error) {
              if (!(error instanceof Error) || error.name !== 'TimeoutError') throw error;
            }
            break;
          }
        }
        return await dialog.isVisible();
      },
      { timeout: 150000, intervals: [100, 200] },
    )
    .toBe(true);
  await expect(dialog.getByLabel('结算', { exact: true })).toBeVisible();
  await expect(dialog.locator('.balances')).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath('real-settlement.png'), fullPage: true });
  const currentHand = () =>
    page.evaluate(async () => {
      const login = JSON.parse(sessionStorage.getItem('mahjong-login')!);
      const response = await fetch('/v1/snapshot', {
        headers: { Authorization: `Bearer ${login.token}` },
      });
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      const snapshot = (await response.json()) as { views?: View[] };
      return snapshot.views?.[0]?.observation.public?.hand_id;
    });
  const settledHand = await currentHand();
  const complete = dialog.getByRole('button', { name: '完成本场', exact: true });
  const ended = (await complete.count()) > 0;
  await (ended ? complete : dialog.getByRole('button', { name: '继续', exact: true })).click();
  await expect(dialog).toHaveCount(0);
  if (ended) await expect(page.getByRole('button', { name: '准备', exact: true })).toBeEnabled();
  else {
    await expect(page.getByLabel('四人麻将牌桌')).toBeVisible();
    await expect
      .poll(async () => {
        const hand = await currentHand();
        return !!hand && hand !== settledHand;
      })
      .toBe(true);
    await page.getByRole('button', { name: '投票解散', exact: true }).click();
    await page.getByRole('button', { name: '确认投同意票', exact: true }).click();
  }
  expect(errors).toEqual([]);
});

test('短号保留前导零、预览确认绑定永久房间且拒绝旧预览', async ({ page }) => {
  const roomID = '019a5560-0000-7000-8000-000000000001';
  let push: (rooms: unknown[]) => void;
  let sequence = 0;
  await page.routeWebSocket('**/v1/ws', (socket) => {
    push = (rooms) =>
      socket.send(JSON.stringify({ type: 'snapshot', sequence: ++sequence, data: { rooms } }));
    socket.onMessage(() => push([]));
  });
  await page.route('**/v1/dev/login', (route) =>
    route.fulfill({ json: { token: 'fixture', user: 'you', expires_at: '2099-01-01T00:00:00Z' } }),
  );
  let lookups = 0;
  await page.route('**/v1/rooms/resolve', async (route) => {
    expect(route.request().postDataJSON()).toEqual({ join_code: '028461' });
    lookups++;
    await route.fulfill({
      json: {
        room_id: roomID,
        join_code: '028461',
        host: '朋友甲',
        count: 1,
        capacity: 4,
        status: 'waiting',
        joinable: true,
      },
    });
  });
  let joins = 0;
  await page.route('**/v1/commands', async (route) => {
    expect(route.request().postDataJSON()).toMatchObject({
      type: 'room.join',
      room_id: roomID,
      join_code: '028461',
    });
    joins++;
    if (joins === 1) {
      await route.fulfill({ json: { code: 'ROOM_NOT_FOUND' } });
    } else {
      await route.fulfill({ json: { code: 'OK' } });
      push([
        {
          id: roomID,
          join_code: '028461',
          kind: 'friend',
          host: '朋友甲',
          status: 'waiting',
          members: [
            { user: '朋友甲', seat: '0', ready: false },
            { user: 'you', seat: '1', ready: false },
          ],
        },
      ]);
    }
  });
  await login(page, 'you');
  await page.getByLabel('房间号', { exact: true }).fill('028461');
  await page.getByRole('button', { name: '查找房间', exact: true }).click();
  await expect(page.getByText('房主：朋友甲', { exact: true })).toBeVisible();
  expect(joins).toBe(0);
  await page.getByRole('button', { name: '确认加入', exact: true }).click();
  await expect(page.getByText('房间不存在或房间号已失效', { exact: true })).toBeVisible();
  await expect(page.getByTestId('room-code')).toHaveCount(0);
  await page.getByRole('button', { name: '查找房间', exact: true }).click();
  await page.getByRole('button', { name: '确认加入', exact: true }).click();
  await expect(page.getByTestId('room-code')).toHaveText('028461');
  expect(lookups).toBe(2);
  expect(joins).toBe(2);
});
