// 自动任务（额外新功能）：点任务窗口"可接任务"或追踪条上的"自动"，人物自己按任务提示走：
//   · "可接"的任务先远程接下（QuestTake）；
//   · 追踪中的任务解析提示的第一个 NPC（名字与楼层号在 QuestLog.npcs 里查），同层就走过去对话；
//     不同层先向服务端要跨楼层路线（WarpRouteReq），一段段踩传送点过去；
//   · 到了 NPC 旁边自动对话；弹出的 NPC 窗口自动按"是"（＝确定，有"下一页"先按到最后一页），
//     直到任务状态变化（服务端 QuestLog 重送后再看下一步）；
//   · 途中遇敌交给已有的自动战斗（战斗画面不归这里管）；手动移动、任务窗口开着时暂停。
// 打怪 / 采集类步骤自动化不了（提示会写"还差：带着：xxx"），遇到时提示玩家自己做。

import type { QuestEntry, S2CNpcWindow, WarpStep } from "./proto.gen.ts";
import type { Field } from "./field.ts";
import { FONT } from "./ui.ts";

const BTN_OK = 1 << 0, BTN_YES = 1 << 2, BTN_NEXT = 1 << 5;
const TALK_GAP = 1200;   // 两次对话 / 按钮之间至少隔多久（ms）
const REPATH_GAP = 2500; // 同一目标重新要路线 / 重设目标至少隔多久

export interface AutoTaskHost {
  field: Field | null;
  chat(text: string, color: string): void;
  send(m: unknown): void;
  modal(): S2CNpcWindow | null;   // 当前打开的 NPC 窗口（有就自动按）
  battle(): boolean;              // 战斗中（暂停走路）
  quests(): QuestEntry[];         // 追踪中的任务（含状态与提示）
  available(): QuestEntry[];      // 可接的任务
  questNpcs(): { name: string; floor: number }[]; // 任务 NPC 名字 → 楼层号（QuestLog.npcs）
  questsOpen(): boolean;          // 任务窗口开着时不接管
}

/** 提示里的第一个 NPC 名（"名字（楼层名）、…" 或 "…　还差：…"） */
function firstHintNpc(hint: string): string {
  const [who] = hint.split("　还差：");
  return who?.split("、")[0]?.split("（")[0].trim() ?? "";
}

export class AutoTask {
  on = false;
  questId = -1;                  // 当前跑的任务（事件编号；任务窗口的"自动"列亮它）
  private goal = "";             // 上次播报的目标（不重复播）
  private steps: WarpStep[] = []; // 跨楼层路线（第一段是当前层的传送格）
  private routeReqAt = 0;        // 上次要路线的时间
  private actAt = 0;             // 上次动作（对话 / 按钮）的时间
  private walkKey = "";          // 正在走的目标（去重，不反复重设打断寻路）
  private talks = 0;             // 到了以后对同一个 NPC 说了几次（没有下文就停，不刷屏）
  private waitUntil = 0;         // 按了按钮后的短暂等待
  private host: AutoTaskHost;

  constructor(host: AutoTaskHost) { this.host = host; }

  /** 开 / 关；q 是从哪一条点开的（可接任务先接下，追踪任务直接跑） */
  toggle(q?: QuestEntry) {
    this.on = !this.on;
    if (!this.on) {
      this.stop();
      this.host.chat("自动任务停止。", FONT.RED);
      return;
    }
    if (q && q.state === "可接") {
      this.questId = q.id;
      this.host.send({ t: "QuestTake", id: q.id }); // 远程接下，服务端弹确认窗口，下面的 tick 会自动按
      this.host.chat(`自动任务：接下「${q.name}」。`, FONT.RED);
      return;
    }
    if (q) this.questId = q.id;
    this.host.chat(`自动任务开始：${q?.name ?? "追踪中的任务"}。`, FONT.RED);
  }

  private stop() {
    this.steps = []; this.walkKey = ""; this.questId = -1; this.goal = "";
    if (this.host.field) this.host.field.target = null;
  }

  /** 战斗开始（startBattle 调）：field.target 已被清掉，这里把走路记号也清掉，打完 tick 会重新设定目标接着走 */
  pauseForBattle() {
    this.walkKey = "";
  }

  /** 服务端的跨楼层答复：直接传送模式下没有步骤，清掉状态让它重新解析（人已经到目标层了） */
  setRoute(ok: boolean, steps: WarpStep[]) {
    if (ok && steps.length) {
      this.steps = steps;
      this.host.chat(`自动任务：要走 ${steps.length} 段传送点。`, FONT.AQUA);
      return;
    }
    this.steps = []; this.walkKey = ""; this.routeReqAt = 0;
  }

