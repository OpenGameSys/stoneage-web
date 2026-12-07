package battle

import "testing"

// 统计两个同速玩家普攻同一目标时服务端产出合击的频率（应接近 96%）
func TestJointRate(t *testing.T) {
	p0, p1 := player(0), player(1)
	e := enemy(EnemySlot(0), "at:0;0;9") // 不防御，纯挨打
	t.Logf("p0 Quick=%v p1 Quick=%v", p0.Quick, p1.Quick)
	nJoint := 0
	const N = 500
	for seed := uint64(1); seed <= N; seed++ {
		b := New(rnd(seed))
		q0, q1, qe := *p0, *p1, *e
		q0.fixed, q1.fixed, qe.fixed = false, false, false
		q0.HP, q1.HP, qe.HP, qe.MaxHP = 10000, 10000, 100000, 100000
		b.Add(&q0)
		b.Add(&q1)
		b.Add(&qe)
		cmds := map[int]Command{0: {Kind: Attack, Target: 15}, 1: {Kind: Attack, Target: 15}}
		ev := b.Resolve(cmds)
		for _, x := range ev {
			if x.Kind == Attack && x.Actor < 10 && x.Joint >= 2 {
				nJoint++
				break
			}
		}
	}
	t.Logf("500 回合中出现合击的回合数：%d（%.0f%%）", nJoint, float64(nJoint)/N*100)
	if nJoint < 300 {
		t.Fatalf("合击率过低：%d/500", nJoint)
	}
}

// 三个同速的人合击同一目标：只能有一波合击（先成的组把人拿走，剩下的人不能再自成一组），
// 每个攻击者一回合最多出一次攻击事件。
func TestJointOncePerTurn(t *testing.T) {
	nJoint := 0
	for seed := uint64(1); seed < 200; seed++ {
		b := New(rnd(seed))
		p0, p1, p2 := *player(0), *player(1), *player(2)
		p0.fixed, p1.fixed, p2.fixed = false, false, false
		p0.HP, p1.HP, p2.HP = 10000, 10000, 10000
		e := *enemy(EnemySlot(0), "gu:1")
		e.HP, e.MaxHP = 1 << 30, 1 << 30
		b.Add(&p0); b.Add(&p1); b.Add(&p2); b.Add(&e)
		cmds := map[int]Command{0: {Kind: Attack, Target: 15}, 1: {Kind: Attack, Target: 15}, 2: {Kind: Attack, Target: 15}}
		var seen [Slots]int
		for _, x := range b.Resolve(cmds) {
			if x.Kind == Attack && x.Actor < 10 {
				seen[x.Actor]++
				nJoint++
			}
		}
		for i, n := range seen {
			if n > 1 {
				t.Fatalf("seed %d：攻击者 %d 一回合出了 %d 次攻击", seed, i, n)
			}
		}
	}
	if nJoint == 0 {
		t.Fatal("200 个 seed 一个合击都没出：测试无效")
	}
	t.Logf("合击事件 %d 条", nJoint)
}
