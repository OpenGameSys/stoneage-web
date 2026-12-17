package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestLoginTokens(t *testing.T) {
	ctx := context.Background()
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := st.(*sqliteStore)
	a, err := s.CreateAccount(ctx, "Alice", "pw", "code")
	if err != nil {
		t.Fatal(err)
	}
	tok, err := s.IssueToken(ctx, a.ID, true)
	if err != nil || len(tok) != 64 {
		t.Fatalf("发令牌：%q %v", tok, err)
	}
	var stored int
	s.db.QueryRow(`SELECT COUNT(*) FROM login_tokens WHERE hash = ?`, []byte(tok)).Scan(&stored)
	if stored != 0 {
		t.Fatal("库里不能存令牌本身，只能存杂凑")
	}
	if got, rem, err := s.TokenLogin(ctx, "alice", tok); err != nil || got.ID != a.ID || !rem {
		t.Fatalf("令牌应能登录（账号名不分大小写）：%v %v %v", got, rem, err)
	}
	if _, _, err := s.TokenLogin(ctx, "bob", tok); !errors.Is(err, ErrBadLogin) {
		t.Fatal("令牌只能登录发给它的账号")
	}
	// 过期的不能用，而且会被删掉
	s.db.Exec(`UPDATE login_tokens SET expires_at = ?`, time.Now().Add(-time.Minute).Unix())
	if _, _, err := s.TokenLogin(ctx, "alice", tok); !errors.Is(err, ErrBadLogin) {
		t.Fatal("过期的令牌不能登录")
	}
	// 作废
	tok2, _ := s.IssueToken(ctx, a.ID, false)
	if _, rem, err := s.TokenLogin(ctx, "alice", tok2); err != nil || rem {
		t.Fatalf("不记住的令牌也能登录（断线重连用）：%v %v", rem, err)
	}
	s.RevokeToken(ctx, tok2)
	if _, _, err := s.TokenLogin(ctx, "alice", tok2); !errors.Is(err, ErrBadLogin) {
		t.Fatal("作废后不能登录")
	}
	// 改密码、用安全码重设密码都让令牌全部作废
	tok3, _ := s.IssueToken(ctx, a.ID, true)
	if err := s.SetPassword(ctx, "alice", "pw2"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.TokenLogin(ctx, "alice", tok3); !errors.Is(err, ErrBadLogin) {
		t.Fatal("改密码后旧令牌应作废")
	}
	tok4, _ := s.IssueToken(ctx, a.ID, true)
	if err := s.ResetPassword(ctx, "alice", "code", "pw3"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.TokenLogin(ctx, "alice", tok4); !errors.Is(err, ErrBadLogin) {
		t.Fatal("重设密码后旧令牌应作废")
	}
	// 每个账号最多留 TokenMax 个，最旧的先删
	first, _ := s.IssueToken(ctx, a.ID, true)
	for i := 0; i < TokenMax; i++ {
		s.IssueToken(ctx, a.ID, true)
	}
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM login_tokens WHERE account_id = ?`, a.ID).Scan(&n)
	if n != TokenMax {
		t.Errorf("每个账号应只留 %d 个令牌，有 %d 个", TokenMax, n)
	}
	if _, _, err := s.TokenLogin(ctx, "alice", first); !errors.Is(err, ErrBadLogin) {
		t.Error("超过上限时最旧的令牌应被删掉")
	}
}
