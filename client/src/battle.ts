// 战斗画面，按原客户端的语义实现：
//   战斗背景    battlemap.cpp ReadBattleMap：battleNN.sab（"SAB " + 20×20 地块图号，BE u16），斜向铺开
//   站位        oft.cpp oft_test：己方在右下、敌方在左上，每排 5 人，monster_place_no 决定中间优先
//   指令面板    battlemenu.cpp BattleMenuProc：CG_BTL_BUTTON_*，从右侧滑入；选攻击后点目标（BattleTargetSelect）
//   倒数        BattleCntDownDisp：CG_CNT_DOWN_0..9，30 秒
//   血条        HpMeterDisp：己方头顶的 CG_BATTLE_BAR_*，绿线 HP、黄线 MP
//   伤害数字    damage_num：红色数字上浮；Miss / Guard / Escape 等用 CG_ICON_*
//   命中特效    set_hit_mark：CG_HIT_MARK_22（被防御时 _12）三帧递减；会心一击放出 5 个 CG_HIT_MARK_01 火花
//   异常状态    头顶 64 像素处的状态动画（SPR_poison / shock / sleep / stone / drunk / conf）
//   偷袭        SurprisalDisp：" 遭敌偷袭 " / "出其不意的攻击"
//   自动战斗    系统菜单的"自动战斗"（原版 AI_SELECT）：照"战斗设定"补血、复活、补气、攻击或逃跑（ai.ts）
// 每回合服务端给出按速度排好的行动列表（BattleTurn），这里按顺序播放：
// 攻击者走到目标面前 → 攻击动画 → 在动画的命中帧（事件 10000..10099）让目标受伤 / 闪避 → 走回原位；连击时中途不走回去。

import { ANIM, findAction, type AnimAction, type Assets } from "./assets.ts";
import { sfx, setSfx } from "./audio.ts";
import type { BattleEvent, BattleFighter, InvItem, PetInfo, S2CBattleEnd, S2CBattleJoin, S2CBattleStart, S2CBattleTurn, S2CInventory, S2CPets } from "./proto.gen.ts";
import { battleItems } from "./items.ts";
import { album } from "./album.ts";
import type { AiSettings } from "./ai.ts";
import { smartChoose, type AiMemory, type SmartFighter } from "./aismart.ts";
import { FONT, SCENE_X0, SCENE_X1, SYS, boxColor, measure, wrapBytes, type Ui } from "./ui.ts";
import { gem, GEM_POS, AUTO_POS } from "./gem.ts";

const CG = {
  BTN_ATTACK: 25100, BTN_JUJUTU: 25102, BTN_CAPTURE: 25104, BTN_HELP: 25106, BTN_GUARD: 25108,
  BTN_ITEM: 25110, BTN_PET: 25112, BTN_ESCAPE: 25114, BTN_BASE: 25116, BTN_CROSS: 25117,
  PET_BTN_BASE: 25140, PET_BTN_WAZA: 25141, PET_BTN_CANCEL: 25143,
  PET_WAZA_WND: 26130, PET_WAZA_BAR_1: 26131, CLOSE_BTN: 26042, // directdraw.cpp SetAnimTbl 的 8 位图分支
  CNT_DOWN_0: 25900,
  BAR_PLAYER: 26019, BAR_PET: 26014,
  ICON_MISS: 26504, ICON_FAIL: 26505, ICON_GET: 26506, ICON_COUNTER: 26507, ICON_NO: 26509, ICON_GUARD: 26510,
  ICON_ESCAPE: 26511, ICON_CAPTURE: 26512, ICON_LEAVE: 26513, ICON_GUARD_BREAK: 26514, ICON_COME_ON: 26501, ICON_GO: 26502,
  HIT_MARK_00: 25500, HIT_MARK_01: 25501, HIT_MARK_10: 25502, HIT_MARK_12: 25504, HIT_MARK_20: 25505, HIT_MARK_22: 25507,
};
// 异常状态动画（oft.cpp set_single_jujutsu），下标为状态编号 1 毒 2 麻 3 眠 4 石 5 醉 6 乱 7 虚 8 剧 9 障 10 默
const STATUS_SPR = [0, 100555, 100551, 100553, 100550, 100552, 100554, 101420, 101417, 101421, 101419];
const ST_NOCAST = 10;
// 咒术（battlemenu.cpp BattleButtonJujutsu）：窗口 MakeWindowDisp(520, 140, 271, 281)（_NEW_WIN_POS_，不平移），底图 CG_JUJUTU_WND
const JUJUTU = { WND: 26068, X: 520, Y: 140, W: 271, H: 281, EFFECT_USER: 100600 };
// MAGIC_TARGET_*（magic.h）与 MAGIC_FIELD_MAP
const M_MYSELF = 0, M_OTHER = 1, M_ALLMYSIDE = 2, M_ALLOTHERSIDE = 3, M_ALL = 4, M_WHOLEOTHERSIDE = 8, M_SINGLE = 9, M_ONE_ROW = 10, M_ALL_ROWS = 11;
const MAGIC_FIELD_MAP = 2;
const ITEM_EFFECT_USER = 100612; // SPR_item3
const ELEM = ["", "地", "水", "火", "风"];
// 换宠物（BattleButtonPet）：MakeWindowDisp(520, 160, 271, 281)（不平移），底图 CG_BTL_PET_CHANGE_WND，收回钮 CG_BTL_PET_RETURN_BTN
const PETCHG = { WND: 26040, RETURN_BTN: 26041, X: 520, Y: 160, W: 271, H: 281 };
const ATR_ICONS: [number, number][] = [[25120, 25122], [25123, 25125], [25126, 25128], [25129, 25131]]; // CG_ATR_ICON_*_BIG / _SML

// oft.cpp 的站位：四排的起点与间距（800×600 模式，己方加了 DISPLACEMENT）
const ROWS: [number, number, number, number][] = [
  [613, 552, 32, -24],  // 0..4  己方人物
  [453, 528, 64, -48],  // 5..9  己方宠物
  [37, 198, 32, -24],   // 10..14 敌方后排
  [69, 298, 64, -48],   // 15..19 敌方前排
];
const PLACE = [2, 1, 3, 0, 4, 7, 6, 8, 5, 9, 12, 11, 13, 10, 14, 17, 16, 18, 15, 19]; // monster_place_no
function slotPos(slot: number): [number, number] {
  const place = PLACE[slot], row = Math.floor(place / 5), i = place % 5;
  const [x, y, dx, dy] = ROWS[row];
  return [x + dx * i, y + dy * i];
}

const HIT_EVENT = (e: number) => e >= 10000 && e < 10200; // 10000-10199 都是命中帧记号（101xx 是第二套，damageSe 会减 100）

/**
 * play_damage（oft.cpp 1097）：挨打的声音按攻击动画的命中帧记号（武器种类）：10000 空手 250、10001 爪 254、10002 斧 / 10003 棍 251、
 * 10004 枪 252、10005 弓 / 10006 投掷斧 没有、10007 咒术 254，其余 250；10100 以上（连击）先减 100。
 */
function damageSe(marker: number): number {
  const m = marker >= 10100 ? marker - 100 : marker;
  return ({ 10000: 250, 10001: 254, 10002: 251, 10003: 251, 10004: 252, 10005: 0, 10006: 0, 10007: 254 } as Record<number, number>)[m] ?? 250;
}
const FRAME = 1000 / 60;
/**
 * 战斗演出的速度倍数（额外新功能，rules.battleSpeed，和地图上的 walkSpeed 分开），BattleStart.speed 是它的百分比：
 * 走动（moveStep、walkStep）、走路与攻击等动作的动画（Fighter.frame）都按它加速；站立、倒地的循环动画照常速。
 */
let speedMul = 1;
const battleSpeed = () => speedMul;
/** 远程武器的飞行物（anim_tbl.h）：箭 CG_ARROW_00..15 按 32 方向的 crs/2 选图、影子 +20；碎石器 25785 / 影子 25786；投掷斧 SPR_ono / SPR_onokage。
 *  回力镖 SPR_boomerang 100502 在这套（和 8.0 的）客户端资源里都没有，照原版代码里留的备选改用投掷斧的图。 */
/** 光 / 镜 / 守挨打的记号（set_guard_mark）、攻击者头上的技能图示（set_damage_num 的图示型）、倒地的星星、属性反转、战场属性 */
const FX = { MIRROR: 100650, BARRIER: 100651, ABSORB: 100652, STAR: 100501, REVERSE: 100556, FIELD: 100600, ATR_ICON: 25131 };
const SKILL_ICON: Record<number, number> = { 1: 26514, 2: 101415, 3: 101403, 4: 101404, 5: 101402, 6: 101405, 7: 101408, 8: 101409, 9: 101407, 10: 101410, 11: 25869, 12: 101418 };
const MISSILE = { ARROW: 25630, STONE: 25785, STONE_SHADOW: 25786, AXE: 100504, AXE_SHADOW: 100505, BOOMERANG: 100502, SPEED: 32 };
const ANGRY = 8; // loadsprbin.h ANIM_ANGRY

// PETSKILL_TARGET_*（pet_skill.h）与 PETSKILL_FIELD_MAP
const T_MYSELF = 0, T_OTHER = 1, T_ALLMYSIDE = 2, T_ALLOTHERSIDE = 3, T_ALL = 4, T_NONE = 5, T_WITHOUTME = 6, T_WITHOUTMEANDPET = 7;
const FIELD_MAP = 2;

/** 屏幕上的方向 → 角色方向 0..7（等距投影下，屏幕向量换回格子向量再取方向） */
function dirToward(sx: number, sy: number): number {
  const gx = sx / 64 - sy / 48, gy = sx / 64 + sy / 48; // 反解 sx=(gx+gy)*32, sy=(gy-gx)*24
  const deg = (Math.atan2(gy, gx) * 180) / Math.PI - 135 + 22.5;
  return Math.floor((((deg % 360) + 360) % 360) / 45) & 7;
}

/** 战斗中的一个角色。动作播一次就停在最后一帧（死亡）或回到站立。 */
class Fighter {
  f: BattleFighter;
  x: number; y: number;      // 当前绘制位置
  homeX: number; homeY: number;
  dir: number;
  hp: number; mp: number;
  rideHp: number;           // 骑着的宠物的 HP（没骑为 0；落马后为 0）
  status = 0;
  dead = false; gone = false; hidden = false;
  fly: [number, number] | null = null; // 被击飞：每毫秒的位移，飞出画面就 gone（oft.cpp case 55）
  bounce: [number, number] | null = null; // flymode 必飞（fly=3）的撞墙反弹：撞到边缘后改成这个速度飞向斜后方
  spinAt = 0;            // 击飞途中一边飞一边转圈（捕捉演出那种转向）：上次转到第几方向的时刻
  shakeUntil = 0;        // 挨打后原地抖动到几时（hit stop：普通 8 帧、会心 / 反射 32 帧）
  motion: { phase: "back" | "wait" | "return"; from: [number, number]; to: [number, number]; at: number; ms: number } | null = null; // 击退 → 停 → 走回原位
  dying = false;         // 走回原位后才倒下（VCT_NO_DIE）
  deadAt = 0;            // 倒地动画开始的时刻（播完放星星与 SE 6）
  stars = false;         // 倒地后头上绕着星星（set_piyo_loop）
  reversed = false;      // 属性反转中（BR，头上 SPR_zokusei）
  private action = ANIM.STAND; private loop = true; private actAt = 0;
  private onHit: (() => void) | null = null; private hitDone = false;
  // 多段攻击：第一段走 onHit 结算，后面每段只做演出（挨打音效 + 火花），不重复扣血
  private onExtraHit: ((marker: number, isLast: boolean) => void) | null = null;
  private hitAt = new Set<number>();
  /** 当前动作是多段攻击（命中帧不止一个）：击退与倒地留到最后一段 */
  multiHit = false;
  /** 多段攻击的进度（0..1）：第几段命中，applyHit 按它把血条分摊着掉 */
  hitProgress = 0;
  /** 被多段攻击打之前的目标 HP（分摊血条用，最后一段清掉） */
  hitHpStart = 0;
  /** 多段攻击的总段数（伤害数字按它分摊，最后一段补余数） */
  hitTotal = 1;
  private lastFrame = -1;
  private lastAct: AnimAction | null = null; // lastFrame 是哪个动作的
  hitMarker = 10000; // 这次攻击动画的命中帧记号（ATR_HIT，挨打的声音按它选）
  private pauseAt = 0; private pauseMs = 0; // hit stop：攻击动画在命中帧定住几帧（oft.cpp case 2 的 ATR_HIT_STOP）
  /** 动画在 now 这一刻定住 ms 毫秒，之后从定住的那一格接着播 */
  freeze(now: number, ms: number) { this.pauseAt = now; this.pauseMs = ms; }
  walkFast = false; // 走过去时走路动画两倍速
  /** 不循环的动作已经播完、回到站立（或本来就在站立 / 循环的动作） */
  idle(assets: Assets, now: number): boolean {
    if (this.loop || this.action === ANIM.STAND) return true;
    const def = assets.anim(this.f.sprite), act = def && findAction(def, this.dir, this.action);
    if (!act || act.frames.length === 0) return true;
    return now - this.actAt - (this.pauseAt ? this.pauseMs : 0) >= act.frames.length * Math.max(1, act.ticks) * FRAME;
  }
  rect: [number, number, number, number] | null = null; // 上一帧画出的范围（点选目标用）

  constructor(f: BattleFighter) {
    this.f = f;
    [this.homeX, this.homeY] = slotPos(f.slot);
    this.x = this.homeX; this.y = this.homeY;
    this.dir = this.homeDir();
    this.hp = f.hp; this.mp = f.mp; this.rideHp = f.rideMaxHp > 0 ? f.rideHp : 0;
  }

  homeDir() { return this.f.slot < 10 ? 3 : 7; } // 己方朝左上，敌方朝右下

  play(action: number, now: number, loop = false, onHit: (() => void) | null = null) {
    this.action = action; this.loop = loop; this.actAt = now; this.onHit = onHit; this.hitDone = false; this.lastFrame = -1;
    this.hitAt.clear(); this.onExtraHit = null; // 每次起新动作都重置多段命中的记账
  }

  /** 多段攻击的后续命中帧：只播挨打音效与火花，不动伤害（第一段仍由 play 的 onHit 结算） */
  setExtraHit(fn: ((marker: number, isLast: boolean) => void) | null) { this.onExtraHit = fn; }

