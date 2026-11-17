import type { View, Snapshot } from './types';
import type { LepingWireView } from './leping';

type Private = NonNullable<View['observation']['private']>;
export type RiichiWireView = Omit<View, 'observation'> & {
  observation: Omit<View['observation'], 'private'> & {
    version: 'riichi/v1.0.0';
    private?: Omit<Private, 'waits' | 'discard_waits' | 'furiten'> & {
      waits?: string | null;
      discard_waits?: Record<string, string> | null;
      furiten?: Omit<NonNullable<Private['furiten']>, 'tiles'> & { tiles: string | null };
    };
  };
};

// Go encodes slices of uint8 tile types as Base64, unlike physical tile IDs.
export function decodeTileTypes(value: unknown): number[] | null {
  if (value === undefined || value === null) return null;
  if (typeof value !== 'string') throw new Error('待牌集合格式错误');
  const bytes = atob(value);
  if (btoa(bytes) !== value) throw new Error('待牌集合编码错误');
  const types = Array.from(bytes, (byte) => byte.charCodeAt(0));
  if (types.some((type) => type >= 34)) throw new Error('待牌牌种超出范围');
  return types;
}

export function decodeDiscardWaits(value: unknown): Record<string, number[]> | null {
  if (value === undefined || value === null) return null;
  if (typeof value !== 'object' || Array.isArray(value)) throw new Error('弃牌待牌格式错误');
  return Object.fromEntries(
    Object.entries(value).map(([tile, waits]) => {
      if (!/^(0|[1-9]\d*)$/.test(tile) || Number(tile) > 135) throw new Error('弃牌实体超出范围');
      const types = decodeTileTypes(waits);
      if (!types) throw new Error('弃牌待牌缺少集合');
      return [tile, types];
    }),
  );
}

export function projectRiichi(view: RiichiWireView): View {
  const privateView = view.observation.private;
  return {
    ...view,
    observation: {
      ...view.observation,
      private: privateView
        ? {
            ...privateView,
            waits: decodeTileTypes(privateView.waits),
            discard_waits: decodeDiscardWaits(privateView.discard_waits),
            furiten: privateView.furiten
              ? {
                  ...privateView.furiten,
                  tiles: decodeTileTypes(privateView.furiten.tiles),
                }
              : undefined,
          }
        : undefined,
    },
  };
}

export type WireSnapshot = Omit<Snapshot, 'views'> & {
  views?: (RiichiWireView | LepingWireView)[] | null;
};
export type RiichiSnapshot = Omit<Snapshot, 'views'> & { views?: RiichiWireView[] | null };
