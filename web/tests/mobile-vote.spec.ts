import { expect, test, type Page } from '@playwright/test';
import { lepingRoom, lepingView } from './leping.fixture';

async function tableFixture(page: Page) {
  await page.addInitScript(() =>
    document.addEventListener('DOMContentLoaded', () => {
      Object.defineProperty(document.documentElement, 'requestFullscreen', {
        configurable: true,
        value: () => Promise.reject(new Error('fullscreen fixture')),
      });
    }),
  );
  const room = lepingRoom();
  const view = lepingView();
  let sequence = 0;
  let push = () => {};
  const commands: Record<string, unknown>[] = [];
  await page.routeWebSocket('**/v1/ws', (socket) => {
    push = () =>
      socket.send(
        JSON.stringify({
          type: 'snapshot',
          sequence: ++sequence,
          data: { rooms: [room], views: [view] },
        }),
      );
    socket.onMessage(push);
  });
  await page.route('**/v1/dev/login', (route) =>
    route.fulfill({ json: { token: 'fixture', user: 'you', expires_at: '2099-01-01T00:00:00Z' } }),
  );
  await page.route('**/v1/commands', async (route) => {
    commands.push(route.request().postDataJSON());
    room.votes = { ...room.votes, you: true };
    await route.fulfill({ json: { code: 'OK' } });
    push();
  });
  await page.goto('/');
  await page.getByLabel('你的昵称').fill('you');
  await page.getByRole('button', { name: '进入大厅' }).click();
  await expect(page.getByLabel('四人麻将牌桌')).toBeVisible();
  return { room, view, commands, push: () => push() };
}

test('解散投票自动提醒，关闭不投票，同轮不重复，新轮再提醒并绑定当前场次', async ({ page }) => {
  const fixture = await tableFixture(page);
  fixture.room.dissolution = {
    required: 3,
    electorate: ['you', 'right', 'opposite', 'left'],
    presence_epoch: 'round1',
  };
  fixture.room.votes = { right: true };
  fixture.push();
  const dialog = page.getByRole('dialog', { name: '有人发起解散投票' });
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText('right 已同意 · 1 / 3 票');
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  fixture.push();
  await expect(dialog).toHaveCount(0);
  expect(fixture.commands).toHaveLength(0);
  fixture.room.dissolution.presence_epoch = 'round2';
  fixture.push();
  await expect(dialog).toBeVisible();
  await dialog.getByRole('button', { name: '确认投同意票' }).click();
  await expect.poll(() => fixture.commands.length).toBe(1);
  expect(fixture.commands[0]).toMatchObject({
    type: 'room.dissolve',
    room_id: fixture.room.id,
    session_id: fixture.room.session_id,
  });
  fixture.push();
  await expect(dialog).toHaveCount(0);
});