  frame(assets: Assets, now: number): [number, number, number] | null {
    if (this.pauseAt) {
      if (now < this.pauseAt + this.pauseMs) now = this.pauseAt;
      else { this.actAt += this.pauseMs; this.pauseAt = 0; }
    }
    if (this.f.sprite > 0 && this.f.sprite < 100000 && assets.anim(this.f.sprite) === null) {
      // 不是动画编号而是地图图号（矿石、药草、火山口等）：照原版 pattern.cpp 画那张静态图（realGetNo / realGetPos，
      // 位移在图像资料里，ui.image 会套上）；没有动作可播，命中帧直接触发。
      // 资源包里没有这张静态图也没有回退动画时这里什么都画不出来（空气怪），anim() 的回退表管不了它
      if (this.onHit && !this.hitDone) { this.hitDone = true; this.onHit(); }
      const idx = assets.tile(this.f.sprite);
      return idx === undefined ? null : [idx, 0, 0];
    }
    const def = assets.anim(this.f.sprite);
    if (!def) return null;
    let act: AnimAction | undefined = findAction(def, this.dir, this.action);
    if (!act || act.frames.length === 0) return null;
    const ms = Math.max(1, act.ticks) * FRAME / (this.walkFast && this.action === ANIM.WALK ? 2 : 1)
      / (this.action === ANIM.STAND || this.action === ANIM.DEAD ? 1 : battleSpeed());
    let i = Math.max(0, Math.floor((now - this.actAt) / ms)); // 动作可能在本帧稍后才开始（actAt 略大于 now）
    if (i >= act.frames.length) {
      if (this.onHit && !this.hitDone) { this.hitDone = true; this.onHit(); } // 没有命中帧的动作在结束时触发
      if (this.loop) i %= act.frames.length;
      else if (this.dead || this.action === ANIM.DEAD) i = act.frames.length - 1;
      else { this.play(ANIM.STAND, now, true); act = findAction(def, this.dir, ANIM.STAND)!; i = 0; }
    } else if (this.onHit) {
      // 多段攻击（帖拉所伊朵这类）：攻击动画里有好几个命中帧，第一段结算伤害，其余每段只放挨打音效与火花；
      // 击退与倒地留到最后一段（multiHit 由命中帧个数决定），否则第一下就把人打飞、后面全是空动作
      const hitIdx: number[] = [];
      for (let k = 0; k < act.frames.length; k++) if (HIT_EVENT(act.frames[k][3])) hitIdx.push(k);
      this.multiHit = hitIdx.length > 1;
      const lastHit = hitIdx.length ? hitIdx[hitIdx.length - 1] : -1;
      for (let k = 0; k <= i; k++) {
        const ev = act.frames[k][3];
        if (!HIT_EVENT(ev) || this.hitAt.has(k)) continue;
        this.hitAt.add(k);
        this.hitMarker = ev;
        this.hitTotal = hitIdx.length || 1;
        this.hitProgress = hitIdx.length ? (hitIdx.indexOf(k) + 1) / hitIdx.length : 1;
        if (!this.hitDone) { this.hitDone = true; this.onHit(); }
        else if (this.onExtraHit) this.onExtraHit(ev, k === lastHit);
      }
    }
    // 帧事件 1..9999 是音效（pattern.cpp），这一帧刚变成当前帧时放；画面帧率比动画慢时会跳过几帧，跳过的帧上的音效也补放
    // （刚开始播或同一个动作里往前走才补；循环回头只放当前这帧）
    const idx = Math.min(i, act.frames.length - 1);
    if (idx !== this.lastFrame || act !== this.lastAct) {
      const from = this.lastFrame < 0 || (act === this.lastAct && idx > this.lastFrame) ? this.lastFrame + 1 : idx; // 刚开始播（play 把 lastFrame 设成 -1）从第 0 帧补
      this.lastFrame = idx; this.lastAct = act;
      for (let k = from; k <= idx; k++) {
        const ev = act.frames[k][3];
        if (ev > 0 && ev < 10000) sfx(ev, this.x);
      }
    }
    const [img, fx, fy] = act.frames[idx];
    return img < 0 ? null : [img, fx, fy];
  }
}

/** 一个会随时间变化的小特效：浮起的数字 / 图示、命中火花 */
interface Fx { at: number; ms: number; draw(t: number, age: number): void; }

type Step = (now: number) => boolean; // 返回 true 表示这一步播完

export interface BattleHost {
  ui: Ui;
  assets: Assets;
  root: string; // 资源根目录（读 battlemap）
  sendHelp(on: boolean): void; // lssproto_HL_send
  captured(): void;            // 自己抓到宠物（放抓宠的音乐）
  send(kind: string, target: number, item?: number): void;
  sendPet(skill: number, target: number): void; // 宠物的指令（lssproto_B "W|技能|目标"，-1 为什么也不做）
  pets(): S2CPets | null;
  inventory(): S2CInventory;
  chat(text: string, color: string): void;
  auto(): boolean; // 是否开着自动战斗（含快速战斗：快速战斗也自动下指令）
  autoSetting(): boolean; // 自动战斗开关本身的状态（右下角斧头钮的亮 / 灰，与地图画面一致）
  toggleAuto(): void;       // 切换自动战斗（menus.toggleAuto，聊天提示开 / 关）
  aiSettings(): AiSettings; // 战斗设定（ai.ts）
  aiMemory(): AiMemory;     // 智能战斗学到的伤害（aismart.ts）
  myAtk(): number;          // 自己的攻击力（状态窗口的数字）
  place(): [number, number, number]; // 楼层、x、y（自动抓宠在楼层 500 的部分区域不动作）
  finish(end: S2CBattleEnd | null): void; // 战斗画面结束，回到地图（结果窗口画在地图上）
  quick(): boolean;         // 快速战斗：不画战斗画面（quickFrame），开战时决定
  names(): boolean;         // F11：头顶名字（BattleNameDisp）
  autoEncount(): boolean;   // 自动遇敌开着没有（右下角恶魔宝石的亮 / 灰）
  setAutoEncount(on: boolean): void;
}

export class BattleScreen {
  private host: BattleHost;
  private fighters = new Map<number, Fighter>();
  private me: number;
  private watch = false;         // 观战（BattleStart.watch）：没有指令面板，只看；"离开观战"送 BattleCommand leave
  private turnMs: number;
  private surprise: number;
  private tiles: Uint16Array | null = null;
  private startAt = performance.now();
  private queue: Step[] = [];
  private fx: Fx[] = [];
  private banner = { text: "", until: 0 }; // 技能名（原版 p_kanji 在画面上方显示技能名）
  private menuAt = 0;            // 指令面板出现的时刻；0 表示不显示
  private deadline = 0;          // 本回合倒数结束的时刻
  private selecting = false;     // 选目标中
  private itemMenu = false;      // 道具选单（BattleButtonItem）
  // 上回合按的按钮（battleButtonBak2：攻击 / 捕捉下回合直接选目标、咒术直接开窗口）与宠物选好的技能格（battleWazaTargetBak）。
  // 原版只记在这一场里；这里存进 localStorage（sa.battle.<角色名>），下一场战斗也沿用
  private mem = { lastButton: "attack", petSkill: -1 };
  private memKey = "";
  private get lastButton() { return this.mem.lastButton; }
  private set lastButton(v: string) { this.mem.lastButton = v; this.saveMem(); }
  private get petSkill() { return this.mem.petSkill; }
  private set petSkill(v: number) { this.mem.petSkill = v; this.saveMem(); }
  private saveMem() {
    try { if (this.memKey) localStorage.setItem(this.memKey, JSON.stringify(this.mem)); } catch { /* 无痕模式等存不了就算了 */ }
  }
  private capturing = false;     // 选目标是为了捕捉（BATTLE_CAPTURE）
  private magicMenu = false;     // 咒术窗口（BattleButtonJujutsu）
  private itemPick: InvItem | null = null; // 选好的道具，选目标中
  private petChange = false;     // 换宠物的窗口（BattleButtonPet）
  private magicItem: { m: InvItem; which: 1 | 2 } | null = null; // 选好的咒术（BattleJujutuNo），选目标中；which 2 是私服扩展的第二套咒术
  private fieldAttr = 0;         // 战场属性（BV）：0 无 1 地 2 水 3 火 4 风
  private sent = false;
  // 宠物的指令面板（BattleMenuProc 的 BATTLE_MENU_PET）：人下完指令后滑入
  private petMenuAt = 0;
  private petSent = true;
  private petWnd = false;        // 技能窗口（BattleButtonWaza）
  private petSelecting = false;
  private turns = 0;
  // 自动战斗：这场的第一回合（AI_First）、决定的事（AI_Choosen，播放时显示）、宠物的指令
  private aiFirst = true;
  private aiLabel = "";
  private aiPet: [number, number] = [-1, -1];
  private end: S2CBattleEnd | null = null;
  private helpFlag = false;
  pvp = false; // DuelFlag：决斗
  private event = false; // eventEnemyFlag：NPC 开的战斗（智能战斗不考虑逃跑）
  private aiKey = ""; private aiPetKey = ""; // 智能战斗这回合选的行动（学习用）
  private endIdleAt = 0;
  // 快速战斗（额外新功能）：不切到战斗画面，排队的动画用快进的时钟一口气播完（只为了照样更新 HP、倒下、捕获等状态），
  // 马上照战斗设定下指令；服务端收齐指令就结算，所以整场几乎是一瞬间打完
  readonly quick: boolean;
  private clock = 0;

  /** lssproto_HL_recv：服务端的求救旗标 */
  setHelp(on: boolean) { this.helpFlag = on; }

  /** 有人中途加入（BATTLE_RescueEntry 的 BP|…|JOIN）：从画面外滑进来 */
  join(m: S2CBattleJoin) {
    const added: Fighter[] = [];
    for (const f of m.fighters) {
      const a = new Fighter(f);
      const off = f.slot < 10 ? 300 : -300;
      a.x += off; a.y += off;
      this.fighters.set(f.slot, a);
      added.push(a);
    }
    let at = -1;
    this.queue.push((now) => {
      if (at < 0) at = now;
      const t = Math.min(1, (now - at) / 600);
      for (const a of added) {
        const off = (a.f.slot < 10 ? 300 : -300) * (1 - t);
        a.x = a.homeX + off; a.y = a.homeY + off;
      }
      return t >= 1;
    });
  }

  constructor(host: BattleHost, m: S2CBattleStart) {
    this.host = host;
    this.quick = host.quick();
    this.me = m.mySlot;
    this.watch = !!m.watch;
    if (this.watch) { this.sent = true; this.petSent = true; }
    this.pvp = m.pvp;
    this.event = m.event;
    this.turnMs = m.turnTime;
    speedMul = m.speed > 0 ? Math.max(0.25, Math.min(16, m.speed / 100)) : 1;
    this.missileSpeed = m.missileSpeed > 0 ? Math.max(0.25, Math.min(4, m.missileSpeed / 100)) : 1; // rules.missileSpeed：飞行物速度（1 是原版）
    this.flySpeed = m.flySpeed > 0 ? Math.max(0.25, Math.min(4, m.flySpeed / 100)) : 1; // rules.flySpeed：击飞速度（1 是原版）
    this.surprise = m.surprise;
    for (const f of m.fighters) {
      album.seen(f.sprite); // CheckBattleNewPet
      const a = new Fighter(f);
      // 入场：从画面外滑进来（oft.cpp：起点在定位点 ±300）
      const off = f.slot < 10 ? 300 : -300;
      a.x += off; a.y += off;
      this.fighters.set(f.slot, a);
    }
    const no = String(Math.max(0, m.field)).padStart(2, "0");
    if (this.quick) this.tiles = new Uint16Array(0); // 不画背景
    else fetch(`${host.root}battlemap/battle${no}.sab`).then((r) => r.ok ? r.arrayBuffer() : Promise.reject(r.status)).then((b) => {
      const v = new DataView(b), t = new Uint16Array(400);
      for (let i = 0; i < 400 && 4 + i * 2 + 1 < b.byteLength; i++) t[i] = v.getUint16(4 + i * 2);
      this.tiles = t;
    }).catch(() => { this.tiles = new Uint16Array(0); });
    if (!this.quick) this.queue.push(this.enterStep());
    const self = m.fighters.find((f) => f.slot === m.mySlot);
    this.memKey = self ? `sa.battle.${self.name}` : "";
    try {
      const saved = this.memKey ? JSON.parse(localStorage.getItem(this.memKey) ?? "null") : null;
      if (saved && typeof saved.lastButton === "string" && typeof saved.petSkill === "number") this.mem = saved;
    } catch { /* 坏掉的资料不用 */ }
  }

  onTurn(m: S2CBattleTurn) {
    this.menuAt = 0; this.selecting = false; this.turns++;
    const ev = m.events;
    // 智能战斗：看这回合的结果学习（敌人一次打我方多少、自己与宠物这回合的行动打掉多少）；观战不学
    if (!this.watch) {
      const mem = this.host.aiMemory(), mySide = (s: number) => (s < 10) === (this.me < 10);
      mem.observe(ev, (s) => this.fighters.get(s)?.f.name ?? "", mySide, this.me, this.aiKey, this.aiPetKey);
      mem.save();
      this.aiKey = ""; this.aiPetKey = "";
    }
    for (let i = 0; i < ev.length; i++) {
      if (ev[i].actor < 0) {
        // 战场属性的回合数到了，回到无属性
        if (ev[i].kind === "field") this.queue.push(this.waitStep(1, () => { this.fieldAttr = 0; }));
        continue;
      }
      // 合击（joint ≥ 2、同一目标；actor 可以相同——空手连击的合击是同一人连续几下）合成一组演出：
      // 一起冲上去、挨个出招、一起走回来
      if (ev[i].kind === "attack" && ev[i].joint >= 2) {
        let j = i, t = ev[i].target;
        while (j < ev.length - 1 && ev[j + 1].kind === "attack" && ev[j + 1].joint >= 2 && ev[j + 1].target === t) j++;
        this.queue.push(...this.jointAttackSteps(ev.slice(i, j + 1)));
        i = j;
        continue;
      }
      // 同一个人的连击合成一组：只在第一下前走过去、最后一下后走回来
      let j = i;
      while (j < ev.length - 1 && ev[j].combo && ev[j + 1].actor === ev[i].actor) j++;
      this.queue.push(...this.eventSteps(ev.slice(i, j + 1)));
      i = j;
    }
  }

  onEnd(m: S2CBattleEnd) { this.end = m; }

  // ---------------- 播放 ----------------

  private enterStep(): Step {
    // 进场：从画面外沿对角线走到战斗位置，播走路动画（两倍速，看着像小跑）；矿石等没有走路动作的形象自动回退成站立
    let started = false;
    const inner: Step[] = [];
    return (now) => {
      if (!started) {
        started = true; this.startAt = now;
        for (const a of this.fighters.values()) {
          const [x, y] = [a.homeX + (a.f.slot < 10 ? 300 : -300), a.homeY + (a.f.slot < 10 ? 300 : -300)];
          a.x = x; a.y = y;
          a.walkFast = true;
          inner.push(this.moveStep(a, () => [a.homeX, a.homeY], 600));
        }
      }
      return inner.map((m) => m(now)).every(Boolean);
    };
  }

  private moveStep(a: Fighter, tx: () => [number, number], ms: number, face = true): Step {
    let from: [number, number] | null = null, to: [number, number] = [0, 0], at = 0;
    return (now) => {
      if (!from) {
        ms = Math.max(FRAME, ms / battleSpeed()); // 跟着 rules.walkSpeed 加速
        a.motion = null;
        from = [a.x, a.y]; to = tx(); at = now; a.play(ANIM.WALK, now, true);
        if (face && Math.hypot(to[0] - a.x, to[1] - a.y) > 1) a.dir = dirToward(to[0] - a.x, to[1] - a.y);
      }
      const t = Math.min(1, (now - at) / ms);
      a.x = from[0] + (to[0] - from[0]) * t; a.y = from[1] + (to[1] - from[1]) * t;
      if (t >= 1) { a.play(ANIM.STAND, now, true); return true; }
      return false;
    };
  }

  /**
   * 走过去 / 走回来：和地图上原速走路一样快（一格 40 像素走 260 ms），moveStep 再按 rules.battleSpeed 加速，走路动画也一起加速。
   * 原版这里是每帧 8 像素、走路动画两倍速（ATR_SPD 32），比地图上快一倍多，看起来像在冲，所以不照原版。
   */
  private walkStep(a: Fighter, tx: () => [number, number]): Step {
    let inner: Step | null = null;
    return (now) => {
      if (!inner) { const [x, y] = tx(); inner = this.moveStep(a, () => [x, y], Math.max(FRAME, Math.hypot(x - a.x, y - a.y) / 40 * 260)); }
      return inner(now);
    };
  }

  private waitStep(ms: number, fn?: (now: number) => void): Step {
    let at = -1;
    return (now) => {
      if (at < 0) { at = now; fn?.(now); }
      return now - at >= ms;
    };
  }

  /** 招式名称框（oft.cpp master 的 disp_kanji 窗口）：出现时 SE 202 */
  private showSkill(name: string, now: number) {
    if (!name) return;
    this.banner = { text: name, until: now + 1200 };
    sfx(202, 400);
  }

