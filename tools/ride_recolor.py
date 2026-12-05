# 为 12 类人物生成"黑金宝"骑乘动画：
#   底版 = NewRideNoList[id-1][6]（该类人物骑卡卡金宝的原版合绘动画）
#   输出 = 104440 + (id-1)，帧转 rgba 页、金宝红染黑灰渐变
# images/300.json 图号连续分配（104440 的条目也重排）。
import json, struct, gzip, os, re
from PIL import Image
import numpy as np
A='/mnt/data/stoneage-web/repo/assets'
buf = gzip.open(A+'/index.bin.gz','rb').read()
o=8; chunks=struct.unpack_from('<I',buf,o)[0]; o+=4; ch={}
for i in range(chunks):
    c,n = struct.unpack_from('<II',buf,o); ch[c]=[o+8,n]; o+=8+n*16
def entry(id):
    c=id>>12; i=id&0xFFF
    if c not in ch: return None
    base,n=ch[c]
    if i>=n: return None
    p=base+i*16
    if buf[p]==255: return None
    page,x,y,w,h,ox,oy = struct.unpack_from('<7h', buf, p+2)
    return dict(set=buf[p],page=page,x=x,y=y,w=w,h=h,ox=ox,oy=oy)
pal_im = Image.open(A+'/palettes.png').convert('RGB')
pal = [pal_im.getpixel((i,0)) for i in range(256)]

def black_map(idx):
    # 只染金宝真正的主色段 224-233（金宝身上 96% 的红）。24-37 / 234-239 原来也染，
    # 但那些段金宝几乎不用（每帧合计 <60 像素），反而是人物衣物在用（人物1 的红帽红衣约 900 像素）——
    # 染了会把人物衣物一起变黑（"错位"），所以保留原色。
    if 224 <= idx <= 227: v = 85 - (idx-224)*9
    elif 228 <= idx <= 233: v = 35 - (idx-228)*4
    else: return None
    return (max(10,v),)*3

# 人物衣物也用 224-233 段（骑白虎合绘里同人物也大面积出现这些下标），光靠下标区分不了金宝和人物。
# 加空间掩膜：目标下标的连通块 ≥150 像素（金宝的大团）或 y ≥ 0.62×tile 高（金宝的身体区）才染，
# 其余（人物的红帽、红衣碎块）保留原色。
from collections import deque
def paint_mask(idx_img):
    mask = (idx_img >= 224) & (idx_img <= 233)
    if not mask.any():
        return mask
    H, W = mask.shape
    lab = np.zeros((H, W), int); cur = 0; sizes = [0]
    for y in range(H):
        for x in range(W):
            if mask[y, x] and lab[y, x] == 0:
                cur += 1; q = deque([(y, x)]); lab[y, x] = cur; s = 0
                while q:
                    cy, cx = q.popleft(); s += 1
                    for dy, dx in ((1,0),(-1,0),(0,1),(0,-1)):
                        ny, nx = cy+dy, cx+dx
                        if 0 <= ny < H and 0 <= nx < W and mask[ny, nx] and lab[ny, nx] == 0:
                            lab[ny, nx] = cur; q.append((ny, nx))
                sizes.append(s)
    big = np.zeros((H, W), bool)
    for k, s in enumerate(sizes):
        if k and s >= 150:
            big |= lab == k
    return big | (mask & (np.arange(H)[:, None] >= 0.62 * H))

pgcache={}
def frame_rgba(id):
    e=entry(id)
    if e is None: return None, None
    key=(e['set'], e['page'])
    if key not in pgcache: pgcache[key]=Image.open(A+"/pages/%s/%05d.webp"%('i8' if e['set']==0 else 'rgba', e['page'])).convert('RGBA')
    pg=pgcache[key]
    tile=pg.crop((e['x'],e['y'],e['x']+e['w'],e['y']+e['h']))
    if e['set']==0:
        arr = np.array(tile)
        r = arr[:,:,0]
        paint = paint_mask(r)  # 金宝空间掩膜：掩膜内的目标下标染黑，掩膜外（人物衣物）保留
        black = {}
        out = np.zeros((arr.shape[0], arr.shape[1], 4), dtype=np.uint8)
        for yy in range(arr.shape[0]):
            for xx in range(arr.shape[1]):
                idx = int(r[yy,xx])
                if idx == 0: continue
                if paint[yy,xx]:
                    if idx not in black:
                        black[idx] = black_map(idx) or tuple(int(v) for v in pal[idx])
                    out[yy,xx,:3] = black[idx]
                else:
                    out[yy,xx,:3] = pal[idx]
                out[yy,xx,3] = 255
        tile = Image.fromarray(out)
    return tile, e

