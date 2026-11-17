import type { PublicTable, Room, Settlement } from './types';
import { reasonNames, memberName } from './game';
import { scoreYakuNames, fuNames } from './labels';
import { doraTypes } from './visibility';
import { Tile, TileTheme } from './Tile';
import { FinalScores } from './FinalScores';
import { LepingResult } from './LepingResult';
import { DoraWall } from './DoraWall';

export function Result({ table, room }: { table: PublicTable; room: Room }) {
  if (table.leping) return <LepingResult table={table} room={room} />;
  const result = table.result;
  const name = (seat: string) => {
    const member = room.members.find((m) => m.seat === seat);
    return member ? memberName(member) : seat.includes('riichi_pool') ? '供托' : seat;
  };
  const balances = (settlement: Settlement) => (
    <>
      <div className="balances">
        {(settlement.balances ?? []).map((balance) => (
          <div key={balance.account}>
            <span>{name(balance.account)}</span>
            <strong className={balance.change >= 0 ? 'positive' : 'negative'}>
              {balance.change >= 0 ? '+' : ''}
              {balance.change}
            </strong>
            <small>
              {balance.before} → {balance.after}
            </small>
          </div>
        ))}
      </div>
      <details>
        <summary>支付明细</summary>
        {(settlement.lines ?? []).map((line, index) => (
          <p key={index}>
            {name(line.from)} → {name(line.to)}：{line.amount} 点{' '}
            <small>
              基础 {line.base} 点 / 本场 {line.honba} 点 / 供托 {line.deposits} 点
            </small>
          </p>
        ))}
      </details>
    </>
  );
  return (
    <TileTheme.Provider value={{ redFives: true, doraTypes: doraTypes(table.indicators ?? []) }}>
      <section className="panel result-panel" aria-label="结算">
        <div className="section-heading">
          <div>
            <span className="eyebrow">ROUND RESULT</span>
            <h2>{result ? (reasonNames[result.reason] ?? result.reason) : '半庄结束'}</h2>
          </div>
          <span className="muted">
            {table.hand_number < 4 ? '东' : '南'}
            {(table.hand_number % 4) + 1}局 · {table.honba} 本场
          </span>
        </div>
        {!!table.final?.length && <FinalScores standings={table.final} members={room.members} />}
        <DoraWall table={table} />
        {(result?.scores ?? []).map((score, index) => {
          const seat = result?.winners?.[index] ?? '';
          const player = table.players.find((p) => p.seat === seat);
          const gain = result?.settlement?.balances?.find(
            (balance) => balance.account === seat,
          )?.change;
          const winning = result?.winning_tile;
          const names = scoreYakuNames(score);
          return (
            <article className="winner" key={seat}>
              <h3>
                {name(seat)}{' '}
                <span className="gold">
                  {result?.reason === 'nagashi'
                    ? '满贯'
                    : score.Yakuman
                      ? `${score.Yakuman}倍役满`
                      : `${score.Han}番 ${score.Fu}符`}
                </span>
              </h3>
              {gain !== undefined && (
                <div className="winner-gain">
                  本局得分{' '}
                  <strong>
                    {gain >= 0 ? '+' : ''}
                    {gain.toLocaleString()}
                  </strong>{' '}
                  点
                </div>
              )}
              <div className="result-hand" aria-label={`${name(seat)}的和牌牌型`}>
                {(player?.hand ?? [])
                  .filter((id) => id !== winning)
                  .map((id) => (
                    <Tile id={id} key={id} />
                  ))}
                {(player?.melds ?? []).map((meld, index) => (
                  <span className="result-meld" key={index} title={meld.Meld.Kind}>
                    {meld.Meld.Tiles.map((id, i) => (
                      <Tile
                        id={id}
                        key={id}
                        back={
                          meld.Meld.Kind === 'closed_kan' &&
                          (i === 0 || i === meld.Meld.Tiles.length - 1)
                        }
                      />
                    ))}
                  </span>
                ))}
                {winning !== undefined && (
                  <span className="winning-tile">
                    <Tile id={winning} />
                    <small>和牌</small>
                  </span>
                )}
              </div>
              <p>
                {(score.Yaku ?? [])
                  .map(
                    (yaku, index) =>
                      `${names[index]} ${yaku.Yakuman ? `${yaku.Yakuman}倍役满` : `${yaku.Han}番`}`,
                  )
                  .join(' · ') || '流局满贯'}
              </p>
              {score.breakdown?.version === 'riichi/score-breakdown/v1.0.0' && (
                <div className="score-breakdown">
                  <h4>番符与宝牌</h4>
                  <p>
                    表宝牌 {score.breakdown.bonus.dora} · 杠宝牌 {score.breakdown.bonus.kan_dora} ·
                    里宝牌 {score.breakdown.bonus.ura} · 杠里宝牌 {score.breakdown.bonus.kan_ura} ·
                    赤宝牌 {score.breakdown.bonus.aka}
                  </p>
                  <p>
                    {(score.breakdown.fu.items ?? [])
                      .map((item) => `${fuNames[item.kind] ?? item.kind} ${item.fu}`)
                      .join(' + ')}
                    ；进位 {score.breakdown.fu.rounding}，共 {score.breakdown.fu.total} 符
                  </p>
                  <p>基本点 {score.breakdown.points.base}</p>
                </div>
              )}
            </article>
          );
        })}
        {!!result?.tenpai?.length && <p>听牌：{result.tenpai.map(name).join('、')}</p>}
        {result?.settlement && balances(result.settlement)}
        {table.final_settlement && (
          <>
            <h3>终局供托分配</h3>
            {balances(table.final_settlement)}
          </>
        )}
      </section>
    </TileTheme.Provider>
  );
}