test('手机旋转和窗口长宽比变化时牌桌紧邻手牌，操作区始终在视口内', async ({ page }, testInfo) => {
  const fixture = await tableFixture(page);
  fixture.view.timers = [
    {
      id: fixture.view.observation.public!.decision_id!,
      kind: 'decision',
      deadline: new Date(Date.now() + 60000).toISOString(),
    },
  ];
  fixture.view.observation.public!.players.forEach((player, seat) => {
    player.discards = Array.from({ length: 30 }, (_, index) => ({
      Tile: (seat * 30 + index) % 136,
      Called: false,
    }));
  });
  fixture.view.observation.public!.players.forEach((player, seat) => {
    player.melds = [0, 1, 2, 3].map((index) => ({
      kind: index === 3 ? 'minkan' : 'pon',
      tiles: index === 3 ? [32, 33, 34, 35] : [16 + index * 4, 17 + index * 4, 18 + index * 4],
      from: (seat + 1) % 4,
      discard: 0,
    }));
    player.hand_count = 1;
  });
  fixture.view.observation.private!.melds = fixture.view.observation.public!.players[0].melds;
  fixture.push();
  for (const size of [
    { width: 320, height: 568 },
    { width: 390, height: 844 },
    { width: 844, height: 390 },
    { width: 667, height: 375 },
    { width: 1024, height: 600 },
    { width: 1366, height: 768 },
    { width: 2560, height: 1440 },
  ]) {
    await page.setViewportSize(size);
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
    await expect
      .poll(() =>
        page.locator('.game-layout').evaluate((element) => {
          const board = element.querySelector('.mahjong-table')!.getBoundingClientRect();
          const hand = element.querySelector('.hand-panel')!.getBoundingClientRect();
          const gap = hand.top - board.bottom;
          return (
            gap >= -1 &&
            gap <= 12 &&
            Math.abs((hand.left + hand.right - board.left - board.right) / 2) < 4
          );
        }),
      )
      .toBe(true);
    if (size.width / size.height >= 1.2 && size.height <= 600) {
      await expect(page.locator('.own-hand')).toBeVisible();
      expect(
        await page
          .locator('.own-hand')
          .evaluate((element) => element.scrollWidth <= element.clientWidth + 1),
      ).toBe(true);
      expect(
        await page
          .locator('.own-hand .hand-slot')
          .evaluateAll(
            (elements) =>
              Math.max(...elements.map((e) => e.getBoundingClientRect().top)) -
              Math.min(...elements.map((e) => e.getBoundingClientRect().top)),
          ),
      ).toBeLessThan(2);
    }
    const center = (await page.locator('.table-center').boundingBox())!;
    const leftRiver = (await page.locator('.player-left .river').boundingBox())!;
    const rightRiver = (await page.locator('.player-right .river').boundingBox())!;
    expect(center.x - leftRiver.x - leftRiver.width).toBeCloseTo(4, 0);
    expect(rightRiver.x - center.x - center.width).toBeCloseTo(4, 0);
    const topRiver = (await page.locator('.player-top .river').boundingBox())!;
    const bottomRiver = (await page.locator('.player-bottom .river').boundingBox())!;
    expect(center.y - topRiver.y - topRiver.height).toBeCloseTo(4, 0);
    expect(bottomRiver.y - center.y - center.height).toBeCloseTo(4, 0);
    const table = (await page.locator('.mahjong-table').boundingBox())!;
    for (const river of [topRiver, bottomRiver, leftRiver, rightRiver]) {
      expect(river.x).toBeGreaterThanOrEqual(table.x);
      expect(river.y).toBeGreaterThanOrEqual(table.y);
      expect(river.x + river.width).toBeLessThanOrEqual(table.x + table.width);
      expect(river.y + river.height).toBeLessThanOrEqual(table.y + table.height);
    }

    for (const [side, river] of [
      ['top', topRiver],
      ['bottom', bottomRiver],
      ['left', leftRiver],
      ['right', rightRiver],
    ] as const) {
      for (const image of await page.locator(`.player-${side} .meld img`).all()) {
        const box = (await image.boundingBox())!;
        const overlapX =
          Math.min(box.x + box.width, river.x + river.width) - Math.max(box.x, river.x);
        const overlapY =
          Math.min(box.y + box.height, river.y + river.height) - Math.max(box.y, river.y);
        expect(
          Math.min(overlapX, overlapY),
          JSON.stringify({ side, size, box, river }),
        ).toBeLessThanOrEqual(0);
        expect(box.y).toBeGreaterThanOrEqual(table.y);
        expect(box.y + box.height).toBeLessThanOrEqual(table.y + table.height);
        expect(box.x).toBeGreaterThanOrEqual(table.x);
        expect(box.x + box.width).toBeLessThanOrEqual(table.x + table.width);
        if (side === 'top') {
          const indicators = (await page.locator('.dora-tray').boundingBox())!;
          const x =
            Math.min(box.x + box.width, indicators.x + indicators.width) -
            Math.max(box.x, indicators.x);
          const y =
            Math.min(box.y + box.height, indicators.y + indicators.height) -
            Math.max(box.y, indicators.y);
          expect(Math.min(x, y)).toBeLessThanOrEqual(0);
        }
      }
    }

    expect(
      Math.abs(leftRiver.y + leftRiver.height / 2 - center.y - center.height / 2),
    ).toBeLessThan(1);
    expect(
      Math.abs(rightRiver.y + rightRiver.height / 2 - center.y - center.height / 2),
    ).toBeLessThan(1);
    await expect(page.getByRole('button', { name: '自动和牌', exact: true })).toHaveText('和');
    expect(
      (await page.getByRole('button', { name: '自动和牌', exact: true }).boundingBox())!.height,
    ).toBe(44);
    expect((await page.getByRole('timer').boundingBox())!.height).toBe(44);
    expect(
      (await page.locator('.own-hand .tile').first().boundingBox())!.width,
    ).toBeLessThanOrEqual(64);
    expect(
      await page.locator('.action-bar').evaluate((bar) => {
        const a = bar.getBoundingClientRect();
        return [...document.querySelectorAll('.river-tile')].every((tile) => {
          const b = tile.getBoundingClientRect();
          return a.right <= b.left || a.left >= b.right || a.bottom <= b.top || a.top >= b.bottom;
        });
      }),
    ).toBe(true);
    const cards = await page
      .locator('.own-hand .hand-tile')
      .evaluateAll((elements) => elements.map((e) => e.getBoundingClientRect()));
    for (let index = 1; index < cards.length; index++)
      expect(
        Math.abs(cards[index].left - cards[index - 1].right - (index === cards.length - 1 ? 8 : 1)),
      ).toBeLessThan(1);
    await expect(page.getByText('查看上一局结算')).toHaveCount(0);
    expect((await page.locator('.playing-toolbar').boundingBox())!.height).toBeLessThanOrEqual(34);
    const before = await page.getByLabel('四人麻将牌桌').boundingBox();
    const handBefore = await page.locator('.hand-panel').boundingBox();
    expect(handBefore!.height).toBeLessThanOrEqual(106);
    await page.locator('.hand-tile:enabled').first().click();
    await expect(page.getByLabel('提牌听牌提示')).toHaveCount(0);
    await expect.poll(() => page.getByLabel('四人麻将牌桌').boundingBox()).toEqual(before);
    await expect.poll(() => page.locator('.hand-panel').boundingBox()).toEqual(handBefore);
    fixture.view.observation.public!.decision_id += '-next';
    fixture.view.timers![0].id = fixture.view.observation.public!.decision_id!;
    fixture.push();
    await expect(page.getByLabel('提牌听牌提示')).not.toBeVisible();
    await expect.poll(() => page.getByLabel('四人麻将牌桌').boundingBox()).toEqual(before);
    await page.screenshot({ path: testInfo.outputPath(`table-${size.width}x${size.height}.png`) });
  }
});

