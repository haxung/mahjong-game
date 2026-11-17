import type { Score } from './types';

export const yakuNames: Record<string, string> = {
  riichi: '立直',
  double_riichi: '双立直',
  ippatsu: '一发',
  menzen_tsumo: '门前清自摸和',
  tanyao: '断幺九',
  pinfu: '平和',
  iipeikou: '一杯口',
  ryanpeikou: '二杯口',
  chiitoitsu: '七对子',
  toitoi: '对对和',
  sanankou: '三暗刻',
  sankantsu: '三杠子',
  sanshoku_doujun: '三色同顺',
  sanshoku_doukou: '三色同刻',
  ittsu: '一气通贯',
  chanta: '混全带幺九',
  junchan: '纯全带幺九',
  honroutou: '混老头',
  honitsu: '混一色',
  chinitsu: '清一色',
  shousangen: '小三元',
  yakuhai_dragon: '役牌·三元牌',
  yakuhai_seat: '役牌·自风',
  yakuhai_round: '役牌·场风',
  rinshan: '岭上开花',
  chankan: '抢杠',
  haitei: '海底摸月',
  houtei: '河底捞鱼',
  kokushi: '国士无双',
  suuankou: '四暗刻',
  daisangen: '大三元',
  shousuushii: '小四喜',
  daisuushii: '大四喜',
  tsuuiisou: '字一色',
  ryuuiisou: '绿一色',
  chinroutou: '清老头',
  chuuren: '九莲宝灯',
  suukantsu: '四杠子',
  tenhou: '天和',
  chiihou: '地和',
};
export const fuNames: Record<string, string> = {
  base: '底符',
  chiitoitsu: '七对子',
  pinfu_tsumo: '平和自摸',
  menzen_ron: '门前清荣和加符',
  tsumo: '自摸',
  dragon_pair: '三元牌雀头',
  seat_wind_pair: '自风雀头',
  round_wind_pair: '场风雀头',
  tanki: '单骑听',
  kanchan: '嵌张听',
  penchan: '边张听',
  triplet: '刻子',
  kan: '杠子',
  open_ron_minimum: '副露荣和补符（最低30符）',
};

export function scoreYakuNames(score: Score): string[] {
  const yaku = score.Yaku ?? [];
  const dragons =
    score.breakdown?.version === 'riichi/score-breakdown/v1.0.0'
      ? (score.breakdown.shape?.groups ?? [])
          .filter(
            (group) =>
              ['triplet', 'kan'].includes(group.kind) &&
              Number.isInteger(group.tile) &&
              group.tile >= 31 &&
              group.tile <= 33,
          )
          .map((group) => group.tile)
          .sort((a, b) => a - b)
      : [];
  const precise =
    dragons.length === yaku.filter((item) => item.Name === 'yakuhai_dragon').length &&
    new Set(dragons).size === dragons.length;
  let dragon = 0;
  return yaku.map((item) => {
    if (item.Name === 'yakuhai_dragon' && precise)
      return `役牌·${['白', '发', '中'][dragons[dragon++] - 31]}`;
    return yakuNames[item.Name] ?? item.Name;
  });
}
