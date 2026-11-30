// 右下角浮动的恶魔宝石（额外新功能）：图标用的是道具"恶魔宝石"的图标号 24702
// （itemset6 里 ID=20129、Image=24702，原版 ITEM_useDeathcounter 原地遇敌的道具）。
// 灰色 = 自动遇敌关着，彩色亮起 = 自动遇敌开着，点一下切换并有聊天提示。
// 地图画面与战斗画面都画；战斗里点了等回到地图再开始走。
import { boxColor, type Ui } from "./ui.ts";
import type { Assets } from "./assets.ts";

const GEM = 24702;
// 强力伴侣（额外新功能）：图标用的是道具"愿藏娃娃"的图标号 24316（itemset 里 ID=2613、Image=24316）
const PARTNER = 24316;
// 自动战斗（额外新功能）：图标用的是道具"合成投掷斧头3"的图标号 20507（itemset 里 ID=6660）
const AUTO_BATTLE = 20507;
// 羽毛传送（额外新功能）：图标用的是道具"精灵的羽毛"的图标号 24076（itemset 里 ID=13041、Image=24076）
const FEATHER = 24076;
// 聊天记录（额外新功能）：图标用的是道具"皇后写的信"的图标号 22265（itemset 里 ID=1329、Image=22265）
const CHAT = 22265;
// 商城（额外新功能）：图标用的是图号 22885（chunk 5 / ix 2405，竖长的挂灯样式，itemset 没有道具用它）
const SHOP = 22885;
// 积分商城页的礼盒装饰：用的是道具"#元旦礼包"（ID=22885）的图标号 24307，47×50 礼盒样子
const GIFT = 24307;

/** 画的位置（置中）：右下角偏左（手机好按），地图上是聊天 ◆ 钮（778,473）的左上方，战斗里也不压指令面板。
 * 五个钮一列纵排（热区 ±24 像素，间距要 ≥48）：恶魔宝石 444、自动战斗 396、强力伴侣 348、羽毛传送 300、商城 252 */
export const GEM_POS: [number, number] = [742, 444];
/** 自动战斗画在恶魔宝石的正上方 */
export const AUTO_POS: [number, number] = [742, 444 - 48];
/** 强力伴侣画在自动战斗的正上方 */
export const PARTNER_POS: [number, number] = [742, 444 - 96];
/** 羽毛传送画在强力伴侣的正上方 */
export const FEATHER_POS: [number, number] = [742, 444 - 96 - 48];
/** 商城画在羽毛传送的正上方 */
export const SHOP_POS: [number, number] = [742, 444 - 96 - 48 - 48];

class GemButton {
  private on: HTMLCanvasElement | null = null;   // 开：彩色
  private off: HTMLCanvasElement | null = null;  // 关：灰化
  private partner: HTMLCanvasElement | null = null;  // 强力伴侣的图标（愿藏娃娃）
  private auto: HTMLCanvasElement | null = null;     // 自动战斗的图标（合成投掷斧头3）
  private feather: HTMLCanvasElement | null = null;  // 羽毛传送的图标（精灵的羽毛）
  private chat: HTMLCanvasElement | null = null;     // 聊天记录的图标（皇后写的信）
  private shop: HTMLCanvasElement | null = null;     // 商城的图标（图 22885）
  private gift: HTMLCanvasElement | null = null;     // 积分商城页的礼盒装饰（图 24307）

  async init(assets: Assets) {
    const r = await assets.imageCanvas(GEM);
    if (!r) return;
    const [src] = r;
    this.on = src;
    const g = document.createElement("canvas");
    g.width = src.width; g.height = src.height;
    const c = g.getContext("2d")!;
    c.filter = "grayscale(1) brightness(0.55)";
    c.drawImage(src, 0, 0);
    this.off = g;
    const pr = await assets.imageCanvas(PARTNER);
    if (pr) this.partner = pr[0];
    const ar = await assets.imageCanvas(AUTO_BATTLE);
    if (ar) this.auto = ar[0];
    const fr = await assets.imageCanvas(FEATHER);
    if (fr) this.feather = fr[0];
    const cr = await assets.imageCanvas(CHAT);
    if (cr) this.chat = cr[0];
    const sr = await assets.imageCanvas(SHOP);
    if (sr) this.shop = sr[0];
    const gr = await assets.imageCanvas(GIFT);
    if (gr) this.gift = gr[0];
  }

  /** 画在 (cx, cy) 置中；on 为自动遇敌的开关状态。返回这一帧有没有被点下 */
  frame(ui: Ui, cx: number, cy: number, on: boolean, id: string): boolean {
    const img = (on ? this.on : this.off) ?? this.on;
    const x1 = cx - 24, y1 = cy - 24, x2 = cx + 24, y2 = cy + 24; // 45×46 的图标，热区略大于图
    const hover = ui.hitBox(x1, y1, x2, y2, id, false);
    if (img) ui.pic(img, Math.round(cx - img.width / 2), Math.round(cy - img.height / 2));
    if (hover) ui.box(x1, y1, x2, y2, boxColor(), false);
    return ui.clicked(id);
  }

