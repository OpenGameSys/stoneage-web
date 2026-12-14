package battle

import "slices"

// Reference: AthenaCN/StoneAge_Original at 4323134e2ce19ecb4aa9c60913e7be6f81d0d03c,
// gmsv battle.c (BATTLE_DexCalc, ComboCheck, ComboCheck2) and battle_event.c (BATTLE_Combo).

// roundAction retains the original deployment: a pet entering the same slot
// cannot inherit its pending action or join its queued combo.
type roundAction struct {
	f        *Fighter
	dex      int
	cmd      Command
	jointEnd int // exclusive index of the original group, zero outside a group
}

// BATTLE_DexCalc: normal actions use a 0–30% penalty. Item, magic and
// the two accelerated attacks use the actor's own speed, not mount speed.
// Legacy equipment sequence bonuses have no corresponding Web stat.
func (b *Battle) actionDex(f *Fighter, c Command) int {
	own := float64(f.Quick + 20)
	if c.Skill != nil {
		switch c.Skill.Func {
		case "PETSKILL_SpeedyAttack":
			return max(1, int(own*1.3))
		case "PETSKILL_DamageToHp2":
			return max(1, int(own*1.2))
		}
	}
	w, bonus := float64(int(f.rideQuick())+20), 0.0
	switch c.Kind {
	case UseItem:
		w, bonus = own, own*0.15
	case Magic:
		w = own
	}
	return max(1, int(w-b.rand(0, w*0.3)+bonus))
}

func (o *roundAction) jointOK() bool {
	f, c := o.f, o.cmd
	return c.Kind == Attack && c.Skill == nil && c.ItemFunc == "" && !f.throwing() &&
		f.canMove() && !f.hidden && f.charge < 0 &&
		c.Target >= 0 && c.Target < Slots && c.Target/SideOffset != f.Side()
}

const jointCom Kind = "joint" // BATTLE_COM_COMBO is not a counter-eligible command

// ComboCheck (gmsv 8.0): only adjacent entries in initiative order can join.
// A failed roll leaves the next entry free to start its own group.
func (b *Battle) markJointGroups(order []roundAction) {
	for i := 0; i+1 < len(order); {
		a := &order[i]
		matches := func(o *roundAction) bool {
			return o.f.Side() == a.f.Side() && o.cmd.Target == a.cmd.Target && o.jointOK()
		}
		if !a.jointOK() || !matches(&order[i+1]) { // no need to roll for a singleton
			i++
			continue
		}
		chance := 50
		if a.f.Enemy() {
			chance = 20
		}
		if b.randi(1, 100) > chance {
			i++
			continue
		}
		end := i + 2
		for end < len(order) && matches(&order[end]) {
			end++
		}
		for j := i; j < end; j++ {
			order[j].jointEnd = end
			order[j].f.com = jointCom
		}
		i = end
	}
}

func (b *Battle) jointEntryPresent(f *Fighter) bool {
	return b.F[f.Slot] == f && !f.Escaped && !f.Flown
}

// ComboCheck2 stops at an entry that has left the battle, but skips fallen
// or immobile fighters who are still on the field. It has no side effects.
func (b *Battle) jointHasPartner(followers []roundAction) bool {
	for _, o := range followers {
		if !b.jointEntryPresent(o.f) {
			break
		}
		if o.f.Alive() && o.f.canMove() {
			return true
		}
	}
	return false
}

func (b *Battle) executeOrder(order []roundAction) []Event {
	var ev []Event
	for i := 0; i < len(order); {
		if done, _ := b.Over(); done {
			break
		}
		o := order[i]
		i++
		f := o.f
		if !b.jointEntryPresent(f) || !f.Alive() {
			continue
		}
		c, ok := b.statusSeq(f, o.cmd, &ev)
		if !ok || !f.Alive() {
			continue
		}
		if f.Pet && !(b.Turn == 1 && b.Surprised == 1-f.Side()) {
			// Only standalone actors (including the starter) check loyalty.
			if c, ok = b.loyalCheck(f, c, &ev); !ok {
				continue
			}
		}
		if f.com == jointCom && i < o.jointEnd && b.jointHasPartner(order[i:o.jointEnd]) {
			// TargetAdjust once, before processing the remaining participants.
			if d := b.pickTarget(f, c.Target); d != nil {
				var members [SideOffset]*Fighter
				members[0] = f
				group := members[:1]
				for _, n := range order[i:o.jointEnd] {
					if !b.jointEntryPresent(n.f) {
						continue // once admitted, skip departed entries rather than stopping
					}
					// BATTLE_COM_COMBO runs follower status processing, not their
					// standalone action or loyalty check. The group shares one target.
					if _, ok := b.actionStatus(n.f, n.cmd, &ev, true); ok && n.f.Alive() {
						group = append(group, n.f)
					}
				}
				i = o.jointEnd
				b.jointAttack(group, d, &ev)
				for _, member := range group {
					b.afterAct(member, &ev)
				}
			} else {
				b.act(f, Command{Kind: None}, &ev)
				b.afterAct(f, &ev)
			}
			continue
		}
		if f.com == jointCom {
			f.com = Attack // ComboCheck2 did not admit the candidate
		}
		b.act(f, c, &ev)
		b.afterAct(f, &ev)
	}
	return ev
}

