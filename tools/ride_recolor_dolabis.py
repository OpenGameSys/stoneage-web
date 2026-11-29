# 为 12 类人物生成"白朵拉比斯"骑乘动画（v2，并集模板染色）：
#   底版 = NewRideNoList[id-1][2]（该类人物骑朵拉比斯的原版合绘动画）
#   输出 = 104460 + (id-1)，帧转 rgba 页、朵拉比斯的黄段(209-216)染白灰渐变
# v1 的错位根源：黄段 209-216 与部分人物的黄发共享，纯下标染色会把人物黄发染白、
#   又把被白肚皮/鬃毛切碎的朵拉小黄块（连通块 <150）漏染成黄斑。
# v2 做法：12 张合绘逐帧结构完全一致、宠物图层位置相同；取 7 个"本体无黄"
#   人物（1/3/5/6/7/8/9）同帧黄色掩膜的并集（按 ox/oy 锚点对齐画布），
#   就是朵拉比斯的精确模板——模板内的黄染白，模板外（人物黄发）保留原色。
# images/302.json 图号连续分配（chunk 302，页 320 起，避开金宝染黑占用的 300/301 与页 200-312）。
import json, struct, gzip, os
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
    # 主黄段 → 白色渐变（v4：整体更白，明暗差收窄到 255→210，暗部不再发灰）。
    # 暗黄只在模板膨胀 1px 的环带内染（朵拉阴影紧贴黄身），人物身体只损失贴背 1px 轮廓。
    if idx == 209: v = 255
    elif idx == 210: v = 254
    elif idx == 211: v = 253
    elif idx == 212: v = 250
    elif idx == 213: v = 245
    elif idx == 214: v = 238
    elif idx == 215: v = 224
    elif idx == 216: v = 210
    elif idx in DARK_SET:
        r, g, b = pal[idx]
        # 暗部也朝白提亮：在原亮度转灰的基础上加 60，再夹到 230 以下保留一点阴影层次
        v = min(230, int(0.5*g + 0.3*r + 0.2*b) + 60)
        return (v, v, v)
    else: return None
    return (v, v, v)

# 朵拉本体实际在用的暗黄/土黄下标（217/218 朵拉不用，人物大量用，排除）
DARK_SET = {71,72,73,74,75,76,77,78,84,86,88,89,194,195,196,197,198,199,200,201,202,203,204}

pgcache={}
def tile8(id):
    e=entry(id)
    if e is None: return None
    key=(e['set'], e['page'])
    if key not in pgcache: pgcache[key]=Image.open(A+"/pages/%s/%05d.webp"%('i8' if e['set']==0 else 'rgba', e['page'])).convert('RGB')
    return np.array(pgcache[key].crop((e['x'],e['y'],e['x']+e['w'],e['y']+e['h'])))[:,:,0]

# —— 朵拉模板：7 个本体无黄人物的黄色掩膜并集（画布坐标） ——
CW, CH = 280, 280
bases = [101307, 101315, 101323, 101331, 101339, 101347, 101355, 101363, 101371, 101379, 101387, 101395]
CLEAN = [0, 2, 4, 5, 6, 7, 8]  # 人物 1/3/5/6/7/8/9（本体站立帧黄 ≤13px）
def frames_of(no):
    d=json.load(open(A+'/anim/%d.json'%no))
    out={}
    for a in d['actions']:
        for fi,f in enumerate(a['frames']): out[(a['dir'],a['type'],fi)] = f[0]
    return out
frs = [frames_of(b) for b in bases]
def canvas_mask(id):
    """黄色掩膜贴到锚点画布（tile 原点在画布 (-ox,-oy) 处）"""
    e=entry(id); m=np.isin(tile8(id), range(209,217))
    out=np.zeros((CH,CW),bool)
    y0,x0=-e['oy'],-e['ox']
    H,W=m.shape
    ys,xs=max(0,y0),max(0,x0); ye,xe=min(CH,y0+H),min(CW,x0+W)
    if ye>ys and xe>xs: out[ys:ye,xs:xe]=m[ys-y0:ye-y0,xs-x0:xe-x0]
    return out