  /**
   * damage_num（oft.cpp 348-430）：在 (x, y-64) 出现，速度 24 每帧减 2 往上 12 帧（共 39 像素，先快后慢），
   * 再往下加速 12 帧落回原处，停 60 帧后消失，共 84 帧。stay 为真时是图示型的（Guard 等）原地不动。
   */
  private popup(a: Fighter, now: number, p: { text?: string; icon?: number; color?: string; dy?: number; stay?: boolean }) {
    const x = a.x, y = a.y - 64 + (p.dy ?? 0), ui = this.host.ui;
    this.fx.push({ at: now, ms: 84 * FRAME, draw: (_t, age) => {
      const f = age / FRAME;
      // 上升：第 i 帧移动 (24 − 2i)/4；落下对称
      const up = (n: number) => { const m = Math.min(12, Math.max(0, n)); return (24 * m - m * (m - 1)) / 4; };
      const yy = p.stay ? y : f < 12 ? y - up(f) : f < 24 ? y - 39 + (39 - up(24 - f)) : y;
      if (p.icon) ui.image(p.icon, x, yy);
      if (p.text) ui.texts.push({ x, y: yy - 8, text: p.text, color: p.color ?? FONT.RED, size: 17, align: "center" }); // 伤害数字放大 1.2 倍（默认 14）
    } });
  }

  /** set_hit_mark：普通命中一个三帧递减的火花（8 帧）；会心一击放出 5 个向外飞的火花 */
  private hitMark(t: Fighter, now: number, guarded: boolean, critical: boolean) {
    const ui = this.host.ui, x = t.x, y = t.y - 32;
    const base = guarded ? CG.HIT_MARK_12 : CG.HIT_MARK_22;
    const life = (critical ? 32 : 8) * FRAME;
    if (!critical) { this.fx.push({ at: now, ms: life, draw: (k) => ui.image(base - Math.min(2, Math.floor(k * 3)), x, y) }); return; }
    for (let d = 5; d > 0; d--) {
      const crs = d * 6, ang = crs / 32 * Math.PI * 2, spd = (4 + Math.floor(Math.random() * 4)) / 4;
      this.fx.push({ at: now, ms: life, draw: (k, age) => {
        const dist = spd * age / FRAME;
        ui.image(k < 0.5 ? CG.HIT_MARK_01 : CG.HIT_MARK_00, x + Math.sin(ang) * dist, y - Math.cos(ang) * dist);
      } });
    }
  }

  private eventSteps(group: BattleEvent[]): Step[] {
    const e = group[0];
    const a = this.fighters.get(e.actor);
    if (!a || a.gone) return [];
    const steps: Step[] = [];
    switch (e.kind) {
      case "attack":
      case "counter":
        return this.attackSteps(a, group);
      case "guard":
        steps.push(this.waitStep(400, (now) => { this.showSkill(e.skill, now); a.play(ANIM.GUARD, now); this.popup(a, now, { icon: CG.ICON_GUARD }); }));
        break;
      case "stat": {
        // BD|…|d1 3..6："攻 上升N％" 绿字在目标 y-64（oft.cpp 5527-5600 damage_num 37-40）
        const t = this.fighters.get(e.target) ?? a;
        const name = ["回避", "攻", "防", "敏"][e.stat - 37] ?? "";
        // 数值没下发（旧服务端或字段被 omitempty 吞掉）时不弹提示，免得出现「下降NaN%」
        if (Number.isFinite(e.statVal)) {
          steps.push(this.waitStep(350, (now) => { this.popup(t, now, { text: `${name} ${e.statVal > 0 ? "上升" : "下降"}${Math.abs(e.statVal)}％`, color: FONT.GREEN, dy: 16 }); }));
        }
        break;
      }
      case "escape":
        if (e.ok) {
          // BATTLE_Exit：玩家逃走时出场的宠物一起离开
          const pet = a.f.slot % 10 < 5 ? this.fighters.get(a.f.slot + 5) : undefined;
          const runners = [a, ...(pet && !pet.dead && !pet.gone ? [pet] : [])];
          steps.push(this.waitStep(1, (now) => { for (const r of runners) r.dir = (r.dir + 4) & 7; this.popup(a, now, { icon: CG.ICON_ESCAPE }); }));
          const off = a.f.slot < 10 ? 400 : -400;
          const moves = runners.map((r) => this.moveStep(r, () => [r.homeX + off, r.homeY + off], 900, false));
          steps.push((now) => moves.map((m) => m(now)).every(Boolean));
          steps.push(this.waitStep(1, () => { for (const r of runners) r.gone = true; }));
        } else {
          steps.push(this.waitStep(1, () => { a.dir = (a.dir + 4) & 7; }));
          const off = a.f.slot < 10 ? 40 : -40;
          steps.push(this.moveStep(a, () => [a.homeX + off, a.homeY + off], 300, false));
          steps.push(this.waitStep(1, (now) => { this.popup(a, now, { icon: CG.ICON_FAIL }); a.dir = (a.dir + 4) & 7; }));
          steps.push(this.moveStep(a, () => [a.homeX, a.homeY], 300, false));
          steps.push(this.waitStep(1, () => { a.dir = a.homeDir(); }));
        }
        break;
      case "capture":
        return this.captureSteps(a, e);
      case "magic":
        return this.magicSteps(a, group);
      case "disobey":
        // 宠物不听话（BX）："No!" 并摇头
        steps.push(this.waitStep(700, (now) => {
          this.popup(a, now, { icon: CG.ICON_NO });
          const d = a.dir;
          [150, 300, 450].forEach((ms, i) => setTimeout(() => { a.dir = i === 2 ? d : (d + (i === 0 ? 1 : 7)) & 7; }, ms));
        }));
        break;
      case "leave": {
        // 宠物逃走（BATTLE_LostEscape）："Leave!" 后跑出画面
        steps.push(this.waitStep(400, (now) => { this.popup(a, now, { icon: CG.ICON_LEAVE }); a.dir = (a.dir + 4) & 7; }));
        const off = a.f.slot < 10 ? 400 : -400;
        steps.push(this.moveStep(a, () => [a.homeX + off, a.homeY + off], 900, false));
        steps.push(this.waitStep(1, () => { a.gone = true; }));
        break;
      }
      case "flee": {
        // 被赶出战场 / 自己离开（怯战、旅程伙伴、偷窃：BATTLE_Exit）：转身跑出画面
        steps.push(this.waitStep(1, () => { a.dir = (a.homeDir() + 4) & 7; }));
        const off = a.f.slot < 10 ? 400 : -400;
        steps.push(this.moveStep(a, () => [a.homeX + off, a.homeY + off], 700, false));
        steps.push(this.waitStep(1, () => { a.gone = true; }));
        break;
      }
      case "abduct":
      case "steal": {
        // 旅程伙伴（B!）/ 偷窃（B#）：走到对方面前，成功时冒"Get!!"，失败冒"Fail..."
        const t = this.fighters.get(e.target);
        steps.push(this.waitStep(1, (now) => this.showSkill(e.skill, now)));
        if (!t) break;
        const front = (): [number, number] => {
          const dx = a.homeX - t.homeX, dy = a.homeY - t.homeY, len = Math.hypot(dx, dy) || 1;
          return [t.homeX + dx / len * 50, t.homeY + dy / len * 50];
        };
        steps.push(this.moveStep(a, front, 350));
        steps.push(this.waitStep(600, (now) => { a.play(ANIM.ATTACK, now); this.popup(t, now, { icon: e.ok ? CG.ICON_GET : CG.ICON_FAIL }); }));
        if (!e.ok || e.kind === "abduct") steps.push(this.moveStep(a, () => [a.homeX, a.homeY], 350, false));
        steps.push(this.waitStep(1, () => { a.dir = a.homeDir(); }));
        break;
      }
      case "vary":
        // 暗月变身：放出效果后换图（变回来时也一样）
        steps.push(this.waitStep(600, (now) => {
          this.showSkill(e.skill, now);
          this.animOnce(101120, a.x, a.y, now);
          a.f.sprite = e.sprite;
        }));
        break;
      case "petin": {
        // BATTLE_PetIn（BS f0）：主人头上冒"Come On!"、SE 216（oft.cpp case 60），宠物转身跑回去、离开战场
        const t = this.fighters.get(e.target);
        if (!t || t.gone) break;
        steps.push(this.waitStep(400, (now) => { this.popup(a, now, { icon: CG.ICON_COME_ON }); sfx(216, a.x); }));
        steps.push(this.waitStep(1, () => { t.dir = (t.homeDir() + 4) & 7; }));
        const off = t.f.slot < 10 ? 400 : -400;
        steps.push(this.moveStep(t, () => [t.homeX + off, t.homeY + off], 700, false));
        steps.push(this.waitStep(1, () => { t.gone = true; this.fighters.delete(e.target); }));
        break;
      }
      case "petout": {
        // BATTLE_PetOut（BS f1）：主人头上冒"Go!"（oft.cpp case 62），新的宠物从画面外跑进来
        const f: BattleFighter = { slot: e.target, name: e.name, sprite: e.sprite, level: e.level, hp: e.hp, maxHp: e.maxHp, mp: 0, maxMp: 0,
          rideName: "", rideLevel: 0, rideHp: 0, rideMaxHp: 0, fallSprite: 0 };
        const n = new Fighter(f);
        const off = f.slot < 10 ? 400 : -400;
        steps.push(this.waitStep(400, (now) => { this.popup(a, now, { icon: CG.ICON_GO }); }));
        steps.push(this.waitStep(1, () => { n.x = n.homeX + off; n.y = n.homeY + off; this.fighters.set(f.slot, n); }));

        steps.push(this.moveStep(n, () => [n.homeX, n.homeY], 700, true));
        steps.push(this.waitStep(1, () => { n.dir = n.homeDir(); }));
        break;
      }
      case "field":
        // BV：战场属性改变；回合数到了（actor -1，不会走到这里）在 onTurn 处理
        // case 85 / 86：施法者转回自己那一边站着，SPR_effect01 放在身体中央，播完属性才换
        steps.push(this.waitStep(900, (now) => { this.showSkill(e.skill, now); a.dir = a.homeDir(); a.play(ANIM.STAND, now, true); this.animOnce(FX.FIELD, a.x, a.y - 32, now); }));
        steps.push(this.waitStep(1, () => { this.fieldAttr = e.status; }));
        break;
      case "poison":
        // BD|r|0|0|人|p骑宠|：骑宠的那一份另外显示
        steps.push(this.waitStep(500, (now) => {
          a.hp = e.hp; a.status = e.status;
          if (a.f.rideMaxHp > 0) a.rideHp = e.rideHp;
          if (e.damage > 0) this.popup(a, now, { text: String(e.damage), color: FONT.PURPLE });
          if (e.petDamage > 0) this.popup(a, now, { text: String(e.petDamage), color: FONT.PURPLE, dy: 25 });
          a.play(ANIM.DAMAGE, now);
        }));
        break;
      case "cure":
        steps.push(this.waitStep(200, () => { a.status = e.status; }));
        break;
      case "stun":
        steps.push(this.waitStep(400, () => { a.status = e.status; }));
        break;
      case "charge":
      case "noguard":
        steps.push(this.waitStep(500, (now) => { this.showSkill(e.skill || "蓄力", now); a.play(ANIM.GUARD, now); }));
        break;
      case "hide": {
        // 地球一周（BF，oft.cpp monster case 80）：朝自己背后走出画面（己方方向 7 往右下、敌方方向 3 往左上），
        // 下回合（BI，ATT_IN）从画面另一头进场攻击，像绕了地球一圈
        steps.push(this.waitStep(1, (now) => this.showSkill(e.skill, now)));
        const out: [number, number] = a.f.slot < 10 ? [880, a.homeY + (880 - a.homeX) * 0.75] : [-80, a.homeY - (a.homeX + 80) * 0.75];
        steps.push(this.walkStep(a, () => out));
        steps.push(this.waitStep(1, () => { a.hidden = true; a.x = a.homeX; a.y = a.homeY; }));
        break;
      }
      case "item":
        // 道具（BJ，使用者身上放出 SPR_item3）：播放同咒术
        return this.magicSteps(a, group, ITEM_EFFECT_USER);
      case "regen":
        // 咒 / 恩 / 祝每回合的增减（BD）：HP 绿字、MP 黄字（减少时红字）
        steps.push(this.waitStep(500, (now) => {
          a.hp = e.hp; if (a.f.slot === this.me) a.mp = e.actorMp;
          if (e.damage !== 0) this.popup(a, now, { text: String(Math.abs(e.damage)), color: e.damage > 0 ? FONT.GREEN : FONT.RED });
          if (e.mpDamage !== 0) this.popup(a, now, { text: String(Math.abs(e.mpDamage)), color: e.mpDamage > 0 ? FONT.YELLOW : FONT.RED, dy: 14 });
          if (e.damage > 0 || e.mpDamage > 0) sfx(102, a.x); // master：HP / MP 回复时 SE 102
        }));
        break;
      case "heal":
      case "revive": {
        const t = this.fighters.get(e.target);
        if (!t) break;
        steps.push(this.waitStep(1, (now) => { this.showSkill(e.skill, now); a.play(ANIM.ATTACK, now); }));
        steps.push(this.waitStep(600 / 3, (now) => { // 补血节奏加速 3 倍（跟 magicSteps 的 DIV 一致）
          t.hp = e.hp; t.status = e.status;
          if (e.kind === "revive") { t.dead = false; t.play(ANIM.STAND, now, true); }
          this.popup(t, now, { text: String(e.damage), color: FONT.GREEN });
          sfx(102, t.x);
        }));
        break;
      }
    }
    return steps;
  }

  /**
   * 咒术（BJ）：施法者转回原来的方向站着、身上放出 MAGIC_EFFECT_USER，接着每个对象身上放出效果动画（回复 / 状态 / 攻击魔法的图），
   * 播完时一起结算：回复与复活冒绿字，攻击魔法冒红字，附加状态失败冒"Fail..."，闪开冒"Miss"。没有对象（MP 不够、沉默）时只冒"Fail..."。
   * 咒术节奏是原版的固定等待（不跟 battleSpeed），太拖（额外新功能）：全部除以 HEAL_STEP_DIV=3 加速——施法前摇、
   * 施法者 / 目标的效果动画、结算等待都放快 3 倍。
   */
  private magicSteps(a: Fighter, group: BattleEvent[], userEffect = JUJUTU.EFFECT_USER): Step[] {
    const DIV = 3; // 咒术加速倍数（补血 / 攻击魔法等走这里的演出都放快）
    const first = group[0];
    const steps: Step[] = [];
    steps.push(this.waitStep(700 / DIV, (now) => {
      this.showSkill(first.skill, now);
      // oft.cpp ATT_JUJUTSU → case 75：施法的人（人或宠物）不做攻击动作，只转回自己那一边的方向（我方 3、敌方 7）站着，
      // 效果动画放在他身上（以前这里播攻击动作，宠物施法时会对着空气扑一下）
      a.dir = a.homeDir();
      a.play(ANIM.STAND, now, true);
      a.mp = first.actorMp;

      this.animOnce(userEffect, a.x, a.y, now, DIV);
      if (first.target < 0 && first.result === "fail") this.popup(a, now, { icon: CG.ICON_FAIL });
    }));
    const hits = group.filter((e) => e.target >= 0 && this.fighters.has(e.target));
    if (hits.length === 0) return steps;
    let wait = 600 / DIV;
    steps.push(this.waitStep(1, (now) => {
      // 攻击魔法照 attmagic.bin 放动画（BuildAttackMagicData / RunTimeMagic）：显示方式 1 是画面上的固定位置（640 座标）；
      // 整排同时 / 全体同时是所有目标的中心 + (x, y) 放一次；其余每个目标的位置 + (x, y)，轮流的按时间差依次放
      const att = first.att ? first.att.split("|").map(Number) : null;
      if (att && first.effect) {
        const [type, slice, show, sx, sy] = att;
        if (show === 1 || type === 2 || type === 4) {
          let x = sx + 80, y = sy + 60;
          if (show !== 1) {
            const ts = hits.map((e) => this.fighters.get(e.target)!);
            x = sx + ts.reduce((s, t) => s + t.homeX, 0) / ts.length;
            y = sy + ts.reduce((s, t) => s + t.homeY, 0) / ts.length;
          }
          wait = Math.max(wait, Math.min(2500 / DIV, this.animOnce(first.effect, x, y, now, DIV)));
        } else {
          hits.forEach((e, i) => {
            const t = this.fighters.get(e.target)!, delay = type === 0 ? 0 : i * slice / DIV;
            wait = Math.max(wait, Math.min(2500 / DIV, delay + this.animOnce(first.effect, t.homeX + sx, t.homeY + sy, now + delay, DIV)));
          });
        }
        return;
      }
      for (const e of hits) {
        const t = this.fighters.get(e.target)!;
        if (e.effect) wait = Math.max(wait, Math.min(1500 / DIV, this.animOnce(e.effect, t.x, t.y, now, DIV)));
      }
    }));
    let at = -1;
    steps.push((now) => {
      // 等最长的效果动画播完再结算
      if (at < 0) at = now;
      if (now - at < wait) return false;
      for (const e of hits) this.applyMagic(e, this.fighters.get(e.target)!, a, now);
      return true;
    });
    steps.push(this.waitStep(300 / DIV));
    return steps;
  }