test('手机横屏锁定不可用时保留可操作布局并提示手动旋转', async ({ browser }) => {
  const context = await browser.newContext({
    viewport: { width: 390, height: 844 },
    hasTouch: true,
    isMobile: true,
  });
  const page = await context.newPage();
  try {
    await page.addInitScript(() => {
      Object.defineProperty(screen.orientation, 'lock', {
        value: () => Promise.reject(new Error('unsupported')),
      });
      Object.defineProperty(document.documentElement, 'requestFullscreen', {
        value: () => Promise.reject(new Error('unsupported')),
      });
    });
    await tableFixture(page);
    await page.getByRole('button', { name: '全屏', exact: true }).click();
    await expect(page.getByRole('button', { name: '全屏', exact: true })).toHaveAttribute(
      'title',
      /手动旋转/,
    );
    await expect(page.locator('.hand-tile:enabled').first()).toBeEnabled();
  } finally {
    await context.close();
  }
});

test('支持方向锁的手机进入对局尝试横屏，退出对局释放方向锁', async ({ browser }) => {
  const context = await browser.newContext({
    viewport: { width: 390, height: 844 },
    hasTouch: true,
    isMobile: true,
  });
  const page = await context.newPage();
  try {
    await page.addInitScript(() => {
      const calls: string[] = [];
      Object.defineProperty(window, 'orientationCalls', { value: calls });
      Object.defineProperty(screen.orientation, 'lock', {
        value: async () => {
          calls.push('landscape');
        },
      });
      Object.defineProperty(screen.orientation, 'unlock', {
        value: () => {
          calls.push('unlock');
        },
      });
    });
    const fixture = await tableFixture(page);
    await expect
      .poll(() => page.evaluate(() => Reflect.get(window, 'orientationCalls')))
      .toEqual(['landscape']);
    fixture.room.status = 'waiting';
    fixture.push();
    await expect
      .poll(() => page.evaluate(() => Reflect.get(window, 'orientationCalls')))
      .toEqual(['landscape', 'unlock']);
  } finally {
    await context.close();
  }
});

