const clamp = (value: number, min: number, max: number) => Math.max(min, Math.min(max, value));

export function tableSizing(width: number, height: number, compact: boolean) {
  const aspect = width / Math.max(1, height);
  const portrait = aspect < 0.9;
  const boardWidth = portrait
    ? compact
      ? 760
      : 900
    : Math.round(clamp(900 + (aspect - 1.2) * 220, 900, 1200));
  const baseHeight = compact ? 700 : 760;
  const boardHeight = portrait
    ? Math.round(
        clamp((boardWidth * Math.max(1, height - 80)) / Math.max(1, width), baseHeight, 1120),
      )
    : baseHeight;
  const centerWidth = boardWidth * 0.24;
  const centerHeight = boardHeight * 0.24;
  const minHand = width < 480 ? 32 : 36;
  // Always reserve fourteen slots, the draw gap and controls, independent of turn state.
  const fitHand = (width - 72 - 12 - 7) / 14 - 1;
  let handWidth = minHand;
  let scale = 1;
  for (let pass = 0; pass < 4; pass++) {
    const handHeight = Math.max(44, handWidth * 1.36) + 18;
    scale = Math.max(
      0.01,
      Math.min(width / boardWidth, Math.max(1, height - handHeight - 4) / boardHeight, 1.6),
    );
    handWidth = Math.round(clamp(Math.min(fitHand, 35 * scale * 1.8), minHand, 64));
  }
  const handHeight = Math.max(44, handWidth * 1.36) + 18;
  scale = Math.max(
    0.01,
    Math.min(width / boardWidth, Math.max(1, height - handHeight - 4) / boardHeight, 1.6),
  );
  return {
    boardWidth,
    boardHeight,
    centerWidth,
    centerHeight,
    handWidth,
    scale,
    screenHeight: boardHeight * scale,
    handHeight,
  };
}