  private applyMagic(e: BattleEvent, t: Fighter, a: Fighter, now: number) {
    if (e.effect === 100606) t.reversed = e.ok; // MAGIC_AttReverse（BR）：头上的反转记号
    switch (e.result) {
      case "heal":
      case "revive":
        if (e.result === "revive" && e.hp > 0) { t.dead = false; t.play(ANIM.STAND, now, true); }
        if (e.damage > 0 || e.result === "revive") this.popup(t, now, { text: String(e.damage), color: FONT.GREEN });
        if (e.damage > 0 || e.mpDamage > 0 || e.result === "revive") sfx(102, t.x); // master：HP / MP 回复时 SE 102
        if (e.mpDamage > 0) { if (t !== a) t.mp += e.mpDamage; this.popup(t, now, { text: String(e.mpDamage), color: FONT.YELLOW, dy: 14 }); } // 对自己用时 actorMp 已经是回复后的
        if (e.petDamage > 0) this.popup(t, now, { text: String(e.petDamage), color: FONT.GREEN, dy: 25 });
        break;
      case "fail":
        this.popup(t, now, { icon: CG.ICON_FAIL });
        break;
      case "dodge":
        this.popup(t, now, { icon: CG.ICON_MISS });
        break;
      case "damage":
        // 咒术的伤害（oft.cpp master 的 set_jujutsu_hit_mark）不放 play_damage，声音只有效果动画帧上的
        this.applyHit(e, t, a, now, 0);
        return;
    }
    t.hp = e.hp; t.status = e.status;
    if (t.f.rideMaxHp > 0) t.rideHp = e.rideHp;
  }

  /** 在 (x, y) 放一次动画（不循环）；回传播放时间（动画还没载入时按 600 毫秒）。div 是加速倍数（咒术演出传 3，其余 1） */
  private animOnce(id: number, x: number, y: number, now: number, div = 1): number {
    const def = this.host.assets.anim(id);
    const act = def && findAction(def, 0, ANIM.STAND);
    const ms = (act && act.frames.length > 0 ? act.frames.length * Math.max(1, act.ticks) * FRAME : 600) / div;
    let last = -1; // 放过音效的最后一帧
    this.fx.push({ at: now, ms, draw: (_k, age) => {
      if (age < 0) return; // 还没轮到（轮流攻击的时间差）
      const d = this.host.assets.anim(id), ac = d && findAction(d, 0, ANIM.STAND);
      if (!ac || ac.frames.length === 0) return;
      const i = Math.min(ac.frames.length - 1, Math.floor(age / (Math.max(1, ac.ticks) * FRAME / div)));
      // 咒术、技能的效果动画和角色一样由 pattern() 播：帧事件 1..9999 是音效（跳过的帧也补放）
      for (let k = last + 1; k <= i; k++) { const ev = ac.frames[k][3]; if (ev > 0 && ev < 10000) sfx(ev, x); }
      last = Math.max(last, i);
      const [img, fx, fy] = ac.frames[i];
      if (img >= 0) this.host.ui.image(img, x + fx, y + fy, undefined, true);
    } });
    return ms;
  }

  /**
   * 捕捉（oft.cpp 35..45）：走到敌人面前做攻击动作，命中帧冒"Capture!"，然后拖着敌人往回走；
   * 成功时回到原位冒"Get!!"、敌人消失；失败时敌人挣脱，冒"Fail..."、生气一下再走回去。
   */
  private captureSteps(a: Fighter, e: BattleEvent): Step[] {
    const t = this.fighters.get(e.target);
    if (!t) return [];
    const front = (): [number, number] => {
      const dx = a.homeX - t.homeX, dy = a.homeY - t.homeY, len = Math.hypot(dx, dy) || 1;
      return [t.homeX + dx / len * 50, t.homeY + dy / len * 50];
    };
    const steps: Step[] = [this.moveStep(a, front, 350)];
    let hit = false, at = 0;
    steps.push((now) => {
      if (at === 0) {
        at = now;
        a.dir = dirToward(t.x - a.x, t.y - a.y);
        a.play(ANIM.ATTACK, now, false, () => { hit = true; this.popup(a, this.vnow, { icon: CG.ICON_CAPTURE }); });
      }
      if (!hit && now - at > 2500) hit = true;
      return hit && now - at > 500;
    });
    // 拖着敌人往回走：敌人跟在身后
    const pull = e.ok ? 1 : 0.4;
    const ax = a.x, ay = a.y;
    let from = 0;
    steps.push((now) => {
      if (from === 0) { from = now; a.play(ANIM.WALK, now, true); t.play(ANIM.WALK, now, true); a.dir = (a.dir + 4) & 7; }
      const k = Math.min(1, (now - from) / 900) * pull;
      a.x = ax + (a.homeX - ax) * k; a.y = ay + (a.homeY - ay) * k;
      t.x = t.homeX + (a.x - ax); t.y = t.homeY + (a.y - ay);
      return now - from >= 900 * pull;
    });
    if (e.ok) {
      steps.push(this.waitStep(900, (now) => {
        a.play(ANIM.STAND, now, true); a.dir = a.homeDir();
        t.gone = true;
        this.popup(a, now, { icon: CG.ICON_GET });
        if (a.f.slot === this.me && !this.quick) this.host.captured(); // 抓到宠物的音乐（oft.cpp 8675：play_bgm(0)）
      }));
    } else {
      steps.push(this.waitStep(700, (now) => { this.popup(a, now, { icon: CG.ICON_FAIL }); a.play(ANGRY, now, true); }));
      steps.push((now) => { t.play(ANIM.STAND, now, true); return true; });
      steps.push(this.moveStep(t, () => [t.homeX, t.homeY], 300));
      steps.push(this.moveStep(a, () => [a.homeX, a.homeY], 300, false));
      steps.push(this.waitStep(80, () => { a.dir = a.homeDir(); t.dir = t.homeDir(); }));
    }
    return steps;
  }

  /** 攻击（含连击、反击、守护）：走到目标面前 → 每一下攻击动画在命中帧结算 → 走回原位；远程武器不走过去，射 / 丢出飞行物 */
  private attackSteps(a: Fighter, group: BattleEvent[]): Step[] {
    const steps: Step[] = [];
    const first = group[0];
    if (first.shoot > 0 && !a.hidden) return first.shoot === 4 ? this.boomerangSteps(a, group) : this.shootSteps(a, group);
    const t0 = this.fighters.get(first.target);
    if (!t0) return [];
    const front = (t: Fighter): [number, number] => {
      const dx = a.homeX - t.homeX, dy = a.homeY - t.homeY, len = Math.hypot(dx, dy) || 1;
      return [t.homeX + dx / len * 64, t.homeY + dy / len * 64]; // case 1：距离 ≤ 32×2 就到了
    };
    if (a.hidden) {
      // 地球一周的第二回合（BI，oft.cpp ATT_IN）：己方从左上角 (−SCREEN_OUT, 8)、敌方从右下角进场，走到目标面前攻击，打完照常走回原位
      steps.push(this.waitStep(1, (now) => {
        a.hidden = false;
        [a.x, a.y] = a.f.slot < 10 ? [-80, 8] : [880, 592];
        this.showSkill(first.skill, now);
      }));
      steps.push(this.walkStep(a, () => front(t0)));
    } else {
      steps.push(this.waitStep(1, (now) => {
        this.showSkill(first.skill, now);
        this.skillIcon(a, first.icon, now);
        if (first.kind === "counter") this.popup(a, now, { icon: CG.ICON_COUNTER });
      }));
      steps.push(this.walkStep(a, () => front(t0)));
    }
    for (const e of group) {
      const t = this.fighters.get(e.target);
      if (!t) continue;
      const g = e.guardian >= 0 ? this.fighters.get(e.guardian) : undefined;
      if (g) {
        // 守护者冲到被守护者身前替他挨打
        steps.push(this.moveStep(g, () => {
          const [fx, fy] = front(t);
          return [(fx + t.homeX) / 2, (fy + t.homeY) / 2];
        }, 200));
      }
      // case 2：播攻击动作，命中帧结算并定住 hit stop（普通 8 帧、会心 32），动作播完后等 20 帧（STIMER）再走回去；连击直接接下一下
      let hit = false, at = 0, ended = 0;
      const strike = (now: number) => {
        if (hit) return;
        hit = true; this.applyHit(e, g ?? t, a, now);
        if (e.damage > 0 || e.result === "vanish" || e.result === "absorb") a.freeze(now, (e.result === "critical" ? 32 : 8) * FRAME);
      };
      steps.push((now) => {
        if (at === 0) {
          at = now;
          a.dir = dirToward(t.x - a.x, t.y - a.y);
          a.play(ANIM.ATTACK, now, false, () => strike(this.vnow)); // 命中帧的时刻（不是这一步开始的时刻），否则挨打的动作一开始就已经播完
          a.setExtraHit((mk, isLast) => {
            const tg = g ?? t;
            sfx(damageSe(mk), tg.x);
            this.hitMark(tg, this.vnow, false, e.result === "critical"); // 会心的星星每段都要有
            if (isLast) { // 最后一段才击退、击飞、倒地
              // 补一次抖动：慢动作（slowUntil）靠 shakeUntil 算长度，不补的话多段攻击打死人没有慢放
              tg.shakeUntil = this.vnow + (e.result === "critical" ? 32 : 8) * FRAME;
              if (!e.fly && !e.guarded) this.knockback(tg, a, this.vnow, e.result === "critical", !!e.dead);
              this.hitFinish(e, tg, a, this.vnow);
            }
          });
        }
        if (!hit && now - at > 2500) strike(now); // 动画数据没到时也不能卡住
        if (!hit) return false;
        if (ended === 0 && a.idle(this.host.assets, now)) ended = now; // 攻击动作播完（回到站立）
        if (ended === 0 && now - at > 4000) ended = now;
        return ended > 0 && now - ended >= (e.combo ? 0 : 20 * FRAME);
      });
      if (g) steps.push(this.moveStep(g, () => [g.homeX, g.homeY], 200));
    }
    steps.push(this.walkStep(a, () => [a.homeX, a.homeY]));
    steps.push(this.waitStep(1, () => { a.dir = a.homeDir(); }));
    return steps;
  }

  /**
   * 合击（额外新功能，服务端 joint ≥ 2）：几名成员的行动顺序值相同、指向同一目标，合并成一次同时攻击（必中）。
   * 演出：所有人一起冲到目标面前，按事件顺序挨个做攻击动作与结算（前一人动作播完接后一人，不一个个走回去），
   * 全部打完一起走回原位。伤害一样是每下单独弹（服务端各自结算）。
   */
  private jointAttackSteps(group: BattleEvent[]): Step[] {
    const atk = group.filter((e) => this.fighters.get(e.actor) && !this.fighters.get(e.actor)!.gone);
    if (atk.length === 0) return [];
    const steps: Step[] = [];
    const t0 = this.fighters.get(atk[0].target);
    if (!t0) return [];
    const runners = atk.map((e) => this.fighters.get(e.actor)!);
    // 一起冲上去：走到离目标 64 像素的正面（近战）；远程武器的事件不会进合击（服务端过滤），这里只演近战
    const front = (r: Fighter): [number, number] => {
      const dx = r.homeX - t0.homeX, dy = r.homeY - t0.homeY, len = Math.hypot(dx, dy) || 1;
      return [t0.homeX + dx / len * 64, t0.homeY + dy / len * 64];
    };
    steps.push(this.waitStep(1, (now) => {
      for (const r of runners) { this.showSkill(atk[0].skill, now); this.skillIcon(r, atk[0].icon, now); }
    }));
    const moves = runners.map((r) => this.moveStep(r, () => front(r), 350, false));
    steps.push((now) => moves.map((m) => m(now)).every(Boolean));
    // 挨个出招：每个人一个攻击动作，命中帧结算（与 attackSteps 的单下攻击一样）
    for (const e of atk) {
      const a = this.fighters.get(e.actor)!, t = this.fighters.get(e.target) ?? t0;
      if (!t) continue;
      const g = e.guardian >= 0 ? this.fighters.get(e.guardian) : undefined;
      if (g) steps.push(this.moveStep(g, () => {
        const [fx, fy] = front(t);
        return [(fx + t.homeX) / 2, (fy + t.homeY) / 2];
      }, 200));
      let hit = false, at = 0, ended = 0;
      const strike = (now: number) => {
        if (hit) return;
        hit = true; this.applyHit(e, g ?? t, a, now);
        if (e.damage > 0 || e.result === "vanish" || e.result === "absorb") a.freeze(now, (e.result === "critical" ? 32 : 8) * FRAME);
      };
      steps.push((now) => {
        if (at === 0) {
          at = now;
          a.dir = dirToward(t.x - a.x, t.y - a.y);
          a.play(ANIM.ATTACK, now, false, () => strike(this.vnow));
        }
        if (!hit && now - at > 2500) strike(now);
        if (!hit) return false;
        if (ended === 0 && a.idle(this.host.assets, now)) ended = now;
        if (ended === 0 && now - at > 4000) ended = now;
        return ended > 0 && now - ended >= 10 * FRAME;
      });
      if (g) steps.push(this.moveStep(g, () => [g.homeX, g.homeY], 200));
    }
    // 一起走回原位
    const backs = runners.map((r) => this.walkStep(r, () => [r.homeX, r.homeY]));
    steps.push((now) => backs.map((m) => m(now)).every(Boolean));
    steps.push(this.waitStep(1, () => { for (const r of runners) r.dir = r.homeDir(); }));
    return steps;
  }

  /**
   * 飞行物（oft.cpp 的 T_PRIO_BOW 物件）：每帧按 pos() 的位置画，pos() 回 null 就消失。
   * 图号 ≥ 100000 是动画（按 dir 取攻击动作，循环播放），否则是地图图号。
   */
  private missile(img: number, dir: number, now: number, pos: () => [number, number] | null) {
    const fx: Fx = { at: now, ms: 1e9, draw: (_k, age) => {
      const p = pos();
      if (!p) { fx.ms = 0; return; }
      if (img >= 100000) this.animAt(img, p[0], p[1], age, dir, ANIM.ATTACK);
      else this.host.ui.image(img, p[0], p[1]);
    } };
    this.fx.push(fx);
  }

  /** 原版 radar 的 32 方向（0 朝上、顺时针），箭的图按 crs / 2 选 */
  private crs32(dx: number, dy: number): number {
    return ((Math.round(Math.atan2(dx, -dy) / (Math.PI * 2) * 32) % 32) + 32) % 32;
  }

