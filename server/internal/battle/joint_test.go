package battle

import (
	"math/rand/v2"
	"slices"
	"testing"

	"sa/server/internal/data"
)

type jointRolls []int

func (s *jointRolls) Uint64() uint64 {
	n := (*s)[0]
	*s = (*s)[1:]
	return uint64((float64(n) - 0.5) / 100 * float64(1<<53))
}

func TestJointStarterRoll(t *testing.T) {
	for _, tc := range []struct {
		name  string
		enemy bool
		rolls jointRolls
		start int
	}{
		{"player at threshold", false, jointRolls{50}, 0},
		{"enemy at threshold", true, jointRolls{20}, 0},
		{"player restart after failure", false, jointRolls{51, 50}, 1},
		{"enemy never starts", true, jointRolls{21, 21}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rand.New(&tc.rolls))
			order := make([]roundAction, 3)
			for i := range order {
				f := player(i)
				f.Player, f.charge = !tc.enemy, -1
				order[i] = roundAction{f: f, dex: 99 - i*20, cmd: Command{Kind: Attack, Target: 15}}
			}
			b.markJointGroups(order)
			for i, o := range order {
				if want := i >= tc.start; (o.jointEnd == len(order)) != want {
					t.Fatalf("entry %d: jointEnd=%d, expected in group=%v", i, o.jointEnd, want)
				}
			}
			if len(tc.rolls) != 0 {
				t.Fatal("starter rolls not consumed as expected")
			}
		})
	}
}

func TestJointInterruptsAtIncompatibleAction(t *testing.T) {
	for _, change := range []struct {
		name  string
		apply func(*roundAction)
	}{
		{"guard", func(o *roundAction) { o.cmd.Kind = Guard }},
		{"ranged", func(o *roundAction) { o.f.Weapon = data.ItemBow }},
		{"different side", func(o *roundAction) { o.f.Slot = 12; o.cmd.Target = 0 }},
		{"different target", func(o *roundAction) { o.cmd.Target++ }},
		{"skill", func(o *roundAction) { o.cmd.Skill = &data.Skill{Func: "PETSKILL_Mighty"} }},
		{"immobile", func(o *roundAction) { o.f.status[StStone] = 1 }},
	} {
		t.Run(change.name, func(t *testing.T) {
			r := jointRolls{}
			b := New(rand.New(&r))
			order := make([]roundAction, 3)
			for i := range order {
				f := player(i)
				b.Add(f)
				order[i] = roundAction{f: f, cmd: Command{Kind: Attack, Target: 15}}
			}
			change.apply(&order[1])
			b.markJointGroups(order)
			for _, o := range order {
				if o.jointEnd != 0 {
					t.Fatal("joined across interruption")
				}
			}
		})
	}
}

func TestJointCommandCannotCounterBeforeItsTurn(t *testing.T) {
	b := New(rnd(1))
	a, c := player(0), player(1)
	for _, f := range []*Fighter{a, c} {
		b.Add(f)
		f.com = Attack
	}
	r := jointRolls{1}
	b.Rnd = rand.New(&r)
	order := []roundAction{{f: a, cmd: Command{Kind: Attack, Target: 15}}, {f: c, cmd: Command{Kind: Attack, Target: 15}}}
	b.markJointGroups(order)
	a.Quick = 120
	for seed := uint64(0); seed < 32; seed++ {
		b.Rnd = rnd(seed)
		if _, ok, _ := b.counter(a, player(15)); ok {
			t.Fatal("a pending combo starter countered")
		}
	}
}

func TestJointInitiativeUsesLegacySpread(t *testing.T) {
	// An 11% difference cannot reverse under Web's old 10% spread,
	// but must sometimes reverse with the 8.0 30% spread.
	for seed := uint64(0); seed < 64; seed++ {
		b := New(rnd(seed))
		a, c, d := player(0), player(1), player(10)
		a.Quick, c.Quick = 92, 80
		for _, f := range []*Fighter{a, c, d} {
			b.Add(f)
		}
		ev := b.Resolve(map[int]Command{0: {Kind: Guard}, 1: {Kind: Guard}})
		if len(ev) >= 2 && ev[0].Actor == 1 && ev[1].Actor == 0 {
			return
		}
	}
	t.Fatal("slower actor never moved ahead with the 8.0 initiative spread")
}

