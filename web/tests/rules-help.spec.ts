import { expect, test, type Page } from '@playwright/test';
import { lepingRoom, lepingView } from './leping.fixture';
import { chooseOption } from './select.helper';

async function expectDialogFits(page: Page) {
  const dialog = page.getByRole('dialog', { name: '玩法与规则介绍' });
  await expect(dialog).toBeVisible();
  const box = await dialog.boundingBox();
  expect(box!.x).toBeGreaterThanOrEqual(0);
  expect(box!.y).toBeGreaterThanOrEqual(0);
  expect(box!.x + box!.width).toBeLessThanOrEqual(page.viewportSize()!.width + 1);
  expect(box!.y + box!.height).toBeLessThanOrEqual(page.viewportSize()!.height + 1);
  await expect
    .poll(() =>
      dialog.locator('.rules-dialog-body').evaluate((body) => body.scrollWidth <= body.clientWidth),
    )
    .toBe(true);
}

test('规则问号入口支持当前玩法、计分表、牌例及窄屏实战', async ({ page }, testInfo) => {
  const room = lepingRoom();
  room.status = 'waiting';
  const view = lepingView();
  let inRoom = false;
  let sequence = 0;
  let push = () => {};
  await page.route('**/v1/dev/login', (route) =>
    route.fulfill({
      json: { token: 'rules-fixture', user: 'you', expires_at: '2099-01-01T00:00:00Z' },
    }),
  );
  await page.routeWebSocket('**/v1/ws', (socket) => {
    push = () =>
      socket.send(
        JSON.stringify({
          type: 'snapshot',
          sequence: ++sequence,
          data: {
            rooms: inRoom ? [room] : [],
            views: inRoom && room.status === 'running' ? [view] : [],
          },
        }),
      );
    socket.onMessage(push);
  });
  await page.goto('/');
  const trigger = page.getByRole('button', { name: '玩法与规则介绍', exact: true });
  const dialog = page.getByRole('dialog', { name: '玩法与规则介绍' });
  await trigger.click();
  await expect(dialog.getByRole('button', { name: '四人日麻' })).toHaveAttribute(
    'aria-pressed',
    'true',
  );
  await expect(dialog.getByText('四组面子 + 一个雀头')).toBeVisible();
  await expect(dialog.getByAltText('1万').first()).toBeVisible();
  await dialog.getByRole('button', { name: '牌型与计分' }).click();
  await expect(dialog.getByRole('rowheader', { name: '国士无双' })).toBeVisible();
  await expect(dialog.getByRole('rowheader', { name: '立直', exact: true })).toBeVisible();
  await expectDialogFits(page);
  await page.screenshot({ path: testInfo.outputPath('riichi-rules.png') });
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(trigger).toBeFocused();
  await page.getByLabel('你的昵称').fill('you');
  await page.getByRole('button', { name: '进入大厅' }).click();
  await expect(page.getByText('已同步', { exact: true })).toBeVisible();
  await chooseOption(page.getByLabel('玩法', { exact: true }), 'leping');
  await chooseOption(page.getByLabel('乐平场长'), '24');
  await page.getByLabel('乐平支付封顶').fill('35');
  await trigger.click();
  await expect(dialog.getByRole('button', { name: '乐平麻将' })).toHaveAttribute(
    'aria-pressed',
    'true',
  );
  await expect(dialog.getByText('本说明按 24 局介绍', { exact: false })).toContainText('35 分');
  await dialog.getByRole('button', { name: '牌型与计分' }).click();
  await expect(dialog.getByRole('rowheader', { name: /^七字全/ })).toBeVisible();
  await expect(dialog.getByText('逐笔取最高分', { exact: false })).toBeVisible();
  await page.setViewportSize({ width: 320, height: 568 });
  await expectDialogFits(page);
  await page.screenshot({ path: testInfo.outputPath('leping-rules-mobile.png') });
  await dialog.getByRole('button', { name: '关闭规则介绍' }).click();
  await expect(dialog).toHaveCount(0);
  inRoom = true;
  push();
  await expect(page.getByText('等你入座', { exact: true })).toBeVisible();
  await trigger.click();
  await expect(dialog.getByText('本说明按 16 局介绍', { exact: false })).toContainText('40 分');
  await dialog.getByRole('button', { name: '关闭规则介绍' }).click();
  await page.setViewportSize({ width: 844, height: 390 });
  room.status = 'running';
  push();
  await expect(page.getByLabel('四人麻将牌桌')).toBeVisible();
  await trigger.click();
  await expect(dialog.getByText('查看规则时，对局计时继续进行。')).toBeVisible();
  await expectDialogFits(page);
  await page.screenshot({ path: testInfo.outputPath('rules-playing.png') });
  await dialog.getByRole('button', { name: '关闭规则介绍' }).click();
  await expect(page.getByLabel('四人麻将牌桌')).toBeVisible();
});
