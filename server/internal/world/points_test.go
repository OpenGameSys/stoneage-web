package world

import (
	"context"
	"errors"
	"testing"

	"sa/server/internal/store"
)

// 积分（私服扩展）：存在账号上，同账号的角色共用；GM /point 查询与加减。
func TestPoints(t *testing.T) {
	_, db, _ := setup(t)
	ctx := context.Background()

	// 两个账号、各一个角色；同账号再建第二个角色验证共用
	mk := func(acc, name string) (int64, int64) {
		a, err := db.AccountByName(ctx, acc)
		if err != nil {
			a, err = db.CreateAccount(ctx, acc, "0", "")
			if err != nil {
				t.Fatal(err)
			}
		}
		c := store.Character{AccountID: a.ID, Name: name, Sprite: 100700, Level: 1, Hometown: 1, Floor: 100, X: 100, Y: 100, Face: 30000,
			Vital: 10, Str: 10, Tgh: 10, Dex: 10, Earth: 10, Charm: 60, HP: -1, MP: 100}
		c2, err := db.CreateCharacter(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		return a.ID, c2.ID
	}
	acc1, ch1 := mk("积分测试一", "积分角色一")
	_, ch1b := mk("积分测试一", "积分角色二")
	acc2, _ := mk("积分测试二", "积分角色三")

	// 初始 0
	if n, _ := db.GetPoints(ctx, acc1); n != 0 {
		t.Fatalf("初始积分应为 0，实际 %d", n)
	}
	// 加 100
	if n, err := db.AddPoints(ctx, acc1, 100); err != nil || n != 100 {
		t.Fatalf("加 100 后应 100：%d %v", n, err)
	}
	// 同账号第二个角色查询也应 100（共用）
	if n, _ := db.GetPoints(ctx, acc1); n != 100 {
		t.Fatalf("同账号另一角色查询应 100，实际 %d", n)
	}
	// 扣 30
	if n, err := db.AddPoints(ctx, acc1, -30); err != nil || n != 70 {
		t.Fatalf("扣 30 后应 70：%d %v", n, err)
	}
	// 扣成负数拒绝
	if _, err := db.AddPoints(ctx, acc1, -80); !errors.Is(err, store.ErrBadPoints) {
		t.Fatalf("扣成负数应 ErrBadPoints：%v", err)
	}
	if n, _ := db.GetPoints(ctx, acc1); n != 70 {
		t.Fatalf("拒绝后积分应仍 70，实际 %d", n)
	}
	// 账号之间不串
	if n, _ := db.GetPoints(ctx, acc2); n != 0 {
		t.Fatalf("别的账号应 0，实际 %d", n)
	}
	// 按角色名查所属账号
	id, name, err := db.AccountIDOfChar(ctx, "积分角色二")
	if err != nil || id != acc1 || name != "积分角色二" {
		t.Fatalf("AccountIDOfChar 应回 acc1：%d %s %v", id, name, err)
	}
	if _, _, err := db.AccountIDOfChar(ctx, "不存在的角色"); !errors.Is(err, store.ErrBadLogin) {
		t.Fatalf("不存在的角色应 ErrBadLogin：%v", err)
	}
	// GM 命令：在线角色查询与发放（ch1 上线，GM 从自己发）
	_ = ch1
	_ = ch1b
}
