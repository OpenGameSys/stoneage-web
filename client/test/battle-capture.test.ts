import assert from "node:assert/strict";
import test from "node:test";
import { ANIM, type AnimAction } from "../src/assets.ts";
import { BattleScreen } from "../src/battle.ts";
import { fillDefaults, type BattleFighter, type S2CBattleStart, type S2CBattleTurn } from "../src/proto.gen.ts";

const HAPPY = 7, ANGRY = 8;

/** 捕捉的演出（oft.cpp case 35..46）：一回合只有一次捕捉，逐帧记下两人的动作、位置与方向 */
function capture(ok: boolean, random: number) {
  const actions = Array.from({ length: 8 }, (_, dir) =>
    [...Object.values(ANIM), HAPPY, ANGRY].map((type): AnimAction => ({
      dir, type, ticks: 2, frames: [[-1, 0, 0, type === ANIM.ATTACK ? 10000 : 0], [-1, 0, 0, 0]],
    }))).flat();
  let captured = 0;
  const host = {
    root: "data:,",
    quick: () => false,
    assets: { anim: () => ({ actions }), tile: () => null, image: () => null },
    ui: { texts: [], image: () => {}, box: () => {}, text: () => false },
    names: () => false,
    chat: () => {},
    finish: () => {},
    captured: () => { captured++; },
  } as unknown as ConstructorParameters<typeof BattleScreen>[0];
  const fighter = (slot: number): BattleFighter => ({ slot, hp: 100, maxHp: 100, sprite: 100100 + slot } as BattleFighter);
  const screen = new BattleScreen(host, { mySlot: 0, watch: true, field: 0, speed: 100, fighters: [fighter(0), fighter(10)] } as S2CBattleStart);
  const me = screen["fighters"].get(0)!, enemy = screen["fighters"].get(10)!;
  const home = [enemy.homeX, enemy.homeY];
  screen.onTurn(fillDefaults({ t: "BattleTurn", events: [{ kind: "capture", actor: 0, target: 10, ok }] } as S2CBattleTurn));
  const seen = { meActs: new Set<number>(), enemyDirsWhileDragged: new Set<number>(), enemyMovedWithMe: false, maxGap: 0 };
  const rnd = Math.random;
  Math.random = () => random;
  try {
    for (let now = 1; now < 60_000 && screen["queue"].length; now += 16) {
      screen.frame(now);
      seen.meActs.add(me["action"]);
      if (enemy["action"] === ANIM.DAMAGE) {
        seen.enemyDirsWhileDragged.add(enemy.dir);
        if (Math.hypot(enemy.x - home[0], enemy.y - home[1]) > 40) seen.enemyMovedWithMe = true;
      }
    }
  } finally { Math.random = rnd; }
  return { screen, me, enemy, home, seen, captured: () => captured };
}

test("a successful capture spins the enemy back to the player, who cheers with the capture jingle", () => {
  const { screen, me, enemy, seen, captured } = capture(true, 0);
  assert.equal(screen["queue"].length, 0, "the capture must finish");
  assert.equal(seen.enemyDirsWhileDragged.size, 8, "the grabbed enemy turns through every direction");
  assert.ok(seen.enemyMovedWithMe, "the grabbed enemy is dragged towards the player's side");
  assert.ok(seen.meActs.has(HAPPY), "the player cheers after the catch");
  assert.ok(!seen.meActs.has(ANGRY));
  assert.equal(captured(), 1, "the capture jingle plays once");
  assert.equal(enemy.gone, true);
  assert.deepEqual([me.x, me.y, me.dir], [me.homeX, me.homeY, me.homeDir()]);
});

test("a failed capture can break free midway; the enemy walks home and the angry player runs back", () => {
  const { me, enemy, home, seen, captured } = capture(false, 0); // Math.random 0：第一帧就挣脱
  assert.ok(seen.meActs.has(ANGRY));
  assert.ok(!seen.meActs.has(HAPPY));
  assert.equal(captured(), 0);
  assert.equal(enemy.gone, false);
  assert.deepEqual([enemy.x, enemy.y, enemy.dir], [home[0], home[1], enemy.homeDir()]);
  assert.deepEqual([me.x, me.y, me.dir], [me.homeX, me.homeY, me.homeDir()]);
});

test("a failed capture that never breaks free on the way escapes at the player's spot", () => {
  const { me, enemy, home, seen } = capture(false, 0.999999); // 路上都没挣脱
  assert.equal(seen.enemyDirsWhileDragged.size, 8);
  assert.ok(seen.enemyMovedWithMe, "the enemy is dragged all the way before it breaks free");
  assert.ok(seen.meActs.has(ANGRY));
  assert.equal(enemy.gone, false);
  assert.deepEqual([enemy.x, enemy.y], home);
  assert.deepEqual([me.x, me.y, me.dir], [me.homeX, me.homeY, me.homeDir()]);
});