func TestJointCommitsDamageAfterAllAttackers(t *testing.T) {
	for seed := uint64(0); seed < 128; seed++ {
		b := New(rnd(seed))
		a, p := player(0), player(5)
		a.Atk, a.Quick = 100, 200
		p.Atk, p.Quick, p.Player, p.Pet, p.Loyalty = 100, 10, false, true, 100
		d := &Fighter{Slot: 15, Level: 1, HP: 1, MaxHP: 1000, Tactics: "gu:100"}
		for _, f := range []*Fighter{a, p, d} {
			b.Add(f)
		}
		var before []int
		b.OnHit = func(from, to *Fighter, _ int) {
			if to == d {
				before = append(before, to.HP)
			}
		}
		ev := b.Resolve(map[int]Command{0: {Kind: Attack, Target: 15}, 5: {Kind: Attack, Target: 15}})
		if len(before) != 2 {
			continue
		}
		if before[0] != 1 || before[1] != 1 || d.HP != 0 || d.KilledBy != 5 {
			t.Fatalf("seed %d: hit-time HP=%v, final HP=%d, killer=%d", seed, before, d.HP, d.KilledBy)
		}
		var attacks []Event
		for _, e := range ev {
			if e.Kind == Attack && e.Target == 15 {
				attacks = append(attacks, e)
			}
		}
		if len(attacks) != 2 || attacks[0].Actor != 0 || attacks[0].Dead || attacks[0].HP != 1 || attacks[1].Actor != 5 || !attacks[1].Dead {
			t.Fatalf("seed %d: attacks=%+v", seed, attacks)
		}
		return
	}
	t.Fatal("no adjacent player/pet joint attack completed against a one-HP target")
}

func TestJointRetargetsOnceAfterOriginalTargetFalls(t *testing.T) {
	b := New(rnd(1))
	a, c := player(0), player(1)
	a.Atk, c.Atk = 100, 100
	d, next, last := player(15), player(16), player(17)
	for _, f := range []*Fighter{a, c, d, next, last} {
		b.Add(f)
	}
	next.HP, last.HP = 1, 1
	order := []roundAction{{f: a, cmd: Command{Kind: Attack, Target: 15}}, {f: c, cmd: Command{Kind: Attack, Target: 15}}}
	r := jointRolls{1}
	b.Rnd = rand.New(&r)
	b.markJointGroups(order)
	d.HP = 0 // earlier action removed the named target
	b.Rnd = rnd(1)
	ev := b.executeOrder(order)
	if len(ev) != 2 || ev[0].Target == d.Slot || ev[0].Target != ev[1].Target || ev[0].Dead || !ev[1].Dead || next.HP+last.HP != 1 {
		t.Fatalf("expected both hits on one replacement target: %+v", ev)
	}
}

func TestJointUnavailableFollowerDoesNotTakeAnAction(t *testing.T) {
	for _, change := range []struct {
		name  string
		apply func(*Battle, *Fighter)
	}{
		{"swap", func(b *Battle, f *Fighter) { b.Add(&Fighter{Slot: f.Slot, Pet: true, HP: 100, Loyalty: 100}) }},
		{"stun", func(_ *Battle, f *Fighter) { f.status[StParalysis] = 1 }},
		{"dead", func(_ *Battle, f *Fighter) { f.HP = 0 }},
	} {
		t.Run(change.name, func(t *testing.T) {
			b := New(rnd(2))
			a, p, d := player(0), player(5), player(15)
			a.Atk, p.Player, p.Pet, p.Loyalty, d.HP, d.guard = 100, false, true, 100, 1, true
			for _, f := range []*Fighter{a, p, d} {
				b.Add(f)
			}
			order := []roundAction{{f: a, cmd: Command{Kind: Attack, Target: 15}}, {f: p, cmd: Command{Kind: Attack, Target: 15}}}
			r := jointRolls{1}
			b.Rnd = rand.New(&r)
			b.markJointGroups(order)
			change.apply(b, p)
			b.Rnd = rnd(2)
			for _, e := range b.executeOrder(order) {
				if e.Actor == p.Slot && e.Kind == Attack {
					t.Fatal("unavailable fighter took its original action")
				}
			}
			if d.ComboDefeat() || a.com == jointCom {
				t.Fatal("single attacker did not fall back to normal attack")
			}
		})
	}
}

