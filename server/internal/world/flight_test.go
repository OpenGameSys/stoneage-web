package world

import (
	"math/rand/v2"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestPetFlightDoesNotRemoveSameTurnReplacement(t *testing.T) {
	for _, tc := range []struct {
		name  string
		joint bool
	}{
		{"joint attack", true},
		{"ordinary attack", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, g := setup(t)
			ca, _ := petOwner(t, w, db, "fly-a", 20, 100)
			cb, _ := petOwner(t, w, db, "fly-b", 20, 100)
			cc, client := petOwner(t, w, db, "fly-target", 20, 100)
			ene := petEnemy(t, g, 1)
			oldSlot := givePet(t, w, int(cc.ID), ene, 20)
			newSlot := givePet(t, w, int(cc.ID), ene, 20)
			client.take()

			w.Do(func() {
				a, b, c := w.players[int(ca.ID)], w.players[int(cb.ID)], w.players[int(cc.ID)]
				c.pets.Battle = oldSlot
				engine := battle.New(rand.New(rand.NewPCG(2, 7)))
				engine.PvP = true
				room := &battleRoom{b: engine, pvp: true}
				w.joinRoom(room, a, 0)
				w.joinRoom(room, b, 1)
				w.joinRoom(room, c, 10)
				old := engine.F[15]
				for i, quick := range map[int]int{0: 300, 1: 150, 10: 50, 15: 0} {
					f := engine.F[i]
					f.FixQuick, f.FixAtk, f.Weapon, f.FixDef, f.Attr = quick, 58, -1, 0, [4]int{}
				}
				old.HP, old.MaxHP, old.Loyalty = 1, 100, 100
				replacement := w.petFighter(c, newSlot, 15)
				replacement.Loyalty = 100
				c.fight.swapTo = newSlot
				c.fight.cmd = &battle.Command{Kind: battle.PetSwap, Swap: replacement}
				c.fight.petCmd = &battle.Command{Kind: battle.None}
				attack := battle.Command{Kind: battle.Attack, Target: 15}
				a.fight.cmd, b.fight.cmd = &attack, &attack
				if !tc.joint {
					engine.F[0].FixAtk = 160
					b.fight.cmd = &battle.Command{Kind: battle.Guard}
				}
				w.resolveTurn(room)
				if !old.Flown || !old.Escaped {
					t.Errorf("old pet: flown=%v escaped=%v; want both", old.Flown, old.Escaped)
				}
				if engine.F[15] != replacement || !replacement.Alive() || c.pets.Battle != newSlot || c.fight.pet != newSlot {
					t.Errorf("replacement escaped=%v alive=%v selected=%d want=%d", replacement.Escaped, replacement.Alive(), c.pets.Battle, newSlot)
				}

				guard := battle.Command{Kind: battle.Guard}
				a.fight.cmd, b.fight.cmd, c.fight.cmd = &guard, &guard, &guard
				c.fight.petCmd = &battle.Command{Kind: battle.Attack, Target: 0}
				w.resolveTurn(room)
			})
			acted := false
			for _, msg := range client.take() {
				if turn, ok := msg.(*proto.BattleTurn); ok && turn.Turn == 2 {
					for _, event := range turn.Events {
						acted = acted || (event.Actor == 15 && event.Kind == "attack" && event.Target == 0)
					}
				}
			}
			if !acted {
				t.Error("replacement did not attack on the next turn")
			}
		})
	}
}
