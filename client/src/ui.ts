// 立即模式界面，对应原客户端的 StockDispBuffer / StockFontBuffer / MakeHitBox / HitDispNo：
// 每帧重新登记要画的图和文字；鼠标命中按"上一帧最上层的那个"判定（原版也是用上一帧的 HitDispNo）。
// 坐标为 800×600 逻辑像素。原版 640×480 坐标的界面用 OFFSET_640 平移到画面中央。

import type { Assets } from "./assets.ts";
import type { Quad } from "./renderer.ts";

export const OFFSET_640: [number, number] = [80, 60];

// 宽屏时场景逻辑宽度最多加宽到 1600（renderer 的 SCENE_MAX_W），所有 quad 统一右移居中后，
// 场景在界面座标里覆盖 −400 .. 1200：全屏遮罩（挡点击的 hitBox、进出场黑幕、暗化背景）盖到这个范围，
// 两端延伸区的点击才不会被漏到地图上
export const SCENE_X0 = -400, SCENE_X1 = 1200;

// 原版文字调色（loadrealbin.h FontPal）
export const FONT = {
  WHITE: "#ffffff", AQUA: "#00ffff", PURPLE: "#ff00ff", BLUE: "#4848fa", YELLOW: "#ffea39",
  GREEN: "#a0f43a", RED: "#b53817", GRAY: "#a0a0a4", BLUE2: "#a6caf0", GREEN2: "#c0dcc0",
};
// 原版系统色（directdraw.h SYSTEM_PAL_*，属性条等用）
export const SYS = { GREEN: "#00ff00", GREEN2: "#008000", AQUA: "#00ffff", AQUA2: "#008080", RED: "#ff0000", RED2: "#800000", YELLOW: "#ffff00", YELLOW2: "#808000", BLACK: "#000000" };

export const FONT_SIZE = 14; // FONT_SIZE1

// 原版悬停框的颜色（mouse.cpp BoxColorTbl，每帧换一格、60 帧一轮）：
// 调色板 250（亮绿）45 帧，再 15 / 2 / 15（directdraw.cpp 系统色 #28e128 / #008000）各 5 帧，看起来是一闪一闪的绿框
const BOX_COLOR_TBL: [string, number][] = [["#00ff00", 45], ["#28e128", 5], ["#008000", 5], ["#28e128", 5]];
export function boxColor(now = performance.now()): string {
  let f = Math.floor(now / (1000 / 60)) % 60;
  for (const [c, n] of BOX_COLOR_TBL) { if (f < n) return c; f -= n; }
  return BOX_COLOR_TBL[0][0];
}

export interface Text { x: number; y: number; text: string; color: string; size?: number; align?: CanvasTextAlign; }
interface Hit { id: string; x1: number; y1: number; x2: number; y2: number; }
export interface Box { x1: number; y1: number; x2: number; y2: number; color: string; fill: boolean; }
/** 直接画在 2D 覆盖层上的小画布（自动地图这种逐像素画的东西），在方框与文字之前 */
export interface Pic { canvas: HTMLCanvasElement; x: number; y: number; }

export class Mouse {
  x = -1e9; y = -1e9; down = false; clicked = false; rightClicked = false; // 不在画布上：比宽屏左边界（−400）更小的哨兵
  downAt = 0; // 左键按下的时刻（原版 mouseLeftPushTime 用）
  attach(canvas: HTMLCanvasElement) {
    const pos = (e: MouseEvent) => {
      const r = canvas.getBoundingClientRect(); // 画布铺满窗口（宽屏时场景加宽、UI 居中用的是同一套 800×600 界面座标），滑鼠换算回逻辑座标；点到 4:3 区域外的地图时 x 会超出 0..800
      const s = Math.min(r.width / 800, r.height / 600);
      this.x = (e.clientX - r.left - (r.width - 800 * s) / 2) / s;
      this.y = (e.clientY - r.top - (r.height - 600 * s) / 2) / s;
    };
    canvas.addEventListener("mousemove", pos);
    canvas.addEventListener("mousedown", (e) => {
      pos(e);
      if (e.button === 0) { this.down = true; this.clicked = true; this.downAt = performance.now(); }
      if (e.button === 2) this.rightClicked = true;
    });
    addEventListener("mouseup", () => { this.down = false; });
    canvas.addEventListener("mouseleave", () => { this.x = this.y = -1e9; }); // 不在画布上：比宽屏左边界（−400）更小的哨兵
    canvas.addEventListener("contextmenu", (e) => e.preventDefault());
  }
}

