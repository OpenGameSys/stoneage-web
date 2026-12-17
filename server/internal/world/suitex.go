// 套装兑换（渔村，兜恺旁边的 SuitEx NPC）：苍绿3 阶装备换四大套装（褐那 / 碧华 / 洛炎 / 温特）。
// 三种兑换：
//  1. 入口：苍绿之兜3 或 苍绿之铠3 ×3 → 等级 1 的任意部位（兜 / 铠 / 腰带 / 靴 / 手套）任选一套
//  2. 升阶：同部位同阶的装备 ×3（四套任意混）→ 下一阶、任选一套
//     兜 / 铠：1 → 2 → 3 → 4 → LV5；腰带 / 靴 / 手套：LV1 → … → LV5
//  3. 同等级互换（免费）：同部位同阶 ×1 → 另一套的同件
// 盾与武器（斧 / 枪 / 棍）全链不参与；兜 / 铠的「基础版」（无数字后缀）不参与。
// 收走旧装备时镶的宝石退回道具栏（helmex.go hxGemsOf 同款逻辑）。
package world

import (
	"fmt"
	"strings"

	"sa/server/internal/data"
)

// sxVerify 是确认窗（确定 / 取消）
const (
	sxMain   = 581 // 部位选单（select）
	sxTarget = 582 // 目标选单（select：入口 / 升阶 / 互换的目标件）
	sxVerify = 583 // 确认窗（message）
)

// sxPart 是一个部位的全部兑换链：lv 是每一阶全部可用的道具号（四套混在同一阶里）。
// 下标 0 是等级 1（入口换到的），往后每级升一阶；兜 / 铠 5 级（1..4、LV5），腰带 / 靴 / 手套 5 级（LV1..LV5）。
type sxPart struct {
	name string
	lv   [][]int
}

// 四套按 褐那 / 碧华 / 洛炎 / 温特；兜 / 铠的等级 1 是 20880 组（20897 组是重复数据，也一起认）。
var sxParts = []sxPart{
	{name: "兜", lv: [][]int{
		{20880, 20885, 20890, 20895, 20901, 20906, 20911, 20916},
		{33200, 33203, 33206, 33209}, // 2 阶（褐 / 碧 / 洛 / 温）
		{33201, 33204, 33207, 33210}, // 3 阶
		{33202, 33205, 33208, 33211}, // 4 阶
		{26230, 26235, 26240, 26245}, // LV5
	}},
	{name: "铠", lv: [][]int{
		{20881, 20886, 20891, 20896, 20902, 20907, 20912, 20917},
		{33201 + 8, 33204 + 8, 33207 + 8, 33210 + 8},  // 2 阶（33209..33218 段：铠的排在兜后面）
		{33202 + 8, 33205 + 8, 33208 + 8, 33211 + 8},  // 3 阶
		{33203 + 8, 33206 + 8, 33209 + 8, 33212 + 8},  // 4 阶
		{26231, 26236, 26241, 26246},                  // LV5
	}},
	{name: "腰带", lv: [][]int{
		{26247, 26267, 26287, 26307},
		{26248, 26268, 26288, 26308},
		{26249, 26269, 26289, 26309},
		{26250, 26270, 26290, 26310},
		{26251, 26271, 26291, 26311},
	}},
	{name: "靴", lv: [][]int{
		{26252, 26272, 26292, 26312},
		{26253, 26273, 26293, 26313},
		{26254, 26274, 26294, 26314},
		{26255, 26275, 26295, 26315},
		{26256, 26276, 26296, 26316},
	}},
	{name: "手套", lv: [][]int{
		{26257, 26277, 26297, 26317},
		{26258, 26278, 26298, 26318},
		{26259, 26279, 26299, 26319},
		{26260, 26280, 26300, 26320},
		{26261, 26281, 26301, 26321},
	}},
}

// sxEntry 是入口兑换的两件苍绿 3 阶（都能换等级 1 的全部部位）
var sxEntry = []int{1944, 1945} // 苍绿之兜3、苍绿之铠3

// sxNames 是四套的名字（按下标与上面各阶道具的排列对应）
var sxSuits = []string{"褐那", "碧华", "洛炎", "温特"}

// sxID 是道具号对应的套装名（褐那 / 碧华 / 洛炎 / 温特；不在四套里的回 ""）
func sxSuitOf(id int) string {
	for _, part := range sxParts {
		for _, lv := range part.lv {
			for i, x := range lv {
				if x == id && i < len(sxSuits) {
					return sxSuits[i]
				}
			}
		}
	}
	return ""
}

