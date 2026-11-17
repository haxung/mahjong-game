import { chooseOption } from './select.helper';
import { expect, test, type Page } from '@playwright/test';
import { lepingRoom } from './leping.fixture';

async function expectPageFits(page: Page) {
  await expect
    .poll(() => page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
    .toBe(true);
  for (const selector of ['.brand', '.header-right', 'main']) {
    const box = await page.locator(selector).boundingBox();
    expect(box).not.toBeNull();
    expect(box!.x).toBeGreaterThanOrEqual(0);
    expect(box!.x + box!.width).toBeLessThanOrEqual(page.viewportSize()!.width + 1);
  }
}

test('登录、大厅与等待房间在桌面和手机排版完整', async ({ page }, testInfo) => {
  const room = lepingRoom();
  room.status = 'waiting';
  let inRoom = false;
  let sequence = 0;
  let push = () => {};
  await page.route('**/v1/dev/login', (route) =>
    route.fulfill({ json: { token: 'fixture', user: 'you', expires_at: '2099-01-01T00:00:00Z' } }),
  );
  await page.routeWebSocket('**/v1/ws', (socket) => {
    push = () =>
      socket.send(
        JSON.stringify({
          type: 'snapshot',
          sequence: ++sequence,
          data: { rooms: inRoom ? [room] : [], views: [] },
        }),
      );
    socket.onMessage(push);
  });
  await page.route('**/v1/commands', async (route) => {
    inRoom = true;
    await route.fulfill({ json: { code: 'OK' } });
    push();
  });
  await page.goto('/');
  const sizes = [
    { width: 1366, height: 900 },
    { width: 844, height: 390 },
    { width: 390, height: 844 },
    { width: 320, height: 568 },
  ];
  for (const size of sizes) {
    await page.setViewportSize(size);
    await expectPageFits(page);
    await page.screenshot({ path: testInfo.outputPath(`login-${size.width}.png`), fullPage: true });
  }
  await page.getByLabel('你的昵称').fill('you');
  await page.getByRole('button', { name: '进入大厅' }).click();
  await expect(page.getByText('已同步', { exact: true })).toBeVisible();
  const engine = page.getByRole('combobox', { name: '玩法', exact: true });
  await engine.click();
  await expect(page.getByRole('option', { name: '四人日麻 · 东南半庄' })).toHaveAttribute(
    'aria-selected',
    'true',
  );
  await engine.press('Escape');
  await expect(page.getByRole('listbox')).toHaveCount(0);
  await expect(engine).toBeFocused();
  await engine.press('ArrowDown');
  await engine.press('End');
  await engine.press('Enter');
  await expect(engine).toHaveText('乐平麻将');
  await chooseOption(page.getByLabel('乐平场长'), '24');
  await expect(page.getByLabel('乐平场长')).toHaveText('24 局');
  await chooseOption(page.getByLabel('机器人数量', { exact: true }), '1');
  for (const size of sizes) {
    await page.setViewportSize(size);
    await expectPageFits(page);
    const cards = await page.locator('.lobby-grid > .panel').all();
    expect(cards).toHaveLength(4);
    for (const card of cards) {
      const box = await card.boundingBox();
      expect(box!.width).toBeGreaterThan(250);
      for (const control of await card.locator('input, button').all()) {
        const rect = await control.boundingBox();
        expect(rect!.x).toBeGreaterThanOrEqual(box!.x);
        expect(rect!.x + rect!.width).toBeLessThanOrEqual(box!.x + box!.width + 1);
      }
    }
    await engine.click();
    const menu = await page.getByRole('listbox').boundingBox();
    expect(menu!.x).toBeGreaterThanOrEqual(0);
    expect(menu!.y).toBeGreaterThanOrEqual(0);
    expect(menu!.x + menu!.width).toBeLessThanOrEqual(size.width);
    expect(menu!.y + menu!.height).toBeLessThanOrEqual(size.height);
    await page.screenshot({ path: testInfo.outputPath(`lobby-${size.width}.png`), fullPage: true });
    await page.getByRole('heading', { name: '今天，和谁同桌？' }).click();
    await expect(page.getByRole('listbox')).toHaveCount(0);
  }
  await page.getByRole('button', { name: '创建房间', exact: true }).click();
  await expect(page.getByText('等你入座', { exact: true })).toBeVisible();
  const bots = page.getByRole('combobox', { name: '房间机器人数量' });
  await bots.click();
  await expect(page.getByRole('option', { name: '3 名', exact: true })).toHaveAttribute(
    'aria-disabled',
    'true',
  );
  await bots.press('End');
  await bots.press('Enter');
  await expect(bots).toHaveText('0 名');
  await bots.click();
  await bots.press('Tab');
  await expect(page.getByRole('listbox')).toHaveCount(0);
  for (const size of sizes) {
    await page.setViewportSize(size);
    await expectPageFits(page);
    await expect(page.locator('.seat-card')).toHaveCount(4);
    await page.screenshot({ path: testInfo.outputPath(`room-${size.width}.png`), fullPage: true });
  }
});