  /**
   * 弓 / 投掷斧 / 碎石器（oft.cpp ATT_BOW，向量 30..33）：站在原地做攻击（弓）或投掷动作，命中帧飞出飞行物与地上的影子，
   * 每帧 32 像素飞到目标、落到时结算。
   * 多支连射（额外新功能）：每支就是"拉弓 → 动画命中帧放箭"一个动作，一支接一支做（不等上一支命中）；
   * 箭的飞行与结算都是并发的，全部支都结算完（命中或 Miss）才轮到下一段演出。
   * 飞行速度是独立的 rules.missileSpeed（额外新功能，BattleStart.missileSpeed 百分比），1 是原版。
   */
  private shootSteps(a: Fighter, group: BattleEvent[]): Step[] {
    const steps: Step[] = [];
    const kind = group[0].shoot; // 1 弓、2 投掷斧、3 碎石器
    const shots = group.flatMap((e) => {
      const t0 = this.fighters.get(e.target);
      if (!t0) return [];
      const g = e.guardian >= 0 ? this.fighters.get(e.guardian) : undefined;
      return [{ e, t: g ?? t0 }];
    });
    if (shots.length === 0) return [];
    type Shot = { e: BattleEvent; t: Fighter; start: number; ms: number; hit: boolean; done: number };
    const flight: Shot[] = shots.map(({ e, t }) => ({ e, t, start: 0, ms: 0, hit: false, done: 0 }));
    let cur = 1, at = 0, fired = false, firedAt = 0;
    // fire 放出第 n 支箭（在动作命中帧的回调里调用）
    const fire = (n: number) => {
      const s = flight[n];
      s.start = this.vnow;
      const dx = s.t.x - a.x, dy = s.t.y - a.y, dist = Math.hypot(dx, dy);
      s.ms = Math.max(120, dist / (MISSILE.SPEED * this.missileSpeed) * FRAME);
      const crs = this.crs32(dx, dy), dir = dirToward(dx, dy);
      const img = kind === 1 ? MISSILE.ARROW + (crs >> 1) : kind === 2 ? MISSILE.AXE : MISSILE.STONE;
      const shadow = kind === 1 ? img + 20 : kind === 2 ? MISSILE.AXE_SHADOW : MISSILE.STONE_SHADOW;
      const [sx, sy] = [a.x, a.y];
      const k = () => Math.min(1, (this.vnow - s.start) / s.ms);
      // 影子贴着地面直飞；飞行物从 28 像素高射出，中途再抛高一点（原版用 ATR_V_MINI 的抛物线）
      this.missile(shadow, dir, s.start, () => s.hit ? null : [sx + dx * k(), sy + dy * k()]);
      this.missile(img, dir, s.start, () => { if (s.hit) return null; const q = k(); return [sx + dx * q, sy + dy * q - 28 - 36 * Math.sin(Math.PI * q)]; });
    };
    // 拉第 n 支的弓（每支一个攻击 / 投掷动作）；动画数据没到时 600ms 后直接放行
    const draw = (n: number, now: number) => {
      a.dir = dirToward(flight[n].t.x - a.x, flight[n].t.y - a.y);
      fired = false; firedAt = now;
      a.play(kind === 1 ? ANIM.ATTACK : ANIM.THROW, now, false, () => { fired = true; fire(n); });
    };
    steps.push((now) => {
      if (at === 0) {
        at = now;
        this.showSkill(shots[0].e.skill, now);
        this.skillIcon(a, shots[0].e.icon, now);
        draw(0, now); // 第一支的命中帧回调里 fire(0)
      }
      if (!fired && now - firedAt > 600) { fired = true; fire(0); } // 动画数据没到时也不能卡住
      return fired;
    });
    // 共用的一步：上一支命中帧放箭 → 立刻拉下一支的弓；各支到时间各自结算
    steps.push((now) => {
      if (fired && cur < flight.length) draw(cur++, now);
      if (!fired && now - firedAt > 600 && cur < flight.length) { fire(cur - 1); draw(cur++, now); } // 动画卡住时放行（命中的 fire 已补上）
      let all = true;
      for (const s of flight) {
        if (!s.hit && s.start > 0 && now - s.start >= s.ms) {
          s.hit = true; s.done = now;
          this.applyHit(s.e, s.t, a, now, kind === 1 ? 12 : 252);
          // axe_shadow：打中后斧头弹开（hit stop 8 帧 + 弹 35 帧）落地，SE 251（打空了没有弹开）
          if (kind === 2 && (s.e.damage > 0 || s.e.result === "vanish" || s.e.result === "absorb")) this.later(now, (8 + 35) * FRAME, () => sfx(251, s.t.x));
        }
        if (!s.hit || now - s.done < 150) all = false;
      }
      return all;
    });
    steps.push(this.waitStep(150, (now) => { a.dir = a.homeDir(); a.play(ANIM.STAND, now, true); }));
    return steps;
  }

  /**
   * 回力镖（oft.cpp ATT_BOOMERANG，向量 70..73）：攻击动作的命中帧丢出，飞过对方那一排（服务端 BoomerangVsTbl 的顺序）、
   * 经过每个人时结算，再飞回手上；接住时做挥手动作 16 帧。
   */
  private boomerangSteps(a: Fighter, group: BattleEvent[]): Step[] {
    const hits = group.flatMap((e) => { const t = this.fighters.get(e.target); return t ? [{ e, t }] : []; });
    if (hits.length === 0) return [];
    const steps: Step[] = [];
    let launched = false, at = 0;
    steps.push((now) => {
      if (at === 0) {
        at = now;
        this.showSkill(group[0].skill, now);
        this.skillIcon(a, group[0].icon, now);
        a.dir = dirToward(hits[0].t.x - a.x, hits[0].t.y - a.y);
        a.play(ANIM.ATTACK, now, false, () => { launched = true; });
      }
      if (!launched && now - at > 2500) launched = true;
      return launched;
    });
    type Leg = { from: [number, number]; to: [number, number]; ms: number; hit: { e: BattleEvent; t: Fighter } | null };
    const legs: Leg[] = [];
    let idx = 0, legAt = 0, cur: [number, number] | null = null, flying = false, caught = false;
    steps.push((now) => {
      if (!flying) {
        flying = true; legAt = now;
        let p: [number, number] = [a.x, a.y];
        const stops = [...hits.map((h) => ({ pt: [h.t.x, h.t.y] as [number, number], hit: h as Leg["hit"] })), { pt: [a.x, a.y] as [number, number], hit: null }];
        for (const s of stops) {
          legs.push({ from: p, to: s.pt, ms: Math.max(100, Math.hypot(s.pt[0] - p[0], s.pt[1] - p[1]) / 24 * FRAME), hit: s.hit });
          p = s.pt;
        }
        cur = [a.x, a.y];
        const img = this.host.assets.anim(MISSILE.BOOMERANG) ? MISSILE.BOOMERANG : MISSILE.AXE;
        this.missile(img, a.dir, now, () => caught || !cur ? null : [cur[0], cur[1] - 28]);
      }
      const leg = legs[idx], q = Math.min(1, (now - legAt) / leg.ms);
      cur = [leg.from[0] + (leg.to[0] - leg.from[0]) * q, leg.from[1] + (leg.to[1] - leg.from[1]) * q];
      if (q < 1) return false;
      if (leg.hit) this.applyHit(leg.hit.e, leg.hit.t, a, now, 252); // boomerang：打中 SE 252
      idx++; legAt = now;
      if (idx < legs.length) return false;
      caught = true;
      return true;
    });
    steps.push(this.waitStep(16 * FRAME, (now) => { a.play(ANIM.HAND, now, true); }));
    steps.push(this.waitStep(80, (now) => { a.dir = a.homeDir(); a.play(ANIM.STAND, now, true); }));
    return steps;
  }

  /** 过 ms 之后做一次 fn（跟着战斗的时钟走，挂在特效清单上） */
  private later(now: number, ms: number, fn: () => void) {
    let done = false;
    this.fx.push({ at: now, ms: ms + 100, draw: (_k, age) => { if (!done && age >= ms) { done = true; fn(); } } });
  }

  /**
   * 结算一下的演出。hitSe 是挨打的声音：近战照攻击动画的命中帧记号（play_damage）；远程武器由飞行物自己放
   * （oft.cpp bow 12、axe_shadow / stone_shadow / boomerang 252），所以呼叫的地方另外给。
   */
  private applyHit(e: BattleEvent, t: Fighter, a: Fighter, now: number, hitSe = damageSe(a.hitMarker)) {
    switch (e.result) {
      case "dodge": {
        // 闪避：往攻击者的反方向一闪再回来（SE 8）；攻击者正站在面前，所以就是背着他退一步
        sfx(8, t.x);
        const hx = t.x, hy = t.y;
        this.popup(t, now, { icon: CG.ICON_MISS });
        const dx = hx - a.x, dy = hy - a.y, len = Math.hypot(dx, dy);
        if (len > 0) { t.x = hx + dx / len * 30; t.y = hy + dy / len * 22; } else { t.x = hx - 24; t.y = hy - 18; }
        setTimeout(() => { t.x = hx; t.y = hy; }, 250);
        return;
      }
      case "miss":
        sfx(8, t.x);
        this.popup(t, now, { icon: CG.ICON_MISS });
        break;
      case "guard":
        sfx(hitSe, t.x);
        this.popup(t, now, { icon: CG.ICON_GUARD, dy: 16, stay: true });
        this.hitMark(t, now, true, false);
        t.play(ANIM.GUARD, now);
        break;
      case "vanish":
        // 守之精灵（ATT_BALLIA）：SPR_barrior 盖在目标 y-32，没有数字、没有受伤动作，但有火花与声音、抖 8 帧
        sfx(hitSe, t.x);
        this.animOnce(FX.BARRIER, t.x, t.y - 32, now);
        this.hitMark(t, now, false, false);
        t.shakeUntil = now + 8 * FRAME;
        break;
      case "absorb":
        // 光之精灵（ATT_ABSORPTION）：SPR_kyusyu，伤害变成绿字回血（y-64），有火花与声音、抖 8 帧
        sfx(hitSe, t.x);
        this.animOnce(FX.ABSORB, t.x, t.y - 32, now);
        this.hitMark(t, now, false, false);
        this.popup(t, now, { text: String(e.damage), color: FONT.GREEN });
        t.shakeUntil = now + 8 * FRAME;
        break;
      case "reflect": {
        // 镜之精灵（ATT_REFLEX）：SPR_mirror 盖在目标身上，攻击者自己挨这一下：红字、受伤动作、抖 32 帧，死了就倒
        this.animOnce(FX.MIRROR, t.x, t.y - 32, now);
        sfx(hitSe, a.x);
        this.hitMark(a, now, false, false);
        this.popup(a, now, { text: String(e.damage), color: FONT.RED });
        a.play(ANIM.DAMAGE, now);
        a.shakeUntil = now + 32 * FRAME;
        if (e.actorHp <= 0) { a.dead = true; a.status = 0; a.dying = true; a.deadAt = 0; this.knockback(a, t, now, true, true); }
        break;
      }
      default: {
        const crit = e.result === "critical";
        sfx(hitSe, t.x);
        this.hitMark(t, now, e.guarded, crit);
        // 多段攻击时伤害数字也按段弹：每段弹总额的 1/N，最后一段补余数（总和不变）
        const n = a.multiHit ? Math.max(1, a.hitTotal) : 1;
        const shown = n > 1
          ? (a.hitProgress >= 1 ? e.damage - Math.round(e.damage / n) * (n - 1) : Math.round(e.damage / n))
          : e.damage;
        this.popup(t, now, { text: String(shown), color: crit ? FONT.YELLOW : FONT.RED });
        if (e.mpDamage > 0) this.popup(t, now, { text: String(e.mpDamage), color: FONT.YELLOW, dy: 14 });
        t.play(e.guarded ? ANIM.GUARD : ANIM.DAMAGE, now);
        // hit stop：原地抖 8 帧（会心 32），然后被击退 52.5 像素（会心 81）、停 16 帧再走回原位（oft.cpp case 10..14）
        t.shakeUntil = now + (crit ? 32 : 8) * FRAME;
        // 多段攻击：击退与倒地留到最后一段（multiHit 时不在这里飞）
        if (!a.multiHit && !e.fly && !e.guarded) this.knockback(t, a, now, crit, !!e.dead);
      }
    }
    if (a.multiHit && a.hitProgress > 0 && a.hitProgress < 1) {
      // 多段攻击：血条按段数分摊着掉（最后一段直接用 e.hp），不然第一下就空血
      if (!t.hitHpStart) t.hitHpStart = t.hp;
      t.hp = Math.round(t.hitHpStart + (e.hp - t.hitHpStart) * a.hitProgress);
    } else {
      if (a.multiHit) { t.hitHpStart = 0; }
      t.hp = e.hp; t.status = e.status;
    }
    if (t.f.rideMaxHp > 0 && t.rideHp > 0) {
      // BATTLE_DamageSub：骑宠分到的伤害（BH 的 p），骑宠 HP 到 0 就落马，换回人的形象
      if (e.petDamage > 0) this.popup(t, now, { text: String(e.petDamage), color: FONT.RED, dy: 25 });
      t.rideHp = e.rideHp;
      if (e.fall) {
        t.rideHp = 0;
        t.f.sprite = t.f.fallSprite;
        if (t.f.slot === this.me) this.host.chat("你的座骑受伤过重，已退出战斗。", FONT.YELLOW);
      }
    }
    if (e.actorHp > a.hp) this.popup(a, now, { text: String(e.actorHp - a.hp), color: FONT.GREEN });
    a.hp = e.actorHp;
    // 击飞与倒地：多段攻击留到最后一段（否则第一下就把人打飞、后面全是空动作）
    if (!a.multiHit) this.hitFinish(e, t, a, now);
  }

  /** 一击的收尾：击飞（flyMode）或倒地。多段攻击由最后一段调，前面的段只做受伤演出 */
  private hitFinish(e: BattleEvent, t: Fighter, a: Fighter, now: number) {
    if (e.fly) {
      t.motion = null;
      // 击飞（oft.cpp case 55：ATT_AKO1 / AKO2）：朝攻击者的反方向飞出画面（SE 11），飞出去就离场；服务端已把他请出战斗。
      // 原版每帧 63 像素；速度是独立的 rules.flySpeed（额外新功能，BattleStart.flySpeed 百分比），1 是原版。
      // fly=3 是 flymode 必飞（额外新功能）：一边飞一边转圈，先飞向画面边缘，撞"墙"弹回斜后方，再弹出画面消失。
      t.dead = true; t.status = 0; t.play(ANIM.DAMAGE, now);
      sfx(11, t.x);
      const dx = t.x - a.x, dy = t.y - a.y, len = Math.hypot(dx, dy) || 1;
      const spd = 63 * this.flySpeed / FRAME;
      t.fly = [dx / len * spd, dy / len * spd];
      if (e.fly >= 3) { t.spinAt = now; t.bounce = this.bounceDir(t); } else t.spinAt = 0; // 预先算好撞墙后弹回的方向
      if (t.f.slot === this.me) this.host.chat(e.fly >= 3 ? "你被击飞，重重撞在了墙上！" : "你被击飞了！", FONT.YELLOW);
    } else if (e.dead) {
      t.dead = true; t.status = 0;
      if (!this.quick) this.slowUntil = Math.max(this.slowUntil, now + Math.max(0, t.shakeUntil - now)); // 打倒的瞬间到他抖完：慢动作
      // 走回原位后才倒下（VCT_NO_DIE）；没有击退动作（防御中、无效……）就直接倒
      if (t.motion) t.dying = true; else this.die(t, now);
    }
  }

  /** 被击退：朝攻击者的反方向退 52.5 像素（会心 81），停 16 帧，再走回原位（倒下的 1 像素 / 帧、其余 2.5）。dying 为真时回到原位就倒下 */
  private knockback(t: Fighter, a: Fighter, now: number, crit: boolean, dying: boolean) {
    const dx = t.x - a.x, dy = t.y - a.y, len = Math.hypot(dx, dy) || 1, dist = crit ? 81 : 52.5;
    const shake = Math.max(0, t.shakeUntil - now);
    t.motion = { phase: "back", from: [t.x, t.y], to: [t.x + dx / len * dist, t.y + dy / len * dist * 0.75], at: now + shake, ms: (crit ? 18 : 15) * FRAME };
    t.dying = dying;
  }

