import type { PublicTable } from './types';

export function doraTypes(indicators: readonly number[]): number[] {
  return indicators.map((id) => {
    const type = Math.floor(id / 4);
    if (type < 27) return Math.floor(type / 9) * 9 + ((type + 1) % 9);
    if (type < 31) return 27 + ((type - 27 + 1) % 4);
    return 31 + ((type - 31 + 1) % 3);
  });
}

// Count known physical tiles once: a called discard also appears in its meld.
export function unseenTileCounts(table: PublicTable, hand: readonly number[]): number[] {
  const visible = new Set<number>(hand);
  for (const tile of table.indicators ?? []) visible.add(tile);
  for (const player of table.players) {
    for (const discard of player.discards ?? []) visible.add(discard.Tile);
    for (const meld of player.melds ?? []) {
      if (!meld.hidden) for (const tile of meld.Meld.Tiles) visible.add(tile);
    }
  }
  const counts = Array<number>(34).fill(4);
  for (const tile of visible) {
    if (Number.isInteger(tile) && tile >= 0 && tile < 136) counts[Math.floor(tile / 4)]--;
  }
  return counts;
}
