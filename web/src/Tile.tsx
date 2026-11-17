import { createContext, useContext } from 'react';
import { tileInfo } from './game';

export const TileTheme = createContext<{
  redFives: boolean;
  bonusType?: number;
  doraTypes?: readonly number[];
}>({
  redFives: true,
});

export function Tile({ id, back = false }: { id?: number; back?: boolean }) {
  const theme = useContext(TileTheme);
  const info =
    back || id === undefined ? { file: 'Back', label: '牌背' } : tileInfo(id, theme.redFives);
  const dora = !back && id !== undefined && theme.doraTypes?.includes(Math.floor(id / 4));
  const bonus = !back && id !== undefined && Math.floor(id / 4) === theme.bonusType;
  return (
    <img
      title={dora ? `${info.label} · 表宝牌（含杠宝）` : bonus ? `${info.label} · 宝牌` : undefined}
      className={`tile ${dora ? 'dora-tile' : ''} ${back ? 'tile-back' : ''} ${bonus ? 'bonus-tile' : ''}`}
      src={`/tiles/${info.file}.svg`}
      alt={info.label}
      draggable={false}
    />
  );
}
