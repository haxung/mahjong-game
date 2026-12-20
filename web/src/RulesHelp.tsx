import { useId, useLayoutEffect, useRef, useState } from 'react';
import { Tile, TileTheme } from './Tile';
import { yakuNames } from './labels';
import { lepingPatterns as lepingPatternNames } from './leping';

type Ruleset = 'riichi' | 'leping';

const riichiYaku = [
  ['riichi', '1 / —', '门清听牌，宣言并支付 1000 点。'],
  ['ippatsu', '1 / —', '立直后至本人下一次摸牌后的弃牌结束前和牌，期间无人鸣牌或开杠。'],
  ['menzen_tsumo', '1 / —', '门清状态下自摸和牌。'],
  ['pinfu', '1 / —', '四顺子、非役牌雀头、两面听牌。'],
  ['iipeikou', '1 / —', '有两副完全相同的顺子。'],
  ['tanyao', '1 / 1', '全部为 2～8 的数牌。'],
  ['yakuhai_dragon', '1 / 1', '白、发、中刻子或杠子，各计 1 番。'],
  ['yakuhai_seat', '1 / 1', '自风刻子或杠子。'],
  ['yakuhai_round', '1 / 1', '场风刻子或杠子。'],
  ['rinshan', '1 / 1', '杠后补牌自摸。'],
  ['chankan', '1 / 1', '荣和他家的加杠牌。'],
  ['haitei', '1 / 1', '最后一张正常摸牌自摸。'],
  ['houtei', '1 / 1', '最后一张弃牌荣和。'],
  ['double_riichi', '2 / —', '本人首次弃牌时立直，此前无人鸣牌或开杠。'],
  ['chiitoitsu', '2 / —', '七种不同的对子。'],
  ['sanshoku_doujun', '2 / 1', '万、筒、索各有相同数字的顺子。'],
  ['ittsu', '2 / 1', '同一花色的 123、456、789 三副顺子。'],
  ['chanta', '2 / 1', '每组面子及雀头均含幺九牌或字牌，且至少有一副顺子及一张字牌。'],
  ['toitoi', '2 / 2', '四副刻子或杠子。'],
  ['sanankou', '2 / 2', '三副暗刻或暗杠；荣和补成的刻子不计暗刻。'],
  ['sanshoku_doukou', '2 / 2', '万、筒、索各有相同数字的刻子或杠子。'],
  ['sankantsu', '2 / 2', '三副杠子。'],
  ['honroutou', '2 / 2', '全部由 1、9 数牌及字牌组成。'],
  ['shousangen', '2 / 2', '两种三元牌为刻子或杠子，另一种为雀头。'],
  ['ryanpeikou', '3 / —', '两组一杯口。'],
  ['honitsu', '3 / 2', '一种数牌花色与字牌。'],
  ['junchan', '3 / 2', '每组面子及雀头均含 1 或 9，至少一副顺子，无字牌。'],
  ['chinitsu', '6 / 5', '全部为同一种数牌花色。'],
];
const riichiYakuman = [
  ['kokushi', '六种幺九数牌与七种字牌齐全，其中一种为对子。'],
  ['suuankou', '四副暗刻或暗杠。'],
  ['daisangen', '白、发、中各为刻子或杠子。'],
  ['shousuushii', '三种风牌刻子或杠子加第四种风牌雀头。'],
  ['daisuushii', '四种风牌刻子或杠子。'],
  ['tsuuiisou', '全部为字牌。'],
  ['ryuuiisou', '仅使用 2、3、4、6、8 索及发。'],
  ['chinroutou', '全部为 1 或 9 数牌。'],
  ['chuuren', '门清且同门 1112345678999 加任意一张同门数牌。'],
  ['suukantsu', '四副杠子。'],
  ['tenhou', '庄家起手自摸。'],
  ['chiihou', '闲家未被鸣牌或杠中断的首次摸牌自摸。'],
];
const lepingPatterns = [
  ['plain', '四组面子加一对雀头。', '2', '4'],
  ['half_flush', '一种数牌花色与字牌组成的通常形。', '4', '8'],
  ['full_flush', '一种数牌花色组成的通常形。', '8', '16'],
  ['all_honors', '全部字牌组成的通常形。', '16', '32'],
  ['unconnected', '14 张互不重复，同门数牌间隔至少 3。', '4', '8'],
  ['seven_honors', '十三烂且七种字牌本牌齐全。', '8', '16'],
  ['seven_pairs', '门清七对，四张相同牌可作两对。', '4', '20'],
  ['all_triplets', '四副刻子或杠子加一对雀头。', '10', '20'],
  ['kan_win', '杠后补牌自摸。', '10', '20'],
  ['rob_kan', '明杠或加杠未选择杠开后，和该杠牌。', '10', '20'],
  ['heaven', '庄家起手即和。', '10', '20'],
  ['earth', '和庄家第一张弃牌。', '10', '20'],
];