export class Ui {
  quads: Quad[] = [];
  texts: Text[] = [];
  boxes: Box[] = [];
  pics: Pic[] = [];
  private hits: Hit[] = [];
  private hot = "";     // 上一帧鼠标下最上层的元素
  private clickHot = ""; // 本帧要触发点击的元素
  bottomLine = "";      // 原版 ShowBottomLineString：画面左下角的说明文字
  // 这一帧点到了看得见的按钮（图、可点的字、会亮框的热区；窗口底图那种不亮框的不算）：主程序在帧末放点击声（SE 217）
  clickSound = false;
  private interactive = new Set<string>();
  bottomLineY = 580;    // 游戏画面里任务栏常驻在最下方，说明文字要往上挪
  debug = new URLSearchParams(location.search).has("hits"); // ?hits：画出所有热区，调布局用
  readonly assets: Assets;
  readonly mouse: Mouse;

  constructor(assets: Assets, mouse: Mouse) {
    this.assets = assets;
    this.mouse = mouse;
  }

  begin() {
    // 点击按按下那一刻的鼠标位置、对照上一帧的热区判定（鼠标移过去立刻按下，也不能漏掉）
    if (this.mouse.clicked) this.hot = this.hitAt(this.mouse.x, this.mouse.y);
    this.clickHot = this.mouse.clicked ? this.hot : "";
    this.quads = []; this.texts = []; this.boxes = []; this.hits = []; this.pics = [];
    this.bottomLine = "";
    this.clickSound = false;
    this.interactive.clear();
  }

  private hitAt(x: number, y: number): string {
    for (let i = this.hits.length - 1; i >= 0; i--) {
      const h = this.hits[i];
      if (x >= h.x1 && x < h.x2 && y >= h.y1 && y < h.y2) return h.id;
    }
    return "";
  }

  /** 帧末：算出鼠标下最上层的元素，供下一帧判定悬停与点击 */
  end() {
    this.hot = this.hitAt(this.mouse.x, this.mouse.y);
    if (this.bottomLine) this.text(8, this.bottomLineY, this.bottomLine, FONT.WHITE);
    this.bottomLineY = 580;
    if (this.debug) for (const h of this.hits) if (h.id !== "modal-block") this.box(h.x1, h.y1, h.x2, h.y2, "#ff00ff", false);
    this.mouse.clicked = false;
    this.mouse.rightClicked = false;
  }

  hovered(id: string) { return this.hot === id; }
  /** 鼠标是否停在某个界面元素上（此时地图上的点击不生效） */
  overUi() { return this.hot !== ""; }
  clicked(id: string) {
    const c = this.clickHot === id;
    if (c && this.interactive.has(id)) this.clickSound = true;
    return c;
  }

  /**
   * 画一张图：num 默认是地图图号（原版 StockDispBuffer 的 CG 编号，经 realGetNo 换算），≥1000000 为高彩图号；
   * rawIndex 为 true 时 num 直接是图像索引（动画帧）。给了 id 就参与命中，返回是否悬停。
   * 悬停时照原版 HitMouseCursor（hitFlag 2）在图外围 2 像素画闪烁的框；highlight 为 false 相当于 hitFlag 1。
   */
  image(num: number, x: number, y: number, id?: string, rawIndex = false, highlight = true, alpha = 1): boolean {
    // 道具图标不是地图图号（自定义道具的图标号如 50048 不在图号表里），表里查不到就当图像索引用：
    // 图像索引里没有这张图时 image() 回 null，仍然什么都不画
    const idx = rawIndex || num >= 1000000 ? num : this.assets.tile(num) ?? num;
    if (idx === undefined) return false;
    const e = this.assets.image(idx);
    if (!e || e.page < 0) return false;
    const tex = this.assets.page(e.set, e.page);
    const qx = Math.round(x + e.ox), qy = Math.round(y + e.oy);
    if (tex) this.quads.push({ tex, x: qx, y: qy, u: e.x, v: e.y, w: e.w, h: e.h, alpha });
    if (id) {
      this.hits.push({ id, x1: qx, y1: qy, x2: qx + e.w, y2: qy + e.h });
      if (highlight) this.interactive.add(id);
      const on = this.hovered(id);
      if (on && highlight) this.box(qx - 2, qy - 2, qx + e.w + 2, qy + e.h + 2, boxColor(), false);
      return on;
    }
    return false;
  }

