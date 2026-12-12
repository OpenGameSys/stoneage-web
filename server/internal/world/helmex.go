// 兜恺兑换（渔村 61,69）：铜矿一步步兑上来的头盔兑换树。
// 共用前置 1..3 阶（铜矿×3 → 铜兜1 → ×2 → 铜兜2 → ×2 → 铜兜3），
// 4 阶起分两支：铜兜3×2 选「苍绿之兜1」（防高）或「湛蓝之兜1」（HP），再各自 ×2 升到 3 阶。
// 全部按道具 ID 精确收（不用名字前缀，免得"铜兜"误收高一阶的）。
package world

import (
	"fmt"
	"strings"

	"sa/server/internal/data"
)

// hxVerify 是确认窗（是 / 否）、hxSub 是组内选单
const (
	hxMain   = 571 // 主选单（select）
	hxVerify = 572 // 确认窗（是 / 否）
	hxSub    = 573 // 组内选单（select）
)

// hxRule 是一条兑换：收 wantID（道具号）×count，给 giveID 1 件。
type hxRule struct {
	wantID int
	count  int
	giveID int
}

// hxRules 是全部兑换（按树从下往上排，主选单直接把全部条目列出来，玩家能换哪条一眼看到）。
// 兜与铠是平行的两棵树，消耗一样：铜矿×3 起、每步 ×2，4 阶起分四支：
// 苍绿（防御）/ 湛蓝（HP，兜）或敏捷（铠）/ 岚黄（敏捷，兜）/ 焰红（攻击）。
var hxRules = []hxRule{
	{20235, 3, 20273}, // 铜矿×3 → 铜兜1
	{20273, 2, 20274}, // 铜兜1×2 → 铜兜2
	{20274, 2, 20275}, // 铜兜2×2 → 铜兜3
	{20275, 2, 1880},  // 铜兜3×2 → 苍绿之兜1（防御分支）
	{1880, 2, 1912},   // 苍绿之兜1×2 → 苍绿之兜2
	{1912, 2, 1944},   // 苍绿之兜2×2 → 苍绿之兜3
	{20275, 2, 1891},  // 铜兜3×2 → 湛蓝之兜1（HP 分支）
	{1891, 2, 1917},   // 湛蓝之兜1×2 → 湛蓝之兜2
	{1917, 2, 1949},   // 湛蓝之兜2×2 → 湛蓝之兜3
	{20275, 2, 1907},  // 铜兜3×2 → 岚黄之兜1（敏捷分支）
	{1907, 2, 1927},   // 岚黄之兜1×2 → 岚黄之兜2
	{1927, 2, 1959},   // 岚黄之兜2×2 → 岚黄之兜3
	{20275, 2, 1896},  // 铜兜3×2 → 焰红之兜1（攻击分支）
	{1896, 2, 1922},   // 焰红之兜1×2 → 焰红之兜2
	{1922, 2, 1954},   // 焰红之兜2×2 → 焰红之兜3
	{20235, 3, 20270}, // 铜矿×3 → 铜铠1
	{20270, 2, 20271}, // 铜铠1×2 → 铜铠2
	{20271, 2, 20272}, // 铜铠2×2 → 铜铠3
	{20272, 2, 1881},  // 铜铠3×2 → 苍绿之铠1（防御分支）
	{1881, 2, 1913},   // 苍绿之铠1×2 → 苍绿之铠2
	{1913, 2, 1945},   // 苍绿之铠2×2 → 苍绿之铠3
	{20272, 2, 1892},  // 铜铠3×2 → 湛蓝之铠1（HP / 敏捷分支）
	{1892, 2, 1918},   // 湛蓝之铠1×2 → 湛蓝之铠2
	{1918, 2, 1950},   // 湛蓝之铠2×2 → 湛蓝之铠3
	{20272, 2, 1908},  // 铜铠3×2 → 岚黄之铠1（敏捷分支）
	{1908, 2, 1928},   // 岚黄之铠1×2 → 岚黄之铠2
	{1928, 2, 1960},   // 岚黄之铠2×2 → 岚黄之铠3
	{20272, 2, 1897},  // 铜铠3×2 → 焰红之铠1（攻击分支）
	{1897, 2, 1923},   // 焰红之铠1×2 → 焰红之铠2
	{1923, 2, 1955},   // 焰红之铠2×2 → 焰红之铠3
}