  /**
   * flymode 必飞（fly=3）撞墙后的弹回方向（额外新功能）：先撞上的那面"墙"按镜像反弹，再混入随机斜向，
   * 弹回速度是撞墙前的六成。返回速度向量；fly=null 时不反弹（普通击飞）。
   */
  private bounceDir(t: Fighter): [number, number] {
    const spd = 63 * this.flySpeed / FRAME * 0.6;
    let [vx, vy] = t.fly!;
    // 找先撞上的边缘：x 出画面是"左右墙"（vx 镜像），y 出画面是"上下墙"（vy 镜像）
    const tx = vx > 0 ? (920 - t.x) / vx : vx < 0 ? (t.x + 120) / -vx : Infinity;
    const ty = vy > 0 ? (720 - t.y) / vy : vy < 0 ? (t.y + 120) / -vy : Infinity;
    if (tx <= ty) vx = -vx; else vy = -vy;
    // 随机偏一个角度（±45° 内），每次弹的方向都不一样
    const ang = Math.atan2(vy, vx) + (Math.random() - 0.5) * Math.PI / 2;
    return [Math.cos(ang) * spd, Math.sin(ang) * spd];
  }

  /** 倒下：播一次倒地动画，播完头上绕星星、SE 6（VCT_NO_DIE+2 set_piyo_loop） */
  private die(t: Fighter, now: number) {
    t.dying = false; t.deadAt = now; t.play(ANIM.DEAD, now);
  }

  /** 攻击者头上的技能图示（set_damage_num 的图示型：目标 y-48，静止 84 帧） */
  private skillIcon(a: Fighter, code: number, now: number) {
    const img = SKILL_ICON[code];
    if (!img) return;
    const x = a.x, y = a.y - 48;
    this.fx.push({ at: now, ms: 84 * FRAME, draw: (_k, age) => { if (img >= 100000) this.animAt(img, x, y, age); else this.host.ui.image(img, x, y); } });
  }

  // ---------------- 每帧 ----------------

  private lastNow = 0;
  /** 战斗的时钟：平常跟着真实时间走，慢动作（slowUntil 之前）时只走 1/4 */
  private vnow = performance.now();
  private slowUntil = 0;
  /** 飞行物（弓箭等）与击飞的速度倍数（rules.missileSpeed / flySpeed，BattleStart 带来的百分比；1 是原版） */
  private missileSpeed = 1;
  private flySpeed = 1;

  frame(realNow: number) {
    const ui = this.host.ui;
    const rdt = this.lastNow > 0 ? Math.min(100, realNow - this.lastNow) : FRAME;
    this.lastNow = realNow;
    const dt = this.vnow < this.slowUntil ? rdt / 4 : rdt;
    this.vnow += dt;
    const now = this.vnow;
    for (const f of this.fighters.values()) {
      if (f.gone) continue;
      if (f.fly) {
        f.x += f.fly[0] * dt; f.y += f.fly[1] * dt;
        // flymode 必飞（fly=3）：飞行途中像捕捉演出那样原地转圈（每 80ms 换一个方向，转个不停），撞到画面边缘（"墙"）反弹弹回，之后再弹出画面消失
        if (f.spinAt > 0) { const d = Math.floor((now - f.spinAt) / 80) & 7; if (d !== f.dir) f.dir = d; }
        if (f.bounce) {
          if (f.x < 0 || f.x > 800) { f.x = Math.max(0, Math.min(800, f.x)); f.fly = f.bounce; f.bounce = null; sfx(10, f.x); }
          else if (f.y < 0 || f.y > 600) { f.y = Math.max(0, Math.min(600, f.y)); f.fly = f.bounce; f.bounce = null; sfx(10, f.x); }
          continue;
        }
        if (f.x < -120 || f.x > 920 || f.y < -120 || f.y > 720) { f.gone = true; f.fly = null; }
        continue;
      }
      const m = f.motion;
      if (m && now >= m.at) {
        const k = Math.min(1, (now - m.at) / m.ms);
        f.x = m.from[0] + (m.to[0] - m.from[0]) * k; f.y = m.from[1] + (m.to[1] - m.from[1]) * k;
        if (k >= 1) {
          if (m.phase === "back") f.motion = { phase: "wait", from: m.to, to: m.to, at: now, ms: 16 * FRAME };
          else if (m.phase === "wait") {
            const d = Math.hypot(f.homeX - f.x, f.homeY - f.y);
            f.motion = { phase: "return", from: [f.x, f.y], to: [f.homeX, f.homeY], at: now, ms: Math.max(1, d / (f.dying ? 1 : 2.5) * FRAME) };
            f.play(ANIM.WALK, now, true);
          } else {
            f.motion = null;
            if (f.dying) this.die(f, now); else if (!f.dead) f.play(ANIM.STAND, now, true);
          }
        }
      }
      // 倒地动画播完：星星绕头 + SE 6（VCT_NO_DIE+2）
      if (f.dead && f.deadAt > 0 && !f.stars) {
        const def = this.host.assets.anim(f.f.sprite), act = def && findAction(def, f.dir, ANIM.DEAD);
        const len = act && act.frames.length ? act.frames.length * Math.max(1, act.ticks) * FRAME : 600;
        if (now - f.deadAt >= len) { f.stars = true; sfx(6, f.x); }
      }
    }
    while (this.queue.length > 0 && this.queue[0](now)) this.queue.shift();
    const idle = this.queue.length === 0;
    if (idle && !this.end && this.menuAt === 0 && this.tiles !== null && !(this.surprise === 2 && this.turns === 0)) this.openMenu(now);

    this.drawBackground();
    this.drawFighters(now);
    this.drawFx(now);
    if (this.watch) { // 观战：上方写着观战中，右下角可以离开
      ui.box(400 - 80, 40, 400 + 80, 62, "rgba(0,0,0,0.6)", true);
      ui.texts.push({ x: 400, y: 44, text: `观战中　第 ${this.turns + 1} 回合`, color: FONT.YELLOW, align: "center" });
      if (ui.text(640, 500, "【 离开观战 】", FONT.AQUA, "watch-leave")) this.host.send("leave", -1);
    }
    // AI_Choosen：自动战斗决定的事，播放中靠右画在 (640 − 宽 − 4, 440) + (80, 60)
    if (this.aiLabel && this.menuAt === 0 && this.host.auto()) {
      ui.text(720 - 4 - measure(this.aiLabel), 500, this.aiLabel, FONT.YELLOW);
    }
    if (this.banner.text && now < this.banner.until) {
      const w = measure(this.banner.text) + 24;
      ui.box(400 - w / 2, 12, 400 + w / 2, 34, "rgba(0,0,0,0.6)", true);
      ui.texts.push({ x: 400, y: 16, text: this.banner.text, color: FONT.YELLOW, align: "center" });
    }
    // SurprisalDisp：第一回合播完之前显示
    // 战场属性（BV）：画在左上角
    if (this.fieldAttr > 0 && this.fieldAttr < ELEM.length) { ui.text(16, 16, `战场属性：${ELEM[this.fieldAttr]}`, FONT.YELLOW); ui.image(FX.ATR_ICON + this.fieldAttr, 688, 476); } // disp_attrib：右下角 CG_ATR_ICON_*_BATTLE
    if (this.surprise && this.turns === 0) {
      ui.window(304, 252, 3, 2);
      ui.text(304 + 38, 252 + 40, this.surprise === 2 ? " 遭敌偷袭 " : "出其不意的攻击", FONT.WHITE);
    }
    if (this.menuAt > 0 && !this.end) this.menu(now);
    if (this.petMenuAt > 0 && !this.petSent && !this.end) this.petMenu(now);
    // 右下角的恶魔宝石（额外新功能）：与地图画面同一个开关，点了会聊天提示开始 / 停止；战斗里点了等回到地图再开始走
    if (!this.quick) {
      if (gem.frame(this.host.ui, GEM_POS[0], GEM_POS[1], this.host.autoEncount(), "gem-enc")) this.host.setAutoEncount(!this.host.autoEncount());
      if (this.host.ui.hovered("gem-enc")) this.host.ui.bottomLine = this.host.autoEncount() ? "自动遇敌开着，点这里停止。" : "自动遇敌（恶魔宝石）：点这里开始原地遇敌。";
      // 自动战斗（额外新功能）：恶魔宝石与强力伴侣中间，彩色 = 开、灰色 = 关，点一下切换并聊天提示
      if (gem.autoFrame(this.host.ui, AUTO_POS[0], AUTO_POS[1], this.host.autoSetting(), "gem-auto")) this.host.toggleAuto();
      if (this.host.ui.hovered("gem-auto")) this.host.ui.bottomLine = this.host.autoSetting() ? "自动战斗开着，点这里关闭。" : "自动攻击模式（自动战斗）：点这里开启。";
    }
    if (idle && this.end) {
      if (!this.endIdleAt) this.endIdleAt = now;
      if (now - this.endIdleAt > 600) this.host.finish(this.end);
    }
    const fade = 1 - Math.min(1, (now - this.startAt) / 400);
    if (fade > 0) ui.box(SCENE_X0, 0, SCENE_X1, 600, `rgba(0,0,0,${fade.toFixed(2)})`, true);
  }

  /** 快速战斗的一帧：播完排队的动画（静音、快进），轮到下指令就马上照战斗设定下；打完回到地图。只在画面上方写一行字 */
  quickFrame(now: number) {
    if (this.queue.length > 0) {
      const mute = sfx;
      setSfx(() => {});
      let t = Math.max(this.clock, now), n = 0;
      try {
        while (this.queue.length > 0 && n++ < 200000) { if (this.queue[0](t)) this.queue.shift(); else t += 50; }
      } finally { setSfx(mute); }
      this.queue.length = 0;
      this.clock = t;
      this.fx = [];
    }
    if (this.end) { this.host.finish(this.end); return; }
    if (this.menuAt === 0 && !(this.surprise === 2 && this.turns === 0)) this.openMenu(now);
    if (this.menuAt > 0 && !this.sent) this.autoCommand();
    // "快速战斗中"的提示只在打得久的时候显示（等队友下指令、服务端慢）：一般一场几百毫秒就打完，
    // 一出现就消失看起来像弹窗闪了一下
    if (this.quickAt === 0) this.quickAt = now;
    if (now - this.quickAt < 1500) return;
    const label = `快速战斗中…　第 ${this.turns + 1} 回合`, ui = this.host.ui;
    ui.box(400 - 90, 40, 400 + 90, 62, "rgba(0,0,0,0.6)", true);
    ui.texts.push({ x: 400, y: 44, text: label, color: FONT.YELLOW, align: "center" });
  }
  private quickAt = 0; // 快速战斗开始画的时刻
  private aiSaid = new Set<string>(); // 智能战斗这一场说过的话（每回合都缺补血时不要一直刷）

  private openMenu(now: number) {
    if (this.watch) return;
    const me = this.fighters.get(this.me);
    if (!me || me.gone) return;
    this.menuAt = now; this.deadline = now + this.turnMs;
    if (!this.quick) sfx(202, 400); // BattleMenuProc：面板出现（快速战斗没有面板，不放）
    this.petMenuAt = 0; this.petSent = this.myPet() === null;
    if (me.dead) {
      // 自己倒下：没有人的指令，宠物也不下指令（BattleMenuProc 送 "W|FF|FF"）
      this.sent = true;
      if (!this.petSent) this.sendPet(-1, -1);
      return;
    }
    this.sent = false;
    this.offButtons();
    this.capturing = this.lastButton === "capture" && this.petCount() < 5;
    this.selecting = this.lastButton === "attack" || this.capturing;
    // 上回合用了咒术：直接打开咒术窗口（battleButtonBak2 = 1），沉默中不开
    this.magicMenu = this.lastButton === "magic" && me.status !== ST_NOCAST;
  }

  /** 出场中还站着的自己的宠物（p_party[BattleMyNo + 5]）与它在宠物栏的资料 */
  private myPet(): { a: Fighter; info: PetInfo } | null {
    const a = this.fighters.get(this.me + 5);
    const p = this.host.pets();
    const info = p?.pets.find((x) => x.slot === p.battle);
    if (!a || a.dead || a.gone || !info) return null;
    return { a, info };
  }

  private petCount(): number { return this.host.pets()?.pets.length ?? 0; }

  private drawBackground() {
    const ui = this.host.ui, t = this.tiles;
    if (!t || t.length < 400) return;
    // 20×20 的图样斜向铺开；800×600 下 20×20 盖不满四角（原版 800 模式改用 33×33 的 .sabex），这里按 20 取模铺 30×30
    const R = 30, c = (R - 1) / 2;
    for (let i = 0; i < R; i++) for (let j = 0; j < R; j++) {
      const n = t[((i + 25) % 20) * 20 + ((j + 25) % 20)];
      if (!n) continue;
      ui.image(n, 400 + (i - c) * 32 + (j - c) * 32, 300 + (i - c) * 24 - (j - c) * 24);
    }
  }

  private drawFighters(now: number) {
    const ui = this.host.ui, assets = this.host.assets;
    const list = [...this.fighters.values()].filter((a) => !a.gone && !a.hidden).sort((p, q) => p.y - q.y);
    for (const a of list) {
      const fr = a.frame(assets, now);
      a.rect = null;
      if (!fr) {
        // 这套资源没有它的动画（如奇宝 104152、霍尔克 104153 是后来补丁包的图，原客户端 spradrn 最大只到 103277）：
        // 画一个虚框占位，点选目标时照样能点到（以前没有范围就选不到它）
        if (!a.dead) {
          a.rect = [a.x - 30, a.y - 84, 60, 88];
          ui.box(a.x - 30, a.y - 84, a.x + 30, a.y + 4, "rgba(255,255,255,0.35)", false);
          ui.texts.push({ x: Math.round(a.x), y: Math.round(a.y - 48), text: "？", color: FONT.GRAY, align: "center" });
        }
        continue;
      }
      const e = assets.image(fr[0]);
      const shake = now < a.shakeUntil ? (Math.floor(now / FRAME) % 2 ? 4 : -4) : 0; // case 11：以 4 像素幅度来回抖
      ui.image(fr[0], a.x + fr[1] + shake, a.y + fr[2], undefined, true);
      // 图像或它所在的图集页没就绪（转场、显存预算把页释放了又重拉）时 ui.image 会静默不画：
      // 画"？"占位，不然就是能打能挨打却看不见的"空气怪"，也没有热区可以点选目标
      if (e) {
        a.rect = [a.x + fr[1] + e.ox, a.y + fr[2] + e.oy, e.w, e.h];
        if (assets.page(e.set, e.page) === null && !a.dead) {
          a.rect = [a.x - 30, a.y - 84, 60, 88];
          ui.box(a.x - 30, a.y - 84, a.x + 30, a.y + 4, "rgba(255,255,255,0.35)", false);
          ui.texts.push({ x: Math.round(a.x), y: Math.round(a.y - 48), text: "？", color: FONT.GRAY, align: "center" });
        }
      } else if (!a.dead) {
        a.rect = [a.x - 30, a.y - 84, 60, 88];
        ui.box(a.x - 30, a.y - 84, a.x + 30, a.y + 4, "rgba(255,255,255,0.35)", false);
        ui.texts.push({ x: Math.round(a.x), y: Math.round(a.y - 48), text: "？", color: FONT.GRAY, align: "center" });
      }
      // 倒地后的星星（set_piyo_loop）：3 颗 SPR_star 绕着头顶转，椭圆 ±24 × ±10，一圈 60 帧，相位各差 1/3
      if (a.stars && e) {
        const cx = a.x, cy = a.y + fr[2] + e.oy, t = Math.floor(now / FRAME);
        for (let i = 0; i < 3; i++) { const th = ((t + i * 20) % 60) / 60 * Math.PI * 2; this.animAt(FX.STAR, cx + Math.cos(th) * 24, cy + Math.sin(th) * 10, now); }
      }
      if (a.reversed && !a.dead) this.animAt(FX.REVERSE, a.x, a.y - 64, now); // BR：属性反转中（SPR_zokusei 循环）
    }
    for (const a of list) {
      // 头顶名字（BattleNameDisp：F11 开关，全部 20 人 "名字 LVn"，自己与自己的宠物黄字）；敌人的常显（原版要滑鼠移上去才显示）
      // 名字在 y-104，不压下方 y-80 起的血条
      if (!a.dead && (a.f.slot >= 10 || this.host.names())) ui.texts.push({ x: Math.round(a.x), y: Math.round(a.y - 104), text: `${a.f.name} LV${a.f.level}`, color: a.f.slot === this.me || a.f.slot === this.me + 5 ? FONT.YELLOW : FONT.WHITE, align: "center" });
      // 异常状态动画（katino）
      if (a.status > 0 && !a.dead) this.animAt(STATUS_SPR[a.status], a.x, a.y - 64, now);
      // 己方头顶的血条（HpMeterDisp）
      if (a.f.slot >= 10 || a.dead || a.hp <= 0) continue;
      const mx = Math.round(a.x), my = Math.round(a.y - 80);
      ui.image(a.f.slot === this.me ? CG.BAR_PLAYER : CG.BAR_PET, mx, my);
      const w = Math.round(a.hp / Math.max(1, a.f.maxHp) * 40);
      ui.box(mx - 21, my - 3, mx - 21 + w, my - 1, SYS.GREEN, true);
      if (a.f.slot === this.me) {
        const m = Math.round(a.mp / Math.max(1, a.f.maxMp) * 40);
        ui.box(mx - 21, my + 1, mx - 21 + m, my + 3, SYS.YELLOW, true);
      }
      // 骑着宠物时下方再画骑宠的血条（HpMeterDisp：onRide > 0 时 meterX + 20、meterY + 25）
      if (a.f.rideMaxHp > 0 && a.rideHp > 0) {
        const rx = mx + 20, ry = my + 25;
        ui.image(CG.BAR_PET, rx, ry);
        ui.box(rx - 21, ry - 1, rx - 21 + Math.round(a.rideHp / a.f.rideMaxHp * 40), ry + 1, SYS.GREEN, true);
      }
    }
  }