func TestJointBarrierReactsPerHitWithNoGuardian(t *testing.T) {
	for _, tc := range []struct {
		name   string
		set    func(*Fighter)
		result Result
	}{
		{"vanish", func(d *Fighter) { d.Vanish = 1 }, Vanished},
		{"absorb", func(d *Fighter) { d.Absorb = 1 }, Absorbed},
		{"reflect", func(d *Fighter) { d.Reflect = 1 }, Reflected},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(1))
			a, c, d, g := player(0), player(1), player(15), player(16)
			a.Atk, c.Atk, d.HP, d.MaxHP, d.skillDuck, d.duckP = 45, 180, 1, 1000, 3, 100
			for _, f := range []*Fighter{a, c, d, g} {
				b.Add(f)
			}
			b.guardian[d.Slot] = g.Slot
			tc.set(d)
			var ev []Event
			b.jointAttack([]*Fighter{a, c}, d, &ev)
			if len(ev) != 2 || ev[0].Result != tc.result || ev[0].Dead || ev[1].Result == Dodge || ev[1].Guardian != -1 || !ev[1].Dead || g.HP != g.MaxHP {
				t.Fatalf("unexpected barrier/guardian outcome: %+v", ev)
			}
			if joined, _ := d.ComboParticipant(a); !joined {
				t.Fatal("a segment that reached a barrier is still a participant")
			}
		})
	}
}

func TestJointVanishOnMountedDefender(t *testing.T) {
	for _, tc := range []struct {
		name   string
		vanish int
		hp     int
	}{
		{"fully blocked", 2, 1}, // Even a single phantom point would kill.
		{"blocked then unblocked", 1, 1000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(1))
			a, c, d := player(0), player(1), player(15)
			a.Atk, c.Atk, d.HP, d.MaxHP, d.Vanish = 200, 200, tc.hp, 1000, tc.vanish
			const mountHP = 1000
			d.Ride = &Mount{HP: mountHP, MaxHP: mountHP, Def: d.Def}
			b.Add(d)

			var ev []Event
			b.jointAttack([]*Fighter{a, c}, d, &ev)
			if len(ev) != 2 || d.Vanish != 0 {
				t.Fatalf("expected two segments and no Vanish charges left; got %d segments, %d charges", len(ev), d.Vanish)
			}
			for i, e := range ev[:tc.vanish] {
				if e.Result != Vanished || e.Damage != 0 || e.PetDamage != 0 || e.Dead || e.Fall || e.HP != tc.hp || e.RideHP != mountHP {
					t.Errorf("blocked segment %d: result=%s damage=(%d,%d) HP=(%d,%d) dead=%v fall=%v; want vanish, zero damage, unchanged HP, no death or fall",
						i+1, e.Result, e.Damage, e.PetDamage, e.HP, e.RideHP, e.Dead, e.Fall)
				}
			}

			wantHP, wantRideHP := tc.hp, mountHP
			last := ev[1]
			if tc.vanish == 1 {
				if last.Damage <= 0 || last.PetDamage <= 0 {
					t.Fatalf("unblocked segment must damage both pools: %+v", last)
				}
				wantHP, wantRideHP = tc.hp-last.Damage, mountHP-last.PetDamage
			}
			if d.HP != wantHP || d.Ride.HP != wantRideHP || last.HP != wantHP || last.RideHP != wantRideHP {
				t.Errorf("final rider/mount HP: state=(%d,%d) event=(%d,%d); want (%d,%d)", d.HP, d.Ride.HP, last.HP, last.RideHP, wantHP, wantRideHP)
			}
			if d.KilledBy != -1 || d.ComboDefeat() || !d.riding() {
				t.Errorf("unexpected defeat or dismount: killer=%d comboDefeat=%v mounted=%v", d.KilledBy, d.ComboDefeat(), d.riding())
			}
		})
	}
}