test('和字以暗亮表示自动状态，只有合法和牌才提醒', async ({ page }) => {
  await page.clock.install();
  const fixture = await tableFixture(page);
  const toggle = page.locator('.auto-win-toggle');
  await expect(toggle).toHaveText('和');
  await expect(toggle).toBeDisabled();
  await expect(page.getByLabel('和牌提示')).toHaveCount(0);
  fixture.view.observation.private!.tenpai = true;
  fixture.push();
  await expect(toggle).toBeEnabled();
  const before = await page.getByLabel('四人麻将牌桌').boundingBox();
  await toggle.click();
  await page.getByLabel('自动和牌', { exact: true }).check();
  await expect(toggle).toHaveAttribute('aria-pressed', 'true');
  await expect(toggle).toHaveClass(/active/);
  await page.getByLabel('自动和牌', { exact: true }).uncheck();
  await expect(toggle).toHaveAttribute('aria-pressed', 'false');
  await page.clock.fastForward(500);
  expect(fixture.commands).toHaveLength(0);
  fixture.view.observation.actions!.push({
    action_id: 'win',
    action_type: 'leping.tsumo',
    parameters: { Kind: 'tsumo' },
  });
  fixture.push();
  await expect(page.getByLabel('和牌提示')).toHaveText('可和牌');
  await expect(page.getByRole('button', { name: '自摸', exact: true })).toHaveText('和');
  expect(await page.getByLabel('四人麻将牌桌').boundingBox()).toEqual(before);
});

test('吃法自动合并后以浮牌提醒，原参数保留且不再有常驻吃碰杠按钮', async ({ page }, testInfo) => {
  const fixture = await tableFixture(page);
  fixture.view.observation.public!.phase = 'response';
  fixture.view.observation.public!.turn = '3';
  fixture.view.observation.public!.decision_id = 'call-window';
  fixture.view.observation.public!.bonus = 6;
  fixture.view.observation.public!.indicator = 21;
  fixture.view.observation.public!.players[3].discards = [{ Tile: 24, Called: false }];
  fixture.view.observation.actions = [
    { action_id: 'pass', action_type: 'leping.pass', parameters: { Kind: 'pass' } },
    { action_id: 'chi-a', action_type: 'leping.chi', parameters: { Kind: 'chi', Tiles: [16, 20] } },
    {
      action_id: 'chi-copy',
      action_type: 'leping.chi',
      parameters: { Kind: 'chi', Tiles: [17, 21] },
    },
    { action_id: 'chi-b', action_type: 'leping.chi', parameters: { Kind: 'chi', Tiles: [20, 28] } },
  ];
  fixture.push();
  const reminder = page.getByRole('region', { name: '吃碰杠浮牌提醒' });
  await expect(reminder).toBeVisible();
  await expect(reminder.locator('button')).toHaveCount(2);
  await expect(reminder.getByLabel('他家弃牌：7万', { exact: true })).toHaveCount(2);
  for (const button of await reminder.locator('button').all()) {
    await expect(button.locator('img')).toHaveCount(3);
    await expect(button.locator('.external-tile')).toHaveCount(1);
    await expect(button.locator('.external-tile img')).toHaveCSS(
      'background-color',
      'rgb(243, 190, 130)',
    );
    await expect(button.locator('.option-tiles')).toHaveCSS('gap', '4px');
    await expect(button.locator('.external-tile img')).toHaveCSS(
      'transform',
      'matrix(0, 1, -1, 0, 0, 0)',
    );
    const bounds = await button
      .locator('.call-tile')
      .evaluateAll((elements) => elements.map((el) => el.getBoundingClientRect()));
    expect(bounds[1].x - bounds[0].right).toBeGreaterThanOrEqual(3);
    expect(bounds[2].x - bounds[1].right).toBeGreaterThanOrEqual(3);
  }

  for (const name of ['吃', '碰', '杠'])
    await expect(page.getByRole('button', { name, exact: true })).toHaveCount(0);
  await page.screenshot({ path: testInfo.outputPath('call-preview.png'), fullPage: true });
  const before = await page.getByLabel('四人麻将牌桌').boundingBox();
  await reminder.getByRole('button', { name: '选择吃牌2' }).click();
  await expect.poll(() => fixture.commands.length).toBe(1);
  expect(fixture.commands[0]).toMatchObject({
    action_id: 'chi-b',
    parameters: { Kind: 'chi', Tiles: [20, 28] },
  });
  expect(await page.getByLabel('四人麻将牌桌').boundingBox()).toEqual(before);
});

