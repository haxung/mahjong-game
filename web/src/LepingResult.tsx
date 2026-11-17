import type { PublicTable, Room } from './types';
import { memberName } from './game';
import { lepingPatterns, lepingReasons } from './leping';
import { FinalScores } from './FinalScores';
import { Tile, TileTheme } from './Tile';

export function LepingResult({ table, room }: { table: PublicTable; room: Room }) {
  const data = table.leping!;
  const result = data.result;
  const name = (seat: string) => {
    const member = room.members.find((member) => member.seat === seat);
    return member ? memberName(member) : seat;
  };
  const transfers = result?.transfers ?? [];
  const net = (seat: string) =>
    transfers.reduce(
      (sum, transfer) =>
        sum +
        (transfer.to_account === seat ? transfer.amount : 0) -
        (transfer.from_account === seat ? transfer.amount : 0),
      0,
    );
  const renderHand = (player: PublicTable['players'][number], winning?: number) => (
    <div className="result-hand" aria-label={`${name(player.seat)}的公开牌型`}>
      {(player.hand ?? [])
        .filter((id) => id !== winning)
        .map((id) => (
          <Tile id={id} key={id} />
        ))}
      {(player.melds ?? []).map((meld, index) => (
        <span className="result-meld" key={index}>
          {meld.Meld.Tiles.map((id) => (
            <Tile id={id} key={id} />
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
  );
  return (
    <TileTheme.Provider value={{ redFives: false, bonusType: data.bonus }}>
      <section className="panel result-panel" aria-label="结算">
        <div className="section-heading">
          <div>
            <span className="eyebrow">LEPING RESULT</span>
            <h2>{result ? (lepingReasons[result.reason] ?? result.reason) : '本场结束'}</h2>
          </div>
          <span className="muted">
            第 {table.hand_number} / {data.limit} 局
          </span>
        </div>
        {!!table.final?.length && (
          <FinalScores standings={table.final} members={room.members} leping />
        )}
        <p>逐笔封顶 {data.paymentCap} 分 · 包含双方打宝累计</p>
        {(result?.winners ?? []).map((seat, index) => {
          const score = result?.scores?.[index];
          const player = table.players.find((player) => player.seat === seat);
          return (
            <article className="winner" key={seat}>
              <h3>
                {name(seat)}{' '}
                <span className="gold">
                  {score ? (score.natural ? '无宝解释' : '使用宝牌替代') : '四宝讨赏'}
                </span>
              </h3>
              <h4>
                {['reward', 'exhaustive_reward'].includes(result?.reason ?? '')
                  ? '讨赏手牌'
                  : '和牌牌型'}
              </h4>
              {player && renderHand(player, result?.tile)}
              <div className="winner-gain">
                本局得分{' '}
                <strong>
                  {net(seat) >= 0 ? '+' : ''}
                  {net(seat)}
                </strong>{' '}
                分
              </div>
              {score && (
                <p>
                  {(score.patterns ?? [])
                    .map(
                      (pattern) =>
                        `${lepingPatterns[pattern.name] ?? pattern.name} ${pattern.base}分${pattern.dealer ? '（庄闲倍率适用）' : ''}`,
                    )
                    .join(' · ')}
                </p>
              )}
            </article>
          );
        })}
        <div className="balances">
          {table.players.map((player) => (
            <div key={player.seat}>
              <span>{name(player.seat)}</span>
              <strong className={net(player.seat) >= 0 ? 'positive' : 'negative'}>
                {net(player.seat) >= 0 ? '+' : ''}
                {net(player.seat)} 分
              </strong>
              <small>
                当前 {player.points} 分 · 打宝 {player.bonus_discards ?? 0} 次
              </small>
            </div>
          ))}
        </div>
        <details open>
          <summary>实际支付明细</summary>
          {transfers.map((transfer, index) => (
            <p key={index}>
              {name(transfer.from_account)} → {name(transfer.to_account)}：{transfer.amount} 分
            </p>
          ))}
        </details>
        {table.players
          .filter((player) => player.hand?.length && !result?.winners?.includes(player.seat))
          .map((player) => (
            <article key={player.seat}>
              <h4>{name(player.seat)} · 公开手牌</h4>
              {renderHand(player)}
            </article>
          ))}
      </section>
    </TileTheme.Provider>
  );
}
