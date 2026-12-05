// 羽毛传送面板（额外新功能，原版没有）：右下角"精灵的羽毛"按钮打开，仿 GM 指令窗口的样式。
// 上面一排两个分类：练级（默认，练级点按低 / 中 / 高三个等级段分组，每行标注适合的级别）、
// 村庄（常用村庄的传送链接，渔村排第一）。点一个链接就送 WarpPanel（服务端按白名单传送），
// 然后关掉面板；Esc / 关闭钮收起。
import { FONT, measure, type Ui } from "./ui.ts";

export interface WarpHost {
  ui: Ui;
  send(target: string): void;      // WarpPanel（服务端的白名单 key）
  chat(text: string): void;        // 本地的提示（服务端也会回一句）
  esc(): boolean;                  // Esc 按着（关窗口）
}

// 目的地清单：[key（服务端 warpSpots 的）, 显示文字, 适合级别]。
const LEVEL_TAB = "练级";
const TOWN_TAB = "村庄";
const LEVEL_GROUPS: { title: string; links: [string, string, string][] }[] = [
  { title: "低等级（1～40）", links: [
    ["lv.keao", "柯奥山小洞窟", "1-15"],
    ["lv.abu", "阿布的洞窟（地下1楼）", "15-20"],
    ["lv.haidi", "奇努伊海底通路", "25-45"],
  ] },
  { title: "中等级（40～80）", links: [
    ["lv.wubr1", "五兄弟洞窟（1楼入口）", "45-60"],
    ["lv.wubr6", "五兄弟洞窟（6楼灰龙点）", "45-60"],
    ["lv.kuang", "北吉鲁矿山", "约80"],
    ["lv.caishi", "吉鲁采石场", "55-61"],
    ["lv.fengcheng", "亚伊欧城区（立杜鲁斯）", "65-75"],
  ] },
  { title: "高等级（80以上、转生后）", links: [
    ["lv.kaila100", "凯菈村北边（玛斯贝卡）", "100-110"],
    ["lv.kaila", "凯菈村附近（蒙哥拉斯）", "100-125"],
    ["lv.bola", "五十年前的波拉岛", "95-120"],
    ["lv.kaila", "凯菈村附近", "100-125"],
  ] },
];
const TOWN_LINKS: [string, string][] = [
  ["town.yu", "玛丽娜丝渔村"],
  ["town.sam", "萨姆吉尔村"],
  ["town.jiajia", "加加村"],
  ["town.kalu", "卡鲁它那村"],
  ["town.keao", "柯奥村"],
  ["town.keerke", "柯尔克村"],
  ["town.huote", "霍特尔村"],
  ["town.katan", "卡坦村"],
  ["town.tamu", "塔姆塔姆村"],
  ["town.duoduo", "多多村"],
  ["town.wulu", "乌鲁力村"],
  ["town.qikaka", "奇喀喀村"],
  ["town.dana", "达那村"],
  ["town.qinuyi", "奇努伊村"],
  ["town.mengda", "蒙达村"],
  ["town.yidian", "伊甸园"],
  ["dgn.tarta", "塔耳塔地城入口"],
  ["dgn.tartaSE", "塔耳塔地城·东南区"],
  ["dgn.tartaNE", "塔耳塔地城·东北区"],
  ["dgn.tartaNW", "塔耳塔地城·西北区"],
  ["dgn.tartaSW", "塔耳塔地城·西南区"],
  ["dgn.tartaC", "塔耳塔地城·中央区"],
  ["town.huo", "弗烈顿火城"],
  ["town.feng", "亚伊欧风城"],
  ["town.nike", "尼克斯水城"],
];

const W = 6, H = 9; // 384×432：练级页三个等级段一行放不下
const ROW = 20;
const TOWN_ROWS = 9; // 村庄页一屏几行（多的翻页）
const LV_RIGHT = 24; // 练级页"适合级别"靠右对齐（离窗口右缘的边距），名字再长也不会和它叠

