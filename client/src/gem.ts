// 右下角浮动的恶魔宝石（额外新功能）：图标用的是道具"恶魔宝石"的图标号 24702
// （itemset6 里 ID=20129、Image=24702，原版 ITEM_useDeathcounter 原地遇敌的道具）。
// 灰色 = 自动遇敌关着，彩色亮起 = 自动遇敌开着，点一下切换并有聊天提示。
// 地图画面与战斗画面都画；战斗里点了等回到地图再开始走。
import { boxColor, type Ui } from "./ui.ts";
import type { Assets } from "./assets.ts";

const GEM = 24702;
// 强力伴侣（额外新功能）：图标用的是道具"愿藏娃娃"的图标号 24316（itemset 里 ID=2613、Image=24316）
const PARTNER = 24316;

/** 画的位置（置中）：右下角偏左（手机好按），地图上是聊天 ◆ 钮（778,473）的左上方，战斗里也不压指令面板 */
export const GEM_POS: [number, number] = [742, 444];
/** 强力伴侣画在恶魔宝石的正上方 */
export const PARTNER_POS: [number, number] = [742, 444 - 56];

class GemButton {
  private on: HTMLCanvasElement | null = null;   // 开：彩色
  private off: HTMLCanvasElement | null = null;  // 关：灰化
  private partner: HTMLCanvasElement | null = null;  // 强力伴侣的图标（愿藏娃娃）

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
}

export const gem = new GemButton();
