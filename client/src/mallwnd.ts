// 商城窗口（额外新功能，原版没有）：右下角的商城按钮打开，仿羽毛传送面板的样式。
// 上面一排两个 tab：石币商城（0 石币领豪华船生鱼片）、积分商城（福利lv5弓 30 天 10 积分）。
// 点"购买"送 MallBuy（服务端按白名单发货，石币页扣石币、积分页扣账号积分），Esc / 关闭钮收起。
import { FONT, measure, type Ui } from "./ui.ts";

export interface MallHost {
  ui: Ui;
  gold(): number;                  // 身上的石币
  points(): number;                // 账号积分（同账号的角色共用，PointInfo）
  buy(item: number): void;         // MallBuy（服务端按白名单发货）
  confirm(text: string, then: (yes: boolean) => void): void; // 二次确认弹窗（app.confirm）
  chat(text: string): void;        // 本地的提示（服务端也会回一句）
  esc(): boolean;                  // Esc 按着（关窗口）
  icon(): HTMLCanvasElement | null; // 积分商城页的礼盒装饰（图 24307）
}

const COIN_TAB = "石币商城";
const POINT_TAB = "积分商城";

// 石币商城的商品清单：[道具号（服务端 mallGoods 的）, 显示名, 价格文字]
const COIN_GOODS: [number, string, string][] = [
  [12808, "豪华船生鱼片", "0 石币"],
  [2172, "PK用气力回复药", "气力100前后回复"],
  [2173, "PK用耐久力回复药", "耐久力800前后回复"],
  [2174, "PK用豪华船生鱼片", "耐500回复（我方全体）"],
  [2175, "PK用麻辣什锦火锅", "沉默状态回复（全体）"],
  [2176, "PK用威鲁护身符1", "魅+1，守护精灵（装备）"],
  [2177, "PK用阿西美拉护身符1", "魅+1，光之精灵（装备）"],
  [2178, "PK用美丽尼亚护身符1", "魅+1，镜之精灵（装备）"],
  [2179, "PK用缪雷金币", "魅+5，极光的精灵（装备）"],
  [2180, "PK用阿鲁帖拉金币", "魅+5，彩虹的精灵（装备）"],
  [2181, "PK用阿萨Lv5金币", "魅+5，大地的精灵Lv5（装备）"],
  [2182, "PK用阿昆尼斯Lv5金币", "魅+5，水的精灵Lv5（装备）"],
  [2183, "PK用芙雷美雅Lv5金币", "魅+5，火炎的精灵Lv5（装备）"],
  [2184, "PK用温蒂妮Lv5的金币", "魅+5，疾风的精灵Lv5（装备）"],
  [2185, "PK用西鲁菲雅Lv2护身符", "魅+1，高等净化精灵Lv2（装备）"],
];

// 积分商城的商品清单（服务端 mallGoods 里 Coin=false 的）
const POINT_GOODS: [number, string, string][] = [
  [2547, "79级玛蕾菲雅 1405血/256攻/256防/199敏（转生用）", "5 积分"],
  [24151, "福利lv5弓（30天）", "10 积分"],
  [32810, "年兽礼盒（随机一只年兽）", "10 积分"],
  [2240, "宠技罐头·撕裂伤口1", "50 积分"],
  [33224, "斑尼迪克骑乘证明（双击学骑）", "10 积分"],
];

// 高成长宠物系列（79 级满属性发货）：名字带成长与属性，一行一个
const POINT_PETS: [number, string, string][] = [
  [33024, "零氪核凸怪（5.5成长）", "1 积分"],
  [3104, "6.0成长 水10 邦司凉朵", "12 积分"],
  [3102, "5.8成长 火1风9 斑尼迪克", "12 积分"],
  [2546, "6.2成长 火5风5 六转机械人龙", "18 积分"],
  [18049, "6.4成长 风10 风暴", "25 积分"],
  [20025, "6.5成长 地5水5 Rebirth艾迪希洛", "35 积分"],
  [1610, "6.8成长 水10 佩鲁夏", "50 积分"],
];

const W = 9, H = 9; // 576×432（石币页 14 个商品：名字 + 效果说明 + 购买三列不重叠；积分页 4 个商品每个独占两行）
const ROW = 20;

const POINT_PAGE = 7; // 积分页每页商品数（每个占两行）；多了翻页

export class MallWindow {
  open = false;
  private tab = COIN_TAB;
  private page = 0; // 积分页的页码
  private host: MallHost;

  constructor(host: MallHost) { this.host = host; }

  toggle() { this.open = !this.open; if (this.open) { this.tab = COIN_TAB; this.page = 0; } }

  close() { this.open = false; }

