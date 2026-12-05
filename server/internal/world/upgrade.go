// 换礼商（升级兑换）：福利商店右边的 NPC。打开后是多页选单（装备 / 待加），每页列出
// "5 件本级合成装备 → 1 个下一级宝箱"的兑换。玩家点一项后弹确认窗，确认时收走
// 5 件装备（任意编号、只要名字是那一级的合成装备，按道具名前缀匹配）给出对应宝箱。
package world

import (
	"fmt"
	"strings"

	"sa/server/internal/data"
)

// 窗口编号（避开原版与 towerSeq=560 已用的号）
const (
	upSeqTab    = 561 // 兑换页（select 选单）
	upSeqVerify = 562 // 确认窗（是 / 否）
	upSeqTabSel = 563 // 分类页（手环 / 铠甲 / 头盔）
)

// upRule 是一条兑换：namePrefix 是收的装备名前缀（"合成手环 7"，素装与带属性的都算），count 是要几件，
// box 是给的宝箱编号，src/target 是给玩家看的说明。
type upRule struct {
	prefix string
	count  int
	box    int
}

// 装备页的兑换表：手环 7→8→9→10、铠 10..19、兜 11..19（每条收 5 件给 1 个下一级宝箱）。
var upRules = []upRule{
	{"合成手环 7", 5, 32783},
	{"合成手环 8", 5, 32784},
	{"合成手环 9", 5, 32779},
	{"合成铠 10", 5, 32785},
	{"合成铠 11", 5, 32786},
	{"合成铠 12", 5, 32787},
	{"合成铠 13", 5, 32788},
	{"合成铠 14", 5, 32789},
	{"合成铠 15", 5, 32790},
	{"合成铠 16", 5, 32791},
	{"合成铠 17", 5, 32792},
	{"合成铠 18", 5, 32793},
	{"合成铠 19", 5, 32794},
	{"合成兜 11", 5, 32795},
	{"合成兜 12", 5, 32796},
	{"合成兜 13", 5, 32797},
	{"合成兜 14", 5, 32798},
	{"合成兜 15", 5, 32799},
	{"合成兜 16", 5, 32800},
	{"合成兜 17", 5, 32801},
	{"合成兜 18", 5, 32802},
	{"合成兜 19", 5, 32803},
}

// upTabSize 是 select 选单一屏几行（原版 NPC 窗口最多 10 个可选行）；超出的翻页。
const upTabSize = 9

func (w *World) upTabs() []string {
	// tab 名与规则下标段：装备一页放不下 22 条，分「手环」「铠甲」「头盔」三页
	return []string{"手环", "铠甲", "头盔"}
}

func (w *World) upRulesOf(tab int) []upRule {
	switch tab {
	case 0:
		return upRules[:3]
	case 1:
		return upRules[3:13]
	default:
		return upRules[13:]
	}
}

// upPageOf 把一个 tab 的规则切成每页 n 条（NPC 窗口一屏 8 行，行间还要空行隔开：4 条一页刚好）。
func upPageOf(rules []upRule, page int) ([]upRule, int) {
	const n = 4
	pages := max(1, (len(rules)+n-1)/n)
	if page < 0 {
		page = 0
	}
	if page >= pages {
		page = pages - 1
	}
	lo := page * n
	hi := min(lo+n, len(rules))
	return rules[lo:hi], pages
}

// upBagCount 数道具栏（不含装备）里名字为前缀的件数（堆叠的按个数）。
func (w *World) upBagCount(p *entity, prefix string) int {
	n := 0
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		it := p.inv[i]
		if it == nil {
			continue
		}
		if def := w.game.Items[it.ID]; def != nil && strings.HasPrefix(def.Name, prefix) {
			n += it.count()
		}
	}
	return n
}

