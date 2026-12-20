import { chooseOption } from './select.helper';
import { expect, test, type Page } from '@playwright/test';
import type { Command } from '../src/types';
import { lepingRoom, lepingView } from './leping.fixture';

async function login(page: Page, user: string) {
  await page.goto('/');
  await page.getByLabel('你的昵称').fill(user);
  await page.getByRole('button', { name: '进入大厅' }).click();
  await expect(page.getByText('已同步', { exact: true })).toBeVisible();
}
async function fits(page: Page) {
  for (const viewport of [
    { width: 1366, height: 768 },
    { width: 390, height: 844 },
    { width: 844, height: 390 },
  ]) {
    await page.setViewportSize(viewport);
    for (const selector of ['.mahjong-table', '.hand-panel', '.action-bar']) {
      await expect
        .poll(() =>
          page.locator(selector).evaluate((element) => {
            const r = element.getBoundingClientRect();
            return (
              r.width > 0 &&
              r.height > 0 &&
              r.left >= -1 &&
              r.top >= -1 &&
              r.right <= innerWidth + 1 &&
              r.bottom <= innerHeight + 1
            );
          }),
        )
        .toBe(true);
    }
    const cards = page.locator('.leping-dora-tray .indicators img');
    await expect(cards).toHaveCount(2);
    const indicator = (await cards.nth(0).boundingBox())!;
    const bonus = (await cards.nth(1).boundingBox())!;
    expect(indicator.x + indicator.width).toBeLessThan(bonus.x);
    expect(indicator.y).toBeCloseTo(bonus.y, 0);
    expect(indicator.height).toBeCloseTo(bonus.height, 0);
  }
}

