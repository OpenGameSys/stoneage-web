package battle

import "testing"

func TestJointMountedReflection(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		atk, hp, mountHP         int
		riderDef, mountDef       int
		riderDamage, mountDamage int // signed shares before display clamping
	}{
		{"both survive", 134, 100, 300, 35, 35, 81, 80},
		{"mount falls", 134, 100, 1, 35, 35, 81, 80},
		{"rider falls", 134, 1, 300, 35, 35, 81, 80},
		{"zero rider defense", 134, 100, 300, 0, 35, 161, 0},
		// Raw reflection is 164 at Atk 138. Negative shares can heal either side.
		{"negative rider defense heals mount", 138, 100, 200, -5, 35, 192, -27},
		{"mount healing capped", 138, 100, 290, -5, 35, 192, -27},
		{"negative mount defense heals rider", 138, 50, 300, 35, -5, -26, 191},
		{"rider healing capped", 138, 90, 300, 35, -5, -26, 191},
		{"opposing defenses cancel", 138, 100, 300, 35, -35, 83, 82},
		{"both defenses zero", 138, 100, 300, 0, 0, 83, 82},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(0))
			a, c, d := player(0), player(1), player(10)
			a.Atk, a.Def, a.Quick, a.HP, a.MaxHP = tc.atk, tc.riderDef, 200, tc.hp, 100
			a.Ride = &Mount{HP: tc.mountHP, MaxHP: 300, Atk: 10, Def: tc.mountDef, Quick: 200}
			c.Atk, c.Quick = 50, 100
			d.HP, d.MaxHP, d.Reflect = 1000, 1000, 1
			d.Ride = &Mount{HP: 600, MaxHP: 600, Def: 10}
			for _, f := range []*Fighter{a, c, d} {
				b.Add(f)
			}

			events := b.Resolve(map[int]Command{0: {Kind: Attack, Target: 10}, 1: {Kind: Attack, Target: 10}})
			if len(events) < 2 || events[0].Result != Reflected || events[0].Actor != a.Slot || events[1].Actor != c.Slot || a.com != jointCom {
				t.Fatalf("expected a reflected segment followed by a normal segment: %+v", events)
			}
			mirror, hit := events[0], events[1]
			// With equal rider and mount defense, 160 reflection deals 81/80, not 160/0 or 80/80.
			if wantHP, wantMount := min(100, max(0, tc.hp-tc.riderDamage)), min(300, max(0, tc.mountHP-tc.mountDamage)); a.HP != wantHP || a.Ride.HP != wantMount || a.Ride.Fell != (wantMount == 0) {
				t.Fatalf("reflection left rider/mount at %d/%d (fell %v), want %d/%d; mirror=%+v", a.HP, a.Ride.HP, a.Ride.Fell, wantHP, wantMount, mirror)
			}
			if mirror.HP != 1000 || mirror.RideHP != 600 || mirror.PetDamage != 0 || mirror.Dead || mirror.Fall || mirror.Fly != 0 {
				t.Fatalf("reflection reported damage to the defender: %+v", mirror)
			}
			if mirror.Damage != max(0, tc.riderDamage) || mirror.ActorPetDamage != max(0, tc.mountDamage) || mirror.ActorHP != a.HP || mirror.ActorRideHP != a.Ride.HP || mirror.ActorFall != a.Ride.Fell {
				t.Fatalf("reflection did not report the attacking rider's split: %+v", mirror)
			}
			if a.Flown || (a.HP == 0 && a.KilledBy != d.Slot) {
				t.Fatalf("reflected rider should be knocked out, not flown: hp=%d flown=%v killer=%d", a.HP, a.Flown, a.KilledBy)
			}
			if d.Reflect != 0 || hit.Damage <= 0 || d.HP != 1000-hit.Damage || d.Ride.HP != 600-hit.PetDamage {
				t.Fatalf("only the second hit may damage defender/riding pet: hp=%d/%d, mirror=%+v hit=%+v", d.HP, d.Ride.HP, mirror, hit)
			}
		})
	}
}