tm_cache={}
def dol_mask(key):
    if key not in tm_cache:
        tm=None
        for k in CLEAN:
            m=canvas_mask(frs[k][key])
            tm = m if tm is None else (tm|m)
        # 膨胀 1px：覆盖紧贴黄身的暗黄阴影环带
        p=np.pad(tm,1)
        tm = (p[:-2,1:-1]|p[2:,1:-1]|p[1:-1,:-2]|p[1:-1,2:]
              |p[:-2,:-2]|p[:-2,2:]|p[2:,:-2]|p[2:,2:]) | tm
        tm_cache[key]=tm
    return tm_cache[key]

def frame_rgba(id, key):
    e=entry(id)
    if e is None: return None, None
    key2=(e['set'], e['page'])
    if key2 not in pgcache: pgcache[key2]=Image.open(A+"/pages/%s/%05d.webp"%('i8' if e['set']==0 else 'rgba', e['page'])).convert('RGBA')
    pg=pgcache[key2]
    tile=pg.crop((e['x'],e['y'],e['x']+e['w'],e['y']+e['h']))
    if e['set']==0:
        arr = np.array(tile)
        r = arr[:,:,0]
        # 朵拉模板（画布坐标）裁回 tile 坐标：tile 坐标 (yy,xx) = 画布 (y0+yy, x0+xx)
        tm = dol_mask(key)
        y0,x0 = -e['oy'], -e['ox']
        H,W = r.shape
        sub = tm[max(0,y0):min(CH,y0+H), max(0,x0):min(CW,x0+W)]
        ty, tx = max(0,y0)-y0, max(0,x0)-x0      # sub 在 tile 坐标里的起点
        tmpl = np.zeros(r.shape, bool)
        h2,w2 = sub.shape
        tmpl[ty:ty+h2, tx:tx+w2] = sub
        paint = (np.isin(r, range(209,217)) | np.isin(r, list(DARK_SET))) & tmpl
        out = np.zeros((arr.shape[0], arr.shape[1], 4), dtype=np.uint8)
        lut = {}
        for yy in range(arr.shape[0]):
            for xx in range(arr.shape[1]):
                idx = int(r[yy,xx])
                if idx == 0: continue
                if paint[yy,xx]:
                    if idx not in lut: lut[idx] = black_map(idx) or pal[idx]
                    out[yy,xx,:3] = lut[idx]
                else:
                    out[yy,xx,:3] = pal[idx]
                out[yy,xx,3] = 255
        tile = Image.fromarray(out)
    return tile, e

outs = [104460+i for i in range(12)]

# 全部重新打包：动画帧 → 图号连续 → 页连续
all_anim = []  # (out_no, d1)
for out_no, base_no in zip(outs, bases):
    d1 = json.load(open(A+'/anim/%d.json'%base_no))
    all_anim.append((out_no, d1))
    print(out_no, '← 底版', base_no, '动作', len(d1['actions']))

frames_flat=[]
actions_per_anim=[]
for (out_no, d1), base_no in zip(all_anim, bases):
    frb = frames_of(base_no)
    meta=[]
    for a1 in d1['actions']:
        fr=[]
        for fi, f in enumerate(a1['frames']):
            t,e=frame_rgba(f[0], (a1['dir'],a1['type'],fi))
            fr.append(len(frames_flat))
            frames_flat.append((t,e))
        meta.append({'dir':a1['dir'],'type':a1['type'],'ticks':a1['ticks'],'freeze':a1.get('freeze',0),'frames':fr})
    actions_per_anim.append((out_no, meta))
print('总帧数', len(frames_flat))

PAGE_W=1024
pages_out={}
page_no=320
entries=[]
cur=Image.new('RGBA',(PAGE_W,1024),(0,0,0,0))
cx=cy=rowh=0
CHUNK=302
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
# 清掉旧的自建页（320-379），防残留
for f in os.listdir(A+'/pages/rgba'):
    no = int(f[:5])
    if 320 <= no < 380:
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
