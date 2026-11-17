import { chooseOption } from './select.helper';
import { expect, test, type Page } from '@playwright/test';
import { tileInfo } from '../src/game';
import type { LepingWireView } from '../src/leping';
import type { Room } from '../src/types';

type FullSnapshot = { rooms: Room[]; views?: LepingWireView[] };
async function query<T>(page: Page, path: string): Promise<T> {
  return page.evaluate(async (path) => {
    const login = JSON.parse(sessionStorage.getItem('mahjong-login')!);
    const response = await fetch(path, { headers: { Authorization: `Bearer ${login.token}` } });
    const value = await response.json();
    if (!response.ok) throw new Error(`HTTP ${response.status}: ${value.code}`);
    return value;
  }, path);
}
function discardLabel(view: LepingWireView): string | undefined {
  const own = view.observation.private!;
  const bonus = view.observation.public.bonus;
  const counts = Array(34).fill(0) as number[];
  for (const id of own.hand ?? []) counts[Math.floor(id / 4)]++;
  let chosen: number | undefined,
    value = Infinity;
  for (const action of view.observation.actions ?? []) {
    if (action.action_type !== 'leping.discard') continue;
    const id = action.parameters?.Tiles?.[0];
    if (id === undefined) continue;
    const type = Math.floor(id / 4);
    let score = type === bonus ? 1000 : (counts[type] - 1) * 8;
    if (type < 27)
      for (const offset of [-2, -1, 1, 2]) {
        const other = type + offset;
        if (other >= 0 && other < 27 && Math.floor(other / 9) === Math.floor(type / 9))
          score += counts[other] * (Math.abs(offset) === 1 ? 3 : 1);
      }
    if (score < value) {
      value = score;
      chosen = id;
    }
  }
  return chosen === undefined ? undefined : `打出${tileInfo(chosen, false).label}`;
}

