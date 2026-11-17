interface DiscardTable {
  hand_id: string;
  phase: string;
  turn: string;
  kan_proposal?: unknown;
  players: {
    seat: string;
    hand_count: number;
    melds?: readonly unknown[] | null;
    discards?: { Tile: number; Called?: boolean }[] | null;
  }[];
}

export interface DiscardMarker {
  seat: string;
  index: number;
  tile: number;
}
export interface DiscardFrame {
  hand: string;
  rivers: { seat: string; tiles: number[] }[];
  latest?: DiscardMarker;
}

function respondingDiscard(table: DiscardTable): DiscardMarker | undefined {
  if (table.phase !== 'response' || table.kan_proposal) return;
  const player = table.players.find((player) => player.seat === table.turn);
  // A discard leaves thirteen structural tiles; a kong supplement leaves fourteen.
  if (
    !player ||
    player.hand_count + 3 * (player.melds?.length ?? 0) !== 13 ||
    !player.discards?.length
  )
    return;
  const index = player.discards.length - 1;
  if (!player.discards[index].Called)
    return { seat: player.seat, index, tile: player.discards[index].Tile };
}

export function trackDiscard(
  previous: DiscardFrame | undefined,
  table: DiscardTable,
): DiscardFrame {
  const rivers = table.players.map((player) => ({
    seat: player.seat,
    tiles: (player.discards ?? []).map((discard) => discard.Tile),
  }));
  const frame: DiscardFrame = { hand: table.hand_id, rivers };
  if (!previous || previous.hand !== table.hand_id || previous.rivers.length !== rivers.length) {
    frame.latest = respondingDiscard(table);
    return frame;
  }
  const appended: DiscardMarker[] = [];
  for (const river of rivers) {
    const old = previous.rivers.find((old) => old.seat === river.seat);
    if (
      !old ||
      old.tiles.length > river.tiles.length ||
      old.tiles.some((tile, index) => river.tiles[index] !== tile)
    ) {
      frame.latest = respondingDiscard(table);
      return frame;
    }
    if (river.tiles.length > old.tiles.length)
      appended.push({
        seat: river.seat,
        index: river.tiles.length - 1,
        tile: river.tiles[river.tiles.length - 1],
      });
  }
  frame.latest =
    appended.length === 1
      ? appended[0]
      : appended.length > 1
        ? respondingDiscard(table)
        : (previous.latest ?? respondingDiscard(table));
  return frame;
}
