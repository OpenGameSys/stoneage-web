// 楼层挑战（刷楼）：福利商店旁的「楼层挑战使者」把玩家送进挑战大本营（40001），
// 每层的守卫 NPC（数据文件里的 NPCEnemy，道场模式）打赢后自动传下一层，5 层打完传到
// 5F 的「挑战奖励官」旁。必须打通关（打赢最终守卫被传到奖励官旁）才有领奖资格，
// 每轮只能领一次，领完（或没资格对话）自动送回渔村。
package world

import (
	"fmt"
)

// 挑战楼层与奖励（tower.create 配套）。
const (
	towerSeq   = 560  // 窗口编号（避开原版已用的 seq）
	towerRate1 = 5    // 润泽手环的机率（%），剩下的在三件宝箱里随机
	towerHomeF = 2000 // 领完奖送回的渔村落点（挑战使者旁）
	towerHomeX = 69
	towerHomeY = 67
)

// 奖励池：[0] 是稀有奖（towerRate1%），其余均分。
var towerRewards = []int{22686, 32780, 32782, 32781} // 润泽手环、铠10宝箱、手环7宝箱、兜11宝箱

// towerEntryTalk 是楼层挑战使者的对话：弹确认窗。
func (w *World) towerEntryTalk(p, n *entity) {
	w.sendWindow(p, n, "message", BtnYesNo, towerSeq,
		npcText(fmt.Sprintf("%s\n\n要挑战楼层吗？每层的守卫打赢后自动传到下一层，第 5 层打完可以找奖励官领一份随机奖励。\n\n（挑战楼层里不能逃跑）", n.name)))
}

// towerEntryReply 确认后传进 1F。
func (w *World) towerEntryReply(p, n *entity, win *npcWindow, button int) {
	if max(abs(n.x-p.x), abs(n.y-p.y)) > 2 || button&BtnYes == 0 {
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
		npcText(fmt.Sprintf("%s\n\n恭喜打通全部楼层！要领取一份随机奖励吗？（%d%% 是润泽手环，其余是铠10宝箱、手环7宝箱、兜11宝箱之一）\n\n（领取后会被送回渔村，每轮只能领一次）", n.name, towerRate1)))
}

// towerRewardReply 确认后按机率发奖，发完清掉资格并送回渔村。
func (w *World) towerRewardReply(p, n *entity, win *npcWindow, button int) {
	if max(abs(n.x-p.x), abs(n.y-p.y)) > 2 || button&BtnYes == 0 || !p.towerWon {
		return
	}
	id := towerRewards[0]
	if w.rnd.IntN(100) >= towerRate1 { // 没中稀有奖：三件宝箱均分
		id = towerRewards[1+w.rnd.IntN(len(towerRewards)-1)]
	}
	def := w.game.Items[id]
	if def == nil {
		return
	}
	if w.addItem(p.inv, w.newItem(def)) < 0 {
		w.sysMsg(p, "道具栏满了，请清理后再来领奖。", colorYellow)
		return // 资格保留，背包腾出来再领
	}
	p.towerWon = false // 领了这一轮的份，资格用掉
	w.itemsChanged(p)
	w.npcSay(p, n, fmt.Sprintf("恭喜！你获得了【%s】！", def.Name))              // 气泡提示
	w.sysMsg(p, fmt.Sprintf("获得【%s】！马上送你回渔村。", def.Name), colorYellow) // 聊天栏提示
	w.warpTo(p, towerHomeF, towerHomeX, towerHomeY)
}

// towerClear 记录通关资格：guard5.arg 打赢后被传到奖励官旁（tower/guard5.arg 的 warpfl 指向这里）。
func (w *World) towerClear(p *entity) {
	p.towerWon = true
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