// hxGroups 是主选单的分组：每组是 hxRules 里一段连续的条目。客户端 select 窗口一屏最多 10 行，
// 30 条放不下，先选组再选具体条目。hxRules 的排法：兜 1..15（铜兜链 3 条 + 四色各 3 条）、
// 铠 16..30（同样排法），每色一组正好 3 条（升 1 阶、2 阶、3 阶）。
var hxGroups = []struct{ name string; lo, hi int }{
	{"铜兜进阶（铜矿→1→2→3阶）", 1, 3},
	{"苍绿之兜（防御向）", 4, 6},
	{"湛蓝之兜（体力向）", 7, 9},
	{"岚黄之兜（敏捷向）", 10, 12},
	{"焰红之兜（攻击向）", 13, 15},
	{"铜铠进阶（铜矿→1→2→3阶）", 16, 18},
	{"苍绿之铠（防御向）", 19, 21},
	{"湛蓝之铠（体力向）", 22, 24},
	{"岚黄之铠（敏捷向）", 25, 27},
	{"焰红之铠（攻击向）", 28, 30},
}

// hxBagCount 数道具栏（不含装备）里某道具号的件数（装备类不堆叠，一件一格）。
func (w *World) hxBagCount(p *entity, id int) int {
	n := 0
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		it := p.inv[i]
		if it == nil {
			continue
		}
		if it.ID == id {
			n += it.count()
		}
	}
	return n
}

// hxGemsOf 是装备上镶的宝石道具（按 Inlay 槽位顺序，每槽反查 TypeCode 对应的宝石；By/Bz 一码多档的
// 宝石分不清原档位，按最低档还）。镶的时候装备 Mods 加了宝石的数值，取下（这里只读不还原）时原样还给玩家。
func (w *World) hxGemsOf(it *Item) []*Item {
	if it == nil || it.Inlay == "" {
		return nil
	}
	var out []*Item
	for _, c := range strings.Split(it.Inlay, "|") {
		if c == "" || c == "NULL" {
			continue
		}
		for _, def := range w.game.Items {
			if def != nil && def.Type == data.ItemJewel && def.TypeCode == c {
				out = append(out, w.newItem(def))
				break
			}
		}
	}
	return out
}

// hxTakeID 收走道具号的 n 件，全收够回 true。
func (w *World) hxTakeID(p *entity, id, n int) bool {	for i := data.EquipSlots; i < data.ItemSlots && n > 0; i++ {
		it := p.inv[i]
		if it == nil || it.ID != id {
			continue
		}
		if it.count() <= n {
			n -= it.count()
			p.inv[i] = nil
		} else {
			it.Pile = it.count() - n
			n = 0
		}
	}
	return n == 0
}

// helmExTalk 是对话入口：主选单 10 个分组（客户端 select 一屏 10 行），点分组进组内选单选具体兑换，再弹确认窗。
func (w *World) helmExTalk(p, n *entity) {
	if max(abs(n.x-p.x), abs(n.y-p.y)) > 2 {
		return
	}
	w.face(p, n)
	w.helmExShow(p, n)
}

// helmExShow 发主选单：10 个分组（兜 / 铠各 5 组），玩家身上有哪条材料就显示哪条。
// 文案首行 0 = 全部行都可点选。点分组进组内选单。
func (w *World) helmExShow(p, n *entity) {
	var sb strings.Builder
	sb.WriteString("0\n")
	for i, g := range hxGroups {
		// 分组标题后附上该组最高阶材料的持有数，让玩家一眼看到能换到哪
		fmt.Fprintf(&sb, "%s（%s 有%d）", g.name, w.game.Items[hxRules[g.hi-1].wantID].Name, w.hxBagCount(p, hxRules[g.hi-1].wantID))
		if i < len(hxGroups)-1 {
			sb.WriteString("\n")
		}
	}
	w.sendWindow(p, n, "select", BtnCancel, hxMain, sb.String())
}

// helmExSub 是组内选单：列出该组每条兑换「材料×个数 → 成品 (有x/n)」。
func (w *World) helmExSub(p, n *entity, gi int) {
	g := hxGroups[gi]
	var sb strings.Builder
	sb.WriteString("0\n")
	for i := g.lo - 1; i < g.hi; i++ {
		r := hxRules[i]
		m := w.game.Items[r.wantID]
		out := w.game.Items[r.giveID]
		if m == nil || out == nil {
			continue
		}
		fmt.Fprintf(&sb, "%s×%d → %s (有%d/%d)", m.Name, r.count, out.Name, w.hxBagCount(p, r.wantID), r.count)
		if i < g.hi-1 {
			sb.WriteString("\n")
		}
	}
	w.sendWindow(p, n, "select", BtnCancel, hxSub, sb.String())
	p.window.cost = gi // 组内选单记着选的分组
}

