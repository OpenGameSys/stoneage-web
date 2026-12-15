// 按需加载导出资源（格式见 h5/CLAUDE.md 的"资源格式规格"第 10 节）。
// 取图接口是同步的：数据没到就返回 null 并在后台开始加载，下一帧再画。

import type { Renderer, Texture } from "./renderer.ts";
import { initResCache, resFetch } from "./rescache.ts";

export interface ImageEntry { set: number; page: number; x: number; y: number; w: number; h: number; ox: number; oy: number; }
export interface AnimAction { dir: number; type: number; ticks: number; freeze?: number; frames: [number, number, number, number][]; blend?: boolean; }
export interface AnimDef { id: number; actions: AnimAction[]; pages: string[]; }

export const ANIM = { ATTACK: 0, DAMAGE: 1, DEAD: 2, STAND: 3, WALK: 4, HAND: 6, GUARD: 10, THROW: 12 }; // loadsprbin.h ANIM_LIST
const SETS = ["i8", "rgba"];

// 资源包里缺失的战斗形象 → 相近的替代形象：这些是后来补丁包的图，原始素材里没有（进去会变成看不见的
// "空气怪"，battle.ts drawFighters 只能画"？"虚框）。按外观找了现有资源里同类的东西顶替：
const SPRITE_FALLBACK: Record<number, number> = {
  // 矿石 / 采集点（原图号在图像清单里有但 tiles 表没有，走 SPRITE_FALLBACK_TILE）
  // 卡龙系（绿106200/火106201/凤106202/蓝106203/卡龙翼等）→ 冰龙 106069
  106200: 106069, 106201: 106069, 106202: 106069, 106203: 106069,
  // 霸系王狮（106212-106215）→ 斑黑虎 105988；金影豹 106430 → 白影豹 106035
  106212: 105988, 106213: 105988, 106214: 105988, 106215: 105988,
  106430: 106035,
  // 帖伊诺斯 / 所伊朵 / 尼迪克系（106388-106392）→ 帖伊诺斯 101819
  106388: 101819, 106389: 101819, 106390: 101819, 106391: 101819,
  106338: 100907,
  // 草泥马（106392/106405）→ 羊咩咩 101014；机械虎 106700 → 斑黑虎；机械雷/白雷（106713/106738）→ 特雷克洛 101542
  106392: 101014, 106405: 101014, 106700: 105988, 106713: 101542, 106738: 101542,
  // 2D朱雀 / 2D机朱雀（106431/106444）→ 菲奇亚 101616
  106431: 101616, 106444: 101616,
  // 绿斑虎 102090 → 斑黑虎；黄金机暴 102166 / Q版机暴 102253 → 银暴 105940；怪兽系（102459-102498）→ 米乐多 102077
  102090: 105988, 102166: 105940, 102253: 105940,
  102459: 102077, 102472: 102077, 102485: 102077, 102498: 102077,
  // 佩鲁夏 / 夏贝卡 / 人龙 / 月多多系（1030xx、1040xx 段整段缺失）→ 普鲁夏 100871、米多多 102075
  103019: 100871, 103021: 100871, 103038: 100871, 103044: 100871, 103045: 100871,
  103048: 102066, 103049: 100871, 103051: 100871, 103053: 100871, 103069: 100871,
  103070: 100871, 103072: 100871, 103074: 100871, 103075: 100871, 103076: 101963,
  103077: 101963, 103078: 101963, 103079: 101963, 103091: 100871, 103092: 100871,
  103093: 100871, 103095: 100871, 103097: 100871, 103098: 102066, 103108: 100871,
  103110: 100871, 103125: 102075, 103143: 100871, 103144: 100871, 103148: 100871,
  103154: 100871, 103156: 100871, 103158: 100871, 103165: 100871,
  104000: 100871, 104104: 100871, 104109: 100871, 104112: 100871, 104115: 100871,
  104118: 100871, 104121: 100871, 104132: 100871, 104135: 100871,
  104512: 100871, 104513: 100871, 104530: 100871, 104545: 100871,
  105589: 106073, 110050: 100871, 110135: 100907,
  // 溶岩奈巴特 / 卡帝亚蒙系（1303xx）→ 暗夜 106073
  130301: 106073, 130302: 106073, 130306: 106073, 130307: 106073,
  // 矿石 / 采集点：火山巨岩 10812 → 吉岩矿、药草 13217 → 特级矿石、小火山口 15323 → 特级矿石、
  // 绿/蓝水晶矿石（15527/15543）→ 一级矿石、红水晶矿石 15575 → 特级矿石、黄水晶矿石 15607 → 一级矿石
  //（它们 sprite < 100000 本来走静态图号分支、图又不在 tiles 表；映射到矿石动画反而有完整动作）
  10812: 100470, 13217: 100469, 15323: 100469, 15527: 100471, 15543: 100471, 15575: 100469, 15607: 100471,
};