// upTakePrefix 收走前缀相符的 n 件，全收够回 true。
func (w *World) upTakePrefix(p *entity, prefix string, n int) bool {
	for i := data.EquipSlots; i < data.ItemSlots && n > 0; i++ {
		it := p.inv[i]
		if it == nil {
			continue
		}
		def := w.game.Items[it.ID]
		if def == nil || !strings.HasPrefix(def.Name, prefix) {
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

// upgradeTalk 是对话入口：发「手环 / 铠甲 / 头盔」三行的 select 选单（第一行是页号 0）。
// 分类之间空一行隔开，免得挨太近点错。
func (w *World) upgradeTalk(p, n *entity) {
	if max(abs(n.x-p.x), abs(n.y-p.y)) > 2 {
		return
	}
	w.face(p, n)
	tabs := w.upTabs()
	var sb strings.Builder
	sb.WriteString("0\n")
	for i, t := range tabs {
		sb.WriteString("· " + t + "升级")
		if i < len(tabs)-1 {
			sb.WriteString("\n\n")
		}
	}
	w.sendWindow(p, n, "select", BtnCancel, upSeqTabSel, sb.String())
}

// upgradeShowTab 发某一页的兑换选单：每行「5个合成手环7 → 手环8宝箱 (身上x/5)」，
// 第一行写起始可选行（drawNpcWindow 的 start=0）。条目之间空一行隔开，每页最多 4 条
// （一屏 8 行），多出来的用上一页 / 下一页按钮翻。按钮回传的行号含空行，选项序 = (行号-1)/2。
func (w *World) upgradeShowTab(p, n *entity, tab, page int) {
	rules, _ := upPageOf(w.upRulesOf(tab), page)
	var sb strings.Builder
	sb.WriteString("0\n")
	for i, r := range rules {
		def := w.game.Items[r.box]
		boxName := fmt.Sprintf("%d号宝箱", r.box)
		if def != nil {
			boxName = def.Name
		}
		fmt.Fprintf(&sb, "%s×%d → %s (有%d/%d)", r.prefix, r.count, boxName,
			w.upBagCount(p, r.prefix), r.count)
		if i < len(rules)-1 {
			sb.WriteString("\n\n")
		}
	}
	buttons := BtnCancel
	if _, pages := upPageOf(w.upRulesOf(tab), page); pages > 1 {
		buttons |= BtnPrev | BtnNext // 多页时加上翻页钮
	}
	w.sendWindow(p, n, "select", buttons, upSeqTab, sb.String())
	// tab 与页号记在窗口上：cost 段闲着，cost=tab、event=page
	p.window.cost, p.window.event = tab, page
}

// upgradeReply 是窗口回传。
func (w *World) upgradeReply(p, n *entity, win *npcWindow, button int, arg string) {
	if max(abs(n.x-p.x), abs(n.y-p.y)) > 2 {
		return
	}
	switch win.seq {
	case upSeqTabSel:
		// 分类页：sel 是第几个 tab（行号含空行，选项序 = (行号-1)/2）
		sel := data.Atoi(arg)
		if sel < 1 || button == BtnCancel || (sel-1)/2 >= len(w.upTabs()) {
			return
		}
		w.upgradeShowTab(p, n, (sel-1)/2, 0)
	case upSeqTab:
		switch button {
		case BtnPrev, BtnNext: // 兑换页翻页（本类目内循环）
			w.upgradeShowTab(p, n, win.cost, win.event+(map[bool]int{true: 1, false: -1}[button == BtnNext]))
		case BtnCancel:
		default:
			// 兑换页：回传的行号含空行（每条选项后跟一个空行），选项序 = (行号-1)/2
			sel := data.Atoi(arg)
			if sel < 1 {
				return
			}
			rules, _ := upPageOf(w.upRulesOf(win.cost), win.event)
			if (sel-1)/2 >= len(rules) {
				return
			}
			r := rules[(sel-1)/2]
			def := w.game.Items[r.box]
			if def == nil {
				return
			}
			text := fmt.Sprintf("确定用%d个%s换一个「%s」吗？\n\n（会从道具栏收走%d件任意种类的%s，换到的宝箱能开出随机一种）",
				r.count, r.prefix, def.Name, r.count, r.prefix)
			w.sendWindow(p, n, "message", BtnYesNo, upSeqVerify, npcText(text))
			p.window.cost, p.window.event = win.cost, win.event*100+(sel-1)/2+1 // 确认窗上记 tab、页号与第几条规则
		}
	case upSeqVerify:
		if button != BtnYes {
			// 取消：回到刚才的兑换页（cost=tab、event=页号*100+第几条）
			w.upgradeShowTab(p, n, win.cost, win.event/100)
			return
		}
		tab, page, sel := win.cost, win.event/100, win.event%100
		rules, _ := upPageOf(w.upRulesOf(tab), page)
		if sel < 1 || sel > len(rules) {
			return
		}
		r := rules[sel-1]
		// 背包里放得下宝箱才收
		if w.freeBagSlots(p) < 1 {
			w.sysMsg(p, "道具栏满了，请清理后再来兑换。", colorYellow)
			return
		}
		if w.upBagCount(p, r.prefix) < r.count {
			w.sysMsg(p, fmt.Sprintf("身上的%s不够%d件。", r.prefix, r.count), colorYellow)
			return
		}
		if !w.upTakePrefix(p, r.prefix, r.count) {
			return
		}
		box := w.game.Items[r.box]
		if box == nil || w.addItem(p.inv, w.newItem(box)) < 0 {
			return
		}
		w.itemsChanged(p)
		w.sysMsg(p, fmt.Sprintf("交出%d件%s，获得%s。", r.count, r.prefix, box.Name), colorYellow)
	}
}
