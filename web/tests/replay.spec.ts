import { expect, test } from '@playwright/test';
import { replayFixture, replayHandFixture } from './replay.fixture';
declare global {
  interface Window {
    replaySounds: string[];
  }
}

for (const fullscreen of [true, false])
  test(`记录入口、回放、摸切、视角切换和只读播放（全屏${fullscreen ? '允许' : '拒绝'}）`, async ({
    page,
  }, testInfo) => {
    if (!fullscreen)
      await page.addInitScript(() => {
        Element.prototype.requestFullscreen = () => Promise.reject(new Error('denied'));
      });
    const errors: string[] = [];
    await page.addInitScript(() => {
      window.replaySounds = [];
      const play = HTMLMediaElement.prototype.play;
      HTMLMediaElement.prototype.play = function () {
        const result = play.call(this);
        void result.then(
          () => window.replaySounds.push(new URL(this.src).pathname),
          () => {},
        );
        return result;
      };
    });
    page.on('pageerror', (error) => errors.push(error.message));
    page.on('console', (message) => {
      if (message.type() === 'error' && message.text().includes('same key'))
        errors.push(message.text());
    });
    const fixture = replayFixture();
    fixture.frames.forEach((frame) => {
      const privateView = frame.views.find((row) => row.seat === '3')?.observation.private;
      if (privateView?.hand) privateView.hand[privateView.hand.length - 1] = 128;
    });

    fixture.frames.forEach((frame) =>
      frame.views.forEach((view) => {
        if (view.observation.version === 'riichi/v1.0.0')
          view.observation.public!.players[1].riichi = true;
      }),
    );
    let commands = 0;
    page.on('request', (request) => {
      if (request.url().endsWith('/v1/commands')) commands++;
    });
    await page.routeWebSocket('**/v1/ws', (socket) =>
      socket.onMessage(() =>
        socket.send(
          JSON.stringify({ type: 'snapshot', sequence: 1, data: { rooms: [], views: [] } }),
        ),
      ),
    );
    await page.route('**/v1/dev/login', (route) =>
      route.fulfill({
        json: { token: 'fixture', user: 'you', expires_at: '2099-01-01T00:00:00Z' },
      }),
    );
    const record = {
      id: fixture.session_id,
      status: 'ended',
      steps: 2,
      review_available: true,
      binding: fixture.binding,
      verification_policy: 'never',
      result: {
        reason: 'south_four',
        ranking: [
          { seat: '0', rank: 1, points: 33000, result_hundredths: 4300 },
          { seat: '1', rank: 2, points: 25000, result_hundredths: 500 },
          { seat: '2', rank: 3, points: 23000, result_hundredths: -1700 },
          { seat: '3', rank: 4, points: 19000, result_hundredths: -3100 },
        ],
      },
    };
    await page.route('**/v1/records', (route) =>
      route.fulfill({
        json: [
          record,
          { ...record, id: 'running-session', status: 'running', review_available: false },
          { ...record, id: 'cancelled-session', status: 'cancelled', review_available: true },
        ],
      }),
    );
    await page.route('**/v1/review/**', (route) => {
      const url = new URL(route.request().url());
      const own = url.pathname.includes('running-session');
      const sessionID = own
        ? 'running-session'
        : url.pathname.includes('cancelled-session')
          ? 'cancelled-session'
          : fixture.session_id;
      if (url.pathname.endsWith('/hands'))
        return route.fulfill({
          json: {
            ...replayHandFixture(),
            session_id: sessionID,
            review_available: !own,
          },
        });
      const selected = replayHandFixture().hands.find(
        (hand) => hand.hand_id === url.searchParams.get('hand_id'),
      )!;
      expect(selected).toBeTruthy();
      const summaryOnly = url.searchParams.get('limit') === '1';
      expect(url.searchParams.get('mode')).toBe(own || summaryOnly ? 'self' : 'all');
      if (summaryOnly) {
        expect(sessionID).toBe('cancelled-session');
        expect(url.searchParams.get('from')).toBe(String(selected.steps - 1));
      }
      return route.fulfill({
        json: {
          ...fixture,
          session_id: sessionID,
          hand_id: selected.hand_id,
          start_step: selected.start_step,
          mode: own || summaryOnly ? 'self' : 'all',
          frames: fixture.frames.map((frame) => ({
            ...frame,
            session_step: selected.start_step + frame.step,
            revision: selected.start_step + frame.step + 1,
            views: (own || summaryOnly ? frame.views.slice(0, 1) : frame.views).map((view) => ({
              ...view,
              observation: {
                ...view.observation,
                public: {
                  ...view.observation.public!,
                  hand_id: selected.hand_id,
                  riichi_sticks: summaryOnly ? 2 : 0,
                  result: selected.number === 2 ? undefined : view.observation.public!.result,
                  players: view.observation.public!.players.map((player) => ({
                    ...player,
                    points: summaryOnly
                      ? [31000, 23000, 27000, 17000][Number(player.seat)]
                      : player.points,
                    hand_count: selected.number === 2 ? 10 : player.hand_count,
                  })),
                },
                private:
                  selected.number === 2
                    ? {
                        ...view.observation.private!,
                        hand: view.observation.private!.hand!.slice(0, 10),
                        drawn: -1,
                      }
                    : view.observation.private,
              },
            })),
          })),
        },
      });
    });
    await page.goto('/');
    await page.getByLabel('你的昵称').fill('you');
    await page.getByRole('button', { name: '进入大厅' }).click();
    await page.getByRole('button', { name: '对局记录', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: '对局记录与回放' });
    await dialog
      .locator('.record-row')
      .filter({ hasText: 'review-session' })
      .getByRole('button', { name: '查看牌局' })
      .click();
    await expect(dialog.locator('.hand-record-row')).toHaveCount(2);
    await expect(
      dialog.getByRole('region', { name: '整场累计成绩' }).locator('tbody tr'),
    ).toHaveCount(4);
    await expect(dialog.getByRole('region', { name: '整场累计成绩' })).toContainText('33,000 点');

    await expect(dialog.locator('.hand-score-summary').first()).toContainText('3番 40符 · 立直');
    await dialog.getByRole('button', { name: '回放', exact: true }).first().click();
    await expect(dialog.locator('.player-right .opponent-hand img:not(.tile-back)')).toHaveCount(
      13,
    );
    await expect(dialog.locator('.hand-tile:enabled')).toHaveCount(0);
    await expect(dialog.locator('.player-left .opponent-hand .dora-tile')).toHaveCSS(
      'background-color',
      'rgb(243, 190, 130)',
    );
    await expect(dialog.locator('.tile-face')).toHaveCount(0);
    await expect(dialog.getByRole('button', { name: '返回场次列表' })).toHaveCount(0);
    await expect(dialog.getByRole('button', { name: '返回牌局列表' })).toHaveCount(1);
    await dialog.locator('summary[aria-label="整场累计成绩"]').click();
    await expect(dialog.getByRole('region', { name: '整场累计成绩' })).toContainText('+43.00');
    await expect(
      dialog.getByRole('region', { name: '整场累计成绩' }).locator('tbody tr'),
    ).toHaveCount(4);
    await dialog
      .getByRole('region', { name: '整场累计成绩' })
      .screenshot({ path: testInfo.outputPath('session-final-scores.png') });
    await dialog.locator('summary[aria-label="整场累计成绩"]').click();

    await expect.poll(() => page.evaluate(() => !!document.fullscreenElement)).toBe(fullscreen);
    await expect(dialog.getByRole('button', { name: '自动和牌', exact: true })).toHaveCount(0);
    for (const size of [
      { width: 1366, height: 768 },
      { width: 844, height: 390 },
      { width: 390, height: 844 },
    ]) {
      await page.setViewportSize(size);
      await expect
        .poll(async () => Math.round((await dialog.boundingBox())!.height))
        .toBe(size.height);
      const bounds = (await dialog.boundingBox())!;
      expect(bounds.x).toBe(0);
      expect(bounds.y).toBe(0);
      const next = dialog.getByRole('button', { name: '下一步', exact: true });
      await next.hover();
      await expect(next).toHaveCSS('background-color', 'rgba(65, 100, 82, 0.6)');
      expect(Math.round(bounds.width)).toBe(size.width);
      const hand = (await dialog.locator('.hand-panel').boundingBox())!;
      const table = (await dialog.locator('.table-stage').boundingBox())!;
      expect(hand.y + hand.height).toBeLessThanOrEqual(size.height);
      expect(
        await dialog
          .locator('.hand-tile')
          .first()
          .evaluate((el) => {
            const r = el.getBoundingClientRect();
            return el.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2));
          }),
      ).toBe(true);
      expect(table.y + table.height).toBeLessThanOrEqual(hand.y + 1);
      const navigation = (await dialog.locator('.replay-navigation').boundingBox())!;
      const ownHand = (await dialog.locator('.own-hand').boundingBox())!;
      expect(navigation.y + navigation.height).toBeLessThanOrEqual(hand.y + 8.1);
      expect(navigation.height).toBeLessThanOrEqual(28);
      expect(navigation.width).toBeLessThanOrEqual(360);
      const meldTiles = await dialog
        .locator('.player-bottom .meld img')
        .evaluateAll((images) => images.map((image) => image.getBoundingClientRect().toJSON()));
      expect(meldTiles).toHaveLength(3);
      for (const meld of meldTiles) {
        const overlapX =
          Math.min(navigation.x + navigation.width, meld.right) - Math.max(navigation.x, meld.x);
        const overlapY =
          Math.min(navigation.y + navigation.height, meld.bottom) - Math.max(navigation.y, meld.y);
        expect(Math.min(overlapX, overlapY)).toBeLessThanOrEqual(0);
      }

      await expect(dialog.locator('.replay-navigation')).toHaveCSS(
        'background-color',
        'rgba(16, 46, 40, 0.3)',
      );
      expect(
        Math.abs(navigation.x + navigation.width / 2 - ownHand.x - ownHand.width / 2),
      ).toBeLessThan(1);
      const board = (await dialog.locator('.mahjong-table').boundingBox())!;
      const geometry = await dialog.locator('.mahjong-table').evaluate((el) => {
        const board = el as HTMLElement;
        const center = el.querySelector<HTMLElement>('.table-center')!;
        const scale = board.getBoundingClientRect().width / board.offsetWidth;
        return {
          width: board.offsetWidth,
          height: board.offsetHeight,
          centerWidth: parseFloat(getComputedStyle(center).width),
          centerHeight: parseFloat(getComputedStyle(center).height),
          renderedCenterWidth: center.getBoundingClientRect().width,
          renderedCenterHeight: center.getBoundingClientRect().height,
          scale,
        };
      });
      expect(geometry.width).toBeGreaterThanOrEqual(760);
      expect(geometry.width).toBeLessThanOrEqual(1200);
      expect(geometry.height).toBeGreaterThanOrEqual(700);
      expect(geometry.height).toBeLessThanOrEqual(1120);
      expect(geometry.centerWidth / geometry.centerHeight).toBeCloseTo(
        geometry.width / geometry.height,
        2,
      );
      const centerBox = (await dialog.locator('.table-center').boundingBox())!;
      const leftRiver = (await dialog.locator('.player-left .river').boundingBox())!;
      const rightRiver = (await dialog.locator('.player-right .river').boundingBox())!;
      expect(centerBox.x - leftRiver.x - leftRiver.width).toBeCloseTo(4, 0);
      expect(rightRiver.x - centerBox.x - centerBox.width).toBeCloseTo(4, 0);
      const topRiver = (await dialog.locator('.player-top .river').boundingBox())!;
      const bottomRiver = (await dialog.locator('.player-bottom .river').boundingBox())!;
      expect(centerBox.y - topRiver.y - topRiver.height).toBeCloseTo(4, 0);
      expect(bottomRiver.y - centerBox.y - centerBox.height).toBeCloseTo(4, 0);

      const stick = (await dialog.locator('.player-right .riichi-stick').boundingBox())!;
      expect(stick.x).toBeGreaterThanOrEqual(centerBox.x + centerBox.width - 0.1);
      expect(stick.x + stick.width).toBeLessThanOrEqual(rightRiver.x + 0.1);
      expect(stick.width).toBeCloseTo(2, 0);

      const stageBox = (await dialog.locator('.table-stage').boundingBox())!;
      expect(board.width).toBeLessThanOrEqual(stageBox.width + 1);
      expect(board.height).toBeCloseTo(stageBox.height, 0);
      expect(Math.abs(board.y - stageBox.y)).toBeLessThan(1);
      expect(geometry.renderedCenterWidth).toBeCloseTo(geometry.centerWidth * geometry.scale, 1);
      expect(
        Math.abs(geometry.renderedCenterHeight - geometry.centerHeight * geometry.scale),
      ).toBeLessThan(0.6);

      for (const position of ['top', 'left', 'right']) {
        const tiles = await dialog
          .locator(`.player-${position} .opponent-hand img`)
          .evaluateAll((images) => images.map((el) => el.getBoundingClientRect().toJSON()));
        expect(tiles).toHaveLength(13);
        for (const tile of tiles) {
          const overlapWidth =
            Math.min(tile.x + tile.width, navigation.x + navigation.width) -
            Math.max(tile.x, navigation.x);
          const overlapHeight =
            Math.min(tile.y + tile.height, navigation.y + navigation.height) -
            Math.max(tile.y, navigation.y);
          expect(Math.min(overlapWidth, overlapHeight)).toBeLessThanOrEqual(0);
        }
        const axis = position === 'top' ? 'x' : 'y';
        const length = position === 'top' ? 'width' : 'height';
        const start = Math.min(...tiles.map((r) => r[axis]));
        const end = Math.max(...tiles.map((r) => r[axis] + r[length]));
        expect(Math.abs((start + end) / 2 - board[axis] - board[length] / 2)).toBeLessThan(1);
        const ratio = await dialog.locator(`.player-${position}`).evaluate((el) => {
          const hand = el.querySelector('.opponent-hand img')!;
          const river = el.closest('.mahjong-table')!.querySelector('.river')!;
          return (
            parseFloat(getComputedStyle(hand).width) /
            parseFloat(getComputedStyle(river).getPropertyValue('--tile-w'))
          );
        });
        expect(ratio).toBeGreaterThanOrEqual(1);
        expect(ratio).toBeLessThan(1.2);
      }
      await expect(
        dialog.locator('.action-bar, .turn-options, .call-previews, [role="timer"]'),
      ).toHaveCount(0);
      expect(await dialog.locator('.replay-navigation button').allTextContents()).toEqual(
        Array(7).fill(''),
      );
      await page.screenshot({
        path: testInfo.outputPath(`replay-${size.width}x${size.height}.png`),
      });
    }
    const beforeHide = await dialog.locator('.table-stage').boundingBox();
    await dialog.getByRole('button', { name: '隐藏回放操作', exact: true }).click();
    await expect(dialog.getByRole('navigation', { name: '回放控制' })).toBeHidden();
    expect(await dialog.locator('.table-stage').boundingBox()).toEqual(beforeHide);
    await dialog.getByRole('button', { name: '显示回放操作', exact: true }).click();
    await expect(dialog.getByRole('navigation', { name: '回放控制' })).toBeVisible();
    const next = dialog.getByRole('button', { name: '下一步', exact: true });
    await next.hover();
    await page.mouse.down();
    await expect(next).toHaveCSS('background-color', 'rgba(105, 139, 94, 0.667)');
    await page.mouse.move(0, 0);
    await page.mouse.up();
    const play = dialog.getByRole('button', { name: '播放', exact: true });
    await play.click();
    const pause = dialog.getByRole('button', { name: '暂停', exact: true });
    await expect(pause).toHaveAttribute('aria-pressed', 'true');
    await expect(pause).toHaveCSS('background-color', 'rgba(104, 134, 94, 0.667)');
    await pause.click();
    await expect(dialog.getByLabel('回放进度')).toHaveValue('1');
    const counter = dialog.getByLabel('回放进度');
    await expect(counter).toHaveAttribute('aria-valuetext', '1/2');
    await expect(dialog.locator('.replay-navigation input[type="range"]')).toHaveCount(0);
    await counter.fill('999');
    await counter.press('Enter');
    await expect(counter).toHaveValue('1');
    await counter.fill('2');
    await counter.press('Escape');
    await expect(counter).toHaveValue('1');
    await expect(dialog).toBeVisible();
    await counter.fill('2');
    await counter.press('Enter');
    await expect(counter).toHaveValue('2');
    await expect(dialog.locator('.replay-result')).toHaveAttribute('open', '');
    expect(
      await page.evaluate(
        () => window.replaySounds.filter((path) => path.endsWith('/win.mp3')).length,
      ),
    ).toBe(0);
    await dialog.getByRole('button', { name: '开局', exact: true }).click();
    await expect(counter).toHaveValue('1');
    const beforeWinBoard = await dialog.getByLabel('四人麻将牌桌').boundingBox();
    const standingPosition = await dialog
      .locator('.player-right .opponent-hand .concealed-slot')
      .first()
      .boundingBox();
    await dialog.getByRole('button', { name: '下一步', exact: true }).click();
    await expect(dialog.getByLabel('回放动作')).toContainText('本局结算 · 荣和');
    const moment = dialog.getByRole('region', { name: '荣和展示' });
    await expect(moment).toBeVisible();
    await expect(moment).toContainText('right');
    await expect(moment).toContainText('you · 放铳');
    await expect(moment.locator('[data-winning-seat="1"] img')).toHaveAttribute('alt', '4万');
    await expect(moment.locator('.central-seat.ron-winner')).toHaveCount(1);
    await expect(moment.locator('.central-seat.ron-source')).toHaveCount(1);
    expect(await dialog.getByLabel('四人麻将牌桌').boundingBox()).toEqual(beforeWinBoard);
    await expect(dialog.locator('.replay-win-moment, .win-moment')).toHaveCount(0);
    await expect(dialog.locator('.replay-result')).toHaveCount(0);
    await moment.screenshot({ path: testInfo.outputPath('replay-ron-moment.png') });
    await expect(dialog.locator('.replay-tile-flight, .replay-action-cue')).toHaveCount(0);
    await expect(dialog.locator('[data-winning-seat="1"] img')).toHaveAttribute('alt', '4万');
    await expect(dialog.locator('[data-ron-claimed] img')).toHaveCSS('opacity', '1');

    await expect
      .poll(() =>
        page.evaluate(() => window.replaySounds.filter((path) => path.endsWith('/win.mp3')).length),
      )
      .toBe(1);
    expect(await page.evaluate(() => window.replaySounds)).toEqual(
      expect.arrayContaining(['/audio/sfx/win.mp3']),
    );
    await expect(dialog.getByLabel('最新弃牌：4万')).toBeVisible();
    const settlement = dialog.locator('.replay-result');
    await expect(settlement).toHaveAttribute('open', '');
    await expect(dialog.locator('[data-ron-claimed] img')).toHaveCSS('opacity', '0.18');
    await expect(settlement.getByRole('heading', { name: '荣和', exact: true })).toBeVisible();
    await expect(settlement.getByText('3番 40符', { exact: true })).toBeVisible();
    await expect(settlement.getByLabel('结算', { exact: true })).toHaveCSS(
      'color',
      'rgb(37, 69, 54)',
    );
    const resultBounds = (await settlement.boundingBox())!;
    expect(resultBounds.y + resultBounds.height).toBeLessThanOrEqual(
      (await dialog.locator('.replay-navigation').boundingBox())!.y,
    );
    const tableWithResult = await dialog.locator('.table-stage').boundingBox();
    await dialog.getByLabel('本局结算详情').click();
    await expect(settlement).not.toHaveAttribute('open', '');
    expect(await dialog.locator('.table-stage').boundingBox()).toEqual(tableWithResult);

    await expect(dialog.locator('.player-right .review-drawn img')).toHaveCount(1);
    expect(
      await dialog.locator('.player-right .opponent-hand .concealed-slot').first().boundingBox(),
    ).toEqual(standingPosition);
    await dialog.getByRole('button', { name: '上一步', exact: true }).click();
    await expect(dialog.locator('.player-right .opponent-hand img')).toHaveCount(13);
    await expect(dialog.locator('.latest-discard')).toHaveCount(0);
    await expect(dialog.locator('.replay-result')).toHaveCount(0);
    expect(
      await page.evaluate(
        () => window.replaySounds.filter((path) => path.endsWith('/win.mp3')).length,
      ),
    ).toBe(1);
    expect(
      await dialog.locator('.player-right .opponent-hand .concealed-slot').first().boundingBox(),
    ).toEqual(standingPosition);
    await dialog.getByRole('button', { name: '下一步', exact: true }).click();
    await expect(moment).toBeVisible();
    await moment.getByRole('button', { name: '查看结算' }).click({ timeout: 1200 });
    await expect(dialog.locator('.replay-result')).toHaveAttribute('open', '');
    await page.screenshot({ path: testInfo.outputPath('omniscient-review.png'), fullPage: true });
    await dialog.getByLabel('回放设置').click();
    await expect(dialog.locator('.replay-controls select')).toHaveCount(0);
    const speedChoices = dialog.getByRole('radiogroup', { name: '播放速度' });
    const normalSpeed = speedChoices.getByRole('radio', { name: '正常' });
    await normalSpeed.focus();
    await normalSpeed.press('ArrowRight');
    await expect(speedChoices.getByRole('radio', { name: '快速' })).toHaveAttribute(
      'aria-checked',
      'true',
    );
    await speedChoices.getByRole('radio', { name: '快速' }).press('ArrowLeft');
    await expect(normalSpeed).toHaveAttribute('aria-checked', 'true');
    await dialog
      .locator('.replay-settings:not(.replay-final-scores) .replay-controls')
      .screenshot({ path: testInfo.outputPath('replay-settings-dark.png') });
    await dialog
      .getByRole('radiogroup', { name: '回放模式' })
      .getByRole('radio', { name: '玩家视角' })
      .click();
    await expect(dialog.locator('.player-right .opponent-hand img.tile-back')).toHaveCount(0);
    await dialog.getByRole('radiogroup', { name: '观看方位' }).getByRole('radio').nth(1).click();
    await expect(dialog.locator('.hand-top')).toContainText('right的手牌');
    await expect(dialog.getByLabel('最新弃牌：4万')).toBeVisible();
    await dialog
      .getByRole('radiogroup', { name: '播放速度' })
      .getByRole('radio', { name: '快速' })
      .click();
    await dialog.getByLabel('回放设置').click();
    await dialog.getByLabel('回放进度').fill('1');
    await dialog.getByLabel('回放进度').press('Enter');
    await dialog.getByRole('button', { name: '播放', exact: true }).click();
    await expect(dialog.getByLabel('回放进度')).toHaveValue('2');
    await expect
      .poll(() =>
        page.evaluate(() => window.replaySounds.filter((path) => path.endsWith('/win.mp3')).length),
      )
      .toBe(3);
    await expect(dialog.locator('.replay-result')).toHaveAttribute('open', '');
    expect(commands).toBe(0);
    await expect(dialog.getByRole('button', { name: '下一步', exact: true })).toBeDisabled();
    await dialog.getByRole('button', { name: '下一局', exact: true }).click();
    await expect(dialog.locator('.replay-heading h2')).toHaveText('东1局 · 1 本场');
    for (const position of ['top', 'left', 'right']) {
      await expect(dialog.locator(`.player-${position} .opponent-hand img`)).toHaveCount(10);
      const centered = await dialog.locator(`.player-${position} .opponent-hand`).evaluate((el) => {
        const tiles = [...el.querySelectorAll('img')].map((image) => image.getBoundingClientRect());
        const board = el.closest('.mahjong-table')!.getBoundingClientRect();
        const horizontal = el.closest('.player-top') !== null;
        const start = Math.min(...tiles.map((r) => (horizontal ? r.x : r.y)));
        const end = Math.max(...tiles.map((r) => (horizontal ? r.right : r.bottom)));
        return Math.abs(
          (start + end) / 2 - (horizontal ? board.x + board.width / 2 : board.y + board.height / 2),
        );
      });
      expect(centered).toBeLessThan(1);
    }
    await expect(dialog.getByLabel('回放进度')).toHaveValue('1');
    await dialog.getByRole('button', { name: '结尾', exact: true }).click();
    await expect(dialog.getByLabel('回放记录结束')).toHaveText('本局已中止，未结算');
    await expect(dialog.locator('.replay-result')).toHaveCount(0);
    await dialog.getByRole('button', { name: '返回牌局列表' }).click();
    await expect(dialog.locator('.hand-record-row')).toHaveCount(2);
    await dialog.getByRole('button', { name: '返回场次列表' }).click();
    await dialog
      .locator('.record-row')
      .filter({ hasText: 'cancelled-session' })
      .getByRole('button', { name: '查看牌局' })
      .click();
    const cancelledScores = dialog.getByRole('region', { name: '解散时成绩' });
    await expect(cancelledScores.locator('tbody tr')).toHaveCount(4);
    await expect(cancelledScores).toContainText('31,000 点');
    await expect(cancelledScores).toContainText('2,000 点保留');
    await expect(cancelledScores.getByRole('columnheader', { name: '名次' })).toHaveCount(0);
    await expect(cancelledScores.getByRole('columnheader', { name: '最终成绩' })).toHaveCount(0);

    await dialog.getByRole('button', { name: '回放', exact: true }).first().click();
    await expect(dialog.locator('.player-right .opponent-hand img:not(.tile-back)')).toHaveCount(
      13,
    );
    await dialog.getByLabel('回放设置').click();
    await dialog.locator('summary[aria-label="解散时成绩"]').click();
    await expect(dialog.getByRole('region', { name: '解散时成绩' })).toContainText('31,000 点');
    await expect(dialog.locator('.replay-settings[open]')).toHaveCount(1);
    await expect(dialog.getByRole('radiogroup', { name: '回放模式' })).toBeHidden();
    await dialog
      .getByRole('region', { name: '解散时成绩' })
      .screenshot({ path: testInfo.outputPath('cancelled-scores.png') });
    await dialog.locator('summary[aria-label="解散时成绩"]').click();
    await dialog.getByLabel('回放设置').click();
    await expect(
      dialog.getByRole('radiogroup', { name: '回放模式' }).getByRole('radio', { name: '四家明牌' }),
    ).toHaveAttribute('aria-checked', 'true');
    await dialog.getByLabel('回放设置').click();
    await dialog.getByRole('button', { name: '返回牌局列表' }).click();
    await dialog.getByRole('button', { name: '返回场次列表' }).click();
    await dialog
      .locator('.record-row')
      .filter({ hasText: 'running-session' })
      .getByRole('button', { name: '查看牌局' })
      .click();
    await dialog.getByRole('button', { name: '回放', exact: true }).first().click();
    await dialog.getByLabel('回放设置').click();
    await expect(dialog.getByRole('radiogroup', { name: '回放模式' })).toHaveCount(0);
    await expect(
      dialog.getByRole('radiogroup', { name: '观看方位' }).getByRole('radio'),
    ).toHaveCount(1);
    await expect(dialog.locator('.player-right .opponent-hand img.tile-back')).toHaveCount(13);
    await dialog.getByRole('button', { name: '关闭回放' }).click();
    await expect(dialog).toHaveCount(0);
    expect(
      await page.evaluate(() => [
        ...new Set(window.replaySounds.filter((path) => path.endsWith('/win.mp3'))),
      ]),
    ).toEqual(['/audio/sfx/win.mp3']);
    expect(commands).toBe(0);
    expect(errors).toEqual([]);
  });
