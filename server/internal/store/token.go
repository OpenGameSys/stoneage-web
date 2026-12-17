package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"
)

// 登录令牌（H5 新增，原版没有）：给"记住我"与断线自动重连用，浏览器存令牌而不是密码的 MD5（那等于密码本身）。
// 令牌是 32 字节随机数（64 位十六进制），库里只存它的 SHA-256；每次用了就把期限往后推（滑动期限）。
// 记住我的令牌放 30 天，只为这一个分页断线重连的放 1 天；每个账号最多留 TokenMax 个，旧的先删。
// 改密码（SetPassword，含 GM /setpw）、用安全码重设密码都会让这个账号的令牌全部作废。
const (
	TokenRememberTTL = 30 * 24 * time.Hour
	TokenSessionTTL  = 24 * time.Hour
	TokenMax         = 20
)

func tokenHash(token string) []byte { h := sha256.Sum256([]byte(token)); return h[:] }

func tokenTTL(remember bool) time.Duration {
	if remember {
		return TokenRememberTTL
	}
	return TokenSessionTTL
}

func (s *sqliteStore) IssueToken(ctx context.Context, accountID int64, remember bool) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token, now := hex.EncodeToString(b), time.Now()
	rem := 0
	if remember {
		rem = 1
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM login_tokens WHERE expires_at < ?`, now.Unix()); err != nil {
		return "", err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO login_tokens(hash, account_id, remember, created_at, expires_at) VALUES(?,?,?,?,?)`,
		tokenHash(token), accountID, rem, now.Unix(), now.Add(tokenTTL(remember)).Unix()); err != nil {
		return "", err
	}
	// 每个账号只留最新的 TokenMax 个
	_, err := s.db.ExecContext(ctx, `DELETE FROM login_tokens WHERE account_id = ? AND hash NOT IN
		(SELECT hash FROM login_tokens WHERE account_id = ? ORDER BY created_at DESC, rowid DESC LIMIT ?)`, accountID, accountID, TokenMax)
	return token, err
}

func (s *sqliteStore) TokenLogin(ctx context.Context, name, token string) (Account, bool, error) {
	var a Account
	var rem int
	var expires int64
	err := s.db.QueryRowContext(ctx, `SELECT a.id, a.name, t.remember, t.expires_at FROM login_tokens t JOIN accounts a ON a.id = t.account_id
		WHERE t.hash = ? AND a.name = ?`, tokenHash(token), name).Scan(&a.ID, &a.Name, &rem, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, false, ErrBadLogin
	}
	if err != nil {
		return Account{}, false, err
	}
	now := time.Now()
	if expires < now.Unix() {
		_ = s.RevokeToken(ctx, token)
		return Account{}, false, ErrBadLogin
	}
	_, err = s.db.ExecContext(ctx, `UPDATE login_tokens SET expires_at = ? WHERE hash = ?`, now.Add(tokenTTL(rem == 1)).Unix(), tokenHash(token))
	return a, rem == 1, err
}

func (s *sqliteStore) RevokeToken(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM login_tokens WHERE hash = ?`, tokenHash(token))
	return err
}

// revokeAccountTokens：改密码 / 重设密码后，这个账号所有记住的登录都要重新输入密码
func (s *sqliteStore) revokeAccountTokens(ctx context.Context, accountID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM login_tokens WHERE account_id = ?`, accountID)
	return err
}
