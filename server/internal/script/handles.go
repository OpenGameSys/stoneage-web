package script

import (
	"fmt"

	rt "github.com/arnodel/golua/runtime"
)

type playerHandle struct {
	eng    *engine
	vm     *vmState
	reg    *registry
	charID int
}

type npcHandle struct {
	eng   *engine
	reg   *registry
	npcID int
	gen   uint64
}

func newPlayerValue(vm *vmState, eng *engine, charID int) rt.Value {
	var reg *registry
	if vm != nil {
		reg = vm.reg
	}
	return vm.rt.NewUserDataValue(&playerHandle{
		eng:    eng,
		vm:     vm,
		reg:    reg,
		charID: charID,
	}, vm.playerMeta)
}

func newNpcValue(vm *vmState, eng *engine, reg *registry, npcID int) rt.Value {
	return vm.rt.NewUserDataValue(&npcHandle{
		eng:   eng,
		reg:   reg,
		npcID: npcID,
		gen:   reg.gen,
	}, vm.npcMeta)
}

func (h *playerHandle) isActive() bool {
	return h != nil && h.eng != nil && !h.eng.closed && h.reg != nil && !h.reg.disposed &&
		(h.reg.loading || (h.eng.vm != nil && h.eng.vm.reg == h.reg))
}

func (h *playerHandle) isOnline() bool {
	return h.isActive() && h.eng.host != nil && h.eng.host.PlayerExists(h.charID)
}

func (h *npcHandle) isValid() bool {
	if h == nil || h.eng == nil || h.eng.closed || h.reg == nil || h.reg.disposed {
		return false
	}
	if !h.reg.loading {
		if !h.reg.active || h.eng.vm == nil || h.eng.vm.reg != h.reg || h.gen != h.eng.vm.reg.gen {
			return false
		}
	}
	ent, ok := h.reg.npcs[h.npcID]
	return ok && !ent.despawned
}

func getPlayerArg(c *rt.GoCont) (*playerHandle, error) {
	if err := c.Check1Arg(); err != nil {
		return nil, err
	}
	ud, err := c.UserDataArg(0)
	if err != nil {
		return nil, fmt.Errorf("#1 must be a Player handle")
	}
	ph, ok := ud.Value().(*playerHandle)
	if !ok {
		return nil, fmt.Errorf("#1 must be a Player handle")
	}
	return ph, nil
}

func getNpcArg(c *rt.GoCont) (*npcHandle, error) {
	if err := c.Check1Arg(); err != nil {
		return nil, err
	}
	ud, err := c.UserDataArg(0)
	if err != nil {
		return nil, fmt.Errorf("#1 must be an Npc handle")
	}
	nh, ok := ud.Value().(*npcHandle)
	if !ok {
		return nil, fmt.Errorf("#1 must be an Npc handle")
	}
	return nh, nil
}

func staleNpcResult(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	return c.PushingNext(t.Runtime, rt.NilValue, rt.StringValue("stale npc handle")), nil
}
