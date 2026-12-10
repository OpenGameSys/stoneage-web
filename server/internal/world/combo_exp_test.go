package world

import (
	"math/rand/v2"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestJointBattleEndExp(t *testing.T) {
	for _, tc := range []struct {
		name               string
		share              bool
		player, pet, mount int
	}{
		{"shared once per household", true, 100, 100, 100},
		{"individual participants", false, 100, 100, 60},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, g := setup(t)
			w.Rules.ShareExp = tc.share
			ca, cla := petOwner(t, w, db, "combo-a", 20, 100)
			cb, clb := petOwner(t, w, db, "combo-b", 20, 100)
			cc, clc := petOwner(t, w, db, "combo-c", 20, 100)
			s := givePet(t, w, int(ca.ID), petEnemy(t, g, 1), 20)
			m := givePet(t, w, int(ca.ID), petEnemy(t, g, 1), 20)
			cla.take()
			w.Do(func() {
				a, b, c := w.players[int(ca.ID)], w.players[int(cb.ID)], w.players[int(cc.ID)]
				a.pets.Battle, a.pets.Ride = s, m
				// Choose a deterministic roll with the three attackers adjacent (the
				// second household delivers the final segment). Run through BattleEnd.
				engine := battle.New(rand.New(rand.NewPCG(2, 7)))
				room := &battleRoom{b: engine}
				for i, p := range []*entity{a, b, c} {
					w.joinRoom(room, p, i)
				}
				engine.F[0].Ride = &battle.Mount{HP: 100, MaxHP: 100, Quick: 300}
				for i, quick := range map[int]int{0: 300, 5: 100, 1: 50, 2: 20} {
					f := engine.F[i]
					f.FixQuick, f.FixAtk, f.Weapon = quick, 100, -1
				}
				engine.F[5].Loyalty = 100
				engine.Add(&battle.Fighter{Slot: 15, Level: 20, HP: 1, MaxHP: 1000, Exp: 100, Tactics: "gu:100"})
				attack := battle.Command{Kind: battle.Attack, Target: 15}
				a.fight.cmd, a.fight.petCmd, b.fight.cmd = &attack, &attack, &attack
				c.fight.cmd = &battle.Command{Kind: battle.Guard}
				beforeAI := a.pets.Pets[s].VariableAI
				w.resolveTurn(room)
				if got := a.pets.Pets[s].VariableAI - beforeAI; got != battle.AIFixPetWin {
					t.Errorf("non-final pet contributor loyalty gain = %d, want %d", got, battle.AIFixPetWin)
				}
			})
			msgs := cla.take()
			turn, _ := find[*proto.BattleTurn](msgs)
			var actors []int
			if turn != nil {
				for _, e := range turn.Events {
					if e.Kind == "attack" && e.Target == 15 {
						actors = append(actors, e.Actor)
					}
				}
			}
			if len(actors) != 3 || actors[0] != 0 || actors[1] != 5 || actors[2] != 1 {
				t.Fatalf("want player, pet, other household combo; got attacks %v", actors)
			}
			ea, _ := find[*proto.BattleEnd](msgs)
			eb, _ := find[*proto.BattleEnd](clb.take())
			ec, _ := find[*proto.BattleEnd](clc.take())
			if ea == nil || ea.Exp != tc.player || len(ea.Pets) != 2 || ea.Pets[0].Exp != tc.pet || ea.Pets[1].Exp != tc.mount {
				t.Errorf("household A: %+v", ea)
			}
			if eb == nil || eb.Exp != 100 {
				t.Errorf("household B: %+v", eb)
			}
			if ec == nil || ec.Exp != 0 {
				t.Errorf("nonparticipant: %+v", ec)
			}
		})
	}
}