function Example({ groups, label }: { groups: number[][]; label: string }) {
  return (
    <div className="rules-example">
      <strong>{label}</strong>
      <div className="rules-tiles">
        {groups.map((group, index) => (
          <span key={index}>
            {group.map((tile) => (
              <Tile key={tile} id={tile} />
            ))}
          </span>
        ))}
      </div>
    </div>
  );
}

function Basics({ leping, hands, cap }: { leping: boolean; hands: number; cap: number }) {
  return (
    <>
      <section className="rules-section">
        <h2>基本玩法</h2>
        <p>
          四人麻将，136 张牌，共 34 种牌面。每种四张，包含万、筒、索和七种字牌，无花牌。
          {leping ? '没有赤五。' : '万、筒、索各有一张赤五，替换普通五。'}
        </p>
        <Example
          label="牌面示例"
          groups={[
            [0, 4, 8],
            [36, 40, 44],
            [72, 76, 80],
            [108, 112, 116, 120],
            [124, 128, 132],
          ]}
        />
        <p>
          庄家先出牌，其余玩家依次摸牌、弃牌。通常持有 13 张结构手牌，摸入或取得和牌张后组成 14
          张结构手牌，杠子按三张计算。
        </p>
        <dl className="rules-definitions">
          <div>
            <dt>吃</dt>
            <dd>
              用两张手牌与上家的弃牌组成顺子。
              {leping && '乐平还允许任意三种不同风牌、中发白组成一组。'}
            </dd>
          </div>
          <div>
            <dt>碰</dt>
            <dd>用两张相同的手牌与他家弃牌组成刻子。</dd>
          </div>
          <div>
            <dt>杠</dt>
            <dd>四张相同牌组成杠子，分明杠、暗杠、加杠，成功开杠后补牌。</dd>
          </div>
          <div>
            <dt>听牌</dt>
            <dd>再获得一张适当的牌即可完成和牌牌形。实际能否和牌仍须满足玩法规则。</dd>
          </div>
          <div>
            <dt>自摸／{leping ? '和牌' : '荣和'}</dt>
            <dd>
              自己摸到和牌张为自摸；
              {leping ? '取得他家弃牌和牌称为点炮和牌。' : '取得他家弃牌和牌称为荣和。'}
            </dd>
          </div>
        </dl>
        <p>
          牌桌上先点击手牌提起，再点击同一张牌确认弃牌；吃、碰、杠及和牌等操作以当前显示的合法选项为准。
        </p>
        <p>吃、碰、明杠属于公开副露。门清指没有吃、碰或明杠（含加杠），暗杠保留门清资格。</p>
      </section>
      <section className="rules-section">
        <h2>基本和牌牌形</h2>
        <p>
          通常形由四组面子（顺子、刻子或杠子）与一个雀头（对子）组成。
          {leping ? '另有七对、十三烂等牌形。' : '还支持七对子及国士无双；和牌至少需要一个有效役。'}
        </p>
        <Example
          label="四组面子 + 一个雀头"
          groups={[
            [0, 4, 8],
            [48, 53, 56],
            [96, 100, 104],
            [124, 125, 126],
            [17, 18],
          ]}
        />
        <Example
          label={leping ? '七对' : '七对子'}
          groups={[
            [0, 1],
            [4, 5],
            [8, 9],
            [36, 37],
            [40, 41],
            [72, 73],
            [108, 109],
          ]}
        />
        {leping ? (
          <Example
            label="十三烂 · 七字全示例"
            groups={[
              [0, 12, 24],
              [40, 52],
              [80, 92],
              [108, 112, 116, 120],
              [124, 128, 132],
            ]}
          />
        ) : (
          <Example
            label="国士无双"
            groups={[
              [0, 1, 32],
              [36, 68],
              [72, 104],
              [108, 112, 116, 120],
              [124, 128, 132],
            ]}
          />
        )}
      </section>
      <section className="rules-section">
        <h2>{leping ? '乐平麻将特色规则' : '日麻特色规则'}</h2>
        {leping ? (
          <ul>
            <li>
              宝牌可在手牌中作为万能牌，也可按本牌使用；吃碰杠只能按本牌，他家弃出的宝牌作为和牌张时也只能按本牌。无宝指存在不使用万能替代的合法解释。
            </li>
            <li>宝牌由指示牌循环得出。数牌 9→1，风牌东→南→西→北→东，三元牌中→发→白→中。</li>
            <li>
              动作优先级为杠、和、碰、吃。明杠及加杠先补牌判定杠开，未选择杠开时才允许抢杠；暗杠不能被抢。
            </li>
            <li>
              每次打宝记 10
              分，摸牌后打宝需过圈才能和牌。失碰、漏和限制同牌，轮到本人下一次摸牌阶段（含被跳过）或本人提前取得回合时解除。
            </li>
            <li>
              四张宝牌均在手牌中可选择四宝讨赏，其余三家各付 10
              分（逐笔封顶）；持有四宝直至流局时自动讨赏。
            </li>
            <li>无立直、无日麻振听，允许一炮多响。</li>
          </ul>
        ) : (
          <ul>
            <li>
              宝牌每枚增加 1 番，不能单独提供和牌所需的役。数牌指示牌
              9→1，风牌北→东，三元牌白→发→中→白。
            </li>
            <li>
              门清听牌、至少 1000 点且活牌墙至少四张时可立直。立直成功扣 1000
              点，立直后通常只能摸切、和牌或符合限制的暗杠。
            </li>
            <li>
              振听时禁止荣和，仍可自摸。本人弃过任意当前待牌、同巡见逃或立直后见逃均可能产生振听。
            </li>
            <li>
              荣和优先于碰／杠，碰／杠优先于吃；允许双响、三响。食断、后付允许，禁止食替（鸣牌后立即打出被鸣牌或可替代所选顺子的牌）。暗杠只允许国士无双抢杠。
            </li>
            <li>荒牌、九种九牌、四风连打、四家立直、四杠散了可流局，满足条件时可成立流局满贯。</li>
          </ul>
        )}
      </section>
      <section className="rules-section">
        <h2>场次与单局</h2>
        <p>
          {leping
            ? `支持固定 16／24 局，本说明按 ${hands} 局介绍。连庄和流局均计入场长，达到局数即结束。庄家赢牌可连庄，多响时须是距离放炮者最近的赢家；流局换庄。每人从 0 分起，按整场累计分排名。每笔支付封顶 ${cap} 分。`
            : '东南半庄，25000 点起，30000 点返。庄家和牌或荒牌听牌连庄，途中流局连庄；南四完成且不连庄时结束，结算后有人低于 0 点也会结束。'}
        </p>
        <p>单局结算后确认继续或等待截止时间，进入下一局。整场结束后好友房可返回准备阶段。</p>
      </section>
    </>
  );
}