  /** 每帧推进（FieldScreen.frame 里调） */
  tick(now: number) {
    if (!this.on) return;
    const f = this.host.field, s = f?.self;
    if (!f || !s || f.floor < 0) return;
    if (this.host.battle() || f.waitingWarp) return; // 战斗交给自动战斗；传送中暂停
    // 弹了 NPC 窗口：自动按（下一页优先，再是"是"＝确定，再是 OK）；select 窗口不乱选
    const win = this.host.modal();
    if (win) {
      if (now < this.waitUntil) return;
      this.waitUntil = now + TALK_GAP;
      const btn = win.buttons & BTN_NEXT ? BTN_NEXT : win.buttons & BTN_YES ? BTN_YES : win.buttons & BTN_OK ? BTN_OK : 0;
      if (!btn) return;
      this.host.send({ t: "NpcWindowReply", id: win.id, seq: win.seq, button: btn, data: "" });
      return;
    }
    if (this.host.questsOpen()) return; // 任务窗口开着时让玩家自己看
    // 只跑点开的那一个任务（questId）：它还在清单里就绝不换；完成了（或不在清单）才停
    let q = this.host.quests().find((t) => t.id === this.questId);
    if (!q) {
      const done = this.host.available().find((t) => t.id === this.questId && t.state === "未满足");
      if (done) { // 变成"未满足"（差打怪 / 道具 / 等级）：提示玩家自己做
        if (this.goal !== done.name) {
          this.goal = done.name;
          const need = done.hint?.split("　还差：")[1] ?? "";
          this.host.chat(`自动任务：「${done.name}」还差 ${need || "条件"}，要自己完成。`, FONT.YELLOW);
        }
        return;
      }
      this.stop(); this.on = false;
      this.host.chat("自动任务：任务完成，停止。", FONT.GREEN);
      return;
    }
    // 未满足：这一步（打怪 / 采集 / 等级）自动化不了，提示玩家
    if (q.state === "未满足") {
      if (this.goal !== q.name) {
        this.goal = q.name;
        const need = q.hint?.split("　还差：")[1] ?? "";
        this.host.chat(`自动任务：「${q.name}」还差 ${need || "条件"}，要自己完成，完成后我再继续。`, FONT.YELLOW);
      }
      return;
    }
    const npcName = firstHintNpc(q.hint ?? "");
    if (!npcName) { this.stop(); this.on = false; this.host.chat("自动任务：提示里没有要找的人，停止。", FONT.YELLOW); return; }
    // 楼层号：QuestLog.npcs 里按名字查
    const fl = this.host.questNpcs().find((n) => n.name === npcName)?.floor ?? -1;
    if (fl < 0) { this.stop(); this.on = false; this.host.chat(`自动任务：找不到「${npcName}」在哪层，停止。`, FONT.YELLOW); return; }
    // 本层就有这个 NPC：远就请服务端直接传到旁边（同层也传，不长途跋涉），近了走过去对话
    if (fl === f.floor) {
      const list = f.npcList(f.floor); // null 时 field 自己会向服务端要，下一帧再试
      if (!list) return;
      const found = list.find((n) => n.name === npcName);
      if (!found) { this.stop(); this.on = false; this.host.chat(`自动任务：这层没找到「${npcName}」（可能在别处），停止。`, FONT.YELLOW); return; }
      if (Math.max(Math.abs(s.x - found.x), Math.abs(s.y - found.y)) > 3) {
        if (now - this.routeReqAt > REPATH_GAP) {
          this.routeReqAt = now;
          this.host.send({ t: "WarpRouteReq", to: fl, from: f.floor, npc: npcName });
        }
        return;
      }
      this.steps = []; // 到了目标层，作废旧路线
      this.gotoNpc(f, s, found.x, found.y, npcName, now);
      return;
    }
    // 跨楼层：直接请服务端把自己传到那个 NPC 旁边（回复后已经到位，下一帧照同层走）
    if (this.steps.length === 0) {
      if (now - this.routeReqAt > REPATH_GAP) {
        this.routeReqAt = now;
        this.host.send({ t: "WarpRouteReq", to: fl, from: f.floor, npc: npcName });
      }
      return;
    }
    const step = this.steps[0];
    if (step.floor !== f.floor) return; // 第一段不是这层？等服务端位置修正后路线会对上（PosCorrect）
    this.gotoWarp(f, s, step, now);
  }

  /** 走到 NPC 旁一格；到了就对话 */
  private gotoNpc(f: Field, s: NonNullable<Field["self"]>, tx: number, ty: number, what: string, now: number) {
    const key = `${tx},${ty}`;
    if (this.walkKey !== key) {
      this.walkKey = key;
      this.talks = 0;
      f.target = [tx, ty]; // 寻路目标（NPC 站的格走不进去，field 会停在旁边）
      if (this.goal !== what) { this.goal = what; this.host.chat(`自动任务：去找 ${what}。`, FONT.AQUA); }
      return;
    }
    if (Math.max(Math.abs(s.x - tx), Math.abs(s.y - ty)) <= 1 && now - this.actAt > TALK_GAP) {
      const id = this.npcIdNear(f, tx, ty, what);
      if (id >= 0) {
        this.actAt = now;
        if (++this.talks > 3) { // 对了好几次都没有下文（窗口没弹、状态没动）：别再刷了
          this.stop(); this.on = false;
          this.host.chat(`自动任务：和 ${what} 对不上话，停止。`, FONT.YELLOW);
          return;
        }
        this.host.send({ t: "Talk", id });
        this.walkKey = ""; // 对话完看任务状态变化再定下一步
      }
    }
  }

  /** 走向传送格；踩上了（等服务端传送）就把这段从路线里去掉 */
  private gotoWarp(f: Field, s: NonNullable<Field["self"]>, step: WarpStep, now: number) {
    const key = `w${step.x},${step.y}`;
    if (s.x === step.x && s.y === step.y) { this.steps.shift(); this.walkKey = ""; return; }
    if (this.walkKey !== key) {
      this.walkKey = key;
      f.target = [step.x, step.y];
      if (this.goal !== `warp${step.floor}-${step.to}`) {
        this.goal = `warp${step.floor}-${step.to}`;
        this.host.chat("自动任务：走向传送点。", FONT.AQUA);
      }
      void now;
    }
  }

  /** 目标格旁视野内、名字相同的 NPC 实体 id（没有就 -1，等它出现） */
  private npcIdNear(f: Field, x: number, y: number, name: string): number {
    let best = -1, bd = 99;
    for (const a of f.actors.values()) {
      if (a.kind !== "npc" || a.name !== name) continue;
      const d = Math.max(Math.abs(a.x - x), Math.abs(a.y - y));
      if (d < bd) { bd = d; best = a.id; }
    }
    return best;
  }
}
