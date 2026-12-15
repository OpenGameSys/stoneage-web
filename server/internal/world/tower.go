// 楼层挑战（刷楼）：福利商店旁的「楼层挑战使者」把玩家送进挑战大本营（40001），
// 每层的守卫 NPC（数据文件里的 NPCEnemy，道场模式）打赢后自动传下一层，5 层打完传到
// 5 层的「挑战奖励官」旁。必须打通关（打赢最终守卫被传到奖励官旁）才有领奖资格，
// 每轮只能领一次，领完（或没资格对话）自动送回渔村。
package world

import (
	"fmt"
)

// 挑战楼层与奖励（tower.create 配套）。
const (
	towerSeq   = 560  // 窗口编号（避开原版已用的 seq）
	towerHomeF = 2000 // 领完奖送回的渔村落点（挑战使者旁）
	towerHomeX = 69
	towerHomeY = 67
)

// 奖励分四档，rate 是千分比（每项的机率）：技能罐头与合成宠物装备 10 级都按稀稀稀有档给（0.4%/项），
// 稀稀有 0.2%/项、稀有 1%/项；没中上面任何一项时默认送手环7宝箱（打开随机一件合成手环7）。
// 装备有两成机会开出带属性版（地/水/火/风之祝福，attr 按地水火风排），开出时记进服务端日志（towerAttrRate 千分比）。
type towerReward struct {
	rate int    // 千分比机率
	name string // 提示里显示的名字
	item int    // 道具号（罐头或装备，素装）
	attr [4]int // 带属性版的道具号（地/水/火/风），罐头与宝箱不填
}

// towerAttrRate 是装备开成带属性版的千分比机率。
const towerAttrRate = 200

var towerRewards = []towerReward{
	{4, "撕裂伤口3罐头", 33001, [4]int{}},
	{4, "憎恨罐头", 33005, [4]int{}},
	{4, "嗜血技3罐头", 33006, [4]int{}},
	{4, "雪地藏迹罐头", 33007, [4]int{}},
	{4, "浴血狂袭罐头", 33008, [4]int{}},
	{4, "MP攻击3罐头", 33009, [4]int{}},
	{2, "撕裂伤口2罐头", 33000, [4]int{}},
	{2, "T五段攻击罐头", 33003, [4]int{}},
	{2, "T一击必杀改罐头", 33004, [4]int{}},
	{10, "撕裂伤口1罐头", 2240, [4]int{}},
	{10, "狂暴攻击罐头", 33002, [4]int{}},
	{4, "合成头套10", 21500, [4]int{21828, 21829, 21830, 21831}},
	{4, "合成牙套10", 21509, [4]int{21868, 21869, 21870, 21871}},
	{4, "合成胸甲10", 21527, [4]int{21948, 21949, 21950, 21951}},
	{4, "合成背甲10", 21536, [4]int{21988, 21989, 21990, 21991}},
	{4, "合成爪套10", 21518, [4]int{21908, 21909, 21910, 21911}},
	{4, "合成脚防具10(2)", 21545, [4]int{22028, 22029, 22030, 22031}},
	{4, "合成脚防具10(4)", 21554, [4]int{22068, 22069, 22070, 22071}},
	{4, "合成鳍护套10", 21563, [4]int{22108, 22109, 22110, 22111}},
	// 其余（91.8%）：默认送手环7宝箱（打开随机一件合成手环7）
	{918, "手环7宝箱", 32782, [4]int{}},
}

// towerEntryTalk 是楼层挑战使者的对话：队伍里有强力伴侣不让进，否则弹确认窗。
func (w *World) towerEntryTalk(p, n *entity) {
	if w.partyClones(p) != nil { // 强力伴侣会跟着队长传送进楼，挑战楼层不允许
		w.npcSay(p, n, "带着强力伴侣不能挑战楼层，请先收回后再来。")
		return
	}
	w.sendWindow(p, n, "message", BtnYesNo, towerSeq,
		npcText(fmt.Sprintf("%s\n\n要挑战楼层吗？每层的守卫打赢后自动传到下一层，第 5 层打完可以找奖励官领一份随机奖励。\n\n（挑战楼层里不能逃跑，也不能带强力伴侣）", n.name)))
}

// towerEntryReply 确认后传进 1F（确认时再查一次强力伴侣：弹窗期间召唤的也拦住）。
func (w *World) towerEntryReply(p, n *entity, win *npcWindow, button int) {
	if max(abs(n.x-p.x), abs(n.y-p.y)) > 2 || button&BtnYes == 0 {
		return
	}
	if w.partyClones(p) != nil {
		w.sysMsg(p, "带着强力伴侣不能挑战楼层，请先收回后再来。", colorYellow)
		return
	}
	if p.party != nil && !p.isLeader() {
		w.npcSay(p, n, "只有队长才能带队挑战。")
		return
	}
	w.warpTo(p, 40001, 5, 7) // (5,5) 是守卫，传到它正下方两格
}