// sxLocate 是道具号在兑换链里的位置（部位下标、阶下标）；不在链里回 -1。
func sxLocate(id int) (int, int) {
	for pi, part := range sxParts {
		for li, lv := range part.lv {
			for _, x := range lv {
				if x == id {
					return pi, li
				}
			}
		}
	}
	return -1, -1
}

// sxCountOf 数道具栏里这一阶（一串道具号）共几件
func (w *World) sxCountOf(p *entity, ids []int) int {
	n := 0
	for _, id := range ids {
		n += w.hxBagCount(p, id)
	}
	return n
}

// sxTakeOf 收走这一阶的 n 件（从前往后整叠收），全收够回 true
func (w *World) sxTakeOf(p *entity, ids []int, n int) bool {
	for _, id := range ids {
		take := min(w.hxBagCount(p, id), n)
		if take > 0 {
			if !w.hxTakeID(p, id, take) {
				return false
			}
			n -= take
			if n == 0 {
				return true
			}
		}
	}
	return n == 0
}

// suitExTalk 是对话入口
func (w *World) suitExTalk(p, n *entity) {
	if max(abs(n.x-p.x), abs(n.y-p.y)) > 2 {
		return
	}
	w.face(p, n)
	w.suitExShow(p, n)
}

// suitExShow 发部位选单
func (w *World) suitExShow(p, n *entity) {
	var sb strings.Builder
	sb.WriteString("0\n")
	for i, part := range sxParts {
		fmt.Fprintf(&sb, "%s（最高 %s）", part.name, w.game.Items[part.lv[len(part.lv)-1][0]].Name)
		if i < len(sxParts)-1 {
			sb.WriteString("\n")
		}
	}
	w.sendWindow(p, n, "select", BtnCancel, sxMain, sb.String())
}

// suitExTarget 发目标选单：这一部位全部可换的目标件（等级 1..最高阶 × 四套）。
// 每行前面标上需要的材料：等级 1 是苍绿3×3，升阶是上一阶×3，同阶换套是 1:1。
func (w *World) suitExTarget(p, n *entity, pi int) {
	part := sxParts[pi]
	var sb strings.Builder
	sb.WriteString("0\n")
	first := true
	for li, lv := range part.lv {
		for si, id := range lv {
			def := w.game.Items[id]
			if def == nil {
				continue
			}
			var need string
			switch {
			case li == 0:
				need = "苍绿3×3"
			case si < len(part.lv[li-1]):
				// 升阶：上一阶（任意套）×3；同阶换套：上一阶的同套件 ×1
				need = fmt.Sprintf("%s×3", w.sxStageName(part, li-1))
			default:
				need = "×1"
			}
			have := 0
			if li == 0 {
				for _, e := range sxEntry {
					have += w.hxBagCount(p, e)
				}
			} else {
				have = w.sxCountOf(p, part.lv[li-1])
			}
			if !first {
				sb.WriteString("\n")
			}
			first = false
			fmt.Fprintf(&sb, "%s（%s，有%d）", def.Name, need, have)
		}
	}
	w.sendWindow(p, n, "select", BtnCancel, sxTarget, sb.String())
	p.window.cost = pi // 目标选单记着部位
}

// sxStageName 是这一阶的统称（升阶材料说明用）
func (w *World) sxStageName(part sxPart, li int) string {
	if li < 0 || li >= len(part.lv) {
		return "?"
	}
	if def := w.game.Items[part.lv[li][0]]; def != nil {
		return def.Name + "类"
	}
	return "?"
}