func TestJointCommitsMountDamageOnce(t *testing.T) {
	b := New(rnd(1))
	a, c, d := player(0), player(1), player(15)
	a.Atk, c.Atk, d.HP, d.MaxHP = 200, 200, 1000, 1000
	d.Ride = &Mount{HP: 1, MaxHP: 1, Def: d.Def}
	var ev []Event
	b.jointAttack([]*Fighter{a, c}, d, &ev)
	if len(ev) != 2 || ev[0].Fall || ev[0].RideHP != 1 || ev[0].HP != 1000 || !ev[1].Fall || ev[1].RideHP != 0 || !d.Ride.Fell || ev[0].PetDamage <= 0 || ev[1].PetDamage <= 0 {
		t.Fatalf("mount did not split both hits before falling: %+v", ev)
	}
	if d.HP != 1000-ev[0].Damage-ev[1].Damage || d.ComboDefeat() {
		t.Fatalf("nonlethal joint damage or credit incorrect: HP=%d, events=%+v", d.HP, ev)
	}
}

func TestJointNonlethalDoesNotAllocateCredits(t *testing.T) {
	b := New(rnd(1))
	a, c, d := player(0), player(1), player(15)
	a.Atk, c.Atk, d.MaxHP = 200, 200, 10000
	group := []*Fighter{a, c}
	ev := make([]Event, 0, len(group))
	allocs := testing.AllocsPerRun(100, func() {
		d.HP = d.MaxHP
		ev = ev[:0]
		b.jointAttack(group, d, &ev)
	})
	if d.HP <= 0 || d.HP >= d.MaxHP || d.ComboDefeat() {
		t.Fatalf("expected nonlethal damage without kill credit, HP=%d", d.HP)
	}
	if allocs != 0 {
		t.Fatalf("nonlethal combo allocated %.1f times with a preallocated event buffer, want 0", allocs)
	}
}

func TestJointFlightUsesFractionalLegacyThreshold(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		damage, existingOverkill, fly int
	}{
		{"direct below", 141, 0, 0},
		{"direct above", 142, 0, 2},
		{"accumulated below", 141, 101, 0}, // 101 + (141 - 101) = 141
		{"accumulated above", 141, 102, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for seed := uint64(0); seed < 128; seed++ {
				b := New(rnd(seed))
				a, c, d := player(0), player(1), player(15)
				a.Atk, c.Atk, d.HP, d.MaxHP, d.Def = 51, 51, 101, 101, 0
				d.ultimate = tc.existingOverkill
				var ev []Event
				b.jointAttack([]*Fighter{a, c}, d, &ev)
				if ev[0].Damage+ev[1].Damage != tc.damage {
					continue
				}
				if ev[1].Fly != tc.fly || d.Flown != (tc.fly > 0) || !ev[1].Dead {
					t.Fatalf("damage=%d, accumulated before hit=%d: Fly=%d, want %d (seed %d)", tc.damage, tc.existingOverkill, ev[1].Fly, tc.fly, seed)
				}
				return
			}
			t.Fatalf("no fixed fixture with %d damage", tc.damage)
		})
	}
}