test.describe('完整乐平场次', () => {
  test.skip(process.env.LEPING_FULL_E2E !== '1', '完整 16／24 局为显式长测');
  test.describe.configure({ mode: 'parallel' });
  for (const hands of [16, 24])
    test(`${hands}局：一名浏览器玩家、三名机器人、自动和牌与终局回房`, async ({
      page,
    }, testInfo) => {
      test.setTimeout(90 * 60 * 1000);
      const errors: string[] = [];
      const accepted = new Set<string>();
      let autoWins = 0,
        acceptedDiscards = 0;
      page.on('pageerror', (error) => errors.push(error.message));
      page.on('response', (response) => {
        if (!response.url().endsWith('/v1/commands')) return;
        const request = response.request().postDataJSON();
        if (request?.type !== 'game.action') return;
        void response
          .json()
          .then((value) => {
            if (value.code !== 'OK') {
              errors.push(`game.action: ${value.code}`);
              return;
            }
            if (accepted.has(request.request_id)) return;
            accepted.add(request.request_id);
            if (['ron', 'tsumo'].includes(request.parameters?.Kind)) autoWins++;
            if (request.parameters?.Kind === 'discard') acceptedDiscards++;
          })
          .catch(() => {});
      });
      await page.goto('/');
      await page.getByLabel('你的昵称').fill(`leping-full-${hands}-${Date.now()}`);
      await page.getByRole('button', { name: '进入大厅' }).click();
      await expect(page.getByText('已同步', { exact: true })).toBeVisible();
      await chooseOption(page.getByLabel('玩法', { exact: true }), 'leping');
      await chooseOption(page.getByLabel('乐平场长'), String(hands));
      await page.getByRole('button', { name: '创建练习房', exact: true }).click();
      await expect(page.locator('.seat-card.occupied')).toHaveCount(4);
      const code = await page.getByTestId('room-code').innerText();
      await page.getByRole('button', { name: '准备', exact: true }).click();
      await page.getByRole('button', { name: '开始本场', exact: true }).click();
      await expect(page.getByLabel('四人麻将牌桌')).toBeVisible();
      const initial = await query<FullSnapshot>(page, '/v1/snapshot');
      const session = initial.rooms[0].session_id!;
      expect(
        initial.rooms[0].members.filter((member) => member.bot).map((member) => member.bot),
      ).toEqual(Array(3).fill('leping-shape/v1.0.0'));
      const completed: string[] = [],
        reasons: string[] = [];
      let balances = new Map(
        initial.views![0].observation.public.players.map((player) => [player.seat, player.points]),
      );
      let currentHand = 0,
        lastQuery = 0;
      const started = Date.now();
      while (completed.length < hands) {
        expect(errors).toEqual([]);
        const dialog = page.getByRole('dialog', { name: '本局结算' });
        if (await dialog.count()) {
          const snapshot = await query<FullSnapshot>(page, '/v1/snapshot');
          const view = snapshot.views![0],
            table = view.observation.public;
          expect(view.session_id).toBe(session);
          expect(table.hand_number).toBe(completed.length + 1);
          expect(table.limit).toBe(hands);
          expect(table.result?.hand_id).toBe(table.hand_id);
          const net = new Map(table.players.map((player) => [player.seat, 0]));
          for (const transfer of table.result!.transfers ?? []) {
            net.set(transfer.from_account, net.get(transfer.from_account)! - transfer.amount);
            net.set(transfer.to_account, net.get(transfer.to_account)! + transfer.amount);
          }
          expect(table.players.reduce((sum, player) => sum + player.points, 0)).toBe(0);
          for (const player of table.players)
            expect(player.points - balances.get(player.seat)!).toBe(net.get(player.seat));
          balances = new Map(table.players.map((player) => [player.seat, player.points]));
          completed.push(table.hand_id);
          reasons.push(table.result!.reason);
          console.log(
            `乐平 ${hands} 局：已结算 ${completed.length}/${hands}，${Math.round((Date.now() - started) / 1000)} 秒`,
          );
          if (completed.length === hands) {
            expect(view.status).toBe('ended');
            expect(table.final).toHaveLength(4);
            await expect(dialog.getByText('本场排名', { exact: true })).toBeVisible();
            await page.screenshot({
              path: testInfo.outputPath(`leping-${hands}-final.png`),
              fullPage: true,
            });
          }
          await dialog
            .getByRole('button', {
              name: completed.length === hands ? '完成本场' : '继续',
              exact: true,
            })
            .click();
          await expect(dialog).toHaveCount(0);
          continue;
        }
        const heading = await page.locator('.table-center h2').innerText();
        const number = Number(heading.match(/第\s*(\d+)/)?.[1]);
        if (number && number !== currentHand) {
          currentHand = number;
          console.log(`乐平 ${hands} 局：进入第 ${number} 局`);
        }
        const toggle = page.locator('.auto-win-toggle');
        if ((await toggle.isEnabled()) && (await toggle.getAttribute('aria-pressed')) !== 'true') {
          await toggle.click({ timeout: 1200 }).catch(() => {});
          const automatic = page.getByRole('checkbox', { name: '自动和牌', exact: true });
          if (await automatic.isVisible()) {
            await automatic.check({ timeout: 1200 }).catch(() => {});
          }
        }
        const auto = (await toggle.getAttribute('aria-pressed')) === 'true';
        if (
          !auto &&
          Date.now() - lastQuery > 200 &&
          (await page.locator('.hand-tile:enabled').count())
        ) {
          lastQuery = Date.now();
          const snapshot = await query<FullSnapshot>(page, '/v1/snapshot');
          const view = snapshot.views?.[0];
          if (
            view?.status === 'running' &&
            !view.observation.private?.tenpai &&
            !view.observation.public.result
          ) {
            const label = discardLabel(view);
            if (label)
              await page
                .getByRole('button', { name: label, exact: true })
                .and(page.locator('.hand-tile:enabled'))
                .first()
                .dblclick({ timeout: 1200 })
                .catch(() => {});
          }
        } else if (!auto) {
          const reward = page.getByRole('button', { name: '四宝讨赏', exact: true });
          const pass = page.locator('.pass-action:enabled');
          if ((await reward.isVisible()) && (await reward.isEnabled()))
            await reward.click({ timeout: 1200 }).catch(() => {});
          else if (await pass.count()) await pass.click({ timeout: 1200 }).catch(() => {});
        }
        await page.waitForTimeout(100);
      }
      await expect(page.getByRole('button', { name: '准备', exact: true })).toBeEnabled();
      await expect(page.getByTestId('room-code')).toHaveText(code);
      expect(new Set(completed).size).toBe(hands);
      expect(acceptedDiscards).toBeGreaterThan(0);
      const records = await query<
        { id: string; status: string; commitments: unknown[]; steps: number }[]
      >(page, '/v1/records');
      const record = records.find((record) => record.id === session)!;
      expect(record.status).toBe('ended');
      expect(record.commitments).toHaveLength(hands);
      expect(record.steps).toBeGreaterThan(hands);
      const audit = await query<{ record_digest: string; revision: number }>(
        page,
        `/v1/audit/${session}`,
      );
      expect(audit.record_digest).toMatch(/^[0-9a-f]{64}$/);
      expect(audit.revision).toBeGreaterThan(hands);
      expect(errors).toEqual([]);
      await testInfo.attach('full-session', {
        body: JSON.stringify(
          {
            hands,
            completed,
            reasons,
            autoWins,
            actions: accepted.size,
            elapsedSeconds: Math.round((Date.now() - started) / 1000),
            audit,
          },
          null,
          2,
        ),
        contentType: 'application/json',
      });
      console.log(
        `乐平 ${hands} 局完成：自动和牌 ${autoWins} 次，动作 ${accepted.size} 次，审计通过`,
      );
      await page.getByRole('button', { name: '离开房间', exact: true }).click();
    });
});
