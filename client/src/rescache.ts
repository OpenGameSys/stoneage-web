// 资源缓存（额外新功能）：界面资源（图集页、调色板、二进制索引等）存浏览器 IndexedDB，
// 启动时先向服务器要 md5 清单（/assets/hashes.json，no-cache 很小），
// 本地存的版本与清单一致就直接用，不一致（服务器更新过）才重新下载——资源没变时几乎零流量。
// 浏览器不给用 IndexedDB（私密浏览、被禁用）时退回普通 fetch，行为同旧版。

export interface ResRecord { md5: string; blob: Blob }

const DB = "sa-res", STORE = "files";
let dbp: Promise<IDBDatabase | null> | null = null;

function db(): Promise<IDBDatabase | null> {
  dbp ??= new Promise((resolve) => {
    try {
      const req = indexedDB.open(DB, 1);
      req.onupgradeneeded = () => { req.result.createObjectStore(STORE); };
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => resolve(null);
      req.onblocked = () => resolve(null);
    } catch { resolve(null); }
  });
  return dbp;
}

async function getRecord(url: string): Promise<ResRecord | null> {
  const d = await db();
  if (!d) return null;
  return new Promise((resolve) => {
    try {
      const req = d.transaction(STORE, "readonly").objectStore(STORE).get(url);
      req.onsuccess = () => resolve((req.result as ResRecord | undefined) ?? null);
      req.onerror = () => resolve(null);
    } catch { resolve(null); }
  });
}

async function putRecord(url: string, rec: ResRecord): Promise<void> {
  const d = await db();
  if (!d) return;
  try {
    const tx = d.transaction(STORE, "readwrite");
    tx.objectStore(STORE).put(rec, url);
  } catch { /* 存不进去就当没有缓存 */ }
}

/** 服务器的 md5 清单（init 时取一次；取不到就当作全部不匹配 → 照旧走网络） */
let hashes: Record<string, string> | null = null;

/** 启动时调一次：取 /assets/hashes.json。失败不阻塞（清单只是优化，拿不到就走普通 fetch） */
export async function initResCache(root: string): Promise<void> {
  try {
    const res = await fetch(root + "hashes.json", { cache: "no-cache" });
    if (res.ok) hashes = await res.json();
  } catch { hashes = null; }
}

/**
 * 带校验的资源获取：返回 Blob。
 * - 本地有缓存且记录的 md5 与服务器清单一致 → 直接用（零网络流量）
 * - 否则 fetch 网络（浏览器自己可能还有 HTTP 缓存），下载后连清单里的 md5 一起存进 IndexedDB
 * - 服务器清单拿不到（init 失败）→ 有缓存也重新 fetch（保守，行为同旧版）
 */
export async function resFetch(url: string): Promise<Blob> {
  const rec = hashes ? await getRecord(url) : null;
  const path = url.split("/").slice(2).join("/"); // 去掉开头的 "/assets/"（root），剩下的是资源相对路径（hashes.json 的键）
  const want = hashes?.[path];
  if (rec && want && rec.md5 === want) return rec.blob;
  const res = await fetch(url);
  if (!res.ok) throw new Error(`${url}: ${res.status}`);
  const blob = await res.blob();
  if (want) putRecord(url, { md5: want, blob }); // 清单里没有的（动态生成）不缓存
  return blob;
}