// 显存里的图集页：没用了很久、总量超过 gpuBudget 时先释放（core 是登录前预加载的界面页，不释放）
interface PageSlot { tex: Texture | null; used: number; core: boolean; }

export class Assets {
  private manifest: any;
  private chunks = new Map<number, (number[] | 0)[] | null>();
  private pages = new Map<string, PageSlot>();
  private anims = new Map<number, AnimDef | null>();
  private tileIndex = new Map<number, number>(); // 地图图号 → 图像索引
  private tileSize = new Map<number, [number, number]>(); // 地图图号 → 占地格数 [x, y]（adrn atari）
  private tileFlat = new Set<number>(); // 地图图号：贴地的可走物件（adrn hit 的百位 = 3，map.cpp checkPrioPartsVsChar：永远画在角色下面，如桥、地毯）
  private root: string;
  private renderer: Renderer;
  pending = 0;
  // 二进制索引（server/tools/assetindex 产生的 index.bin.gz）：图像清单与动画都在这里，读进来之后不必再请求
  private index: DataView | null = null;
  private imgChunks = new Map<number, [number, number]>(); // 块号 → [偏移, 个数]
  private animAt = new Map<number, number>();              // 动画编号 → 偏移
  private keyframeAnims = new Set<number>();               // 关键帧补间形象（manifest.keyframeAnims），anim/<id>.json 覆盖索引版
  private corePages: [number, number][] = [];
  // 显存：每帧 tick() 一次；超过预算就把 120 帧（约 2 秒）没用过的页释放，从最久没用的开始
  private frameNo = 0;
  gpuBytes = 0;
  gpuBudget = 512 * 1024 * 1024;

  constructor(root: string, renderer: Renderer) {
    this.root = root;
    this.renderer = renderer;
  }

  /** 启动时：manifest、地图图号表、调色板、二进制索引（progress 是 0..1 的下载进度） */
  async init(progress: (p: number) => void = () => {}) {
    await initResCache(this.root); // 先取资源 md5 清单（no-cache 很小），之后资源没变就不重新下载
    this.manifest = JSON.parse(await (await resFetch(this.root + "manifest.json")).text());
    const t = JSON.parse(await (await resFetch(this.root + "tiles.json")).text());
    for (const r of t.tiles as number[][]) {
      this.tileIndex.set(r[0], r[1]);
      if (r[2] > 1 || r[3] > 1) this.tileSize.set(r[0], [r[2], r[3]]);
      if (r[4] % 100 !== 0 && Math.floor(r[4] / 100) === 3) this.tileFlat.add(r[0]);
    }
    this.renderer.setPalette(await this.renderer.loadTexture(this.root + "palettes.png", false));
    for (const id of this.manifest.keyframeAnims ?? []) this.keyframeAnims.add(id);
    try { await this.loadIndex(progress); } catch (e) { console.warn("没有二进制索引，改用逐个 JSON", e); this.index = null; }
  }