# 12 类人物的底版（骑卡卡金宝）与新号
bases = [101311, 101319, 101327, 101335, 101343, 101351, 101359, 101367, 101375, 101383, 101391, 101399]
outs  = [104441, 104442, 104443, 104444, None,    104445, 104446, 104447, 104448, 104449, 104450, 104451]
# 人物5 的 104440 已生成过（底版 101343），跳过但保留。

# 全部（含 104440）重新打包：动画帧 → 图号连续 → 页连续
all_anim = []  # (out_no, d1)
todo = [(104440, 101343)] + [(o, b) for o, b in zip(outs, bases) if o]
for out_no, base_no in todo:
    d1 = json.load(open(A+'/anim/%d.json'%base_no))
    all_anim.append((out_no, d1))
    print(out_no, '← 底版', base_no, '动作', len(d1['actions']))

frames_flat=[]
actions_per_anim=[]
for out_no, d1 in all_anim:
    meta=[]
    for a1 in d1['actions']:
        fr=[]
        for f in a1['frames']:
            t,e=frame_rgba(f[0])
            fr.append(len(frames_flat))
            frames_flat.append((t,e))
        meta.append({'dir':a1['dir'],'type':a1['type'],'ticks':a1['ticks'],'freeze':a1.get('freeze',0),'frames':fr})
    actions_per_anim.append((out_no, meta))
print('总帧数', len(frames_flat))

PAGE_W=1024
pages_out={}
page_no=200
entries=[]
cur=Image.new('RGBA',(PAGE_W,1024),(0,0,0,0))
cx=cy=rowh=0
CHUNK=300
def flush():
    global cur,cx,cy,rowh,page_no
    if cx>0 or cy>0:
        h=cy+rowh
        pages_out[page_no]=cur.crop((0,0,PAGE_W,h))
    cur=Image.new('RGBA',(PAGE_W,1024),(0,0,0,0))
    cx=cy=0; rowh=0
    page_no+=1
for t,e in frames_flat:
    w,h=t.size
    if cx+w>PAGE_W:
        cy+=rowh; cx=0; rowh=0
    if cy+h>1024:
        flush()
    cur.alpha_composite(t,(cx,cy))
    entries.append((len(entries), page_no, cx, cy, w, h, e['ox'], e['oy']))
    cx+=w; rowh=max(rowh,h)
flush()
os.makedirs(A+'/pages/rgba',exist_ok=True)
# 清掉旧的自建页（200-214），防残留
for f in os.listdir(A+'/pages/rgba'):
    no = int(f[:5])
    if 200 <= no < 260:
        os.remove(A+'/pages/rgba/'+f)
for no,im in pages_out.items():
    im.save(A+'/pages/rgba/%05d.webp'%no, 'WEBP', lossless=True)
print('页数',len(pages_out), sorted(pages_out))
chunks_out={}
for (gid,page,x,y,w,h,ox,oy) in entries:
    c, ix = CHUNK + (gid>>12), gid & 0xFFF
    lst = chunks_out.setdefault(c, [0]*4096)
    lst[ix]=[1,page,x,y,w,h,ox,oy]
for c, lst in sorted(chunks_out.items()):
    json.dump({'base':c<<12,'img':lst}, open(A+'/images/%d.json'%c,'w'))
    print('images/%d.json 写好' % c)
for out_no, meta in actions_per_anim:
    anim={'id':out_no,'pages':['rgba/%05d'%p for p in sorted(pages_out)],
          'actions':[{'dir':m['dir'],'type':m['type'],'ticks':m['ticks'],'freeze':m['freeze'],
                      'frames':[[((CHUNK+(i>>12))<<12)+(i&0xFFF),0,0,0] for i in m['frames']]} for m in meta]}
    json.dump(anim, open(A+'/anim/%d.json'%out_no,'w'))
print('动画写好:', [a[0] for a in actions_per_anim])