  /** 画一个循环播放的动画（状态标记、飞行物） */
  private animAt(id: number, x: number, y: number, now: number, dir = 0, type = ANIM.STAND) {
    const def = this.host.assets.anim(id);
    const act = def && findAction(def, dir, type);
    if (!act || act.frames.length === 0) return;
    const ms = Math.max(1, act.ticks) * FRAME;
    const [img, fx, fy] = act.frames[((Math.floor(now / ms) % act.frames.length) + act.frames.length) % act.frames.length]; // now 可能略小于 0（特效在这一帧稍后才建立）
    if (img >= 0) this.host.ui.image(img, x + fx, y + fy, undefined, true);
  }

  private drawFx(now: number) {
    this.fx = this.fx.filter((f) => now - f.at < f.ms);
    for (const f of this.fx) f.draw(Math.min(1, (now - f.at) / f.ms), now - f.at);
  }

  private menu(now: number) {
    const ui = this.host.ui;
    if (this.sent) return;
    // 面板从右边滑入：每帧移动量 24、23 … 0，共 300 像素（buttonX 820+160 → 680）
    const f = Math.min(25, Math.floor((now - this.menuAt) / FRAME));
    const moved = 25 * f - f * (f + 1) / 2;
    const bx = 680 + (300 - moved), by = 65;
    if (!this.sent) {
      const rest = Math.max(0, this.deadline - now);
      this.countdown(rest);
      if (rest <= 0) { this.submit("none", -1); return; }
      if (this.host.auto() && this.turnMs - rest >= 1000) { this.autoCommand(); return; } // 面板出现 1 秒后自动下指令（倒数显示 29）
    }
    ui.image(CG.BTN_BASE, bx, by); // 底板在下（DISP_PRIO_MENU），按钮在上（DISP_PRIO_IME3）
    const btn = (num: number, id: string, on: boolean) => {
      ui.image(num + (on ? 1 : 0), bx, by, id);
      return ui.clicked(id);
    };
    if (btn(CG.BTN_ATTACK, "b-attack", this.selecting && !this.capturing && !this.magicItem)) {
      const on = !(this.selecting && !this.capturing && !this.magicItem);
      this.offButtons(); this.selecting = on;
    }
    const todo = (name: string) => { this.host.chat(`${name}尚未开放。`, FONT.RED); };
    // BattleButtonJujutsu：沉默中按不下去（NoCastFlag）
    const nocast = this.fighters.get(this.me)?.status === ST_NOCAST;
    if (nocast) this.magicMenu = false;
    if (btn(CG.BTN_JUJUTU, "b-jujutu", this.magicMenu || this.magicItem !== null) && !nocast) {
      const open = !(this.magicMenu || this.magicItem);
      this.offButtons(); this.magicMenu = open;
    }
    const full = this.petCount() >= 5; // BattleButtonCapture：宠物栏满了不能捕捉，按钮上打叉
    if (btn(CG.BTN_CAPTURE, "b-capture", this.capturing) && !full) {
      const on = !this.capturing;
      this.offButtons(); this.capturing = on; this.selecting = on;
    }
    if (full) ui.image(CG.BTN_CROSS, bx + 28, by - 18);
    // BattleButtonHelp：切换求救（lssproto_HL_send），服务端回 HL 盖过去；不能求救的地方按钮打叉（NoHelpFlag）
    const [floor] = this.host.place();
    const noHelp = this.pvp || floor >= 8200 && floor <= 8213 || floor >= 30017 && floor <= 30021; // PvP 不能求救（NoHelpFlag）
    if (btn(CG.BTN_HELP, "b-help", this.helpFlag) && !noHelp) { this.helpFlag = !this.helpFlag; this.host.sendHelp(this.helpFlag); }
    if (noHelp) ui.image(CG.BTN_CROSS, bx + 82, by - 18);
    if (btn(CG.BTN_GUARD, "b-guard", false)) { this.lastButton = "guard"; this.submit("guard", -1); }
    if (btn(CG.BTN_ITEM, "b-item", this.itemMenu)) { const on = !this.itemMenu; this.offButtons(); this.itemMenu = on; }
    if (btn(CG.BTN_PET, "b-pet", this.petChange)) { const on = !this.petChange; this.offButtons(); this.petChange = on; }
    if (btn(CG.BTN_ESCAPE, "b-escape", false)) { this.lastButton = "escape"; this.submit("escape", -1); }
    const tips: Record<string, string> = { "b-attack": "攻击。", "b-guard": "防御。", "b-escape": "逃脱。", "b-help": "求救。",
      "b-capture": full ? "不能再捕获更多的宠物了。" : "捕获。", "b-jujutu": nocast ? "沉默中无法吟唱咒术。" : "吟唱咒术。", "b-pet": "更换宠物。" };
    for (const id in tips) if (ui.hovered(id)) ui.bottomLine = tips[id];
    if (this.magicItem) this.magicTarget(this.magicItem);
    else if (this.itemPick) this.itemTarget(this.itemPick);
    else if (this.selecting) this.selectTarget();
    if (this.itemMenu) this.itemList();
    if (this.magicMenu) this.magicWindow();
    if (this.petChange) this.petChangeWindow();
  }

  /**
   * 换宠物的窗口：列出待命 / 出战的宠物（pc.selectPetNo），名字水蓝（倒下的红、出战中的黄）居中画在 (x + 17, y + 10)，
   * 属性图在 (x + 214, 行 + 8)；下一行等级 "%3d"、HP "%4d" / 最大 HP "%4d"，再下一行忠诚度 "%3d"，每只占 87。
   * 点了还站着、不是出战中的宠物就送 "S|格位"；有出战的宠物时左下"收回"送 "S|-1"、右下关闭，否则关闭在中间。
   */
  private petChangeWindow() {
    const ui = this.host.ui, wx = PETCHG.X, wy = PETCHG.Y, mx = wx + Math.floor(PETCHG.W / 2), my = wy + Math.floor(PETCHG.H / 2);
    if (ui.mouse.rightClicked) { this.petChange = false; return; }
    ui.hitBox(wx, wy, wx + PETCHG.W, wy + 380, "bpet-wnd", false);
    ui.image(PETCHG.WND, mx, my);
    const p = this.host.pets();
    const cur = p?.battle ?? -1;
    const list = (p?.pets ?? []).filter((x) => x.state === "standby" || x.state === "battle");
    const x = wx + 17;
    let y = wy + 10;
    for (const pet of list) {
      const a = pet.slot === cur ? this.fighters.get(this.me + 5) : undefined;
      const hp = a && !a.gone ? a.hp : pet.hp;
      const color = pet.slot === cur ? FONT.YELLOW : hp <= 0 ? FONT.RED : FONT.AQUA;
      const name = pet.freeName || pet.name, id = `bpet-${pet.slot}`;
      const clicked = ui.text(x + Math.max(0, (16 * 7 - measure(name)) / 2), y, name, color, id);
      const icons: number[] = [];
      ATR_ICONS.forEach(([big, sml], i) => { const v = pet.attrs[i] ?? 0; if (v > 0) icons.push(v > 50 ? big : sml); });
      icons.slice(0, 2).forEach((g, i) => ui.image(g, wx + 214 + i * 16, y + 8));
      y += 26;
      ui.text(x + 27, y, String(pet.level).padStart(3, " "), color);
      ui.text(x + 110, y, String(hp).padStart(4, " "), color);
      ui.text(x + 160, y, String(pet.maxHp).padStart(4, " "), color);
      y += 25;
      ui.text(x + 60, y, String(pet.loyalty).padStart(3, " "), color);
      y += 36;
      if (clicked && hp > 0 && pet.slot !== cur) { this.submitPet(pet.slot); return; }
    }
    if (list.length === 0) ui.text(x + 11, y, "没有参战的宠物", FONT.WHITE);
    if (list.length > 0 && cur >= 0) {
      if (ui.image(PETCHG.RETURN_BTN, wx + 70, wy + 367, "bpet-return") && ui.clicked("bpet-return")) { this.submitPet(-1); return; }
      if (ui.image(CG.CLOSE_BTN, wx + 187, wy + 367, "bpet-close") && ui.clicked("bpet-close")) this.petChange = false;
    } else if (ui.image(CG.CLOSE_BTN, mx, wy + 367, "bpet-close") && ui.clicked("bpet-close")) this.petChange = false;
  }

  private submitPet(slot: number) {
    if (this.sent) return;
    this.sent = true; this.offButtons(); this.lastButton = "pet";
    this.host.send("pet", -1, slot);
    this.afterPlayer("pet");
  }

  /** BattleButtonOff：按另一个按钮时先把其他按钮的状态（选目标、道具选单、咒术窗口）关掉 */
  private offButtons() {
    this.selecting = false; this.capturing = false; this.itemMenu = false; this.magicMenu = false; this.magicItem = null; this.petChange = false;
    this.itemPick = null;
  }

  /** 装备着的道具带的咒术（magic[0..4]，来自 InvItem.magic） */
  private magics(): InvItem[] {
    return this.host.inventory().items.filter((i) => i.slot < 5 && i.magic).sort((p, q) => p.slot - q.slot);
  }

  /**
   * 咒术窗口：名字在 (x + 30, y + 35 + 28n)（MP 不够红字、地图专用灰字）；鼠标停在名字上时 "%2d/%2d"（要的 MP / 现在的 MP）画在 (x + 155, y + 183)，
   * 说明从 (x + 74, y + 208) 起每 22 字节一行，道具图画在 (x + 37, y + 220)；关闭钮在 (mx, y + 272)。点了能用的咒术就进入选目标；右键关闭。
   */
  private magicWindow() {
    const ui = this.host.ui, x = JUJUTU.X, y = JUJUTU.Y, mx = x + Math.floor(JUJUTU.W / 2), my = y + Math.floor(JUJUTU.H / 2);
    if (ui.mouse.rightClicked) { this.magicMenu = false; return; }
    ui.hitBox(x, y, x + JUJUTU.W, y + JUJUTU.H, "bmagic-wnd", false);
    ui.image(JUJUTU.WND, mx, my + 4);
    const me = this.fighters.get(this.me);
    const mp = me?.mp ?? 0;
    // 装备位上最多两套咒术（第二套是私服扩展）：列成两行
    const list: { m: InvItem; which: 1 | 2 }[] = [];
    this.magics().forEach((i) => {
      list.push({ m: i, which: 1 });
      if (i.magic2) list.push({ m: i, which: 2 });
    });
    if (list.length === 0) ui.text(x + 30, y + 35, "没有咒术", FONT.WHITE);
    list.forEach(({ m, which }, i) => {
      const name = which === 2 ? m.magic2 : m.magic, memo = which === 2 ? m.magic2Memo : m.magicMemo,
        mm = which === 2 ? m.magic2Mp : m.magicMp, fld = which === 2 ? m.magic2Field : m.magicField,
        tgt = which === 2 ? m.magic2Target : m.magicTarget, dead = which === 2 ? m.magic2Dead : m.magicDead;
      const id = `bmagic-${m.slot}-${which}`;
      const color = fld === MAGIC_FIELD_MAP ? FONT.GRAY : mm > mp ? FONT.RED : FONT.WHITE;
      const pad = Math.max(0, (16 * 8 - measure(name)) / 2); // CenteringStr(MAGIC_NAME_LEN)
      const clicked = ui.text(x + 30 + pad, y + 35 + i * 28, name, color, id);
      if (ui.hovered(id)) {
        ui.text(x + 155, y + 183, `${String(mm).padStart(2, " ")}/${String(mp).padStart(2, " ")}`, FONT.WHITE);
        wrapBytes(memo, 22).forEach((l, k) => ui.text(x + 74, y + 208 + k * 24, l, FONT.WHITE));
        ui.image(m.image, x + 37, y + 220);
      }
      if (clicked && fld !== MAGIC_FIELD_MAP && mm <= mp) {
        this.magicMenu = false; this.magicItem = { m, which };
        if (tgt === M_MYSELF) this.submitMagic({ m, which }, this.me); // 只能对自己：直接送出
      }
    });
    if (ui.image(CG.CLOSE_BTN, mx, y + 272, "bmagic-close") && ui.clicked("bmagic-close")) this.magicMenu = false;
  }

  /**
   * 咒术的选目标（BattleTargetSelect 的 BATTLE_JUJUTU）：按咒术的目标种类决定哪些人能点、送出的目标编号：
   * 单人送位置；我方全体 20、敌方全体 21、全体 22；"点哪边就是哪边"按点的那边送 20 / 21；一排按点的人在哪排送 26 / 25 / 23 / 24；
   * 不能对倒下的人用的咒术（deadTargetFlag 为假）倒下的人不能点。鼠标停着时同一组的人一起框起来。右键回到咒术窗口。
   */
  private magicTarget(sel: { m: InvItem; which: 1 | 2 }) {
    const m = sel.which === 2
      ? { ...sel.m, magic: sel.m.magic2, magicMemo: sel.m.magic2Memo, magicMp: sel.m.magic2Mp, magicField: sel.m.magic2Field, magicTarget: sel.m.magic2Target, magicDead: sel.m.magic2Dead }
      : sel.m;
    this.chooseTarget(m.magicTarget, m.magicDead, (to) => this.submitMagic(sel, to), () => { this.magicItem = null; this.magicMenu = true; });
  }

  /**
   * 战斗中道具的选目标（BattleTargetSelect 的 BATTLE_ITEM）：目标种类同咒术的 0..4（自己 / 其他人 / 我方全体 / 对方全体 / 全体），
   * 目标栏 100 以上可以点倒下的人。右键回到道具选单。
   */
  private itemTarget(it: InvItem) {
    this.chooseTarget(it.target % 100, it.target >= 100, (to) => this.submitItem(it.slot, to), () => { this.itemPick = null; this.itemMenu = true; });
  }