// helmExReply 是窗口回传。
func (w *World) helmExReply(p, n *entity, win *npcWindow, button int, arg string) {
	if max(abs(n.x-p.x), abs(n.y-p.y)) > 2 {
		return
	}
	switch win.seq {
	case hxMain:
		if button == BtnCancel {
			return
		}
		sel := data.Atoi(arg)
		if sel < 1 || sel > len(hxGroups) {
			return
		}
		w.helmExSub(p, n, sel-1)
	case hxSub:
		if button == BtnCancel {
			w.helmExShow(p, n) // 取消：回主选单
			return
		}
		gi := win.cost
		if gi < 0 || gi >= len(hxGroups) {
			return
		}
		g := hxGroups[gi]
		sel := data.Atoi(arg)
		if sel < 1 || sel > g.hi-g.lo+1 {
			return
		}
		r := hxRules[g.lo-1+sel-1]
		out := w.game.Items[r.giveID]
		m := w.game.Items[r.wantID]
		if out == nil || m == nil {
			return
		}
		text := fmt.Sprintf("确定用%d个「%s」换一个「%s」（%s）吗？", r.count, m.Name, out.Name, strings.TrimSpace(out.Memo))
		w.sendWindow(p, n, "message", BtnYesNo, hxVerify, npcText(text))
		p.window.cost, p.window.event = g.lo-1+sel-1, 0 // 确认窗上记 hxRules 的下标
	case hxVerify:
		if button != BtnYes {
			w.helmExShow(p, n) // 取消：回到主选单
			return
		}
		sel := win.cost
		if sel < 0 || sel >= len(hxRules) {
			return
		}
		r := hxRules[sel]
		g := w.game.Items[r.giveID]
		if g == nil {
			return
		}
		// 材料不够先拒绝（还没动包）
		if w.hxBagCount(p, r.wantID) < r.count {
			m := w.game.Items[r.wantID]
			w.sysMsg(p, fmt.Sprintf("身上的%s不够%d个。", m.Name, r.count), colorYellow)
			return
		}
		// 先数空位再动包：收走材料腾出的格 + 现在的空格 ≥ 成品 1 件 + 被收装备上镶的宝石总数，
		// 镶过宝石的材料会先把宝石一颗颗还到道具栏（每颗一格），放不下就一件不动
		freed := 0
		var gems []*Item // 被收装备上的宝石（按镶的顺序取下）
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			it := p.inv[i]
			if it == nil || it.ID != r.wantID {
				continue
			}
			freed++
			gems = append(gems, w.hxGemsOf(it)...)
		}
		need := 1 + len(gems)
		if w.freeBagSlots(p)+freed < need {
			if len(gems) > 0 {
				w.sysMsg(p, fmt.Sprintf("材料上镶着%d颗宝石要还给你，道具栏放不下，请清理后再来兑换。", len(gems)), colorYellow)
			} else {
				w.sysMsg(p, "道具栏满了，请清理后再来兑换。", colorYellow)
			}
			return
		}
		if !w.hxTakeID(p, r.wantID, r.count) {
			return
		}
		// 镶过宝石的材料：宝石还回道具栏（hxTakeID 收走的装备里挑镶过的；上面 freed 是按件数腾格，这里逐格找）
		for i := data.EquipSlots; i < data.ItemSlots && len(gems) > 0; i++ {
			it := p.inv[i]
			if it == nil || it.ID != r.wantID {
				continue
			}
			for _, gem := range w.hxGemsOf(it) {
				gdef := w.game.Items[gem.ID]
				if gdef != nil {
					w.addItem(p.inv, w.newItem(gdef))
				}
			}
		}
		if w.addItem(p.inv, w.newItem(g)) < 0 {
			return
		}
		w.itemsChanged(p)
		msg := fmt.Sprintf("交出%d个%s，获得%s。", r.count, w.game.Items[r.wantID].Name, g.Name)
		if n := len(gems); n > 0 {
			msg += fmt.Sprintf("材料上镶的%d颗宝石已还给你。", n)
		}
		w.sysMsg(p, msg, colorYellow)
	}
}