  /** 原版的按钮：图本身就是热区，按下时可换一张"按下"图 */
  button(num: number, x: number, y: number, id: string, downNum?: number): boolean {
    const showDown = downNum !== undefined && this.hovered(id) && this.mouse.down;
    this.image(showDown ? downNum : num, x, y, id);
    return this.clicked(id);
  }

  /** MakeHitBox：矩形热区，悬停时画原版的闪烁框 */
  hitBox(x1: number, y1: number, x2: number, y2: number, id: string, highlight = true): boolean {
    this.hits.push({ id, x1, y1, x2, y2 });
    if (highlight) this.interactive.add(id);
    const on = this.hovered(id);
    if (on && highlight) this.box(x1, y1, x2, y2, boxColor(), false);
    return on;
  }

  /** StockFontBuffer：左上角对齐。给了 id 则文字可点击，悬停时照原版（hitFlag 2）加闪烁框 (x-3, y-4)–(x+宽+2, y+字高+4) */
  text(x: number, y: number, text: string, color: string, id?: string, size = FONT_SIZE): boolean {
    if (id) {
      let x1 = x, w = measure(text, size);
      if (text.startsWith(" ") || text.endsWith(" ")) {
        // 前后补了空格的字串，drawOverlay 把字放在宋体等宽时那段字的中点；框也以那里为中心、宽是整串的等宽宽度
        // （黑体的空格窄，用 measure 量会让框偏到字的左边）
        const lead = text.length - text.trimStart().length;
        const cx = x + (lead * 7 + monoWidth(text.trim()) / 2) * size / 14;
        w = monoWidth(text) * size / 14;
        x1 = Math.round(cx - w / 2);
      }
      this.hits.push({ id, x1: x1 - 2, y1: y - 2, x2: x1 + w + 2, y2: y + size + 2 });
      this.interactive.add(id);
      if (this.hovered(id)) this.box(x1 - 3, y - 4, x1 + w + 2, y + size + 4, boxColor(), false);
    }
    this.texts.push({ x, y, text, color, size });
    return id ? this.clicked(id) : false;
  }

  /** 画一个动画角色（原版 pattern()）。帧给出的是图像索引，不是地图图号 */
  actor(a: { frameOf(assets: Assets, now: number, walking: boolean): [number, number, number] | null;
             blendNext?: { frame: [number, number, number, number]; w: number } | null },
    x: number, y: number, now: number, walking: boolean) {
    // 关键帧补间：下一帧低透明度垫底，当前帧画在上面
    const b = a.blendNext;
    if (b) this.image(b.frame[0], x + b.frame[1], y + b.frame[2], undefined, true, true, b.w);
    const f = a.frameOf(this.assets, now, walking);
    if (f) this.image(f[0], x + f[1], y + f[2], undefined, true);
  }

  textButton(x: number, y: number, text: string, color: string, id: string): boolean {
    return this.text(x, y, text, color, id);
  }

  pic(canvas: HTMLCanvasElement, x: number, y: number) { this.pics.push({ canvas, x, y }); }

  box(x1: number, y1: number, x2: number, y2: number, color: string, fill: boolean) {
    this.boxes.push({ x1, y1, x2, y2, color, fill });
  }

  /** MakeWindowDisp：原版九宫格窗口（CG_WND_G_0 = 26001 起 9 张 64×48），sizeX × sizeY 格 */
  window(x: number, y: number, sizeX: number, sizeY: number, id?: string) {
    const base = 26001;
    for (let j = 0; j < sizeY; j++) for (let i = 0; i < sizeX; i++) {
      const row = j === 0 ? 0 : j === sizeY - 1 ? 6 : 3;
      const col = i === 0 ? 0 : i === sizeX - 1 ? 2 : 1;
      this.image(base + row + col, x + 32 + i * 64, y + 24 + j * 48);
    }
    if (id) this.hits.push({ id, x1: x, y1: y, x2: x + sizeX * 64, y2: y + sizeY * 48 });
  }
}

/** 宋体等宽时的宽度（14 像素字：半角 7、全角 14） */
function monoWidth(text: string): number {
  let w = 0;
  for (const ch of text) w += ch.charCodeAt(0) < 0x100 || (ch >= "｡" && ch <= "ﾟ") ? 7 : 14;
  return w;
}

let measureCtx: CanvasRenderingContext2D | null = null;
export function measure(text: string, size = FONT_SIZE): number {
  measureCtx ??= document.createElement("canvas").getContext("2d");
  measureCtx!.font = `${size}px ${FONT_FAMILY}`;
  return measureCtx!.measureText(text).width;
}

