package world

// 会话状态（H5 扩展）：重启前把每个角色的原地遇敌、组队成员、强力伴侣个数存进 characters.session，
// 上线时恢复原来的行为——原地遇敌的接着原地遇敌，原来一队的重聚后自动归队并重新召唤伴侣。
// 存档走 saveProgress 的 30 秒定时存档，kill -9 最多丢 30 秒内的状态变化（退化为上线后自己再开，无损失）。

import (
	"encoding/json"
	"strconv"
	"strings"
)

// sessionState 是 characters.session 的内容。Party 只在队长的记录里写全队成员 ID（包括复制体不算的真人），
// 队员的记录写 PartyLeader（队长的角色 ID）：队长上线时按自己的记录拉人。
type sessionState struct {
	Stay     bool  `json:"stay,omitempty"`     // 原地遇敌开着
	Party    []int `json:"party,omitempty"`    // 队长记录：全队真人的角色 ID（slots[0] 是队长）
	Leader   int   `json:"leader,omitempty"`   // 队员记录：队长的角色 ID
	Partners int   `json:"partners,omitempty"` // 召唤的强力伴侣个数（复制体不落库，上线由本体重新召唤）
}

// sessionString 是 e 当前的会话状态 JSON（saveProgress 的 c.Session）。
func (w *World) sessionString(e *entity) string {
	s := sessionState{Stay: e.stay}
	if p := e.party; p != nil {
		if p.leader() == e {
			for _, m := range p.slots {
				if m != nil && m.kind == "player" && !isClone(m) {
					s.Party = append(s.Party, m.id)
				}
			}
			s.Partners = len(w.partyClones(e))
		} else {
			s.Leader = p.leader().id
		}
	}
	b, err := json.Marshal(s)
	if err != nil {
		return ""
	}
	return string(b)
}

// applySession 是 Enter 里上线恢复：先清掉可能残留的会话状态，再按存档恢复。
func (w *World) applySession(e *entity) {
	var s sessionState
	if e.char.Session != "" {
		if err := json.Unmarshal([]byte(e.char.Session), &s); err != nil {
			return
		}
	}
	e.char.Session = "" // 只用一次：不恢复的状态下次存档就清掉了
	if s.Stay {
		e.stay = true // 原地遇敌：走动或传送会自动取消（world.go 的 leave / walk）
	}
	if s.Leader > 0 && s.Leader != e.id { // 队员：队长在线就归队；不在线等队长上线时按队长的记录拉
		if l := w.players[s.Leader]; l != nil && l.party != nil && l.party.leader() == l && l.party.free() >= 0 &&
			!noPartyFloor(e.floor) && e.floor == l.floor && !e.busy() && !l.busy() {
			w.joinPartyMain(e, l)
		}
	}
	if len(s.Party) > 1 && s.Party[0] == e.id { // 队长：先建起队伍（队员上线归队要看队长已建队），再把已上线的原队员拉回来
		if e.party == nil && !noPartyFloor(e.floor) {
			p := &party{}
			p.slots[0] = e
			e.party = p
			w.broadcastMark(e)
		}
		for _, id := range s.Party[1:] {
			if m := w.players[id]; m != nil && m.party == nil && !m.busy() && m.floor == e.floor {
				w.joinPartyMain(m, e)
			}
		}
		if s.Partners > 0 && e.pets.Battle >= 0 && e.pets.Pets[e.pets.Battle] != nil && e.pets.Pets[e.pets.Battle].HP > 0 {
			for n := 0; n < s.Partners && e.party.free() >= 0; n++ { // 强力伴侣重新召唤（照 ClonePartner 的数量）
				w.createPartner(e)
			}
			w.sysMsg(e, "已恢复下线前的组队与强力伴侣。", colorYellow)
		} else if len(w.partyClones(e)) > 0 || e.party != nil && e.party.leader() == e {
			w.sysMsg(e, "已恢复下线前的组队。", colorYellow)
		}
	}
}

// sessionDump 是 GM /session 的调试输出：列出所有在线角色的会话状态。
func (w *World) sessionDump() string {
	var sb strings.Builder
	for _, e := range w.players {
		if isClone(e) {
			continue
		}
		s := sessionState{Stay: e.stay}
		if p := e.party; p != nil {
			if p.leader() == e {
				s.Partners = len(w.partyClones(e))
			} else {
				s.Leader = p.leader().id
			}
		}
		sb.WriteString(e.name + "：" + strconv.Itoa(e.id))
		if s.Stay {
			sb.WriteString(" 原地遇敌")
		}
		if s.Partners > 0 {
			sb.WriteString(" 队长×" + strconv.Itoa(s.Partners) + "伴侣")
		} else if s.Leader > 0 {
			sb.WriteString(" 队员(队长" + strconv.Itoa(s.Leader) + ")")
		}
		sb.WriteString("\n")
	}
	return sb.String()
}
