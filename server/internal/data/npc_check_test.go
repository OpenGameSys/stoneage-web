package data

import (
	"testing"
)

func TestCheckKingNPC(t *testing.T) {
	npcs, err := LoadNPCs("/mnt/data/stoneage-web/repo/gamedata/npc")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range npcs {
		if n.Floor == 2000 && n.X == 70 && n.Y == 66 {
			t.Logf("found: name=%q function=%q type=%q arg=%q source=%s", n.Name, n.Function, n.Type, n.Arg, n.Source)
		}
	}
}