// 黑体类（笔画粗细均匀），不用宋体：宋体的横很细，放大后加上阴影在浅色地面上看起来像重影
export const FONT_FAMILY = `"Microsoft YaHei", "PingFang SC", "Hiragino Sans GB", "Noto Sans CJK SC", "Source Han Sans SC", "WenQuanYi Micro Hei", sans-serif`;

/**
 * 画布的像素数跟着它在屏幕上的实际像素数走（CSS 大小 × devicePixelRatio，ResizeObserver 的 device-pixel-content-box，
 * 浏览器不支持时用 contentRect × devicePixelRatio），放大、缩小、高分屏都按实际像素画，不让浏览器拉伸 800×600 的画布。
 * 尺寸用 ResizeObserver 记下，避免每帧读布局；有上限（显卡纹理与 2D 画布每帧清屏重画的开销），超过就由浏览器再缩放。
 */
const deviceSize = new WeakMap<HTMLCanvasElement, [number, number]>();
function trackDeviceSize(canvas: HTMLCanvasElement, maxW: number, maxH: number): [number, number] {
  if (!deviceSize.has(canvas)) {
    deviceSize.set(canvas, [800, 600]);
    const set = (w: number, h: number) => deviceSize.set(canvas, [Math.max(1, Math.min(maxW, Math.round(w))), Math.max(1, Math.min(maxH, Math.round(h)))]);
    const ro = new ResizeObserver(([e]) => {
      const d = e.devicePixelContentBoxSize?.[0];
      if (d) set(d.inlineSize, d.blockSize);
      else set(e.contentRect.width * devicePixelRatio, e.contentRect.height * devicePixelRatio);
    });
    try { ro.observe(canvas, { box: "device-pixel-content-box" }); } catch { ro.observe(canvas); }
  }
  return deviceSize.get(canvas)!;
}

/** WebGL 画布：场景在 Renderer 里按 800×600 画，再放大到这个大小 */
export function fitView(canvas: HTMLCanvasElement) {
  const [w, h] = trackDeviceSize(canvas, 4096, 3072);
  if (canvas.width !== w || canvas.height !== h) { canvas.width = w; canvas.height = h; }
}

/** 2D 覆盖层：字与方框按实际像素画（800×600 的字被拉大后，字和 1 像素的黑色阴影会糊成重影），逻辑座标仍是 800×600。
 * 画布铺满窗口、比例不是 4:3 时（renderer 的场景在黑边处画边缘延伸），UI 保持 4:3 等比缩放、居中——不把界面拉变形。
 * 返回 UI 区域在画布 CSS 尺寸里的位置与大小（供鼠标换算）。 */
export function fitOverlay(canvas: HTMLCanvasElement, ctx: CanvasRenderingContext2D) {
  const [w, h] = trackDeviceSize(canvas, 4096, 4096);
  if (canvas.width !== w || canvas.height !== h) { canvas.width = w; canvas.height = h; }
  const scale = Math.min(w / 800, h / 600);
  const tx = (w - 800 * scale) / 2, ty = (h - 600 * scale) / 2;
  ctx.setTransform(scale, 0, 0, scale, tx, ty);
  const r = canvas.getBoundingClientRect();
  return { scale, tx: tx * r.width / w, ty: ty * r.height / h, w: 800 * scale * r.width / w, h: 600 * scale * r.height / h };
}

/** 清空 2D 覆盖层的整个画布（transform 已按 fitOverlay 居中缩放，clearRect(0,0,800,600) 只清得掉中央的 UI 区域） */
export function clearOverlay(canvas: HTMLCanvasElement, ctx: CanvasRenderingContext2D) {
  ctx.save();
  ctx.setTransform(1, 0, 0, 1, 0, 0);
  ctx.clearRect(0, 0, canvas.width, canvas.height);
  ctx.restore();
}

/** 把界面的文字与方框画到 2D 覆盖层。原版是字右下错开 1 像素的黑影；放大后错开的黑影在浅色背景上看起来像重影，
 * 这里改成一圈贴着字的深色描边（四周一样粗），字形不偏、浅色地面上也清楚 */