// towerRewardTalk 是挑战奖励官的对话：只有打赢 5F 最终守卫（刚被传到这格）才有资格领，
// 没资格就说一句话留在原地（不传送）。
func (w *World) towerRewardTalk(p, n *entity) {
	if !p.towerWon {
		w.npcSay(p, n, "还没有挑战成功的资格。从 1F 开始打赢每一层的守卫，最后打倒我身边的大守卫再来找我。")
		return
	}
	w.sendWindow(p, n, "message", BtnYesNo, towerSeq,
		npcText(fmt.Sprintf("%s\n\n恭喜打通全部楼层！要领取一份随机奖励吗？\n\n稀稀稀有奖 0.4%%/项：撕裂伤口3、憎恨、嗜血技3、雪地藏迹、浴血狂袭、MP攻击3（宠技罐头）与合成头套10、牙套10、胸甲10、背甲10、爪套10、脚防具10、鳍护套10\n\n稀稀有奖 0.2%%/项：撕裂伤口2、T五段攻击、T一击必杀改（宠技罐头）\n\n稀有奖 1%%/项：撕裂伤口1、狂暴攻击（宠技罐头）\n\n其余（默认）：手环7宝箱一个（打开随机获得一件合成手环7）；合成装备开出时有两成是带属性版（地 / 水 / 火 / 风之祝福随机一种）\n\n（罐头对宠物使用就能学会技能；领取后会被送回渔村，每轮只能领一次）", n.name)))
}

// towerRewardReply 确认后按机率发奖，发完清掉资格并送回渔村。
// 罐头放进具栏，10 级装备也放进具栏；发之前先看道具栏，技能罐头还要宠物栏有空位（学技能要选宠物）。
func (w *World) towerRewardReply(p, n *entity, win *npcWindow, button int) {
	if max(abs(n.x-p.x), abs(n.y-p.y)) > 2 || button&BtnYes == 0 || !p.towerWon {
		return
	}
	roll := w.rnd.IntN(1000) // 千分比
	var pick *towerReward
	sum := 0
	for i := range towerRewards {
		sum += towerRewards[i].rate
		if roll < sum {
			pick = &towerRewards[i]
			break
		}
	}
	if pick == nil { // 机率表写漏时兜底给装备
		pick = &towerRewards[len(towerRewards)-1]
	}
	def := w.game.Items[pick.item]
	if def == nil {
		return
	}
	// 装备有两成机会开出带属性版（地/水/火/风之祝福四选一）
	if attr := pick.attr; attr[0] > 0 && w.rnd.IntN(1000) < towerAttrRate {
		adef := w.game.Items[attr[w.rnd.IntN(4)]]
		if adef != nil {
			def = adef
		}
	}
	// 技能罐头要对宠物使用（选技能栏），宠物栏满的话学了也用不了，先拒掉
	if def.UseFunc == "ITEM_useSkillCanned" && p.pets.free() < 0 {
		w.sysMsg(p, "宠物栏满了，腾出空位再来领技能罐头。", colorYellow)
		return // 资格保留
	}
	if w.addItem(p.inv, w.newItem(def)) < 0 {
		w.sysMsg(p, "道具栏满了，请清理后再来领奖。", colorYellow)
		return // 资格保留，背包腾出来再领
	}
	p.towerWon = false // 领了这一轮的份，资格用掉
	w.itemsChanged(p)
	w.npcSay(p, n, fmt.Sprintf("恭喜！你获得了【%s】！", def.Name))              // 气泡提示
	w.sysMsg(p, fmt.Sprintf("获得【%s】！马上送你回渔村。", def.Name), colorYellow) // 聊天栏提示
	if def.ID != pick.item { // 开出带属性版：记进日志备查
		w.log.Info("楼层挑战开出带属性装备", "char", p.name, "装备", def.Name, "道具号", def.ID)
	}
	// 只送领奖的人回渔村，不带全队：队友可能还没领（各领各的，领完各自走）
	w.partyWarping = true
	w.warpTo(p, towerHomeF, towerHomeX, towerHomeY)
	w.partyWarping = false
}

// towerClear 记录通关资格：guard5.arg 打赢后被传到奖励官旁（tower/guard5.arg 的 warpfl 指向这里）。
// 组队打的每个队员都记（members 是参战全队）；单打时 members 为空只记发起人。
func (w *World) towerClear(p *entity, members []*entity) {
	p.towerWon = true
	for _, m := range members {
		if m != nil && !isClone(m) {
			m.towerWon = true
		}
	}
}

// Talk 的分派（world.go 的 switch 里 TowerEntry / TowerReward 两个 case 调这里）。
func (w *World) towerTalk(p, n *entity, function string) {
	if max(abs(n.x-p.x), abs(n.y-p.y)) > 2 {
		return
	}
	w.face(p, n)
	if function == "TowerEntry" {
		w.towerEntryTalk(p, n)
	} else {
		w.towerRewardTalk(p, n)
	}
}

// NpcWindowReply 的分派（npcwindow.go 里 TowerEntry / TowerReward 两个 case 调这里）。
func (w *World) towerReply(p, n *entity, win *npcWindow, button int) {
	if win.seq != towerSeq {
		return
	}
	if n.npc.Function == "TowerEntry" {
		w.towerEntryReply(p, n, win, button)
	} else {
		w.towerRewardReply(p, n, win, button)
	}
}