// 转生页：MM 转宠（宠物转生）的素材点。上半是打四原石的试炼洞窟（精灵王-白○○灵75），
// 下半是四大洞窟一楼——带专属灵项链遇灵兽人龙打四灵石（绿/蓝/红/黄人龙，60 级，红人龙攻高小心翻车）。
const ORE_TAB = "转生";
const ORE_LINKS: [string, string, string][] = [
  ["ore.60308", "试炼洞窟第一层", "入口"],
  ["ore.60309", "试炼洞窟二层（地原石）", "75级"],
  ["ore.60310", "试炼洞窟三层（水原石）", "75级"],
  ["ore.60311", "试炼洞窟四层（火原石）", "75级"],
  ["ore.60047", "地下秘密通道（风原石）", "75级"],
];
const SPIRIT_LINKS: [string, string, string][] = [
  ["ore.liuli", "琉璃洞窟（地灵石·绿人龙）", "地60"],
  ["ore.biqing", "碧青洞窟（水灵石·蓝人龙）", "水60"],
  ["ore.shenhong", "深红洞窟（火灵石·红人龙）", "火60"],
  ["ore.xuanhuang", "玄黄洞窟（风灵石·黄人龙）", "风60"],
];

// 材料页：矿区挖矿（额外新功能）。落点是矿区（10601）东南角的专属矿区，
// 每场战斗固定出 3 只骷髅龙（130-140 级）+ 2 只狂怒的海盗（120 级），只机率掉铜矿。
const MAT_TAB = "材料";
const MAT_LINKS: [string, string, string][] = [
  ["mat.kuang", "矿区挖矿（铜矿）", "120-140"],
];

export class WarpWindow {
  open = false;
  private tab = LEVEL_TAB;
  private page = 0;
  private host: WarpHost;

  constructor(host: WarpHost) { this.host = host; }

  toggle() { this.open = !this.open; if (this.open) this.tab = LEVEL_TAB; }

  close() { this.open = false; }

  /** 别的窗口的 DOM 输入框没有；打开时照 GM 窗口把整个窗口的范围报给 rects（名字不画在窗口下面） */
  frame(rects: [number, number, number, number][]) {
    if (!this.open) return;
    const ui = this.host.ui;
    if (this.host.esc()) { this.close(); return; }
    const x = (800 - W * 64) / 2, y = (600 - H * 48) / 2;
    ui.window(x, y, W, H, "warp-wnd");
    rects.push([x, y, x + W * 64, y + H * 48]);
    ui.text(x + W * 32 - 32, y + 16, "精灵的羽毛", FONT.YELLOW);
    // 分类
    let tx = x + 28;
    for (const g of [LEVEL_TAB, TOWN_TAB, ORE_TAB, MAT_TAB]) {
      const on = g === this.tab;
      if (ui.text(tx, y + 44, g, on ? FONT.YELLOW : FONT.AQUA, `warp-g-${g}`) && !on) {
        this.tab = g;
        this.page = 0;
        return;
      }
      if (on) ui.box(tx - 4, y + 60, tx + measure(g) + 4, y + 62, "#ffd84a", true);
      tx += measure(g) + 24;
    }
    ui.box(x + 24, y + 66, x + W * 64 - 24, y + 67, "rgba(255,255,255,0.25)", true);
    if (this.tab === TOWN_TAB) this.townFrame(x, y);
    else if (this.tab === ORE_TAB) this.oreFrame(x, y);
    else if (this.tab === MAT_TAB) this.matFrame(x, y);
    else this.levelFrame(x, y);
    if (ui.text(x + W * 32 - 28, y + H * 48 - 36, "关　闭", FONT.AQUA, "warp-close")) this.close();
  }

  /** 练级页：三个等级段各一个小标题，下面是练级点（右边标注适合的级别） */
  private levelFrame(x: number, y: number) {
    const ui = this.host.ui;
    // "适合级别"和各级别数字都贴右缘对齐：左边名字列不管多长都叠不到它
    const lvX = (t: string) => x + W * 64 - LV_RIGHT - measure(t);
    ui.text(lvX("适合级别"), y + 76, "适合级别", FONT.GRAY);
    let ly = y + 102;
    for (const g of LEVEL_GROUPS) {
      ui.text(x + 28, ly, g.title, FONT.AQUA);
      ly += ROW;
      for (const [key, name, lv] of g.links) {
        if (ui.text(x + 40, ly, `· ${name}`, FONT.WHITE, `warp-${key}`)) this.go(key, name);
        if (ui.hovered(`warp-${key}`)) this.host.ui.bottomLine = `${name}（适合 ${lv} 级）：点这里传送过去。`;
        ui.text(lvX(lv), ly, lv, FONT.YELLOW);
        ly += ROW;
      }
      ly += 6;
    }
  }