type jointDamage struct{ rider, mount int }

// BATTLE_DamageSubCale splits each hit while the same mount is still present;
// BATTLE_DamageSub2 commits both pools once, including any dismount.
func splitJointDamage(d *Fighter, dmg int) (rider, mount int) {
	if dmg <= 0 {
		return 0, 0
	}
	rider = dmg
	if d.riding() {
		rd, md := max(1, d.Def), max(1, d.Ride.Def)
		rider = max(1, dmg*md/(rd+md))
		mount = dmg - rider
	}
	return rider, mount
}

// BATTLE_Combo: one segment per attacker, no counter chain. Barriers react
// per segment; only ordinary damage is accumulated.
func (b *Battle) jointAttack(group []*Fighter, d *Fighter, ev *[]Event) {
	var sum jointDamage
	var credits [SideOffset]comboCredit // at most one side; persist only on defeat
	for i, a := range group {
		owner := a
		if a.Pet {
			owner = nil
			if a.Slot%SideOffset >= 5 {
				owner = b.F[a.Slot-5]
			}
			if owner != nil && !owner.Player {
				owner = nil
			}
		}
		credits[i] = comboCredit{actor: a, owner: owner, mounted: a.riding()}
		e, _ := b.attackOnce(a, d, attackOpts{joint: true}, false)
		if e.Result != Reflected && e.Result != Absorbed {
			sum.rider += e.Damage
			sum.mount += e.PetDamage
		}
		e.RideHP = d.rideHP() // including reflected/absorbed segments
		*ev = append(*ev, e)
	}
	if sum.rider == 0 {
		return
	}
	a := group[len(group)-1]
	e := &(*ev)[len(*ev)-1]
	if d.riding() && sum.mount > 0 {
		d.Ride.HP = max(0, d.Ride.HP-sum.mount)
		if d.Ride.HP == 0 {
			d.Ride.Fell, e.Fall = true, true
		}
	}
	overkill := max(0, sum.rider-d.HP)
	d.HP = max(0, d.HP-sum.rider)
	if d.Sprite != 101813 && d.Sprite != 101814 {
		// BATTLE_DamageSub2 compares against the fractional threshold, not its floor.
		threshold := float64(d.MaxHP)*1.2 + 20
		if float64(sum.rider) >= threshold {
			e.Fly = 2
		} else if overkill > 0 {
			d.ultimate += overkill
			if float64(d.ultimate) >= threshold {
				e.Fly = 1
			}
		}
		if e.Fly > 0 {
			b.markFlight(d, e)
		}
	}
	if d.HP == 0 {
		d.KilledBy, d.KilledRide = a.Slot, a.riding()
		d.comboCredits = slices.Clone(credits[:len(group)])
		e.Dead = true
	}
	e.HP, e.RideHP = d.HP, d.rideHP()
}

type comboCredit struct {
	actor, owner *Fighter
	mounted      bool
}

// RosterPetIdentity has no value semantics: the address of a roster pet's
// token distinguishes it from even an identical pet. It must be non-zero-sized.
type RosterPetIdentity struct{ _ byte }

// ComboDefeat distinguishes a group kill from a kill credited only to KilledBy.
func (f *Fighter) ComboDefeat() bool { return len(f.comboCredits) != 0 }

// ComboParticipant matches the deployment or the same roster pet back in this
// battle; a different pet in the same slot does not inherit direct credit.
func (f *Fighter) ComboParticipant(actor *Fighter) (joined, mounted bool) {
	if actor == nil {
		return false, false
	}
	for _, c := range f.comboCredits {
		if c.actor == actor || (actor.RosterPet != nil && c.actor.RosterPet == actor.RosterPet && c.actor.CharID == actor.CharID) {
			return true, c.mounted
		}
	}
	return false, false
}

// ComboHousehold includes a recalled pet's owner, but not a new owner of the slot.
func (f *Fighter) ComboHousehold(owner *Fighter) bool {
	for _, c := range f.comboCredits {
		if owner != nil && c.owner == owner {
			return true
		}
	}
	return false
}
