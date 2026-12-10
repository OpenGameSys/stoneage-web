import assert from "node:assert/strict";
import test from "node:test";
import { ANIM, type AnimAction } from "../src/assets.ts";
import { BattleScreen } from "../src/battle.ts";
import { fillDefaults, type BattleFighter, type S2CBattleEnd, type S2CBattleStart, type S2CBattleTurn } from "../src/proto.gen.ts";

function playback(riderHP: number, mountHP: number, { speed = 100, quick = false } = {}) {
  const chat: string[] = [];
  const texts: { x: number; text: string }[] = [];
  const actions = Array.from({ length: 8 }, (_, dir) =>
    Object.values(ANIM).map((type): AnimAction => ({
      dir, type, ticks: 2, frames: [[-1, 0, 0, type === ANIM.ATTACK ? 10000 : 0], [-1, 0, 0, 0]],
    }))).flat();
  const finishes: S2CBattleEnd[] = [];
  const host = {
    root: "data:,",
    quick: () => quick,
    assets: { anim: () => ({ actions }), tile: () => null, image: () => null },
    ui: { texts, image: () => {}, box: () => {}, text: () => false },
    names: () => false,
    chat: (message: string) => chat.push(message),
    finish: (end: S2CBattleEnd) => finishes.push(end),
  } as unknown as ConstructorParameters<typeof BattleScreen>[0];
  const fighter = (slot: number, hp: number, rideHp = 0): BattleFighter => ({
    slot, hp, rideHp, maxHp: 300, rideMaxHp: rideHp ? 300 : 0, sprite: 100100 + slot, fallSprite: 100200 + slot,
  } as BattleFighter);
  const screen = new BattleScreen(host, {
    mySlot: 0, watch: true, field: 0, speed, fighters: [fighter(0, riderHP, mountHP), fighter(1, 200), fighter(10, 270, 230)],
  } as S2CBattleStart);
  const attacker = screen["fighters"].get(0)!;
  const defender = screen["fighters"].get(10)!;
  const turn = (wire: object, ...next: object[]) => fillDefaults({ t: "BattleTurn", events: [
    { kind: "attack", result: "reflect", actor: 0, target: 10, guardian: -1, hp: 270, rideHp: 230, ...wire }, ...next,
  ] } as S2CBattleTurn);
  const mirror = (wire: object) => screen["applyHit"](turn(wire).events[0], defender, attacker, 100);
  const damage = () => {
    for (const fx of screen["fx"]) fx.draw(0, 0);
    return texts.map(({x, text}) => [x, text]);
  };
  return { screen, attacker, defender, chat, turn, mirror, damage, finishes };
}

test("combo reflection updates the attacking rider and mount at the hit", () => {
  const { attacker, defender, chat, mirror, damage } = playback(100, 300);
  mirror({ damage: 81, actorHp: 19, actorPetDamage: 80, actorRideHp: 220 });
  assert.deepEqual([attacker.hp, attacker.rideHp, attacker.dead, attacker.f.sprite], [19, 220, false, 100100]);
  assert.deepEqual([defender.hp, defender.rideHp, defender.dead, defender.f.sprite], [270, 230, false, 100110]);
  assert.deepEqual(damage(), [[attacker.x, "81"], [attacker.x, "80"]]);
  assert.deepEqual(chat, []);
});

test("combo reflection dismounts only the attacking rider with an omitted zero mount HP", () => {
  const { attacker, defender, chat, mirror } = playback(100, 1);
  mirror({ damage: 81, actorHp: 19, actorPetDamage: 80, actorFall: true });
  assert.deepEqual([attacker.hp, attacker.rideHp, attacker.dead, attacker.f.sprite], [19, 0, false, 100200]);
  assert.deepEqual([defender.hp, defender.rideHp, defender.dead, defender.f.sprite], [270, 230, false, 100110]);
  assert.equal(chat.length, 1);
});

