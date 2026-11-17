import type { PublicTable } from './types';
import { Tile, TileTheme } from './Tile';

function Indicator({ id, delay = 0 }: { id?: number; delay?: number }) {
  return (
    <span className={`indicator-slot ${id !== undefined ? 'flipped' : ''}`}>
      <span className="indicator-card" style={{ animationDelay: `${delay}ms` }}>
        <span className="indicator-face indicator-back" aria-hidden={id !== undefined}>
          <Tile back />
        </span>
        <span className="indicator-face indicator-front">
          {id !== undefined && <Tile id={id} />}
        </span>
      </span>
    </span>
  );
}

export function DoraWall({
  table,
  animateUra = false,
  stacked = false,
}: {
  table: Pick<
    PublicTable,
    'hand_id' | 'indicators' | 'indicator_positions' | 'ura_indicators' | 'result'
  >;
  animateUra?: boolean;
  stacked?: boolean;
}) {
  const indicators = (table.indicators ?? []).slice(0, 5);
  const ura =
    !stacked && table.result ? (table.ura_indicators ?? []).slice(0, indicators.length) : [];
  const positions = table.indicator_positions ?? [];
  const face = (tiles: number[], slot: number) => {
    const index = positions.indexOf(slot);
    return index < 0 ? undefined : tiles[index];
  };
  return (
    <TileTheme.Provider value={{ redFives: true }}>
      <section
        className={`dora-wall ${animateUra ? 'reveal-ura' : ''} ${stacked ? 'stacked' : ''}`}
        aria-label="宝牌指示牌区"
      >
        <div className="dora-wall-heading">
          <strong>宝牌指示牌</strong>
          <small>{indicators.length} / 5</small>
        </div>
        <div className="dora-wall-row">
          <span>表</span>
          <div className="indicators" aria-label="宝牌指示牌">
            {Array.from({ length: 5 }, (_, i) => (
              <Indicator id={face(indicators, i)} key={i} />
            ))}
          </div>
        </div>
        <div
          className="dora-wall-row ura-row"
          key={animateUra ? (table.result?.hand_id ?? table.hand_id) : 'ura'}
        >
          <span>里</span>
          <div className="indicators" aria-label="里宝牌指示牌">
            {Array.from({ length: 5 }, (_, i) => (
              <Indicator id={face(ura, i)} delay={animateUra ? i * 90 : 0} key={i} />
            ))}
          </div>
        </div>
      </section>
    </TileTheme.Provider>
  );
}