function RiichiScoring() {
  return (
    <>
      <section className="rules-section">
        <h2>役、番与符</h2>
        <p>
          至少有一番有效役才能和牌。番数为役番与宝牌番之和，符数根据面子、雀头、等待方式等计算。七对子固定
          25 符，平和自摸固定 20 符。
        </p>
        <table className="rules-table">
          <thead>
            <tr>
              <th scope="col">役种</th>
              <th scope="col">门清 / 副露</th>
              <th scope="col">成立条件</th>
            </tr>
          </thead>
          <tbody>
            {riichiYaku.map(([name, han, desc]) => (
              <tr key={name}>
                <th scope="row">{yakuNames[name]}</th>
                <td>{han}</td>
                <td>{desc}</td>
              </tr>
            ))}
          </tbody>
        </table>
        <small>数字为番数，— 表示副露后该役不成立。</small>
      </section>
      <section className="rules-section">
        <h2>役满</h2>
        <p>可复合多个役满；本预设不设特殊双倍役满。</p>
        <table className="rules-table">
          <thead>
            <tr>
              <th scope="col">役满</th>
              <th scope="col">成立条件</th>
            </tr>
          </thead>
          <tbody>
            {riichiYakuman.map(([name, desc]) => (
              <tr key={name}>
                <th scope="row">{yakuNames[name]}</th>
                <td>{desc}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>
      <section className="rules-section">
        <h2>点数与结算</h2>
        <p>
          未达到满贯时，基本点为符数 × 2 的（番数 +
          2）次方；闲家荣和为基本点的四倍，庄家为六倍，每笔支付向上取整到百点。例如闲家 30 符 1
          番荣和为 1000 点。
        </p>
        <table className="rules-table">
          <thead>
            <tr>
              <th scope="col">等级</th>
              <th scope="col">番数</th>
              <th scope="col">闲家 / 庄家荣和</th>
            </tr>
          </thead>
          <tbody>
            {[
              ['满贯', '5 番或基本点达 2000', '8000 / 12000'],
              ['跳满', '6～7 番', '12000 / 18000'],
              ['倍满', '8～10 番', '16000 / 24000'],
              ['三倍满', '11～12 番', '24000 / 36000'],
              ['役满', '13 番以上计单倍役满，或役满役', '32000 / 48000'],
            ].map(([name, han, points]) => (
              <tr key={name}>
                <th scope="row">{name}</th>
                <td>{han}</td>
                <td>{points}</td>
              </tr>
            ))}
          </tbody>
        </table>
        <ul>
          <li>自摸由其余三家支付，闲家自摸时庄家支付双倍份额。荣和由放铳者支付，允许多家荣和。</li>
          <li>每本场荣和增加 300 点，自摸各付款者增加 100 点；荒牌未听罚符共 3000 点。</li>
          <li>
            终局按最终点数排名，马点为 +20／+10／−10／−20，头名另加 20。实际收支以结算明细为准。
          </li>
        </ul>
      </section>
    </>
  );
}

function LepingScoring({ cap }: { cap: number }) {
  return (
    <>
      <section className="rules-section">
        <h2>牌型与基础分</h2>
        <p>以下为闲家之间单份支付分值。有宝指使用了万能替代，无宝指有不使用万能替代的合法解释。</p>
        <table className="rules-table rules-pattern-table">
          <thead>
            <tr>
              <th scope="col">牌型与条件</th>
              <th scope="col">有宝</th>
              <th scope="col">无宝</th>
            </tr>
          </thead>
          <tbody>
            {lepingPatterns.map(([name, desc, withBonus, natural]) => (
              <tr key={name}>
                <th scope="row">
                  {lepingPatternNames[name]}
                  <small>{desc}</small>
                </th>
                <td>{withBonus}</td>
                <td>{natural}</td>
              </tr>
            ))}
          </tbody>
        </table>
        <p>
          平和类、十三烂、七字全及有宝七对涉及庄家时单份支付翻倍。无宝七对、碰碰和、杠开、抢杠、天和、地和不分庄闲。四宝讨赏为其余三家各付
          10 分。
        </p>
      </section>
      <section className="rules-section">
        <h2>实际支付</h2>
        <ul>
          <li>自摸由其余三家支付，点炮只由放炮者支付，一炮多响分别结算。</li>
          <li>
            复合牌型分别计算庄闲倍率后，逐笔取最高分；打宝每次 10
            分，仅在打宝者本人参与该笔收支时计入。
          </li>
          <li>每笔支付先加双方适用打宝分，再按 {cap} 分封顶。自摸的三笔或多响的各笔独立封顶。</li>
          <li>
            普通流局闲家各付庄家 2 分。首圈连续四张相同非指示牌或累计三张指示牌流局时，庄家各付闲家
            2 分。讨赏和流局均受逐笔封顶限制。
          </li>
        </ul>
      </section>
    </>
  );
}

export function RulesHelp({
  engine,
  hands = 16,
  paymentCap = 40,
  playing = false,
}: {
  engine: Ruleset;
  hands?: number;
  paymentCap?: number;
  playing?: boolean;
}) {
  const id = useId();
  const dialog = useRef<HTMLDialogElement>(null);
  const body = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);
  const [selected, setSelected] = useState<Ruleset>(engine);
  const [section, setSection] = useState<'basics' | 'scoring'>('basics');
  useLayoutEffect(() => {
    if (open && !dialog.current?.open) dialog.current?.showModal();
  }, [open]);
  const leping = selected === 'leping';
  const cap =
    engine === 'leping' && Number.isInteger(paymentCap) && paymentCap >= 1 && paymentCap <= 10000
      ? paymentCap
      : 40;
  const length = engine === 'leping' ? hands : 16;
  return (
    <>
      <button
        type="button"
        className="rules-help-button"
        aria-label="玩法与规则介绍"
        title="玩法与规则介绍"
        aria-haspopup="dialog"
        onClick={() => {
          setSelected(engine);
          setSection('basics');
          setOpen(true);
        }}
      >
        ?
      </button>
      <dialog
        ref={dialog}
        className="rules-dialog"
        aria-labelledby={id}
        onClose={() => setOpen(false)}
      >
        {open && (
          <>
            <div className="rules-dialog-header">
              <h1 id={id}>玩法与规则介绍</h1>
              <form method="dialog">
                <button type="submit" aria-label="关闭规则介绍" autoFocus>
                  ×
                </button>
              </form>
            </div>
            <div className="rules-dialog-nav">
              <div className="rules-switch" role="group" aria-label="选择介绍玩法">
                <button
                  type="button"
                  aria-pressed={!leping}
                  onClick={() => {
                    setSelected('riichi');
                    if (body.current) body.current.scrollTop = 0;
                  }}
                >
                  四人日麻
                </button>
                <button
                  type="button"
                  aria-pressed={leping}
                  onClick={() => {
                    setSelected('leping');
                    if (body.current) body.current.scrollTop = 0;
                  }}
                >
                  乐平麻将
                </button>
              </div>
              <div className="rules-switch rules-sections" role="group" aria-label="规则介绍章节">
                <button
                  type="button"
                  aria-pressed={section === 'basics'}
                  onClick={() => {
                    setSection('basics');
                    if (body.current) body.current.scrollTop = 0;
                  }}
                >
                  基本玩法
                </button>
                <button
                  type="button"
                  aria-pressed={section === 'scoring'}
                  onClick={() => {
                    setSection('scoring');
                    if (body.current) body.current.scrollTop = 0;
                  }}
                >
                  牌型与计分
                </button>
              </div>
              {playing && <small>查看规则时，对局计时继续进行。</small>}
            </div>
            <div className="rules-dialog-body" ref={body}>
              <TileTheme.Provider value={{ redFives: !leping }}>
                {section === 'basics' ? (
                  <Basics leping={leping} hands={length} cap={cap} />
                ) : leping ? (
                  <LepingScoring cap={cap} />
                ) : (
                  <RiichiScoring />
                )}
              </TileTheme.Provider>
            </div>
          </>
        )}
      </dialog>
    </>
  );
}