  /** 按目标种类决定能点的人与送出的目标编号（咒术与道具共用），onBack 是右键 */
  private chooseTarget(type: number, dead: boolean, onPick: (to: number) => void, onBack: () => void) {
    const ui = this.host.ui, me = this.me, mine = me < 10;
    const m = { magicTarget: type, magicDead: dead };
    if (ui.mouse.rightClicked) { onBack(); return; }
    let wy = 416;
    if (ui.mouse.y > 400) wy = 4;
    ui.window(290, wy, 3, 2);
    ui.text(290 + 38, wy + 28, "请选择", FONT.YELLOW);
    ui.text(290 + 38, wy + 52, "您的目标", FONT.YELLOW);
    const side = (s: number) => s < 10;
    const row = (s: number) => Math.floor(s / 5);
    const ok = (s: number): boolean => {
      switch (m.magicTarget) {
        case M_MYSELF: return s === me;
        case M_ALLMYSIDE: return side(s) === mine;
        case M_ALLOTHERSIDE: case M_SINGLE: case M_ALL_ROWS: return side(s) !== mine;
      }
      return true;
    };
    const send = (s: number): number => {
      switch (m.magicTarget) {
        case M_ALLMYSIDE: return mine ? 20 : 21;
        case M_ALLOTHERSIDE: return mine ? 21 : 20;
        case M_ALL: return 22;
        case M_WHOLEOTHERSIDE: return s < 10 ? 20 : 21;
        case M_ALL_ROWS: return mine ? 21 : 20;
        case M_ONE_ROW: return [26, 25, 23, 24][row(s)];
      }
      return s;
    };
    // 同一组：单人只有自己；整边 / 全体 / 一排按目标编号相同
    let hot = -1;
    const cand = [...this.fighters.values()].filter((a) => ok(a.f.slot) && !a.gone && !a.hidden && a.rect && (m.magicDead || !a.dead));
    for (const a of cand) {
      const [x, y, w, h] = a.rect!;
      if (ui.hitBox(x, y, x + w, y + h, `mt-${a.f.slot}`)) hot = a.f.slot;
      if (ui.clicked(`mt-${a.f.slot}`)) { onPick(send(a.f.slot)); return; }
    }
    if (hot < 0) return;
    const group = send(hot) >= 20 ? cand.filter((a) => send(a.f.slot) === send(hot)) : cand.filter((a) => a.f.slot === hot);
    for (const a of group) {
      const [x, y, w, h] = a.rect!;
      if (a.f.slot !== hot) ui.box(x, y, x + w, y + h, boxColor(), false);
      if (a.f.slot < 10) ui.texts.push({ x: a.x, y: y - 16, text: `${a.f.name} LV${a.f.level}`, color: FONT.WHITE, align: "center" }); // 敌人头上常显名字，滑过时不再画一次（会重影）
    }
  }

  private submitMagic(sel: { m: InvItem; which: 1 | 2 }, target: number) {
    if (this.sent) return;
    this.sent = true; this.offButtons(); this.lastButton = "magic";
    // 第二套咒术：装备位 +100（服务端与地图上 MagicUse 的约定一致），目标编号照旧原样传
    const eslot = sel.which === 2 ? sel.m.slot + 100 : sel.m.slot;
    this.host.send("magic", target, eslot);
    this.afterPlayer("magic");
  }

  /** 战斗中的道具选单：列出能在战斗中用的回复道具，点一下对自己使用（单人战斗没有其他队友）；右键关闭 */
  private itemList() {
    const ui = this.host.ui;
    if (ui.mouse.rightClicked) { this.itemMenu = false; return; }
    const list = battleItems(this.host.inventory());
    const w = 4, h = Math.max(2, Math.ceil((list.length * 22 + 50) / 48)), x = 520, y = 120;
    ui.window(x, y, w, h, "bitem-wnd");
    ui.text(x + 20, y + 16, "使用道具：", FONT.YELLOW);
    if (list.length === 0) ui.text(x + 20, y + 44, "没有可以使用的道具。", FONT.WHITE);
    list.slice(0, 10).forEach((it, i) => {
      const label = it.pile > 1 ? `${it.name} ×${it.pile}` : it.name;
      if (ui.text(x + 20, y + 44 + i * 22, label, FONT.WHITE, `bitem-${it.slot}`)) {
        this.itemMenu = false; this.lastButton = "item";
        if (it.target % 100 === 0) this.submitItem(it.slot, this.me); // 只能对自己：直接送出
        else this.itemPick = it;
      }
      if (ui.hovered(`bitem-${it.slot}`)) ui.bottomLine = it.memo.trim();
    });
  }

  private submitItem(slot: number, target: number) {
    if (this.sent) return;
    this.sent = true; this.offButtons();
    this.host.send("item", target, slot);
    this.afterPlayer("item");
  }

  /** 自动战斗（aismart.ts smartChoose）：按"战斗设定"决定人和宠物这回合的指令；决定的事显示在右下角（原版 AI_Choosen 的位置） */
  private autoCommand() {
    const pet = this.myPet();
    const [floor, gx, gy] = this.host.place();
    const s = this.host.aiSettings(), capturePlace = floor !== 500 || (gx >= 250 && gy >= 360);
    const sf = new Map<number, SmartFighter>();
    for (const [slot, a] of this.fighters) {
      sf.set(slot, { slot, name: a.f.name, hp: a.dead ? 0 : a.hp, maxHp: a.f.maxHp, mp: a.mp, level: a.f.level, status: a.status, gone: a.gone || a.hidden,
        rideHp: a.rideHp, rideMaxHp: a.f.rideMaxHp });
    }
    const cmd = smartChoose(s, {
      me: this.me, first: this.aiFirst, fighters: sf, inv: this.host.inventory().items, myAtk: this.host.myAtk(),
      pet: pet ? { name: pet.info.freeName || pet.info.name, atk: pet.info.atk, skills: pet.info.skills } : null,
      capturePlace, noEscape: this.pvp || this.event, mem: this.host.aiMemory(),
    });
    this.aiKey = cmd.key; this.aiPetKey = cmd.petKey;
    this.aiFirst = false;
    for (const t of cmd.chat) if (!this.aiSaid.has(t)) { this.aiSaid.add(t); this.host.chat(t, FONT.WHITE); } // 同一场同一句只说一次
    this.aiLabel = cmd.label;
    this.aiPet = cmd.pet;
    switch (cmd.kind) {
      case "magic": { // AI 也用装备位上的咒术；槽位号 +100 是第二套咒术（与手动使用、服务端 MagicUse 的约定一致）
        const slot = cmd.item >= 100 ? cmd.item - 100 : cmd.item;
        const m = this.magics().find((i) => i.slot === slot) ?? ({ slot } as InvItem);
        this.submitMagic({ m, which: cmd.item >= 100 ? 2 : 1 }, cmd.target);
        break;
      }
      case "item": this.submitItem(cmd.item, cmd.target); break;
      case "skip": this.sent = true; if (!this.petSent) this.sendPet(...cmd.pet); break;
      default: this.submit(cmd.kind, cmd.target);
    }
  }

  /** BattleTargetSelect：提示窗口 + 点选敌人；右键取消 */
  private selectTarget() {
    const ui = this.host.ui;
    if (ui.mouse.rightClicked) { this.selecting = false; return; }
    // MakeWindowDisp(210, 356, 3, 2) 在 800 模式下平移到 (290, 416)；鼠标靠下时移到上方（_NEW_WIN_POS_）
    let wy = 416;
    if (ui.mouse.y > 400) wy = 4;
    ui.window(290, wy, 3, 2);
    ui.text(290 + 38, wy + 28, "请选择", FONT.YELLOW);
    ui.text(290 + 38, wy + 52, "您的目标", FONT.YELLOW);
    const boomerang = !this.capturing && this.host.inventory().items.some((i) => i.slot === 2 && i.type === 17); // 装着回力镖（ITEM_BOOMERANG）
    for (const a of this.fighters.values()) {
      // BattleButtonAttack：除了自己以外、还站着的 20 人都能点（打自己的宠物 / 队友也行，原版可以）；捕捉只能点敌人
      if ((this.capturing ? a.f.slot < 10 : a.f.slot === this.me) || a.dead || a.gone || a.hidden || !a.rect) continue;
      const [x, y, w, h] = a.rect, id = `t-${a.f.slot}`;
      ui.hitBox(x, y, x + w, y + h, id); // 敌人头上本来就常显名字与等级（drawFighters），滑过时不再画一次，否则两行叠在一起像重影
      // 拿着回力镖时整排一起亮（battlemenu.cpp BATTLE_BP_BOOMERANG：ACT_ATR_HIT_BOX_ALLn）
      if (boomerang && ui.hovered(id)) for (const o of this.fighters.values()) if (Math.floor(o.f.slot / 5) === Math.floor(a.f.slot / 5) && o !== a && !o.dead && !o.gone && o.rect) ui.box(o.rect[0] - 2, o.rect[1] - 2, o.rect[0] + o.rect[2] + 2, o.rect[1] + o.rect[3] + 2, boxColor(), false);
      if (a.f.slot < 10 && ui.hovered(id)) ui.texts.push({ x: Math.round(a.x), y: Math.round(a.y - 96), text: `${a.f.name} LV${a.f.level}`, color: FONT.YELLOW, align: "center" });
      if (ui.clicked(id)) {
        sfx(217, 400); // BattleTargetSelect：选定目标
        const kind = this.capturing ? "capture" : "attack";
        this.lastButton = kind; this.capturing = false;
        this.submit(kind, a.f.slot);
        return;
      }
    }
  }

  private submit(kind: string, target: number) {
    if (this.sent) return;
    this.sent = true; this.offButtons();
    if (!this.quick) sfx(203, 400); // 指令送出（快速战斗不放，否则打完像有个看不见的框被关掉）
    this.host.send(kind, target);
    this.afterPlayer(kind);
  }

  // ---------------- 宠物的指令 ----------------

  /**
   * 人下完指令后轮到宠物（BattleMenuProc：battlePetMenuFlag）：人要逃跑时宠物不下指令（"W|FF|FF"）；
   * 否则面板滑入，上回合选过技能就直接选目标，没有就打开技能窗口。
   */
  private afterPlayer(kind: string) {
    const pet = this.myPet();
    if (!pet || this.petSent) return;
    if (kind === "escape") { this.sendPet(-1, -1); return; }
    if (this.host.auto()) { this.sendPet(...this.aiPet); return; }
    this.petMenuAt = this.vnow;
    // 技能窗口与选目标都不默认进入（额外新功能）：上回合选过的技能不再自动选目标，全部从"技能"钮开始
    this.petSkill = -1;
    this.petSelecting = false;
    this.petWnd = false;
  }

  private sendPet(skill: number, target: number) {
    if (this.petSent) return;
    this.petSent = true; this.petWnd = false; this.petSelecting = false;
    this.host.sendPet(skill, target);
  }

  // 宠物的自动指令由 autoCommand 一起决定（aiPet）
  /** 宠物的指令面板：CG_PET_BTL_BUTTON_BASE 从 (815+160, 48) 滑入；选了技能时显示技能名与"取消"按钮 */
  private petMenu(now: number) {
    const ui = this.host.ui, pet = this.myPet();
    if (!pet) { this.sendPet(-1, -1); return; }
    const rest = Math.max(0, this.deadline - now);
    this.countdown(rest);
    if (rest <= 0) { this.sendPet(-1, -1); return; }
    const f = Math.min(25, Math.floor((now - this.petMenuAt) / FRAME));
    const px = 675 + (300 - (25 * f - f * (f + 1) / 2)), py = 48;
    ui.image(CG.PET_BTN_BASE, px, py);
    const skill = pet.info.skills.find((x) => x.slot === this.petSkill);
    if (this.petSelecting && skill) {
      ui.texts.push({ x: px - 100, y: py - 7, text: skill.name, color: FONT.WHITE });
      ui.image(CG.PET_BTN_CANCEL, px, py, "pb-cancel");
      if (ui.clicked("pb-cancel")) { this.petSkill = -1; this.petSelecting = false; this.petWnd = true; }
    } else {
      ui.image(CG.PET_BTN_WAZA + (this.petWnd ? 1 : 0), px, py, "pb-waza");
      if (ui.clicked("pb-waza")) this.petWnd = !this.petWnd;
      if (ui.hovered("pb-waza")) ui.bottomLine = "使用技能。";
    }
    // 右键：回到技能窗口
    if (ui.mouse.rightClicked) { this.petSkill = -1; this.petSelecting = false; this.petWnd = true; return; }
    if (this.petWnd) this.petWindow(pet.info);
    else if (this.petSelecting && skill) this.petTarget(skill.target);
  }

  /** BattleButtonWaza 的技能窗口：MakeWindowDisp(364, 41, 272, 348) 在 800 模式下平移到 (444, 101) */
  private petWindow(info: PetInfo) {
    const ui = this.host.ui, wx = 444, wy = 101, mx = wx + 136;
    ui.image(CG.PET_WAZA_WND, mx, wy + 174);
    for (let i = 0; i < info.maxSkill && i < 7; i++) ui.image(CG.PET_WAZA_BAR_1 + i, mx, wy + 174);
    const name = info.freeName || info.name;
    ui.text(wx + 12 + Math.max(0, (16 * 7 - measure(name)) / 2), wy + 32, name, FONT.WHITE);
    for (let i = 0; i < info.maxSkill && i < 7; i++) {
      const s = info.skills.find((x) => x.slot === i);
      if (!s) continue;
      const y = wy + 58 + i * 25, id = `pw-${i}`;
      const usable = s.field !== FIELD_MAP;
      if (ui.text(wx + 15 + 44, y, s.name, usable ? FONT.WHITE : FONT.GRAY, id)) {
        if (usable) this.chooseSkill(s.slot, s.target);
      }
      if (ui.hovered(id)) wrapBytes(s.memo, 24).forEach((l, k) => ui.text(wx + 32, wy + 252 + k * 20, l, FONT.WHITE));
    }
    if (ui.image(CG.CLOSE_BTN, mx, wy + 330, "pw-close") && ui.clicked("pw-close")) this.petWnd = false;
  }

  /** BattleSetWazaHitBox：没有目标的技能直接送出（目标是宠物自己），其余进入选目标 */
  private chooseSkill(slot: number, target: number) {
    this.petWnd = false;
    if (target === T_NONE) { this.petSkill = -1; this.sendPet(slot, this.me + 5); return; }
    this.petSkill = slot; this.petSelecting = true;
  }

  /** 宠物技能的选目标：按技能的目标种类决定哪些人可以点（全体类的点任何一个都行）；右键取消在 petMenu 处理 */
  private petTarget(type: number) {
    const ui = this.host.ui, me = this.me, pet = me + 5;
    let wy = 416;
    if (ui.mouse.y > 400) wy = 4;
    ui.window(290, wy, 3, 2);
    ui.text(290 + 38, wy + 28, "请选择", FONT.YELLOW);
    ui.text(290 + 38, wy + 52, "您的目标", FONT.YELLOW);
    const ok = (slot: number) => {
      switch (type) {
        case T_MYSELF: return slot === pet;
        case T_ALLMYSIDE: return slot < 10;
        case T_ALLOTHERSIDE: return slot >= 10;
        case T_OTHER: case T_ALL: return true;
        case T_WITHOUTME: return slot !== pet;
        case T_WITHOUTMEANDPET: return slot !== pet && slot !== me;
      }
      return slot >= 10;
    };
    for (const a of this.fighters.values()) {
      if (!ok(a.f.slot) || a.dead || a.gone || a.hidden || !a.rect) continue;
      const [x, y, w, h] = a.rect, id = `pt-${a.f.slot}`;
      if (ui.hitBox(x, y, x + w, y + h, id) && a.f.slot < 10) ui.texts.push({ x: a.x, y: y - 16, text: `${a.f.name} LV${a.f.level}`, color: FONT.WHITE, align: "center" }); // 敌人头上常显名字，不重画
      if (ui.clicked(id)) { this.sendPet(this.petSkill, a.f.slot); return; }
    }
  }

  private countdown(ms: number) {
    if (this.pvp) this.host.ui.text(370, 245, `第 ${String(this.turns + 1).padStart(2, "0")} 回合`, FONT.YELLOW); // DuelFlag 时的回合数
    const s = String(Math.ceil(ms / 1000)).padStart(2, " ");
    let x = 384;
    for (const ch of s) {
      if (ch !== " ") this.host.ui.image(CG.CNT_DOWN_0 + Number(ch), x, 300);
      x += 32;
    }
  }
}