test('全屏入口可进出，离开对局释放全屏且无上一局信息入口', async ({ page }) => {
  const fixture = await tableFixture(page);
  await page.evaluate(() => {
    Object.defineProperty(document.documentElement, 'requestFullscreen', {
      configurable: true,
      value: async () => {
        Object.defineProperty(document, 'fullscreenElement', {
          configurable: true,
          value: document.documentElement,
        });
        document.dispatchEvent(new Event('fullscreenchange'));
      },
    });
    Object.defineProperty(document, 'exitFullscreen', {
      configurable: true,
      value: async () => {
        Object.defineProperty(document, 'fullscreenElement', { configurable: true, value: null });
        document.dispatchEvent(new Event('fullscreenchange'));
      },
    });
  });
  await page.getByRole('button', { name: '全屏', exact: true }).click();
  await expect(page.getByRole('button', { name: '退出全屏', exact: true })).toBeVisible();
  await page.getByRole('button', { name: '退出全屏', exact: true }).click();
  await expect(page.getByRole('button', { name: '全屏', exact: true })).toBeVisible();
  await page.getByRole('button', { name: '全屏', exact: true }).click();
  fixture.room.status = 'waiting';
  fixture.push();
  await expect.poll(() => page.evaluate(() => document.fullscreenElement)).toBeNull();
  await expect(page.getByText('查看上一局结算')).toHaveCount(0);
});

test('最新出牌使用醒目角标，跨摸牌及被鸣保留且保持平放', async ({ page }) => {
  const fixture = await tableFixture(page);
  await expect(page.locator('.latest-discard')).toHaveCount(0);
  fixture.view.observation.public!.players[1].discards = [{ Tile: 48, Called: false }];
  fixture.push();
  await expect(page.getByLabel('最新弃牌：4筒')).toBeVisible();
  const latest = page.locator('.latest-discard');
  await expect(latest).toHaveCSS('outline-style', 'none');
  expect(await latest.evaluate((element) => getComputedStyle(element, '::after').content)).toBe(
    '\"\"',
  );
  await expect(latest).toHaveCSS('transform', 'none');
  const flag = await latest.evaluate((el) => {
    const style = getComputedStyle(el, '::after');
    const boardScale = Number(
      getComputedStyle(el.closest('.mahjong-table')!).getPropertyValue('--board-scale'),
    );
    return {
      size: parseFloat(style.width) * boardScale,
      color: style.backgroundColor,
      clip: style.clipPath,
      bottom: style.bottom,
      top: style.top,
    };
  });
  expect(flag.size).toBeGreaterThanOrEqual(4.9);
  expect(flag.color).toBe('rgb(255, 107, 94)');
  expect(parseFloat(flag.bottom)).toBeGreaterThan(0);
  expect(parseFloat(flag.top)).toBeGreaterThan(0);
  expect(flag.clip).toContain('polygon');
  fixture.view.observation.public!.turn = '2';
  fixture.push();
  await expect(latest.locator('img')).toHaveAttribute('alt', '4筒');
  fixture.view.observation.public!.players[1].discards![0].Called = true;
  fixture.push();
  await expect(latest).toHaveCSS('opacity', '1');
  await expect(latest.locator('img')).toHaveCSS('opacity', '0.23');

  fixture.view.observation.public!.players[2].discards = [{ Tile: 80, Called: false }];
  fixture.push();
  await expect(latest).toHaveCount(1);
  await expect(latest.locator('img')).toHaveAttribute('alt', '3索');
  fixture.view.observation.public!.hand_id = 'next-hand';
  fixture.push();
  await expect(latest).toHaveCount(0);
});

