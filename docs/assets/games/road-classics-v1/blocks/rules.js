// Rules of Carga Certa, shared by the page, the game search and the check. Plain script: sets one global.
(function (root) {
  const COLS = 9, ROWS = 14;
  // First orientation of each piece, as [row, col]. Three or four crates.
  const KINDS = {
    I3: [[0, 0], [0, 1], [0, 2]], L3: [[0, 0], [1, 0], [1, 1]],
    I4: [[0, 0], [0, 1], [0, 2], [0, 3]], O4: [[0, 0], [0, 1], [1, 0], [1, 1]],
    L4: [[0, 2], [1, 0], [1, 1], [1, 2]], J4: [[0, 0], [1, 0], [1, 1], [1, 2]],
    T4: [[0, 1], [1, 0], [1, 1], [1, 2]], S4: [[0, 1], [0, 2], [1, 0], [1, 1]], Z4: [[0, 0], [0, 1], [1, 1], [1, 2]]
  };
  // One quarter turn clockwise per step, pushed back to row 0 and column 0.
  function shape(kind, rot) {
    let c = KINDS[kind];
    for (let i = 0; i < rot; i++) { const h = Math.max(...c.map(p => p[0])); c = c.map(([r, k]) => [k, h - r]); }
    return c.map(p => p.slice()).sort((a, b) => a[0] - b[0] || a[1] - b[1]);
  }
  const at = (kind, rot, row, col) => shape(kind, rot).map(([r, k]) => [row + r, col + k]);
  const free = (grid, cells) => cells.every(([r, k]) => r >= 0 && r < ROWS && k >= 0 && k < COLS && !grid[r][k]);
  // Row where the piece stops when it goes straight down from `row`; -1 when it does not even fit there.
  function dropRow(grid, kind, rot, col, row = 0) {
    if (!free(grid, at(kind, rot, row, col))) return -1;
    while (free(grid, at(kind, rot, row + 1, col))) row++;
    return row;
  }
  // Full rows leave; everything above comes down as whole rows, so what is left of a piece can hang over a gap.
  function tie(grid) {
    const keep = grid.filter(r => r.some(c => !c)), n = ROWS - keep.length;
    return { grid: [...Array.from({ length: n }, () => Array(COLS).fill(0)), ...keep], rows: n };
  }
  const POINTS = [0, 100, 250, 450, 700]; // points for 0, 1, 2, 3 or 4 rows tied by one piece; nothing else scores
  const empty = () => Array.from({ length: ROWS }, () => Array(COLS).fill(0));
  root.Rules = { COLS, ROWS, KINDS, shape, at, free, dropRow, tie, POINTS, empty };
})(typeof window !== 'undefined' ? window : globalThis);