test('乐平牌型、私有限制、隐藏暗杠、杠开讨赏和终局继续', async ({ page }, testInfo) => {
  const room = lepingRoom(),
    view = lepingView();
  const snapshot = { rooms: [room], views: [view] };
  const commands: Command[] = [];
  let push!: () => void,
    sequence = 0;
  await page.routeWebSocket('**/v1/ws', (socket) => {
    push = () =>
      socket.send(JSON.stringify({ type: 'snapshot', sequence: ++sequence, data: snapshot }));
    socket.onMessage(push);
  });
  await page.route('**/v1/dev/login', (route) =>
    route.fulfill({
      json: { token: 'leping-fixture', user: 'you', expires_at: '2099-01-01T00:00:00Z' },
    }),
  );
  await page.route('**/v1/commands', async (route) => {
    commands.push(route.request().postDataJSON());
    await route.fulfill({ json: { code: 'OK' } });
  });
  const priv = view.observation.private!,
    table = view.observation.public;
  priv.discard_waits = { 124: 'AAQI', 16: 'Gw==' };
  priv.blocked = true;
  priv.missed_pon[0] = true;
  priv.missed_win[1] = true;
  await login(page, 'you');
  await expect(page.getByText('打宝过圈 · 暂不能和牌', { exact: true })).toHaveCount(0);
  await expect(page.getByText('本圈失碰：1万', { exact: true })).toHaveCount(0);
  await expect(page.getByText('本圈漏和：2万', { exact: true })).toHaveCount(0);
  await expect(page.getByRole('button', { name: '立直', exact: true })).toHaveCount(0);
  await expect(page.locator('.auto-win-toggle')).toHaveAttribute('aria-pressed', 'false');
  await expect(page.locator('.player-left .meld img[alt="牌背"]')).toHaveCount(4);
  await expect(page.locator('.own-hand img[alt="5万"]')).toHaveAttribute('src', '/tiles/Man5.svg');
  await expect(page.getByLabel('乐平宝牌').locator('img')).toHaveAttribute('alt', '南');
  const bonus = page.locator('.own-hand .bonus-tile');
  await expect(bonus).toHaveAttribute('title', '南 · 宝牌');
  await expect(bonus).toHaveCSS('outline-style', 'none');
  await expect(bonus).toHaveCSS('background-color', 'rgb(243, 190, 130)');
  await expect(bonus).toHaveCSS('filter', 'contrast(1.12) saturate(1.08)');
  await expect(page.locator('.tile-face')).toHaveCount(0);
  await expect(page.getByText('打宝 ×2', { exact: true })).toBeVisible();
  for (const [seat, position] of [
    ['0', 'bottom'],
    ['3', 'right'],
    ['2', 'top'],
    ['1', 'left'],
  ] as const) {
    table.turn = seat;
    push();
    const current = page.locator(`.central-seat-${position}.is-current`);
    await expect(current).toHaveCount(1);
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

    await expect(page.locator(`.player-${position}`)).toHaveAttribute(
      'aria-label',
      `${room.members[Number(seat)].user}的牌区`,
    );
  }
  table.turn = '0';
  table.players[1].discards = [{ Tile: 16, Called: true }];
  priv.melds = [{ kind: 'pon', tiles: [16, 17, 18], from: 1, discard: 0 }];
  push();
  await expect(page.locator('.player-bottom .meld > span').first()).toHaveClass('called-tile');
  table.players[1].discards = [];
  table.players[3].discards = [{ Tile: 16, Called: true }];
  priv.melds = [{ kind: 'pon', tiles: [16, 17, 18], from: 3, discard: 0 }];
  push();
  await expect(page.locator('.player-bottom .meld > span').last()).toHaveClass('called-tile');
  priv.melds = [];
  table.players[3].discards = [];
  push();

  await fits(page);
  await page.setViewportSize({ width: 1366, height: 768 });
  await page
    .locator('.leping-dora-tray')
    .screenshot({ path: testInfo.outputPath('leping-indicators.png') });
  await page.screenshot({ path: testInfo.outputPath('leping-table.png'), fullPage: true });
  const white = page.getByRole('button', { name: '打出白', exact: true });
  view.observation.actions!.push({
    action_id: 'discard16',
    action_type: 'leping.discard',
    parameters: { Kind: 'discard', Tiles: [16], Meld: 0 },
  });
  priv.hand = priv.hand!.map((id) => (id === 120 ? 17 : id));
  view.observation.actions!.push({
    action_id: 'discard17',
    action_type: 'leping.discard',
    parameters: { Kind: 'discard', Tiles: [17], Meld: 0 },
  });
  push();
  const fives = page.getByRole('button', { name: '打出5万', exact: true });
  await fives.nth(0).click();
  await fives.nth(1).click();
  await expect(fives.nth(0)).toHaveAttribute('aria-pressed', 'false');
  await expect(fives.nth(1)).toHaveAttribute('aria-pressed', 'true');
  expect(commands).toHaveLength(0);
  priv.hand = priv.hand!.map((id) => (id === 17 ? 120 : id));
  view.observation.actions = view.observation.actions!.filter(
    (action) => action.action_id !== 'discard17',
  );
  push();
  await expect(page.locator('.hand-tile.selected')).toHaveCount(0);
  await white.click();
  await expect(white).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByLabel('提牌听牌提示').getByLabel('1万，未见4张')).toBeVisible();
  await expect(page.getByLabel('提牌听牌提示').getByLabel('5万，未见3张')).toBeVisible();
  await expect(page.getByLabel('提牌听牌提示').getByLabel('9万，未见4张')).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath('leping-wait-preview.png'), fullPage: true });
  expect(commands).toHaveLength(0);
  const five = page.getByRole('button', { name: '打出5万', exact: true });
  await five.click();
  await expect(five).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByLabel('提牌听牌提示').getByLabel('东，未见3张')).toBeVisible();
  await expect(white).toHaveAttribute('aria-pressed', 'false');
  expect(commands).toHaveLength(0);
  view.observation.actions = view.observation.actions!.filter(
    (action) => action.action_id !== 'discard16',
  );
  push();
  await expect(page.locator('.hand-tile.selected')).toHaveCount(1);
  view.status = 'paused';
  push();
  await expect(white).toBeDisabled();
  await expect(page.locator('.hand-tile.selected')).toHaveCount(0);
  view.status = 'running';
  push();
  await expect(white).toBeEnabled();
  await expect(white).toHaveAttribute('aria-pressed', 'false');
  await white.press('Enter');
  await expect(white).toHaveAttribute('aria-pressed', 'true');
  expect(commands).toHaveLength(0);
  await white.press('Enter');
  await expect.poll(() => commands.length).toBe(1);
  expect(commands[0]).toMatchObject({
    action_id: 'discard124',
    parameters: { Kind: 'discard', Tiles: [124], Meld: 0 },
  });
  table.phase = 'response';
  table.turn = '3';
  table.players[3].discards = [{ Tile: 108, Called: false }];
  for (const [kind, tiles, label] of [
    ['chi', [112, 120], '吃'],
    ['pon', [109, 110], '碰'],
    ['minkan', [109, 110, 111], '杠'],
  ] as const) {
    table.decision_id = kind;
    const action = {
      action_id: kind,
      action_type: `leping.${kind}`,
      parameters: { Kind: kind, Tiles: [...tiles], Meld: 0 },
    };
    view.observation.actions = [
      action,
      {
        action_id: 'pass-' + kind,
        action_type: 'leping.pass',
        parameters: { Kind: 'pass', Tiles: null, Meld: 0 },
      },
    ];
    push();
    const button = page.getByRole('button', { name: `选择${label}牌1`, exact: true });
    await expect(button.locator('img')).toHaveCount(kind === 'minkan' ? 4 : 3);
    const before = commands.length;
    await button.click();
    await expect.poll(() => commands.length).toBe(before + 1);
    expect(commands.at(-1)).toMatchObject({ action_id: kind, parameters: action.parameters });
  }
  for (const kind of ['ankan', 'kakan']) {
    table.phase = 'turn';
    table.turn = '0';
    table.decision_id = kind;
    priv.melds =
      kind === 'kakan' ? [{ kind: 'pon', tiles: [16, 17, 18], from: 3, discard: 0 }] : [];
    table.players[3].discards = [{ Tile: 16, Called: true }];
    const action = {
      action_id: kind,
      action_type: `leping.${kind}`,
      parameters: { Kind: kind, Tiles: kind === 'ankan' ? [16, 17, 18, 19] : [19], Meld: 0 },
    };
    view.observation.actions = [action];
    push();
    const button = page.getByRole('button', {
      name: '选择杠牌1',
      exact: true,
    });
    await expect(button.locator('img')).toHaveCount(4);
    const before = commands.length;
    await button.click();
    await expect.poll(() => commands.length).toBe(before + 1);
    expect(commands.at(-1)).toMatchObject({ parameters: action.parameters });
  }
  table.phase = 'kan_choice';
  table.decision_id = 'kan-choice';
  view.observation.actions = [
    {
      action_id: 'kan-win',
      action_type: 'leping.tsumo',
      parameters: { Kind: 'tsumo', Tiles: null, Meld: 0 },
    },
    {
      action_id: 'kan-pass',
      action_type: 'leping.pass',
      parameters: { Kind: 'pass', Tiles: null, Meld: 0 },
    },
  ];
  push();
  await expect(page.getByRole('button', { name: '杠开', exact: true })).toBeEnabled();
  const kanBefore = commands.length;
  await page.getByRole('button', { name: '过', exact: true }).click();
  await expect.poll(() => commands.length).toBe(kanBefore + 1);
  expect(commands.at(-1)?.action_id).toBe('kan-pass');
  priv.blocked = false;
  priv.missed_pon.fill(false);
  priv.missed_win.fill(false);
  for (const [phase, kind, label] of [
    ['turn', 'tsumo', '自摸'],
    ['response', 'ron', '和牌'],
    ['kan_choice', 'tsumo', '杠开'],
  ] as const) {
    table.phase = phase;
    table.decision_id = 'win-' + phase;
    const action = {
      action_id: 'win-' + phase,
      action_type: 'leping.' + kind,
      parameters: { Kind: kind, Tiles: null, Meld: 0 },
    };
    view.observation.actions = [
      action,
      {
        action_id: 'decline-' + phase,
        action_type: 'leping.pass',
        parameters: { Kind: 'pass', Tiles: null, Meld: 0 },
      },
    ];
    push();
    const before = commands.length;
    await page.getByRole('button', { name: label, exact: true }).click();
    await expect.poll(() => commands.length).toBe(before + 1);
    expect(commands.at(-1)).toMatchObject({
      action_id: action.action_id,
      parameters: action.parameters,
    });
  }
  table.phase = 'turn';
  table.decision_id = 'reward';
  view.observation.actions = [
    {
      action_id: 'reward',
      action_type: 'leping.reward',
      parameters: { Kind: 'reward', Tiles: null, Meld: 0 },
    },
  ];
  push();
  const rewardBefore = commands.length;
  await page.getByRole('button', { name: '四宝讨赏', exact: true }).click();
  await expect.poll(() => commands.length).toBe(rewardBefore + 1);
  expect(commands.at(-1)?.parameters?.Kind).toBe('reward');
  view.status = 'ended';
  table.phase = 'ended';
  table.hand_number = 16;
  table.result = {
    hand_id: table.hand_id,
    reason: 'ron',
    winners: ['0', '1'],
    source: '2',
    tile: 0,
    transfers: [
      { from_account: '2', to_account: '0', amount: 40 },
      { from_account: '2', to_account: '1', amount: 20 },
    ],
    scores: [
      { natural: true, patterns: [{ name: 'all_honors', base: 32, dealer: true }] },
      { natural: false, patterns: [{ name: 'seven_pairs', base: 4, dealer: true }] },
    ],
    ledger_batches: ['batch1'],
  };
  table.players.forEach((player, index) => {
    player.points = [40, 20, -60, 0][index];
    player.hand = index === 0 ? [0, 16, 20] : [36 + index * 8, 37 + index * 8];
    player.melds = [];
  });
  table.final = [
    { seat: '0', rank: 1, points: 40 },
    { seat: '1', rank: 2, points: 20 },
    { seat: '3', rank: 3, points: 0 },
    { seat: '2', rank: 4, points: -60 },
  ];
  room.continuation = {
    id: 'final',
    deadline: new Date(Date.now() + 30000).toISOString(),
    confirmed: {},
  };
  view.observation.actions = [];
  push();
  const dialog = page.getByRole('dialog', { name: '本局结算' });
  const moment = page.getByRole('region', { name: '荣和展示' });
  await expect(moment).toBeVisible();
  await expect(moment.locator('.own-hand [data-winning-seat="0"] img')).toHaveAttribute(
    'alt',
    '1万',
  );
  await expect(moment.locator('.central-seat.ron-winner')).toHaveCount(2);
  await expect(moment.locator('[data-winning-seat="1"] img')).toHaveAttribute('alt', '1万');
  await expect(moment.locator('.central-seat.ron-source')).toHaveCount(1);
  await expect(dialog).toHaveCount(0);
  await expect(moment).toContainText('you、right');
  await expect(moment).toContainText('opposite · 放铳');
  await expect(dialog.getByRole('region', { name: '整场累计成绩' })).toHaveCount(0);
  await moment.screenshot({ path: testInfo.outputPath('leping-ron-moment.png') });
  await expect(dialog.getByRole('heading', { name: '整场累计成绩', exact: true })).toBeVisible();
  const summary = dialog.getByRole('region', { name: '整场累计成绩' });
  await expect(summary.locator('tbody tr')).toHaveCount(4);
  await expect(summary).toContainText('-60 分');
  expect((await summary.boundingBox())!.y).toBeLessThan(
    (await dialog.locator('.winner').first().boundingBox())!.y,
  );
  await summary.screenshot({ path: testInfo.outputPath('leping-final-scores.png') });

  await expect(dialog.getByText('opposite → you：40 分', { exact: true })).toBeVisible();
  await expect(dialog.getByText('opposite → right：20 分', { exact: true })).toBeVisible();
  await expect(dialog.getByText(/字一色 32分/)).toBeVisible();
  await expect(dialog.locator('img[src*="-Dora"]')).toHaveCount(0);
  await page.screenshot({ path: testInfo.outputPath('leping-result.png'), fullPage: true });
  await dialog.getByRole('button', { name: '完成本场', exact: true }).click();
  await expect.poll(() => commands.at(-1)?.type).toBe('game.continue');
  expect(commands.at(-1)).toMatchObject({ session_id: room.session_id, continuation_id: 'final' });
  room.status = 'waiting';
  room.session_id = undefined;
  room.continuation = undefined;
  room.members.forEach((member) => {
    member.ready = false;
  });
  snapshot.views = [];
  push();
  await expect(dialog).toHaveCount(0);
  await expect(page.getByTestId('room-code')).toHaveText('071628');
  await expect(page.getByRole('button', { name: '准备', exact: true })).toBeEnabled();
  await expect(page.getByLabel('房间机器人数量')).toBeVisible();
});

