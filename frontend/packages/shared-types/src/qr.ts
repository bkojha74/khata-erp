/**
 * Pure TypeScript ISO/IEC 18004 QR Code encoder (Byte mode, Error Correction Level L, Versions 1-6).
 * Zero dependencies; safe for offline Web SVG and React Native grid rendering under strict CSP.
 */

const GF_EXP = new Uint8Array(512);
const GF_LOG = new Uint8Array(256);
(() => {
  let x = 1;
  for (let i = 0; i < 255; i++) {
    GF_EXP[i] = x;
    GF_LOG[x] = i;
    x <<= 1;
    if (x & 0x100) x ^= 0x11d;
  }
  for (let i = 255; i < 512; i++) {
    GF_EXP[i] = GF_EXP[i - 255];
  }
})();

function gfMul(a: number, b: number): number {
  if (a === 0 || b === 0) return 0;
  return GF_EXP[GF_LOG[a] + GF_LOG[b]];
}

function rsGeneratorPoly(degree: number): Uint8Array {
  let poly = new Uint8Array([1]);
  for (let i = 0; i < degree; i++) {
    const next = new Uint8Array(poly.length + 1);
    const factor = GF_EXP[i];
    for (let j = 0; j < poly.length; j++) {
      next[j] ^= poly[j];
      next[j + 1] ^= gfMul(poly[j], factor);
    }
    poly = next;
  }
  return poly;
}

function rsComputeEcc(data: Uint8Array, eccLen: number): Uint8Array {
  const gen = rsGeneratorPoly(eccLen);
  const res = new Uint8Array(eccLen);
  for (let i = 0; i < data.length; i++) {
    const factor = data[i] ^ res[0];
    res.copyWithin(0, 1);
    res[eccLen - 1] = 0;
    for (let j = 0; j < eccLen; j++) {
      res[j] ^= gfMul(gen[j + 1], factor);
    }
  }
  return res;
}

interface VersionSpec {
  version: number;
  size: number;
  dataCodewordsPerBlock: number;
  eccCodewordsPerBlock: number;
  blocks: number;
  alignPos: number[];
}

const VERSIONS_L: VersionSpec[] = [
  { version: 1, size: 21, dataCodewordsPerBlock: 19, eccCodewordsPerBlock: 7, blocks: 1, alignPos: [] },
  { version: 2, size: 25, dataCodewordsPerBlock: 34, eccCodewordsPerBlock: 10, blocks: 1, alignPos: [6, 18] },
  { version: 3, size: 29, dataCodewordsPerBlock: 55, eccCodewordsPerBlock: 15, blocks: 1, alignPos: [6, 22] },
  { version: 4, size: 33, dataCodewordsPerBlock: 80, eccCodewordsPerBlock: 20, blocks: 1, alignPos: [6, 26] },
  { version: 5, size: 37, dataCodewordsPerBlock: 108, eccCodewordsPerBlock: 26, blocks: 1, alignPos: [6, 30] },
  { version: 6, size: 41, dataCodewordsPerBlock: 68, eccCodewordsPerBlock: 18, blocks: 2, alignPos: [6, 34] }
];

function computeFormatBits(mask: number): number {
  // Error Correction L = 01 in 2-bit format indicator
  const data = (0b01 << 3) | (mask & 0b111);
  let rem = data << 10;
  for (let i = 14; i >= 10; i--) {
    if ((rem >> i) & 1) {
      rem ^= 0x537 << (i - 10);
    }
  }
  return ((data << 10) | rem) ^ 0x5412;
}

function buildMaskFn(mask: number): (r: number, c: number) => boolean {
  switch (mask) {
    case 0:
      return (r, c) => (r + c) % 2 === 0;
    case 1:
      return (r) => r % 2 === 0;
    case 2:
      return (_r, c) => c % 3 === 0;
    case 3:
      return (r, c) => (r + c) % 3 === 0;
    case 4:
      return (r, c) => (Math.floor(r / 2) + Math.floor(c / 3)) % 2 === 0;
    case 5:
      return (r, c) => ((r * c) % 2) + ((r * c) % 3) === 0;
    case 6:
      return (r, c) => (((r * c) % 2) + ((r * c) % 3)) % 2 === 0;
    default:
      return (r, c) => (((r + c) % 2) + ((r * c) % 3)) % 2 === 0;
  }
}