export function drawOverlay(ctx: CanvasRenderingContext2D, ui: Ui) {
  ctx.imageSmoothingEnabled = false;
  for (const p of ui.pics) ctx.drawImage(p.canvas, p.x, p.y);
  for (const b of ui.boxes) {
    if (b.fill) { ctx.fillStyle = b.color; ctx.fillRect(b.x1, b.y1, b.x2 - b.x1, b.y2 - b.y1); }
    else { ctx.strokeStyle = b.color; ctx.lineWidth = 1; ctx.strokeRect(b.x1 + 0.5, b.y1 + 0.5, b.x2 - b.x1 - 1, b.y2 - b.y1 - 1); }
  }
  // 字的位置：原版是宋体（半角 7 像素、全角 14 像素等宽，字身贴着 y 往下 14 像素），界面的数字靠 padStart 补空格对齐。
  // 换成黑体后宽度不等宽、字身也偏低，所以：垂直用字身中线（y + 字高/2）对齐；前后补了空格的字串，
  // 按宋体等宽时那段字的中点放（数字栏、选单项目才对得齐），其余照原样
  ctx.textBaseline = "middle";
  for (const t of ui.texts) {
    const size = t.size ?? FONT_SIZE;
    ctx.font = `${size}px ${FONT_FAMILY}`;
    let x = t.x, text = t.text, align = t.align ?? "left";
    if (align === "left" && (text.startsWith(" ") || text.endsWith(" "))) {
      const lead = text.length - text.trimStart().length;
      text = text.trim();
      x = t.x + (lead * 7 + monoWidth(text) / 2) * size / 14;
      align = "center";
    }
    const y = t.y + size / 2 + 0.5;
    ctx.textAlign = align;
    ctx.lineJoin = "round"; ctx.miterLimit = 2;
    ctx.lineWidth = 2.5; ctx.strokeStyle = "rgba(0,0,0,0.8)";
    ctx.strokeText(text, x, y);
    ctx.fillStyle = t.color;
    ctx.fillText(text, x, y);
  }
}

/**
 * 叠在画布上的 HTML 输入框（中文输入法要靠真实的输入框），位置用 800×600 逻辑坐标给出，随画布缩放。
 */
export class InputBox {
  static live = new Set<InputBox>();
  /** 画布大小随窗口变化，每帧重新定位所有输入框 */
  static layoutAll() { for (const b of InputBox.live) b.layout(); }

  readonly el: HTMLInputElement;
  private canvas: HTMLCanvasElement;
  private rect: [number, number, number, number];

  constructor(canvas: HTMLCanvasElement, x: number, y: number, w: number, h: number, opts: { password?: boolean; maxLength?: number } = {}) {
    this.canvas = canvas;
    this.rect = [x, y, w, h];
    const el = document.createElement("input");
    el.type = opts.password ? "password" : "text";
    if (opts.maxLength) el.maxLength = opts.maxLength;
    el.autocomplete = "off";
    el.spellcheck = false;
    Object.assign(el.style, {
      position: "absolute", background: "transparent", border: "0", outline: "none", padding: "0",
      color: FONT.WHITE, fontFamily: FONT_FAMILY, textShadow: "1px 1px 0 #000", caretColor: "#fff",
    });
    canvas.parentElement!.append(el);
    this.el = el;
    this.layout();
    InputBox.live.add(this);
  }

  layout() {
    const r = this.canvas.getBoundingClientRect(), p = this.canvas.parentElement!.getBoundingClientRect();
    // 逻辑座标 → CSS 像素：UI 4:3 等比缩放居中（fitOverlay 同款换算），宽屏时输入框跟着居中的画面走
    const s = Math.min(r.width / 800, r.height / 600);
    const [x, y, w, h] = this.rect;
    Object.assign(this.el.style, {
      left: `${r.left - p.left + (r.width - 800 * s) / 2 + x * s}px`,
      top: `${r.top - p.top + (r.height - 600 * s) / 2 + y * s}px`,
      width: `${w * s}px`, height: `${h * s}px`, fontSize: `${FONT_SIZE * s}px`,
    });
  }

  get value() { return this.el.value; }
  set value(v: string) { this.el.value = v; }
  focus() { this.el.focus(); }
  remove() { this.el.remove(); InputBox.live.delete(this); }
}

/** 按原版的字节数（中文 2 字节）切行（宠物技能说明每行 24 字节、咒术说明 22 字节） */
export function wrapBytes(text: string, max: number): string[] {
  const out: string[] = [];
  let line = "", n = 0;
  for (const ch of text) {
    const w = ch.charCodeAt(0) < 0x80 ? 1 : 2;
    if (n + w > max) { out.push(line); line = ""; n = 0; }
    line += ch; n += w;
  }
  if (line) out.push(line);
  return out;
}