  /** 村庄页：一屏 TOWN_ROWS 行，多的翻页 */
  private townFrame(x: number, y: number) {
    const ui = this.host.ui;
    const links = TOWN_LINKS;
    ui.text(x + 28, y + 76, "点村庄的名字就传送过去。", FONT.GRAY);
    const pages = Math.max(1, Math.ceil(links.length / TOWN_ROWS));
    this.page = Math.min(this.page, pages - 1);
    links.slice(this.page * TOWN_ROWS, (this.page + 1) * TOWN_ROWS).forEach(([key, name], i) => {
      if (ui.text(x + 28, y + 102 + i * ROW, `· ${name}`, FONT.WHITE, `warp-${key}`)) this.go(key, name);
    });
    const by = y + 102 + TOWN_ROWS * ROW + 4;
    ui.text(x + 28, by, `${links.length} 个村庄  第 ${this.page + 1} / ${pages} 页`, FONT.AQUA);
    if (this.page > 0 && ui.text(x + 240, by, "◀上一页", FONT.YELLOW, "warp-prev")) this.page--;
    if (this.page < pages - 1 && ui.text(x + 304, by, "下一页▶", FONT.YELLOW, "warp-next")) this.page++;
  }

  /** 转生页：上半打四原石的试炼洞窟，下面是打四灵石的四大洞窟一楼（右边标注适合级别） */
  private oreFrame(x: number, y: number) {
    const ui = this.host.ui;
    ui.text(x + 28, y + 76, "宠物转生素材：四原石与四灵石。", FONT.GRAY);
    let ly = y + 102;
    for (const [key, name, lv] of ORE_LINKS) {
      if (ui.text(x + 40, ly, `· ${name}`, FONT.WHITE, `warp-${key}`)) this.go(key, name);
      if (ui.hovered(`warp-${key}`)) this.host.ui.bottomLine = `${name}（${lv}）：点这里传送过去。`;
      ui.text(x + W * 64 - LV_RIGHT - measure(lv), ly, lv, FONT.YELLOW);
      ly += ROW;
    }
    ly += 6;
    ui.text(x + 28, ly, "四大灵石（带专属灵项链遇灵兽；宠防御人输出，深红攻高小心）", FONT.AQUA);
    ly += ROW;
    for (const [key, name, lv] of SPIRIT_LINKS) {
      if (ui.text(x + 40, ly, `· ${name}`, FONT.WHITE, `warp-${key}`)) this.go(key, name);
      if (ui.hovered(`warp-${key}`)) this.host.ui.bottomLine = `${name}（${lv}）：点这里传送过去。`;
      ui.text(x + W * 64 - LV_RIGHT - measure(lv), ly, lv, FONT.YELLOW);
      ly += ROW;
    }
  }

  /** 材料页：矿区挖矿（固定出骷髅龙×3 + 狂怒的海盗×2，掉铁·铜矿） */
  private matFrame(x: number, y: number) {
    const ui = this.host.ui;
    ui.text(x + 28, y + 76, "打这些怪掉金属系的矿石材料。", FONT.GRAY);
    let ly = y + 102;
    for (const [key, name, lv] of MAT_LINKS) {
      if (ui.text(x + 40, ly, `· ${name}`, FONT.WHITE, `warp-${key}`)) this.go(key, name);
      if (ui.hovered(`warp-${key}`)) this.host.ui.bottomLine = `${name}（${lv}）：点这里传送过去。`;
      ui.text(x + W * 64 - LV_RIGHT - measure(lv), ly, lv, FONT.YELLOW);
      ly += ROW;
    }
    ly += 6;
    ui.text(x + 28, ly, "矿区深处：骷髅龙×3（130-140级）+ 狂怒的海盗×2（120级）", FONT.AQUA);
    ly += ROW;
    ui.text(x + 40, ly, "每只 0.4% 机率掉落铜矿", FONT.WHITE);
    ly += ROW;
    ui.text(x + 40, ly, "炼成铜块后可在火城加工铜铠·铜兜", FONT.GRAY);
  }

  /** 传送：发给服务端（战斗中服务端会拒绝），提示并收起面板 */
  private go(key: string, name: string) {
    this.host.chat(`乘着精灵的羽毛飞向${name}…`, FONT.YELLOW);
    this.host.send(key);
    this.close();
  }
}
