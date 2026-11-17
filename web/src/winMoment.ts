import { useEffect, useState } from 'react';
import type { PublicTable } from './types';

export const WIN_MOMENT_MS = 1500;

export function winParticipants(table: PublicTable | undefined) {
  const result = table?.result;
  if (!table || !result?.winners?.length || !['ron', 'rob'].includes(result.reason))
    return undefined;
  const tile = result.winning_tile;
  const payers = new Set(
    (result.settlement?.lines ?? [])
      .filter(
        (line) =>
          line.amount > 0 &&
          table.players.some((player) => player.seat === line.from) &&
          result.winners!.includes(line.to),
      )
      .map((line) => line.from),
  );
  const candidate =
    table.leping?.result?.source ??
    (tile === undefined
      ? undefined
      : table.players.find(
          (player) => player.discards?.at(-1)?.Tile === tile && !player.discards.at(-1)?.Called,
        )?.seat) ??
    (payers.size === 1 ? [...payers][0] : undefined);
  const source =
    candidate &&
    table.players.some((player) => player.seat === candidate) &&
    !result.winners.includes(candidate)
      ? candidate
      : undefined;
  return { winners: result.winners, source, tile, robbed: result.reason === 'rob' };
}

// 部分引擎的公开手牌不包含外来的荣和张。
export function completeWinningHand(table: PublicTable, seat: string | undefined, hand: number[]) {
  const tile = table.result?.winning_tile;
  return tile !== undefined && table.result?.winners?.includes(seat ?? '') && !hand.includes(tile)
    ? [...hand, tile]
    : hand;
}

export function useWinMoment(table: PublicTable | undefined, scope: string) {
  const key = winParticipants(table) ? scope : undefined;
  const [finished, setFinished] = useState<string>();
  const active = key !== undefined && finished !== key;
  useEffect(() => {
    if (key === undefined) {
      setFinished(undefined);
      return;
    }
    if (!active) return;
    const timer = setTimeout(() => setFinished(key), WIN_MOMENT_MS);
    return () => clearTimeout(timer);
  }, [key, active]);
  return { active, finish: () => setFinished(key) };
}