func TestJointPetStarterStillChecksLoyalty(t *testing.T) {
	b := New(rnd(1))
	a, p, d := player(0), player(5), player(15)
	a.Atk, a.HP, a.MaxHP = 100, 1000, 1000
	p.Player, p.Pet, p.Loyalty = false, true, 10
	p.Skills[0] = &data.Skill{Func: "PETSKILL_NormalAttack"}
	for _, f := range []*Fighter{a, p, d} {
		b.Add(f)
	}
	d.HP, d.MaxHP = 1000, 1000
	order := []roundAction{{f: p, cmd: Command{Kind: Attack, Target: 15}}, {f: a, cmd: Command{Kind: Attack, Target: 15}}}
	r := jointRolls{1}
	b.Rnd = rand.New(&r)
	b.markJointGroups(order)
	b.Rnd = rnd(1)
	var disobey, attacks int
	for _, e := range b.executeOrder(order) {
		if e.Actor == p.Slot && e.Kind == Disobey {
			disobey++
		}
		if e.Actor == p.Slot && e.Kind == Attack {
			attacks++
			if e.Target != a.Slot {
				t.Fatalf("disobeying pet attacked slot %d instead of its owner", e.Target)
			}
		}
	}
	if disobey != 1 || attacks != 1 {
		t.Fatalf("expected one disobedience and one changed action, got %d and %d", disobey, attacks)
	}
}

func TestJointPetStarterDisobeysWithNoAction(t *testing.T) {
	b := New(rnd(1))
	a, p, d := player(0), player(5), player(15)
	p.Player, p.Pet, p.Loyalty = false, true, 0 // no skills: disobedience selects None
	for _, f := range []*Fighter{a, p, d} {
		b.Add(f)
	}
	attack := Command{Kind: Attack, Target: d.Slot}
	order := []roundAction{{f: p, cmd: attack}, {f: a, cmd: attack}}
	r := jointRolls{1}
	b.Rnd = rand.New(&r)
	b.markJointGroups(order)
	b.Rnd = rnd(1)
	disobeyed := false
	for _, e := range b.executeOrder(order) {
		if e.Actor == p.Slot {
			disobeyed = disobeyed || e.Kind == Disobey
			if e.Kind == Attack {
				t.Fatal("pet attacked after changing its command to None")
			}
		}
	}
	if !disobeyed || p.com != None {
		t.Fatalf("expected a no-action disobedience, command=%q", p.com)
	}
}

func TestJointCannotUsePetOfFlownOwner(t *testing.T) {
	for _, jointFlight := range []bool{false, true} {
		b := New(rnd(1))
		owner, teammate, pet := player(0), player(1), player(5)
		x, y := player(15), player(16)
		x.Player, y.Player = false, false
		owner.HP, owner.MaxHP = 1, 100
		pet.Player, pet.Pet, pet.Loyalty = false, true, 100
		x.Atk, y.Atk = 400, 400
		for _, f := range []*Fighter{owner, teammate, pet, x, y} {
			b.Add(f)
		}
		atOwner, atEnemy := Command{Kind: Attack, Target: owner.Slot}, Command{Kind: Attack, Target: x.Slot}
		order := []roundAction{{f: x, cmd: atOwner}, {f: y, cmd: atOwner}, {f: teammate, cmd: atEnemy}, {f: pet, cmd: atEnemy}}
		r := jointRolls{1, 1}
		if !jointFlight {
			order[1].cmd = Command{Kind: Guard}
			r = jointRolls{1}
		}
		b.Rnd = rand.New(&r)
		b.markJointGroups(order)
		b.Rnd = rnd(1)
		for _, e := range b.executeOrder(order) {
			if e.Actor == pet.Slot && e.Kind == Attack {
				t.Errorf("jointFlight=%v: the flown owner's pet still attacked", jointFlight)
			}
		}
		if !owner.Flown || pet.Alive() || teammate.com != Attack {
			t.Errorf("jointFlight=%v: owner flown=%v, pet alive=%v, teammate command=%q", jointFlight, owner.Flown, pet.Alive(), teammate.com)
		}
	}
}