function penaltyScore(grid: boolean[][]): number {
  const n = grid.length;
  let score = 0;
  // Rule 1: adjacent modules in row/column
  for (let r = 0; r < n; r++) {
    let runR = 1;
    let runC = 1;
    for (let c = 1; c < n; c++) {
      if (grid[r][c] === grid[r][c - 1]) {
        runR++;
        if (runR === 5) score += 3;
        else if (runR > 5) score += 1;
      } else {
        runR = 1;
      }
      if (grid[c][r] === grid[c - 1][r]) {
        runC++;
        if (runC === 5) score += 3;
        else if (runC > 5) score += 1;
      } else {
        runC = 1;
      }
    }
  }
  // Rule 2: 2x2 blocks of same color
  for (let r = 0; r < n - 1; r++) {
    for (let c = 0; c < n - 1; c++) {
      const v = grid[r][c];
      if (grid[r][c + 1] === v && grid[r + 1][c] === v && grid[r + 1][c + 1] === v) {
        score += 3;
      }
    }
  }
  return score;
}

/** Encodes a string into a 2D boolean QR module matrix (true = dark module). */
export function encodeQrMatrix(text: string): boolean[][] {
  const bytes = new TextEncoder().encode(text);
  const spec = VERSIONS_L.find((v) => bytes.length <= v.dataCodewordsPerBlock * v.blocks - 2);
  if (!spec) {
    throw new Error(`QR payload length (${bytes.length} bytes) exceeds supported capacity`);
  }

  const totalData = spec.dataCodewordsPerBlock * spec.blocks;
  const bits: number[] = [];
  const pushBits = (val: number, len: number) => {
    for (let i = len - 1; i >= 0; i--) {
      bits.push((val >> i) & 1);
    }
  };

  pushBits(0b0100, 4); // Byte mode
  pushBits(bytes.length, 8);
  for (let i = 0; i < bytes.length; i++) pushBits(bytes[i], 8);

  const maxBits = totalData * 8;
  const term = Math.min(4, maxBits - bits.length);
  pushBits(0, term);
  while (bits.length % 8 !== 0) bits.push(0);

  const codewords = new Uint8Array(totalData);
  for (let i = 0; i < bits.length / 8; i++) {
    let b = 0;
    for (let k = 0; k < 8; k++) b = (b << 1) | bits[i * 8 + k];
    codewords[i] = b;
  }
  let padIdx = bits.length / 8;
  const padBytes = [0xec, 0x11];
  let toggle = 0;
  while (padIdx < totalData) {
    codewords[padIdx++] = padBytes[toggle & 1];
    toggle++;
  }

  const dataBlocks: Uint8Array[] = [];
  const eccBlocks: Uint8Array[] = [];
  for (let b = 0; b < spec.blocks; b++) {
    const slice = codewords.slice(b * spec.dataCodewordsPerBlock, (b + 1) * spec.dataCodewordsPerBlock);
    dataBlocks.push(slice);
    eccBlocks.push(rsComputeEcc(slice, spec.eccCodewordsPerBlock));
  }

  const finalBytes: number[] = [];
  for (let i = 0; i < spec.dataCodewordsPerBlock; i++) {
    for (let b = 0; b < spec.blocks; b++) finalBytes.push(dataBlocks[b][i]);
  }
  for (let i = 0; i < spec.eccCodewordsPerBlock; i++) {
    for (let b = 0; b < spec.blocks; b++) finalBytes.push(eccBlocks[b][i]);
  }

  const n = spec.size;
  const modules: boolean[][] = Array.from({ length: n }, () => Array(n).fill(false));
  const reserved: boolean[][] = Array.from({ length: n }, () => Array(n).fill(false));

  const setFixed = (r: number, c: number, dark: boolean) => {
    modules[r][c] = dark;
    reserved[r][c] = true;
  };

  const placeFinder = (top: number, left: number) => {
    for (let r = -1; r <= 7; r++) {
      for (let c = -1; c <= 7; c++) {
        const rr = top + r;
        const cc = left + c;
        if (rr < 0 || rr >= n || cc < 0 || cc >= n) continue;
        const inOuter = r === 0 || r === 6 || c === 0 || c === 6;
        const inInner = r >= 2 && r <= 4 && c >= 2 && c <= 4;
        const dark = r >= 0 && r <= 6 && c >= 0 && c <= 6 && (inOuter || inInner);
        setFixed(rr, cc, dark);
      }
    }
  };

  placeFinder(0, 0);
  placeFinder(0, n - 7);
  placeFinder(n - 7, 0);

  for (const r of spec.alignPos) {
    for (const c of spec.alignPos) {
      if (reserved[r][c]) continue;
      for (let dr = -2; dr <= 2; dr++) {
        for (let dc = -2; dc <= 2; dc++) {
          const dark = Math.abs(dr) === 2 || Math.abs(dc) === 2 || (dr === 0 && dc === 0);
          setFixed(r + dr, c + dc, dark);
        }
      }
    }
  }

  for (let i = 8; i < n - 8; i++) {
    setFixed(6, i, i % 2 === 0);
    setFixed(i, 6, i % 2 === 0);
  }
  setFixed(4 * spec.version + 9, 8, true);

  for (let i = 0; i < 9; i++) {
    if (i !== 6) {
      reserved[8][i] = true;
      reserved[i][8] = true;
    }
  }
  for (let i = n - 8; i < n; i++) {
    reserved[8][i] = true;
    reserved[i][8] = true;
  }

  // Place data bits in zigzag upward/downward columns
  let byteIdx = 0;
  let bitIdx = 7;
  let upward = true;
  for (let right = n - 1; right >= 1; right -= 2) {
    if (right === 6) right = 5;
    for (let step = 0; step < n; step++) {
      const r = upward ? n - 1 - step : step;
      for (let dx = 0; dx < 2; dx++) {
        const c = right - dx;
        if (reserved[r][c]) continue;
        let bit = false;
        if (byteIdx < finalBytes.length) {
          bit = ((finalBytes[byteIdx] >> bitIdx) & 1) === 1;
          bitIdx--;
          if (bitIdx < 0) {
            bitIdx = 7;
            byteIdx++;
          }
        }
        modules[r][c] = bit;
      }
    }
    upward = !upward;
  }

  let bestGrid = modules;
  let bestScore = Number.POSITIVE_INFINITY;
  for (let m = 0; m < 8; m++) {
    const fn = buildMaskFn(m);
    const copy = modules.map((row, r) => row.map((v, c) => (reserved[r][c] ? v : v !== fn(r, c))));
    const fmt = computeFormatBits(m);
    for (let i = 0; i < 15; i++) {
      // ISO/IEC 18004 places MSB (bit 14) first at (8,0) / (n-1,8) and LSB (bit 0) at (0,8) / (8,n-1).
      const bit = ((fmt >> (14 - i)) & 1) === 1;
      // Copy 1: around top-left finder
      if (i < 6) copy[8][i] = bit;
      else if (i === 6) copy[8][7] = bit;
      else if (i === 7) copy[8][8] = bit;
      else if (i === 8) copy[7][8] = bit;
      else copy[14 - i][8] = bit;

      // Copy 2: bottom-left vertical (7 bits: rows n-1..n-7) & top-right horizontal (8 bits: cols n-8..n-1)
      if (i < 7) copy[n - 1 - i][8] = bit;
      else copy[8][n - 15 + i] = bit;
    }
    const sc = penaltyScore(copy);
    if (sc < bestScore) {
      bestScore = sc;
      bestGrid = copy;
    }
  }
  return bestGrid;
}

/** Builds a standard NPCI UPI deep-link URI for dynamic counter QR payments. */
export function buildUpiPayUri(params: {
  vpa: string;
  payeeName: string;
  amountPaise: number;
  note?: string;
}): string {
  const vpa = params.vpa.trim();
  const pn = params.payeeName.trim().slice(0, 32) || "Merchant";
  const am = (Math.max(0, params.amountPaise) / 100).toFixed(2);
  const tn = (params.note || "POS Counter Bill").trim().slice(0, 40);
  return `upi://pay?pa=${encodeURIComponent(vpa)}&pn=${encodeURIComponent(pn)}&am=${am}&cu=INR&tn=${encodeURIComponent(tn)}`;
}