  /** 别的窗口的 DOM 输入框没有；打开时照羽毛面板把整个窗口的范围报给 rects */
  frame(rects: [number, number, number, number][]) {
    if (!this.open) return;
    const ui = this.host.ui;
    if (this.host.esc()) { this.close(); return; }
    const x = (800 - W * 64) / 2, y = (600 - H * 48) / 2;
    ui.window(x, y, W, H, "mall-wnd");
    rects.push([x, y, x + W * 64, y + H * 48]);
    ui.text(x + W * 32 - 32, y + 16, "商城", FONT.YELLOW);
    // 分类
    let tx = x + 28;
    for (const g of [COIN_TAB, POINT_TAB]) {
      const on = g === this.tab;
      if (ui.text(tx, y + 44, g, on ? FONT.YELLOW : FONT.AQUA, `mall-g-${g}`) && !on) {
        this.tab = g;
        return;
      }
      if (on) ui.box(tx - 4, y + 60, tx + measure(g) + 4, y + 62, "#ffd84a", true);
      tx += measure(g) + 24;
    }
    ui.box(x + 24, y + 66, x + W * 64 - 24, y + 67, "rgba(255,255,255,0.25)", true);
    if (this.tab === POINT_TAB) this.pointFrame(x, y);
    else this.coinFrame(x, y);
    if (ui.text(x + W * 32 - 28, y + H * 48 - 36, "关　闭", FONT.AQUA, "mall-close")) this.close();
  }

  /** 石币商城页：商品清单（名字 + 效果说明），点"购买"发货；下面标注身上的石币 */
  private coinFrame(x: number, y: number) {
    const ui = this.host.ui;
    ui.text(x + 28, y + 76, `身上的石币：${this.host.gold()}`, FONT.GRAY);
    let ly = y + 102;
    for (const [item, name, desc] of COIN_GOODS) {
      if (ui.text(x + 40, ly, `· ${name}`, FONT.WHITE, `mall-${item}`)) this.buy(item, name, "0 石币");
      if (ui.hovered(`mall-${item}`)) this.host.ui.bottomLine = `${name}（${desc}）：0 石币，点「购买」领到道具栏。`;
      ui.text(x + W * 64 - 310, ly, desc, FONT.GRAY);
      if (ui.text(x + W * 64 - 66, ly, "购买", FONT.YELLOW, `mall-b-${item}`)) this.buy(item, name, "0 石币");
      if (ui.hovered(`mall-b-${item}`)) this.host.ui.bottomLine = `${name}（${desc}）：0 石币，点「购买」领到道具栏。`;
      ly += ROW;
    }
  }

  /** 积分商城页：每个商品独占两行（名字一行、价格 + 购买一行），点"购买"按积分扣（账号共用）；多了翻页 */
  private pointFrame(x: number, y: number) {
    const ui = this.host.ui;
    ui.text(x + 28, y + 76, `我的积分：${this.host.points()}`, FONT.GRAY);
    const all = [...POINT_GOODS, ...POINT_PETS];
    const pages = Math.max(1, Math.ceil(all.length / POINT_PAGE));
    if (this.page >= pages) this.page = pages - 1;
    let ly = y + 102;
    for (const [item, name, price] of all.slice(this.page * POINT_PAGE, (this.page + 1) * POINT_PAGE)) {
      if (ui.text(x + 40, ly, `· ${name}`, FONT.WHITE, `mall-${item}`)) this.buy(item, name, price);
      if (ui.hovered(`mall-${item}`)) this.host.ui.bottomLine = `${name}（${price}）：点「购买」扣积分发到宠物栏。`;
      ly += ROW;
      ui.text(x + 52, ly, price, FONT.YELLOW);
      if (ui.text(x + W * 64 - 96, ly, "购买", FONT.YELLOW, `mall-b-${item}`)) this.buy(item, name, price);
      if (ui.hovered(`mall-b-${item}`)) this.host.ui.bottomLine = `${name}（${price}）：点「购买」扣积分发到宠物栏。`;
      ly += ROW + 4;
    }
    if (pages > 1) { // 翻页：◀ 页码 ▶（画在关闭按钮左边）
      const py = y + H * 48 - 36;
      if (ui.text(x + W * 32 - 140, py, "◀", FONT.AQUA, "mall-pg-prev")) this.page = (this.page + pages - 1) % pages;
      ui.text(x + W * 32 - 116, py, `${this.page + 1}/${pages}`, FONT.GRAY);
      if (ui.text(x + W * 32 - 80, py, "▶", FONT.AQUA, "mall-pg-next")) this.page = (this.page + 1) % pages;
    }
  }

  /** 购买：积分商城先弹确认框（积分扣了不退，防误点），确定后才发给服务端（战斗中服务端会拒绝）；窗口不收起，可以继续买 */
  private buy(item: number, name: string, price: string) {
    if (this.tab === POINT_TAB) {
      this.host.confirm(`确定要花${price}购买${name}吗？`, (yes) => {
        if (!yes) return;
        this.host.chat(`购买${name}…`, FONT.YELLOW);
        this.host.buy(item);
      });
      return;
    }
    this.host.chat(`购买${name}…`, FONT.YELLOW);
    this.host.buy(item);
  }
}