  private async loadIndex(progress: (p: number) => void) {
    // 走 resFetch（md5 与服务器清单一致就直接用 IndexedDB 缓存，不下载）；进度按压缩 blob 的读取近似算
    const blob = await resFetch(this.root + "index.bin.gz");
    const total = blob.size || 0;
    let got = 0;
    const counted = blob.stream().pipeThrough(new TransformStream<Uint8Array, Uint8Array>({
      transform(chunk, ctl) { got += chunk.byteLength; if (total) progress(got / total); ctl.enqueue(chunk); },
    }));
    const buf = await new Response(counted.pipeThrough(new DecompressionStream("gzip"))).arrayBuffer();
    const v = new DataView(buf);
    if (v.getUint32(0, true) !== 0x58494153) throw new Error("index.bin.gz 格式不对"); // "SAIX"
    let o = 8;
    const chunks = v.getUint32(o, true); o += 4;
    for (let i = 0; i < chunks; i++) {
      const c = v.getUint32(o, true), n = v.getUint32(o + 4, true);
      this.imgChunks.set(c, [o + 8, n]);
      o += 8 + n * 16;
    }
    const anims = v.getUint32(o, true); o += 4;
    for (let i = 0; i < anims; i++) {
      this.animAt.set(v.getUint32(o, true), o);
      const pages = v.getUint16(o + 4, true), acts = v.getUint16(o + 6, true);
      o += 8 + pages * 4;
      for (let k = 0; k < acts; k++) o += 8 + v.getUint16(o + 6, true) * 12;
    }
    const core = v.getUint32(o, true); o += 4;
    for (let i = 0; i < core; i++, o += 4) this.corePages.push([v.getUint8(o), v.getUint16(o + 2, true)]);
    this.index = v;
  }

  /** 登录前把核心页（界面、登录画面、选形象用的角色）传进显存；progress 是 0..1 */
  async preloadCore(progress: (p: number) => void) {
    let done = 0, next = 0;
    const list = this.corePages;
    const worker = async () => {
      while (next < list.length) {
        const [set, page] = list[next++];
        const key = `${set}/${page}`;
        const slot: PageSlot = { tex: null, used: 0, core: true };
        this.pages.set(key, slot);
        try { this.setTexture(slot, await this.renderer.loadTexture(this.pageUrl(set, page), set === 0)); } catch { this.pages.delete(key); }
        progress(++done / list.length);
      }
    };
    await Promise.all(Array.from({ length: 6 }, worker));
  }

  get coreCount() { return this.corePages.length; }
  get paletteCount(): number { return this.manifest.palettes; }
  get pageFormat(): string { return this.manifest.pageFormat ?? "png"; }

  /** 地图图号 → 图像索引 */
  tile(mapNumber: number): number | undefined { return this.tileIndex.get(mapNumber); }

  /** 物件的占地：从锚点向 +x 展开 tx 格、向 −y 展开 ty 格 */
  footprint(mapNumber: number): [number, number] { return this.tileSize.get(mapNumber) ?? [1, 1]; }

  /** 贴地的可走物件（桥、地毯）：跟地面一起画，不参与和角色的遮挡排序 */
  flat(mapNumber: number): boolean { return this.tileFlat.has(mapNumber); }

  image(id: number): ImageEntry | null {
    const shift = this.manifest.chunkShift, c = id >>> shift;
    if (this.index) {
      const ch = this.imgChunks.get(c), i = id - (c << shift);
      if (!ch || i < 0 || i >= ch[1]) return null;
      const v = this.index, o = ch[0] + i * 16;
      if (v.getUint8(o) === 255) return null;
      return { set: v.getUint8(o), page: v.getInt16(o + 2, true), x: v.getInt16(o + 4, true), y: v.getInt16(o + 6, true),
        w: v.getInt16(o + 8, true), h: v.getInt16(o + 10, true), ox: v.getInt16(o + 12, true), oy: v.getInt16(o + 14, true) };
    }
    const chunk = this.chunks.get(c);
    if (chunk === undefined) {
      this.chunks.set(c, null);
      // Blob 没有 .json()（只有 Response 有），统一 text() 再 parse
      this.load(resFetch(`${this.root}images/${String(c).padStart(4, "0")}.json`).then((r) => r.text()).then((s) => JSON.parse(s)).then((j) => { this.chunks.set(c, j.img); }));
      return null;
    }
    if (chunk === null) return null;
    const e = chunk[id - (c << shift)];
    return e ? { set: e[0], page: e[1], x: e[2], y: e[3], w: e[4], h: e[5], ox: e[6], oy: e[7] } : null;
  }