test('乐平四浏览器配置、真实单局、重连、结算继续及解散', async ({ browser }, testInfo) => {
  test.setTimeout(180000);
  const contexts = await Promise.all(Array.from({ length: 4 }, () => browser.newContext()));
  const pages = await Promise.all(contexts.map((context) => context.newPage()));
  const errors: string[] = [];
  pages.forEach((page) => page.on('pageerror', (error) => errors.push(error.message)));
  try {
    const suffix = Date.now().toString(36);
    await Promise.all(pages.map((page, i) => login(page, `leping-${suffix}-${i}`)));
    const host = pages[0];
    await chooseOption(host.getByLabel('玩法', { exact: true }), 'leping');
    await chooseOption(host.getByLabel('乐平场长'), '24');
    await host.getByLabel('乐平支付封顶').fill('0');
    await expect(host.getByRole('button', { name: '创建房间', exact: true })).toBeDisabled();
    await host.getByLabel('乐平支付封顶').fill('80');
    await host.getByRole('button', { name: '创建房间', exact: true }).click();
    const code = await host.getByTestId('room-code').innerText();
    await Promise.all(
      pages.slice(1).map(async (page) => {
        await page.getByLabel('房间号', { exact: true }).fill(code);
        await page.getByRole('button', { name: '查找房间', exact: true }).click();
        await page.getByRole('button', { name: '确认加入', exact: true }).click();
        await expect(page.getByText('乐平麻将 · 24局', { exact: true })).toBeVisible();
      }),
    );
    await Promise.all(
      pages.map((page) => page.getByRole('button', { name: '准备', exact: true }).click()),
    );
    await host.getByRole('button', { name: '开始本场', exact: true }).click();
    await Promise.all(pages.map((page) => expect(page.getByLabel('四人麻将牌桌')).toBeVisible()));
    await expect(host.locator('.table-center h2')).toHaveText('第 1 / 24 局');
    await expect(host.getByText('逐笔封顶 80 分', { exact: true })).toBeVisible();
    await expect(host.locator('.mahjong-table img[src*="-Dora"]')).toHaveCount(0);
    await fits(host);
    await host.setViewportSize({ width: 1366, height: 768 });
    await host.screenshot({ path: testInfo.outputPath('leping-real-table.png'), fullPage: true });
    await pages[1].reload();
    await expect(pages[1].getByText('已同步', { exact: true })).toBeVisible();
    const handDeadline = Date.now() + 150000;
    while (Date.now() < handDeadline) {
      if (await host.getByRole('dialog', { name: '本局结算' }).count()) break;
      await Promise.all(
        pages.map(async (page) => {
          const action = page
            .locator('.win-action:enabled, .hand-tile.drawn:enabled, .pass-action:enabled')
            .first();
          if (!(await action.count())) return;
          const button = await action.elementHandle({ timeout: 400 }).catch(() => null);
          if (!button) return;
          try {
            if (!(await button.isEnabled())) return;
            const tile = await button.evaluate((element) =>
              element.classList.contains('hand-tile'),
            );
            await button.click({ timeout: 400 });
            if (tile && (await button.getAttribute('aria-pressed')) === 'true')
              await button.click({ timeout: 400 });
          } catch {
            // The current window can close while another browser responds.
          }
        }),
      );
      await host.waitForTimeout(35);
    }
    await Promise.all(
      pages.map(async (page) => {
        await expect(page.getByRole('dialog', { name: '本局结算' })).toBeVisible();
        await expect(page.locator('.notice.error')).toHaveCount(0);
      }),
    );
    await Promise.all(
      pages.map((page) => page.getByRole('button', { name: '继续', exact: true }).click()),
    );
    await expect(host.locator('.table-center h2')).toHaveText('第 2 / 24 局');
    for (const page of pages.slice(0, 3)) {
      await page.getByRole('button', { name: '投票解散', exact: true }).click();
      await page.getByRole('button', { name: '确认投同意票', exact: true }).click();
    }
    await Promise.all(
      pages.map((page) =>
        expect(page.getByRole('button', { name: '创建房间', exact: true })).toBeVisible(),
      ),
    );
    expect(errors).toEqual([]);
  } finally {
    await Promise.all(contexts.map((context) => context.close()));
  }
});