func TestJointAdmittedFollowerSkipsLoyaltyCheck(t *testing.T) {
	b := New(rnd(0))
	a, p := player(0), player(5)
	a.Quick, a.Atk = 200, 500
	p.Quick, p.Player, p.Pet, p.Loyalty = 30, false, true, 0
	p.Skills[0] = &data.Skill{Func: "PETSKILL_NormalAttack"}
	d := &Fighter{Slot: 15, HP: 1, MaxHP: 1000, Level: 1, Tactics: "gu:100"}
	for _, f := range []*Fighter{a, p, d} {
		b.Add(f)
	}
	attack := Command{Kind: Attack, Target: d.Slot}
	ev := b.Resolve(map[int]Command{a.Slot: attack, p.Slot: attack})
	var actors []int
	for _, e := range ev {
		if e.Actor == p.Slot && (e.Kind == Leave || e.Kind == Disobey) {
			t.Fatalf("admitted follower ran standalone loyalty (%s)", e.Kind)
		}
		if e.Kind == Attack && e.Target == d.Slot {
			actors = append(actors, e.Actor)
		}
	}
	if !slices.Equal(actors, []int{a.Slot, p.Slot}) || d.KilledBy != p.Slot || !d.ComboDefeat() {
		t.Fatalf("want both combo segments and death on second hit; attacks=%v killer=%d", actors, d.KilledBy)
	}
}

func TestJointRecallBoundary(t *testing.T) {
	for _, tc := range []struct {
		name     string
		petQuick int
		want     []int
	}{
		{"after first partner skip the recalled slot", 60, []int{0, 1, 3}},
		{"before first partner fall back to ordinary attack", 175, []int{0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(1))
			a, c, owner, tail, recalled := player(0), player(1), player(2), player(3), player(7)
			owner.Quick, a.Quick, c.Quick, recalled.Quick, tail.Quick = 500, 280, 100, tc.petQuick, 20
			recalled.Player, recalled.Pet, recalled.Loyalty = false, true, 100
			d := &Fighter{Slot: 15, HP: 1, MaxHP: 1000, Level: 1, Tactics: "gu:100"}
			for _, f := range []*Fighter{a, c, owner, tail, recalled, d} {
				f.Atk = 500
				b.Add(f)
			}
			replacement := &Fighter{Pet: true, HP: 100, MaxHP: 100}
			attack := Command{Kind: Attack, Target: d.Slot}
			ev := b.Resolve(map[int]Command{2: {Kind: PetSwap, Swap: replacement}, 0: attack, 1: attack, 7: attack, 3: attack})
			var actors []int
			for _, e := range ev {
				if e.Kind == Attack && e.Target == d.Slot {
					actors = append(actors, e.Actor)
				}
			}
			wantJoint := len(tc.want) > 1
			if !slices.Equal(actors, tc.want) || d.HP != 0 || d.ComboDefeat() != wantJoint || d.ComboHousehold(tail) != wantJoint || d.ComboHousehold(owner) || b.F[7] != replacement {
				t.Fatalf("attacks=%v want %v; HP=%d joint=%v tail credit=%v owner credit=%v", actors, tc.want, d.HP, d.ComboDefeat(), d.ComboHousehold(tail), d.ComboHousehold(owner))
			}
		})
	}
}