  /** 强力伴侣的钮（愿藏娃娃的图标）。返回这一帧有没有被点下 */
  partnerFrame(ui: Ui, cx: number, cy: number, id: string): boolean {
    const img = this.partner;
    if (!img) return false;
    const x1 = cx - 24, y1 = cy - 24, x2 = cx + 24, y2 = cy + 24;
    const hover = ui.hitBox(x1, y1, x2, y2, id, false);
    ui.pic(img, Math.round(cx - img.width / 2), Math.round(cy - img.height / 2));
    if (hover) ui.box(x1, y1, x2, y2, boxColor(), false);
    return ui.clicked(id);
  }

  /** 羽毛传送的钮（精灵的羽毛的图标）。返回这一帧有没有被点下 */
  featherFrame(ui: Ui, cx: number, cy: number, id: string): boolean {
    const img = this.feather;
    if (!img) return false;
    const x1 = cx - 24, y1 = cy - 24, x2 = cx + 24, y2 = cy + 24;
    const hover = ui.hitBox(x1, y1, x2, y2, id, false);
    ui.pic(img, Math.round(cx - img.width / 2), Math.round(cy - img.height / 2));
    if (hover) ui.box(x1, y1, x2, y2, boxColor(), false);
    return ui.clicked(id);
  }

  /** 聊天记录的钮（皇后写的信的图标）。返回这一帧有没有被点下 */
  chatFrame(ui: Ui, cx: number, cy: number, id: string): boolean {
    const img = this.chat;
    if (!img) return false;
    const x1 = cx - 24, y1 = cy - 24, x2 = cx + 24, y2 = cy + 24;
    const hover = ui.hitBox(x1, y1, x2, y2, id, false);
    ui.pic(img, Math.round(cx - img.width / 2), Math.round(cy - img.height / 2));
    if (hover) ui.box(x1, y1, x2, y2, boxColor(), false);
    return ui.clicked(id);
  }

  /** 商城的钮（图 22885 的图标）。返回这一帧有没有被点下 */
  shopFrame(ui: Ui, cx: number, cy: number, id: string): boolean {
    const img = this.shop;
    if (!img) return false;
    const x1 = cx - 24, y1 = cy - 24, x2 = cx + 24, y2 = cy + 24;
    const hover = ui.hitBox(x1, y1, x2, y2, id, false);
    ui.pic(img, Math.round(cx - img.width / 2), Math.round(cy - img.height / 2));
    if (hover) ui.box(x1, y1, x2, y2, boxColor(), false);
    return ui.clicked(id);
  }

  /** 商城图标（图 22885）：积分商城页的占位装饰用的是礼盒图（24307），见 giftIcon */
  shopIcon(): HTMLCanvasElement | null { return this.shop; }

  /** 礼盒图（24307，"#元旦礼包"的图标）：积分商城页的占位装饰 */
  giftIcon(): HTMLCanvasElement | null { return this.gift; }

  /** 自动战斗的钮（合成投掷斧头3的图标）：彩色 = 开、灰化 = 关。返回这一帧有没有被点下 */
  autoFrame(ui: Ui, cx: number, cy: number, on: boolean, id: string): boolean {
    const img = this.auto;
    if (!img) return false;
    // 灰化版本按需生成一次（合成投掷斧头3 本身是灰色的，灰版把它调得更暗些）
    if (on) {
      const x1 = cx - 24, y1 = cy - 24, x2 = cx + 24, y2 = cy + 24;
      const hover = ui.hitBox(x1, y1, x2, y2, id, false);
      ui.pic(img, Math.round(cx - img.width / 2), Math.round(cy - img.height / 2));
      if (hover) ui.box(x1, y1, x2, y2, boxColor(), false);
      return ui.clicked(id);
    }
    if (!this.autoOff) {
      const g = document.createElement("canvas");
      g.width = img.width; g.height = img.height;
      const c = g.getContext("2d")!;
      c.filter = "grayscale(1) brightness(0.55)";
      c.drawImage(img, 0, 0);
      this.autoOff = g;
    }
    const x1 = cx - 24, y1 = cy - 24, x2 = cx + 24, y2 = cy + 24;
    const hover = ui.hitBox(x1, y1, x2, y2, id, false);
    ui.pic(this.autoOff, Math.round(cx - img.width / 2), Math.round(cy - img.height / 2));
    if (hover) ui.box(x1, y1, x2, y2, boxColor(), false);
    return ui.clicked(id);
  }

  private autoOff: HTMLCanvasElement | null = null;
}

export const gem = new GemButton();