test('摸切期间常驻手牌与和按钮位置固定，摸入牌仅在保留槽位替换', async ({ page }) => {
  const fixture = await tableFixture(page);
  const positions = () =>
    page
      .locator('.hand-slot')
      .evaluateAll((elements) =>
        elements
          .slice(0, -1)
          .map((e) => ({ x: e.getBoundingClientRect().x, y: e.getBoundingClientRect().y })),
      );
  const before = await positions();
  const controls = await page.locator('.action-bar').boundingBox();
  const drawn = fixture.view.observation.private!.drawn;
  fixture.view.observation.private!.hand = fixture.view.observation.private!.hand!.filter(
    (tile) => tile !== drawn,
  );
  fixture.view.observation.private!.drawn = -1;
  fixture.view.observation.actions = [];
  fixture.push();
  await expect(page.locator('.drawn-slot.reserved')).toHaveCount(1);
  expect(await positions()).toEqual(before);
  expect(await page.locator('.action-bar').boundingBox()).toEqual(controls);
  fixture.view.observation.private!.hand!.push(128);
  fixture.view.observation.private!.drawn = 128;
  fixture.view.observation.public!.decision_id = 'draw-again';
  fixture.view.observation.actions = [
    {
      action_id: 'discard128',
      action_type: 'leping.discard',
      parameters: { Kind: 'discard', Tiles: [128] },
    },
  ];
  fixture.push();
  await expect(page.locator('.drawn-slot img')).toHaveAttribute('alt', '发');
  expect(await positions()).toEqual(before);
  expect(await page.locator('.action-bar').boundingBox()).toEqual(controls);
  const marker = await page.locator('.drawn-slot').boundingBox();
  expect(
    (await page.getByRole('button', { name: '自动和牌', exact: true }).boundingBox())!.x,
  ).toBeGreaterThanOrEqual(marker!.x + marker!.width);
});

test('非出牌预提牌跨窗口保留，20+5倒计时固定并优先弃提牌', async ({ page }) => {
  await page.clock.install();
  const fixture = await tableFixture(page);
  const pub = fixture.view.observation.public!;
  pub.turn = '1';
  pub.decision_id = 'other-turn';
  fixture.view.observation.actions = [];
  fixture.push();
  const raised = page.getByRole('button', { name: '打出2筒', exact: true });
  await raised.click();
  await raised.click();
  await expect(raised).toHaveAttribute('aria-pressed', 'true');
  expect(fixture.commands).toHaveLength(0);
  const winBox = await page.locator('.auto-win-toggle').boundingBox();
  const timeBox = await page
    .locator('.action-time')
    .evaluate((el) => el.getBoundingClientRect().toJSON());
  pub.turn = '0';
  pub.decision_id = 'own-turn';
  fixture.view.observation.actions = [40, 124].map((tile) => ({
    action_id: `discard${tile}`,
    action_type: 'leping.discard',
    parameters: { Kind: 'discard', Tiles: [tile] },
  }));
  fixture.view.timers = [
    {
      id: 'own-turn',
      kind: 'decision',
      deadline: new Date((await page.evaluate(() => Date.now())) + 25000).toISOString(),
    },
  ];
  fixture.push();
  await expect(raised).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('.action-time')).toContainText('+5秒');
  expect(await page.locator('.auto-win-toggle').boundingBox()).toEqual(winBox);
  expect(
    await page.locator('.action-time').evaluate((el) => el.getBoundingClientRect().toJSON()),
  ).toEqual(timeBox);
  await page.clock.runFor(20250);
  await expect(page.locator('.action-time')).toHaveClass(/urgent/);
  await expect(page.locator('.action-time')).toHaveCSS('color', 'rgb(255, 107, 94)');
  await page.clock.runFor(4500);
  await expect.poll(() => fixture.commands.length).toBe(1);
  expect(fixture.commands[0]).toMatchObject({ action_id: 'discard40', decision_id: 'own-turn' });
  await page.clock.runFor(1000);
  expect(fixture.commands).toHaveLength(1);
});

test('无提牌临近截止打出入张，听牌按钮查看当前待牌且尺寸固定', async ({ page }) => {
  await page.clock.install();
  const fixture = await tableFixture(page);
  fixture.view.observation.private!.tenpai = true;
  fixture.view.observation.private!.waits = btoa(String.fromCharCode(3, 6));
  fixture.push();
  const button = page.getByRole('button', { name: '查看听牌', exact: true });
  const before = await button.boundingBox();
  expect(before!.width).toBeGreaterThanOrEqual(44);
  expect(before!.height).toBeGreaterThanOrEqual(44);
  await button.click();
  await expect(page.getByLabel('当前听牌提示')).toBeVisible();
  await expect(page.getByLabel('当前听牌提示').locator('img')).toHaveCount(2);
  expect(fixture.commands).toHaveLength(0);
  expect(await button.boundingBox()).toEqual(before);
  fixture.view.timers = [
    {
      id: 'l1',
      kind: 'decision',
      deadline: new Date((await page.evaluate(() => Date.now())) + 1200).toISOString(),
    },
  ];
  fixture.push();
  await page.clock.runFor(1000);
  await expect.poll(() => fixture.commands.length).toBe(1);
  expect(fixture.commands[0]).toMatchObject({ action_id: 'discard124' });
});