func TestJointFollowerMobilityIsCheckedAfterStatus(t *testing.T) {
	b := New(rnd(1))
	a, recovering, poisoned, last, d := player(0), player(1), player(2), player(3), player(15)
	a.Atk, recovering.Atk, last.Atk = 150, 150, 150
	d.HP, d.MaxHP = 1, 1000
	for _, f := range []*Fighter{a, recovering, poisoned, last, d} {
		b.Add(f)
	}
	attack := Command{Kind: Attack, Target: d.Slot}
	order := []roundAction{{f: a, cmd: attack}, {f: recovering, cmd: attack}, {f: poisoned, cmd: attack}, {f: last, cmd: attack}}
	r := jointRolls{1}
	b.Rnd = rand.New(&r)
	b.markJointGroups(order)
	recovering.status[StParalysis], poisoned.status[StDeepPoison] = 1, 2
	b.Rnd = rnd(1)
	var actors []int
	var cure, poisonDeath int
	for _, e := range b.executeOrder(order) {
		if e.Kind == Attack && e.Target == d.Slot {
			actors = append(actors, e.Actor)
		}
		if e.Kind == Cure && e.Actor == recovering.Slot {
			cure++
		}
		if e.Kind == Poison && e.Actor == poisoned.Slot && e.Dead {
			poisonDeath++
		}
	}
	if !slices.Equal(actors, []int{a.Slot, recovering.Slot, last.Slot}) || cure != 1 || poisonDeath != 1 || d.HP != 0 || d.ComboHousehold(poisoned) {
		t.Fatalf("attacks=%v; cures=%d poison deaths=%d target HP=%d poison credit=%v", actors, cure, poisonDeath, d.HP, d.ComboHousehold(poisoned))
	}
}

func TestJointTicksFallenFollowerWithoutReviving(t *testing.T) {
	b := New(rnd(1))
	a, fallen, last, d := player(0), player(1), player(2), player(15)
	a.Atk, last.Atk, d.HP, d.MaxHP = 150, 150, 1, 1000
	for _, f := range []*Fighter{a, fallen, last, d} {
		b.Add(f)
	}
	attack := Command{Kind: Attack, Target: d.Slot}
	order := []roundAction{{f: a, cmd: attack}, {f: fallen, cmd: attack}, {f: last, cmd: attack}}
	r := jointRolls{1}
	b.Rnd = rand.New(&r)
	b.markJointGroups(order)
	fallen.HP, fallen.status[StParalysis], fallen.imprecate[1] = 0, 1, [2]int{50, 1}
	b.Rnd = rnd(1)
	var cures int
	for _, e := range b.executeOrder(order) {
		if e.Actor == fallen.Slot && e.Kind == Cure {
			cures++
		}
		if e.Actor == fallen.Slot && (e.Kind == Attack || e.Kind == Regen || e.Dead) {
			t.Fatalf("fallen follower produced an extra combat event: %+v", e)
		}
	}
	if cures != 1 || fallen.status[StParalysis] != 0 || fallen.HP != 0 || d.ComboHousehold(fallen) || !d.ComboHousehold(last) {
		t.Fatalf("cures=%d paralysis=%d fallen HP=%d fallen credit=%v last credit=%v", cures, fallen.status[StParalysis], fallen.HP, d.ComboHousehold(fallen), d.ComboHousehold(last))
	}
}

func TestJointCreditSurvivesPetRecallOnlyForItsHousehold(t *testing.T) {
	b := New(rnd(1))
	owner, a, p := player(0), player(1), player(5)
	p.Player, p.Pet, p.Atk = false, true, 100
	d := &Fighter{Slot: 15, HP: 1, MaxHP: 1000}
	for _, f := range []*Fighter{owner, a, p, d} {
		b.Add(f)
	}
	var ev []Event
	b.jointAttack([]*Fighter{a, p}, d, &ev)
	replacement := &Fighter{Pet: true, HP: 100}
	b.petSwap(owner, Command{Kind: PetSwap, Swap: replacement}, &ev)
	newPetCredit, _ := d.ComboParticipant(replacement)
	ownerCredit, _ := d.ComboParticipant(owner)
	if !d.ComboHousehold(owner) || !d.ComboHousehold(a) || newPetCredit || ownerCredit || !d.ComboDefeat() {
		t.Fatal("recalled pet's participation transferred to the wrong fighter or household")
	}
	// A later, unrelated defeat of a revived target must not use these credits.
	b.support(player(16), Command{Kind: Revive}, &ev)
	if d.HP <= 0 || d.ComboDefeat() || d.KilledBy != -1 {
		t.Fatal("revived enemy retained the previous defeat's attribution")
	}
}