test('乐平匹配使用配置、不分配短号并支持重新加载', async ({ browser }) => {
  const contexts = await Promise.all(Array.from({ length: 4 }, () => browser.newContext()));
  const pages = await Promise.all(contexts.map((context) => context.newPage()));
  try {
    const suffix = Date.now().toString(36);
    await Promise.all(
      pages.map(async (page, index) => {
        await login(page, `leping-match-${suffix}-${index}`);
        await chooseOption(page.getByLabel('玩法', { exact: true }), 'leping');
        await page.getByLabel('乐平支付封顶').fill('5');
      }),
    );
    await pages[0].getByRole('button', { name: '开始匹配', exact: true }).click();
    await expect(pages[0].getByRole('button', { name: '取消匹配', exact: true })).toBeVisible();
    await pages[0].reload();
    await expect(pages[0].getByRole('button', { name: '取消匹配', exact: true })).toBeVisible();
    await expect(pages[0].getByLabel('玩法', { exact: true })).toContainText('乐平麻将');
    await expect(pages[0].getByLabel('乐平支付封顶')).toHaveValue('5');
    await Promise.all(
      pages
        .slice(1)
        .map((page) => page.getByRole('button', { name: '开始匹配', exact: true }).click()),
    );
    await Promise.all(
      pages.map((page) => page.getByRole('button', { name: '确认入场', exact: true }).click()),
    );
    const firstUser = `leping-match-${suffix}-0`;
    const secondUser = `leping-match-${suffix}-1`;
    const seatFor = (page: Page, user: string) =>
      page.locator('.seat-card').filter({ hasText: user });
    const firstSeat = await seatFor(pages[0], firstUser).locator('h3').innerText();
    const secondSeat = await seatFor(pages[0], secondUser).locator('h3').innerText();
    await seatFor(pages[0], secondUser).getByRole('button', { name: '申请换位' }).click();
    await pages[1].getByRole('button', { name: '拒绝换位' }).click();
    await expect(seatFor(pages[0], firstUser).locator('h3')).toHaveText(firstSeat);
    await seatFor(pages[0], secondUser).getByRole('button', { name: '申请换位' }).click();
    await pages[1].getByRole('button', { name: '同意换位' }).click();
    await expect(seatFor(pages[0], firstUser).locator('h3')).toHaveText(
      `${secondSeat.split(' · ')[0]} · ${firstUser} · 你`,
    );
    await Promise.all(
      pages.map((page) => page.getByRole('button', { name: '准备', exact: true }).click()),
    );
    await Promise.all(pages.map((page) => expect(page.getByLabel('四人麻将牌桌')).toBeVisible()));
    await expect(pages[0].getByTestId('room-code')).toHaveCount(0);
    await expect(pages[0].getByText('逐笔封顶 5 分', { exact: true })).toBeVisible();
    await pages[0].getByRole('button', { name: '投票解散', exact: true }).click();
    for (const page of pages.slice(0, 3)) {
      await page.getByRole('button', { name: '确认投同意票', exact: true }).click();
    }
    await Promise.all(
      pages.map((page) =>
        expect(page.getByRole('button', { name: '开始匹配', exact: true })).toBeVisible(),
      ),
    );
  } finally {
    await Promise.all(contexts.map((context) => context.close()));
  }
});

