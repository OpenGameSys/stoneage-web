// 登录令牌（H5 新增）：浏览器只存服务端发的随机令牌，不存密码，也不存密码的 MD5（那就等于密码）。
// - 勾了"记住我"：令牌放 localStorage（sa.login），下次打开页面自动登录，30 天没用就过期；
// - 没勾：令牌只放这个分页的 sessionStorage（关掉分页就没了），只给断线自动重连、服务端换版后整页重载接着玩用。
// 进了游戏把线路与角色记在 sessionStorage（sa.resume），断线重连 / 重载后照着回到同一个角色；自己登出、回选人物时清掉。
// 改密码、找回密码后服务端会让令牌全部作废，下次自动登录失败就清掉、回到输入密码。

export interface LoginToken { account: string; token: string; remember: boolean; }
export interface Resume { line: number; char: number; }

const KEY = "sa.login", RESUME = "sa.resume";

function read(store: Storage, key: string): any {
  try { const s = store.getItem(key); return s ? JSON.parse(s) : null; } catch { return null; }
}
function write(store: Storage, key: string, v: unknown) {
  try { if (v === null) store.removeItem(key); else store.setItem(key, JSON.stringify(v)); } catch { /* 隐私模式等：存不了就算了 */ }
}

/** 这个分页的令牌优先（不管有没有记住），再看记住的 */
export function loadToken(): LoginToken | null {
  const t = read(sessionStorage, KEY) ?? read(localStorage, KEY);
  return t && typeof t.account === "string" && typeof t.token === "string" ? { account: t.account, token: t.token, remember: !!t.remember } : null;
}

/** 记住的令牌（登录页"切换帐号"、预设勾选"记住我"用） */
export function rememberedToken(): LoginToken | null {
  const t = read(localStorage, KEY);
  return t && typeof t.token === "string" ? { account: t.account, token: t.token, remember: true } : null;
}

export function saveToken(t: LoginToken) {
  write(sessionStorage, KEY, t);
  write(localStorage, KEY, t.remember ? t : null);
}

/** 清掉存着的令牌，回传被清掉的（好送 TokenRevoke 叫服务端作废） */
export function forgetToken(): string[] {
  const out = [read(sessionStorage, KEY)?.token, read(localStorage, KEY)?.token].filter((t): t is string => typeof t === "string");
  write(sessionStorage, KEY, null);
  write(localStorage, KEY, null);
  return [...new Set(out)];
}

export function loadResume(): Resume | null {
  const r = read(sessionStorage, RESUME);
  return r && Number.isInteger(r.line) && Number.isInteger(r.char) ? r : null;
}
export function saveResume(r: Resume | null) { write(sessionStorage, RESUME, r); }