  private pageUrl(set: number, page: number) {
    return `${this.root}pages/${SETS[set]}/${String(page).padStart(5, "0")}.${this.manifest.pageFormat ?? "png"}`;
  }

  private setTexture(slot: PageSlot, tex: Texture) {
    slot.tex = tex;
    this.gpuBytes += tex.w * tex.h * (tex.indexed ? 1 : 4);
  }

  page(set: number, page: number): Texture | null {
    const key = `${set}/${page}`;
    const s = this.pages.get(key);
    if (s) { s.used = this.frameNo; return s.tex; }
    const slot: PageSlot = { tex: null, used: this.frameNo, core: false };
    this.pages.set(key, slot);
    this.load(this.renderer.loadTexture(this.pageUrl(set, page), set === 0).then((tex) => {
      if (this.pages.get(key) === slot) this.setTexture(slot, tex); else this.renderer.deleteTexture(tex);
    }));
    return null;
  }

  /**
   * 每帧一次：超过显存预算时，把不是核心页、120 帧没用过的页从最久没用的开始释放，降到预算的 90%。
   * 释放的页下次要用时再读（浏览器缓存里有，不经服务器）。
   */
  tick() {
    this.frameNo++;
    if (this.gpuBytes <= this.gpuBudget || this.frameNo % 30 !== 0) return;
    const old = [...this.pages.entries()].filter(([, s]) => s.tex && !s.core && this.frameNo - s.used > 120).sort((a, b) => a[1].used - b[1].used);
    for (const [key, s] of old) {
      if (this.gpuBytes <= this.gpuBudget * 0.9) break;
      const t = s.tex!;
      this.gpuBytes -= t.w * t.h * (t.indexed ? 1 : 4);
      this.renderer.deleteTexture(t);
      this.pages.delete(key);
    }
  }

  /** 显存里有几张图集页（?debug 显示用） */
  get pageCount() { let n = 0; for (const s of this.pages.values()) if (s.tex) n++; return n; }

  /**
   * 把一张图解码成 RGBA（不经 WebGL，供 CSS 光标等 DOM 用途）：8 位图用 0 号调色板查色，下标 0 透明。
   * 返回 [画布, 锚点偏移 ox, oy]。
   */
  async imageCanvas(mapNumber: number): Promise<[HTMLCanvasElement, number, number] | null> {
    const idx = mapNumber >= 1000000 ? mapNumber : this.tile(mapNumber);
    if (idx === undefined) return null;
    let e = this.image(idx);
    for (let i = 0; !e && i < 50; i++) { await new Promise((r) => setTimeout(r, 50)); e = this.image(idx); }
    if (!e || e.page < 0) return null;
    const load = async (url: string) => {
      const bmp = await createImageBitmap(await resFetch(url), { colorSpaceConversion: "none", premultiplyAlpha: "none" });
      const c = new OffscreenCanvas(bmp.width, bmp.height), g = c.getContext("2d")!;
      g.drawImage(bmp, 0, 0);
      return g.getImageData(0, 0, bmp.width, bmp.height);
    };
    const page = await load(this.pageUrl(e.set, e.page));
    const pal = e.set === 0 ? await load(`${this.root}palettes.png`) : null;
    const out = document.createElement("canvas");
    out.width = e.w; out.height = e.h;
    const g = out.getContext("2d")!, img = g.createImageData(e.w, e.h);
    for (let y = 0; y < e.h; y++) for (let x = 0; x < e.w; x++) {
      const s = ((e.y + y) * page.width + e.x + x) * 4, d = (y * e.w + x) * 4;
      if (pal) {
        const k = page.data[s];
        if (k === 0) continue;
        img.data.set(pal.data.subarray(k * 4, k * 4 + 3), d);
        img.data[d + 3] = 255;
      } else img.data.set(page.data.subarray(s, s + 4), d);
    }
    g.putImageData(img, 0, 0);
    return [out, e.ox, e.oy];
  }