test('乐平练习房调整机器人并由唯一真人解散', async ({ page }) => {
  await login(page, `leping-bots-${Date.now()}`);
  await chooseOption(page.getByLabel('玩法', { exact: true }), 'leping');
  await page.getByRole('button', { name: '创建练习房', exact: true }).click();
  await expect(page.locator('.seat-card.occupied')).toHaveCount(4);
  const selector = page.getByLabel('房间机器人数量', { exact: true });
  for (const count of [1, 0, 2, 3]) {
    await chooseOption(selector, String(count));
    await expect(page.locator('.seat-card.occupied')).toHaveCount(count + 1);
    if (count === 1) {
      await page.locator('.seat-card').nth(3).getByRole('button', { name: '切换到此座' }).click();
      await expect(page.locator('.seat-card').nth(3).locator('h3')).toContainText(' · 你');
    }
  }
  await page.locator('.seat-card').nth(0).getByRole('button', { name: '切换到此座' }).click();
  await expect(page.locator('.seat-card').nth(0).locator('h3')).toContainText(' · 你');
  await page.getByRole('button', { name: '准备', exact: true }).click();
  await page.getByRole('button', { name: '开始本场', exact: true }).click();
  await expect(page.getByLabel('四人麻将牌桌')).toBeVisible();
  await expect(page.locator('.auto-win-toggle')).toHaveAttribute('aria-pressed', 'false');
  await page.getByRole('button', { name: '投票解散', exact: true }).click();
  await page.getByRole('button', { name: '确认投同意票', exact: true }).click();
  await expect(page.getByRole('heading', { name: '今天，和谁同桌？' })).toBeVisible();
});
