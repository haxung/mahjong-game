import type { Member, PublicTable } from './types';
import { memberName } from './game';

export type FinalStanding = NonNullable<PublicTable['final']>[number];

export function FinalScores({
  standings,
  members,
  leping = false,
  cancelled = false,
  pool,
}: {
  standings: (Pick<FinalStanding, 'seat' | 'points'> & Partial<FinalStanding>)[];
  members: Member[];
  leping?: boolean;
  cancelled?: boolean;
  pool?: number;
}) {
  if (!standings.length) return null;
  const title = cancelled ? '解散时成绩' : '整场累计成绩';
  return (
    <section className="final-scores" aria-label={title}>
      <h3>{title}</h3>
      <table>
        <thead>
          <tr>
            {!cancelled && <th scope="col">名次</th>}
            <th scope="col">玩家</th>
            <th scope="col">累计{leping ? '分数' : '点数'}</th>
            {!leping && !cancelled && <th scope="col">最终成绩</th>}
          </tr>
        </thead>
        <tbody>
          {[...standings]
            .sort((a, b) => (cancelled ? 0 : (a.rank ?? 0) - (b.rank ?? 0)))
            .map((row) => {
              const member = members.find((member) => member.seat === row.seat);
              return (
                <tr key={row.seat}>
                  {!cancelled && <td>#{row.rank}</td>}
                  <th scope="row">{member ? memberName(member) : row.seat}</th>
                  <td>
                    {row.points.toLocaleString()} {leping ? '分' : '点'}
                  </td>
                  {!leping && !cancelled && (
                    <td className={(row.result_hundredths ?? 0) >= 0 ? 'positive' : 'negative'}>
                      {row.result_hundredths === undefined
                        ? '—'
                        : `${row.result_hundredths > 0 ? '+' : ''}${(row.result_hundredths / 100).toFixed(2)}`}
                    </td>
                  )}
                </tr>
              );
            })}
        </tbody>
      </table>
      {cancelled && (
        <p>
          仅汇总解散前已发生的收支，未完成小局不追加结算。
          {!leping && pool !== undefined
            ? `供托 ${pool.toLocaleString()} 点保留，未重新分配。`
            : ''}
        </p>
      )}
      {!leping && !cancelled && (
        <p>最终成绩包含返还点、顺位马点及头名奖励，以服务端整场结算为准。</p>
      )}
    </section>
  );
}