// suitExReply 是窗口回传
func (w *World) suitExReply(p, n *entity, win *npcWindow, button int, arg string) {
	if max(abs(n.x-p.x), abs(n.y-p.y)) > 2 {
		return
	}
	switch win.seq {
	case sxMain:
		if button == BtnCancel {
			return
		}
		sel := data.Atoi(arg)
		if sel < 1 || sel > len(sxParts) {
			return
		}
		w.suitExTarget(p, n, sel-1)
	case sxTarget:
		if button == BtnCancel {
			w.suitExShow(p, n) // 取消：回部位选单
			return
		}
		pi := win.cost
		if pi < 0 || pi >= len(sxParts) {
			return
		}
		part := sxParts[pi]
		sel := data.Atoi(arg)
		// sel 对应目标选单里列出的第几件（与 suitExTarget 的行列顺序一致）
		k := 0
		var targetID int
		for _, lv := range part.lv {
			for _, id := range lv {
				if w.game.Items[id] == nil {
					continue
				}
				k++
				if k == sel {
					targetID = id
					break
				}
			}
			if targetID != 0 {
				break
			}
		}
		if targetID == 0 {
			return
		}
		li, _ := sxLocate(targetID)
		out := w.game.Items[targetID]
		// 材料说明：等级 1 是苍绿3×3，其余是上一阶（任意套）×3。同阶 ×1 的换套在确认时兜底判定
		count := 3
		var matName string
		if li == 0 { // 入口：苍绿之兜3 或 苍绿之铠3 ×3
			matName = "苍绿3阶"
		} else {
			matName = w.sxStageName(part, li-1)
		}
		have := 0
		if li == 0 {
			for _, e := range sxEntry {
				have += w.hxBagCount(p, e)
			}
		} else {
			have = w.sxCountOf(p, part.lv[li-1])
		}
		text := fmt.Sprintf("「%s」\n材料：%s×%d（身上有%d件）\n确定兑换？", out.Name, matName, count, have)
		w.sendWindow(p, n, "message", BtnOK|BtnCancel, sxVerify, npcText(text))
		p.window.cost, p.window.event = targetID, 0 // 确认窗记目标道具号
	case sxVerify:
		if button == BtnCancel {
			w.suitExShow(p, n)
			return
		}
		targetID := win.cost
		pi, li := sxLocate(targetID)
		if pi < 0 || li < 0 {
			return
		}
		part := sxParts[pi]
		out := w.game.Items[targetID]
		if out == nil {
			return
		}
		// 收什么：等级 1 收苍绿3×3；升阶收上一阶×3（四套任意混）；同阶不够时退而收同阶×1（换套，免费）。
		// 优先按升阶收（上一阶够 3 件就升阶）。
		var mats []int
		count := 3
		if li == 0 {
			mats = sxEntry
		} else {
			mats = part.lv[li-1]
		}
		if w.sxCountOf(p, mats) < count { // 上一阶不够 3：试试同阶换套（×1，四套里除目标件以外任意一件）
			same := append([]int{}, part.lv[li]...)
			for i, x := range same {
				if x == targetID {
					same = append(same[:i], same[i+1:]...)
					break
				}
			}
			if w.sxCountOf(p, same) < 1 {
				w.sysMsg(p, fmt.Sprintf("身上的材料不够：%s×%d 或 同阶装备×1。", w.sxStageName(part, li-1), count), colorYellow)
				return
			}
			mats, count = same, 1
		}
		// 空位检查（收走装备腾格 + 宝石退还）
		freed := 0
		var gems []*Item
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			it := p.inv[i]
			if it == nil {
				continue
			}
			for _, id := range mats {
				if it.ID == id {
					freed++
					gems = append(gems, w.hxGemsOf(it)...)
					break
				}
			}
		}
		if w.freeBagSlots(p)+freed < 1+len(gems) {
			if len(gems) > 0 {
				w.sysMsg(p, fmt.Sprintf("旧装备上镶着%d颗宝石要还给你，道具栏放不下，请清理后再来兑换。", len(gems)), colorYellow)
			} else {
				w.sysMsg(p, "道具栏满了，请清理后再来兑换。", colorYellow)
			}
			return
		}
		if !w.sxTakeOf(p, mats, count) {
			return
		}
		// 宝石退还
		for _, gem := range gems {
			if gdef := w.game.Items[gem.ID]; gdef != nil {
				w.addItem(p.inv, w.newItem(gdef))
			}
		}
		if w.addItem(p.inv, w.newItem(out)) < 0 {
			return
		}
		w.itemsChanged(p)
		msg := fmt.Sprintf("兑换成功，获得%s。", out.Name)
		if n := len(gems); n > 0 {
			msg += fmt.Sprintf("旧装备上镶的%d颗宝石已还给你。", n)
		}
		w.sysMsg(p, msg, colorYellow)
		if gi := win.cost; true { // 换完回目标选单（材料还有剩就能连续换）
			_ = gi
			w.suitExTarget(p, n, pi)
		}
	}
}

// sxIndexIn 是 id 在这阶清单里的下标，没有回 -1
func sxIndexIn(lv []int, id int) int {
	for i, x := range lv {
		if x == id {
			return i
		}
	}
	return -1
}