func TestJointReflectionOverkill(t *testing.T) {
	for _, tc := range []struct {
		name                                   string
		atk, hp, maxHP, riderDef, mountDef     int
		sprite, existing, damage, wantOverkill int
		mounted                                bool
	}{
		{"raw hit resets even though rider survives", 134, 101, 101, 35, 35, 0, 7, 81, 0, true},
		{"raw hit resets on knockout without flight", 134, 1, 101, 35, 35, 0, 7, 81, 0, true},
		{"large signed share is not the raw hit", 138, 100, 140, -5, 35, 0, 7, 192, 99, true},
		{"rider and mount damage are not overkill on survival", 134, 82, 150, 35, 35, 0, 7, 81, 7, true},
		{"exact lethal does not add overkill", 134, 81, 150, 35, 35, 0, 7, 81, 7, true},
		{"accumulated under threshold", 134, 1, 150, 35, 35, 0, 119, 81, 199, true},
		{"accumulated at threshold resets without flight", 134, 1, 150, 35, 35, 0, 120, 81, 0, true},
		{"unmounted attacker accumulates overkill", 115, 100, 150, 35, 0, 0, 7, 160, 67, false},
		{"flight-immune sprite retains accumulated overkill", 134, 1, 150, 35, 35, 101813, 120, 81, 200, true},
		{"flight-immune sprite retains overkill on direct hit", 134, 1, 101, 35, 35, 101814, 7, 81, 7, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(0))
			a, c, d := player(0), player(1), player(10)
			a.Atk, a.Def, a.Quick, a.HP, a.MaxHP = tc.atk, tc.riderDef, 200, tc.hp, tc.maxHP
			a.Sprite, a.ultimate = tc.sprite, tc.existing
			if tc.mounted {
				a.Ride = &Mount{HP: 300, MaxHP: 300, Atk: 10, Def: tc.mountDef, Quick: 200}
			}
			c.Atk, c.Quick = 50, 100
			d.HP, d.MaxHP, d.Reflect = 1000, 1000, 1
			d.Ride = &Mount{HP: 600, MaxHP: 600, Def: 10}
			for _, f := range []*Fighter{a, c, d} {
				b.Add(f)
			}

			events := b.Resolve(map[int]Command{0: {Kind: Attack, Target: 10}, 1: {Kind: Attack, Target: 10}})
			if len(events) < 2 || a.com != jointCom || events[0].Result != Reflected || events[0].Actor != a.Slot || events[1].Actor != c.Slot {
				t.Fatalf("expected a reflected combo segment followed by a normal segment: %+v", events)
			}
			mirror := events[0]
			if wantHP := max(0, tc.hp-tc.damage); mirror.Damage != tc.damage || a.HP != wantHP || mirror.ActorHP != wantHP {
				t.Fatalf("expected reflected rider damage %d and remaining HP %d: hp=%d event=%+v", tc.damage, wantHP, a.HP, mirror)
			}
			if a.Flown || mirror.Dead || mirror.Fly != 0 || mirror.FlightVictim != nil || (a.HP == 0 && a.KilledBy != d.Slot) {
				t.Errorf("reflection must not emit flight or set the defender's death: flown=%v killer=%d event=%+v", a.Flown, a.KilledBy, mirror)
			}
			if a.ultimate != tc.wantOverkill {
				t.Errorf("overkill accumulator = %d, want %d", a.ultimate, tc.wantOverkill)
			}
		})
	}
}

func TestStandaloneMountedReflectionStillHitsOnlyRider(t *testing.T) {
	b := New(rnd(0))
	a, d := player(0), player(10)
	a.Atk, a.HP, a.MaxHP = 134, 300, 300
	a.Ride = &Mount{HP: 300, MaxHP: 300, Atk: 10, Def: a.Def, Quick: 200}
	d.Reflect = 1
	b.Add(a)
	b.Add(d)

	events := b.Resolve(map[int]Command{0: {Kind: Attack, Target: 10}})
	if len(events) == 0 {
		t.Fatal("no attack event")
	}
	mirror := events[0]
	if mirror.Result != Reflected || mirror.Damage <= 0 || a.HP != 300-mirror.Damage || a.Ride.HP != 300 ||
		mirror.ActorPetDamage != 0 || mirror.ActorRideHP != 0 || mirror.ActorFall {
		t.Fatalf("standalone reflection must leave the mount alone: rider/mount HP=%d/%d, event=%+v", a.HP, a.Ride.HP, mirror)
	}
}
