import { expect, test } from '@playwright/test';

test.describe('真实已结束场次回放', () => {
  test.skip(process.env.REVIEW_REAL_E2E !== '1', '需要独立的完整场次 SQLite 夹具服务');
  for (const engine of ['riichi', 'leping'])
    test(`${engine} 完整历史翻页、结尾、四家明牌与玩家视角`, async ({ page }, testInfo) => {
      const errors: string[] = [];
      let commands = 0;
      page.on('pageerror', (error) => errors.push(error.message));
      page.on('request', (request) => {
        if (request.url().endsWith('/v1/commands')) commands++;
      });
      await page.goto('/');
      await page.getByLabel('你的昵称').fill('user-0');
      await page.getByRole('button', { name: '进入大厅' }).click();
      await page.getByRole('button', { name: '对局记录', exact: true }).click();
      const dialog = page.getByRole('dialog', { name: '对局记录与回放' });
      const row = dialog
        .locator('.record-row')
        .filter({ hasText: engine === 'riichi' ? '日麻半庄' : '乐平麻将' });
      await row.getByRole('button', { name: '查看牌局', exact: true }).click();
      await expect.poll(() => dialog.locator('.hand-record-row').count()).toBeGreaterThan(1);
      await dialog
        .locator('.hand-record-row')
        .last()
        .getByRole('button', { name: '回放', exact: true })
        .click();
      await expect(dialog.locator('.player .opponent-hand img.tile-back')).toHaveCount(0);
      await expect
        .poll(() => dialog.locator('.player .opponent-hand img').count())
        .toBeGreaterThanOrEqual(39);
      await expect(dialog.locator('.hand-tile:enabled')).toHaveCount(0);
      await dialog.getByLabel('回放设置').click();
      await dialog
        .getByRole('radiogroup', { name: '回放模式' })
        .getByRole('radio', { name: '玩家视角' })
        .click();
      await expect
        .poll(() => dialog.locator('.player .opponent-hand img.tile-back').count())
        .toBeGreaterThanOrEqual(39);
      await dialog
        .getByRole('radiogroup', { name: '回放模式' })
        .getByRole('radio', { name: '四家明牌' })
        .click();
      await dialog.getByLabel('回放设置').click();
      const progress = dialog.getByLabel('回放进度');
      await progress.fill('35');
      await progress.press('Enter');
      await expect(progress).toHaveValue('35', { timeout: 15000 });
      const last = (await progress.getAttribute('max'))!;
      expect(Number(last)).toBeGreaterThan(34);
      expect(Number(last)).toBeLessThan(1000);
      await dialog.getByRole('button', { name: '结尾', exact: true }).click();
      await expect(progress).toHaveValue(last, { timeout: 15000 });
      await expect(dialog.getByLabel('本局结算详情')).toBeVisible();
      await expect(dialog.locator('.replay-result')).toHaveAttribute('open', '');
      await expect(
        dialog.locator('.replay-result').getByLabel('结算', { exact: true }),
      ).toBeVisible();
      const paymentSummary = dialog
        .locator('.replay-result .result-panel details > summary')
        .first();
      await expect(paymentSummary).toBeVisible();
      expect((await paymentSummary.boundingBox())!.width).toBeGreaterThan(100);
      expect((await paymentSummary.boundingBox())!.height).toBeLessThan(48);
      await dialog.getByLabel('本局结算详情').click();
      await expect(dialog.locator('.replay-result')).not.toHaveAttribute('open', '');
      await dialog.getByLabel('本局结算详情').click();
      await expect(dialog.locator('.replay-result')).toHaveAttribute('open', '');
      await page.screenshot({
        path: testInfo.outputPath(`${engine}-review-end.png`),
        fullPage: true,
      });
      await dialog.getByRole('button', { name: '开局', exact: true }).click();
      await expect(progress).toHaveValue('1', { timeout: 15000 });
      await dialog.getByLabel('回放设置').click();
      await dialog.getByRole('radiogroup', { name: '观看方位' }).getByRole('radio').nth(1).click();
      await dialog.getByLabel('回放设置').click();
      await expect(dialog.locator('.hand-top')).toContainText('user-1的手牌');
      await page.setViewportSize({ width: 844, height: 390 });
      await expect.poll(async () => Math.round((await dialog.boundingBox())!.height)).toBe(390);
      const bounds = await dialog.boundingBox();
      expect(bounds!.x).toBeGreaterThanOrEqual(0);
      expect(bounds!.y + bounds!.height).toBeLessThanOrEqual(391);
      await expect(dialog.getByRole('button', { name: '关闭回放' })).toBeVisible();
      await dialog.getByRole('button', { name: '上一局', exact: true }).click();
      await expect(progress).toHaveValue('1', { timeout: 15000 });
      await dialog.getByRole('button', { name: '返回牌局列表' }).click();
      await expect(dialog.locator('.hand-record-row').first()).toBeVisible();
      expect(commands).toBe(0);
      expect(errors).toEqual([]);
    });
});
