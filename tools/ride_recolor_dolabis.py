# 为 12 类人物生成"白朵拉比斯"骑乘动画：
#   底版 = NewRideNoList[id-1][2]（该类人物骑朵拉比斯的原版合绘动画）
#   输出 = 104460 + (id-1)，帧转 rgba 页、朵拉比斯黄段(209-216)染白灰渐变
# images/302.json 图号连续分配（chunk 302，页 320 起，避开金宝染黑占用的 300/301 与页 200-312）。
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
    # 朵拉比斯黄身段 → 白灰渐变（206-208 亮黄白是白肚皮/高光，保留；人物黄发主要用 206-209，跳过 209 以下）
    if idx == 209: v = 252
    elif idx == 210: v = 248
    elif idx == 211: v = 244
    elif idx == 212: v = 240
    elif idx == 213: v = 230
    elif idx == 214: v = 218
    elif idx == 215: v = 205
    elif idx == 216: v = 190
    else: return None
    return (v, v, v)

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
        out = np.zeros((arr.shape[0], arr.shape[1], 4), dtype=np.uint8)
        lut = {}
        for yy in range(arr.shape[0]):
            for xx in range(arr.shape[1]):
                idx = int(r[yy,xx])
                if idx == 0: continue
                if idx not in lut:
                    lut[idx] = black_map(idx) or pal[idx]
                out[yy,xx,:3] = lut[idx]
                out[yy,xx,3] = 255
        tile = Image.fromarray(out)
    return tile, e

# 12 类人物的底版（骑朵拉比斯）与新号（petlist 下标 2 = 100362 朵拉比斯）
bases = [101307, 101315, 101323, 101331, 101339, 101347, 101355, 101363, 101371, 101379, 101387, 101395]
outs  = [104460, 104461, 104462, 104463, 104464, 104465, 104466, 104467, 104468, 104469, 104470, 104471]

# 全部（含 104440）重新打包：动画帧 → 图号连续 → 页连续
all_anim = []  # (out_no, d1)
todo = [(o, b) for o, b in zip(outs, bases)]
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
