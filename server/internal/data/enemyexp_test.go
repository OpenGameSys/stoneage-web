package data

import "testing"

// ENEMY_getExp 的基础经验表（enemyexptbl.h）有 200 级：101..200 级、Exp = -1 的敌人也要给经验，超过 200 级才是 0。
func TestEnemyExpTableTo200(t *testing.T) {
	if len(enemyBaseExp) != 200 {
		t.Fatalf("基础经验表应有 200 级，现在 %d", len(enemyBaseExp))
	}
	e, tp := &Enemy{Exp: -1}, &EnemyTemp{} // 成长率总和 0 → 档次 5（加成 0），没有特性加成
	for _, c := range []struct{ lv, want int }{{1, 1}, {100, 1800}, {101, 1836}, {140, 3444}, {200, 6460}, {201, 0}} {
		if got := EnemyExp(e, tp, c.lv); got != c.want {
			t.Errorf("%d 级的经验 %d，应为 %d", c.lv, got, c.want)
		}
	}
	for i := 1; i < len(enemyBaseExp); i++ {
		if i != 73 && enemyBaseExp[i] < enemyBaseExp[i-1] { // 原表第 74 级是 956（比 73 级的 959 小），照抄
			t.Errorf("第 %d 级的基础经验 %d 比前一级 %d 小", i+1, enemyBaseExp[i], enemyBaseExp[i-1])
		}
	}
}