  anim(id: number): AnimDef | null {
    const a = this.anims.get(id);
    if (a !== undefined) return a;
    // 资源包里没有这个动画（补丁包的形象）时用相近的替代形象，不然战斗里是看不见的空气怪
    id = SPRITE_FALLBACK[id] ?? id;
    if (this.index) {
      const o = this.animAt.get(id);
      const def = o === undefined ? null : this.decodeAnim(o);
      this.anims.set(id, def);
      if (def) for (const p of def.pages) { const [s, n] = p.split("/"); this.page(SETS.indexOf(s), Number(n)); }
      // 关键帧补间形象：anim/<id>.json 里带 blend 标志的动画表覆盖二进制索引版本（hashes 清单里没有的文件每次都走网络，量小无所谓）
      if (def && this.keyframeAnims.has(id)) {
        this.load(resFetch(`${this.root}anim/${id}.json`).then((r) => r.text()).then((s) => JSON.parse(s)).then((j: AnimDef) => {
          this.anims.set(id, j);
          for (const p of j.pages) { const [s, n] = p.split("/"); this.page(SETS.indexOf(s), Number(n)); }
        }));
      }
      return def;
    }
    this.anims.set(id, null);
    this.load(resFetch(`${this.root}anim/${id}.json`).then((r) => r.text()).then((s) => JSON.parse(s)).then((j: AnimDef) => {
      this.anims.set(id, j);
      for (const p of j.pages) { const [s, n] = p.split("/"); this.page(SETS.indexOf(s), Number(n)); }
    }));
    return null;
  }

  /** 从二进制索引解出一个动画（格式见 server/tools/assetindex） */
  private decodeAnim(o: number): AnimDef {
    const v = this.index!, id = v.getUint32(o, true), np = v.getUint16(o + 4, true), na = v.getUint16(o + 6, true);
    o += 8;
    const pages: string[] = [];
    for (let i = 0; i < np; i++, o += 4) pages.push(`${SETS[v.getUint8(o)]}/${v.getUint16(o + 2, true)}`);
    const actions: AnimAction[] = [];
    for (let k = 0; k < na; k++) {
      const dir = v.getUint8(o), type = v.getUint8(o + 1), ticks = v.getUint16(o + 2, true), freeze = v.getUint8(o + 4), nf = v.getUint16(o + 6, true);
      o += 8;
      const frames: [number, number, number, number][] = [];
      for (let f = 0; f < nf; f++, o += 12) frames.push([v.getInt32(o, true), v.getInt16(o + 4, true), v.getInt16(o + 6, true), v.getUint16(o + 8, true)]);
      actions.push(freeze ? { dir, type, ticks, freeze, frames } : { dir, type, ticks, frames });
    }
    return { id, actions, pages };
  }

  private load(p: Promise<unknown>) {
    this.pending++;
    p.catch((e) => console.warn("资源加载失败", e)).finally(() => { this.pending--; });
  }
}

/** 原客户端的动作条目选择（规格 6.3）：精确匹配 → 同方向站立 → 第 0 条。 */
export function findAction(def: AnimDef, dir: number, type: number): AnimAction | undefined {
  return def.actions.find((a) => a.dir === dir && a.type === type)
    ?? def.actions.find((a) => a.dir === dir && a.type === ANIM.STAND) ?? def.actions[0];
}

/**
 * 关键帧补间（blend 动作）：按已播放时间算出连续帧位置，返回 [当前帧下标, 下一帧下标, 下一帧权重]。
 * 非补间动作（或权重落在整数帧上）返回 [i, i, 0]，消费方只画一帧。
 * 用原先的“整数帧下标”语义：floor(time/ms) 与 frac。i1 环回循环（loop 动作）或夹在末帧。
 */
export function blendFrames(act: AnimAction, ms: number, elapsed: number, loop: boolean): [number, number, number] {
  if (!act.blend || act.frames.length < 2) return [0, 0, 0];
  const pos = elapsed / ms;
  const i0 = Math.floor(pos);
  const frac = pos - i0;
  if (frac < 0.02 || frac > 0.98) return [i0, i0, 0]; // 几乎整帧：跳过叠加，省一半绘制
  let i1: number;
  if (loop) i1 = (i0 + 1) % act.frames.length;
  else if (i0 >= act.frames.length - 1) return [act.frames.length - 1, act.frames.length - 1, 0];
  else i1 = i0 + 1;
  return [i0 % act.frames.length, i1, frac];
}
