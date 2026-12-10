package world

import (
	"math/rand/v2"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestJointPetCreditAfterRecall(t *testing.T) {
	for _, sharing := range []struct {
		name  string
		share bool
	}{{"individual", false}, {"shared", true}} {
		t.Run(sharing.name, func(t *testing.T) {
			for _, tc := range []struct {
				name  string
				visit func(original, replacement int) []int
			}{
				{"stays out", func(_, _ int) []int { return nil }},
				{"same pet returns", func(original, _ int) []int { return []int{-1, original} }},
				{"different pet enters", func(_, replacement int) []int { return []int{-1, replacement} }},
				{"stays on bench", func(_, _ int) []int { return []int{-1} }},
			} {
				t.Run(tc.name, func(t *testing.T) {
					testJointPetCreditAfterRecall(t, sharing.share, tc.visit)
				})
			}
		})
	}
}

func testJointPetCreditAfterRecall(t *testing.T, share bool, visit func(original, replacement int) []int) {
	t.Helper()
	w, db, g := setup(t)
	w.Rules.ShareExp = share
	c, client := petOwner(t, w, db, "combo-recall", 20, 100)
	id := int(c.ID)
	template := petEnemy(t, g, 1)
	original := givePet(t, w, id, template, 20)
	replacement := givePet(t, w, id, template, 20) // same name and template
	engine := battle.New(rand.New(rand.NewPCG(2, 7)))
	target := &battle.Fighter{Slot: 15, Level: 20, HP: 1, MaxHP: 1000, Exp: 100, Tactics: "gu:100"}
	last := &battle.Fighter{Slot: 16, Level: 20, HP: 1, MaxHP: 1000, Tactics: "gu:100"}
	var firstDeployment *battle.Fighter
	var beforeAI, beforeExp [PetSlots]int
	w.Do(func() {
		e := w.players[id]
		e.pets.Battle = original
		w.joinRoom(&battleRoom{b: engine}, e, 0)
		firstDeployment = engine.F[5]
		firstDeployment.Skills[0] = &data.Skill{Func: "PETSKILL_NormalAttack"}
		firstDeployment.Loyalty = 100
		firstDeployment.FixQuick, firstDeployment.FixAtk = 100, 100
		engine.F[0].FixQuick, engine.F[0].FixAtk, engine.F[0].Weapon = 300, 100, -1
		engine.Add(target)
		engine.Add(last)
		for _, i := range []int{original, replacement} {
			beforeAI[i], beforeExp[i] = e.pets.Pets[i].VariableAI, e.pets.Pets[i].Exp
		}
	})
	client.take()
	w.BattlePetCommand(id, 0, target.Slot)
	w.BattleCommand(id, "attack", target.Slot, 0)
	if joined, _ := target.ComboParticipant(firstDeployment); target.HP != 0 || !joined || last.HP != 1 {
		t.Fatalf("fixture did not produce a pet combo defeat with battle ongoing: joined=%t, HP=%d/%d", joined, target.HP, last.HP)
	}

	active := original
	for _, slot := range visit(original, replacement) {
		if active >= 0 {
			w.BattlePetCommand(id, -1, -1)
		}
		w.BattleCommand(id, "pet", -1, slot)
		active = slot
		var selected int
		w.Do(func() { selected = w.players[id].fight.pet })
		if selected != active {
			t.Fatalf("pet command selected roster slot %d, want %d", selected, active)
		}
	}
	if active >= 0 {
		w.BattlePetCommand(id, -1, -1)
	}
	w.BattleCommand(id, "attack", last.Slot, 0)

	end, _ := find[*proto.BattleEnd](client.take())
	if end == nil || end.Exp != 100 {
		t.Fatalf("victory should pay the owner exactly once for the combo, got %+v", end)
	}
	if active < 0 {
		if len(end.Pets) != 0 {
			t.Errorf("victory should not settle a benched pet, got %+v", end.Pets)
		}
	} else {
		wantExp := 0
		if active == original || share {
			wantExp = 100
		}
		if len(end.Pets) != 1 || end.Pets[0].Slot != active || end.Pets[0].Exp != wantExp {
			t.Errorf("victory pet: want roster slot %d with %d EXP, got %+v", active, wantExp, end.Pets)
		}
	}
	var ai, exp [PetSlots]int
	w.Do(func() {
		e := w.players[id]
		for _, i := range []int{original, replacement} {
			ai[i], exp[i] = e.pets.Pets[i].VariableAI-beforeAI[i], e.pets.Pets[i].Exp-beforeExp[i]
		}
	})
	var wantAI, wantExp [PetSlots]int
	if active == original {
		wantAI[original] = battle.AIFixPetWin
	}
	if active >= 0 && (active == original || share) {
		wantExp[active] = 100
	}
	if ai != wantAI || exp != wantExp {
		t.Errorf("roster deltas loyalty=%v EXP=%v, want loyalty=%v EXP=%v", ai, exp, wantAI, wantExp)
	}
}