test("plain reflection without actor mount fields still damages only the rider", () => {
  const { attacker, defender, chat, mirror } = playback(100, 300);
  mirror({ damage: 98, actorHp: 2 });
  assert.deepEqual([attacker.hp, attacker.rideHp, attacker.dead, attacker.f.sprite], [2, 300, false, 100100]);
  assert.deepEqual([defender.hp, defender.rideHp, defender.dead, defender.f.sprite], [270, 230, false, 100110]);
  assert.deepEqual(chat, []);
});

test("the knocked-out attacking rider falls after reflected combo playback", () => {
  const { screen, attacker, defender, turn } = playback(1, 300);
  screen.onTurn(turn({ damage: 81, actorPetDamage: 80, actorRideHp: 220 }));
  for (let now = 1; now < 30_000 && !attacker.deadAt; now += 50) screen.frame(now);
  assert.deepEqual([attacker.hp, attacker.rideHp, attacker.dead, attacker.fly], [0, 220, true, null]);
  assert.ok(attacker.deadAt > 0, "the return walk must not replace the reflected knockout animation");
  assert.equal(defender.dead, false);
});

const mirrorKO = { damage: 81, actorPetDamage: 80, actorRideHp: 220 };
const revive = { actor: 1, target: 0, kind: "magic", result: "revive", damage: 60, hp: 60, rideHp: 220 };

for (const speed of [100, 400]) {
  test(`mounted combo Mirror KO plays before a same-turn revive at ${speed / 100}×`, () => {
    const { screen, attacker, turn } = playback(1, 300, { speed });
    screen.onTurn(turn(mirrorKO, revive));
    let fellBeforeRevive: boolean | undefined;
    for (let now = 1; now < 30_000 && (screen["queue"].length || attacker.motion); now += 16) {
      screen.frame(now);
      if (attacker.hp === 60) fellBeforeRevive ??= attacker.deadAt > 0;
    }
    assert.equal(attacker.hp, 60, "the queued revive must play");
    assert.equal(attacker.dead, false);
    assert.equal(attacker["action"], ANIM.STAND, "a late KO animation must not overwrite the revive");
    assert.equal(fellBeforeRevive, true, "the rider must fall before the revive");
  });

  test(`mounted combo Mirror KO plays before BattleEnd at ${speed / 100}×`, () => {
    const { screen, attacker, turn, finishes } = playback(1, 300, { speed });
    screen.onTurn(turn(mirrorKO, {
      kind: "attack", result: "normal", actor: 1, target: 10, guardian: -1, damage: 270,
      actorHp: 200, hp: 0, rideHp: 230, dead: true,
    }));
    const end = fillDefaults({ t: "BattleEnd", result: "win" } as S2CBattleEnd);
    screen.onEnd(end);
    for (let now = 1; now < 30_000 && !finishes.length; now += 16) screen.frame(now);
    assert.deepEqual(finishes, [end]);
    assert.equal(attacker.motion, null, "BattleEnd must not cut off the KO motion");
    assert.equal(attacker["action"], ANIM.DEAD);
  });
}

test("quick battle can play a same-turn revive after a mounted combo Mirror KO", () => {
  const { screen, attacker, turn, finishes } = playback(1, 300, { quick: true });
  screen.onTurn(turn(mirrorKO, revive));
  const end = fillDefaults({ t: "BattleEnd", result: "win" } as S2CBattleEnd);
  screen.onEnd(end);
  screen.quickFrame(1);
  assert.deepEqual(finishes, [end]);
  assert.deepEqual([attacker.hp, attacker.dead, attacker["action"]], [60, false, ANIM.STAND]);
});

test("combo reflection accepts increased mount HP without displaying mount damage", () => {
  const { attacker, mirror, damage } = playback(100, 220);
  mirror({ damage: 81, actorHp: 19, actorPetDamage: 0, actorRideHp: 250 });
  assert.equal(attacker.rideHp, 250);
  assert.deepEqual(damage(), [[attacker.x, "81"]]);
});
